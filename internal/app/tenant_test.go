package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"ai-deal-closer/internal/modules/identity"
)

const loginBody = `{"email":"owner@contoh.test","password":"kata-sandi-panjang"}`

func addOwner(t *testing.T, a *App) {
	t.Helper()
	if _, err := a.identity.CreateOwner(t.Context(), "owner@contoh.test", "kata-sandi-panjang", "Toko Uji"); err != nil {
		t.Fatal(err)
	}
}

func TestTokoLainTidakTerlihatDanTidakBisaDiubah(t *testing.T) {
	t.Parallel()
	c := start(t)
	c.rush()
	a := c.post("/api/conversations", `{"channel":"whatsapp","buyer":"Rahasia A","text":"halo"}`, 200)
	storeA, owner := c.store, c.http

	c.visitor()
	if c.store == storeA {
		t.Fatal("dua pengunjung mendapat toko yang sama")
	}
	b := c.state()
	if len(b.Demands)+len(b.Orders)+len(b.Approvals)+len(b.Conversations)+len(b.Messages)+len(b.Runs)+len(b.Tasks)+len(b.Promises) != 0 {
		t.Fatalf("toko baru melihat data toko lain: %+v", b)
	}
	// ID asli milik toko A harus dijawab persis seperti ID yang tidak ada.
	send := func(path, body string) string {
		req, _ := http.NewRequest("POST", c.url+path, strings.NewReader(body))
		res, err := c.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var e struct{ Code, Message string }
		if err := json.NewDecoder(res.Body).Decode(&e); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(res.StatusCode, e)
	}
	for _, r := range []struct {
		path, body string
		id, none   any
	}{
		{"/api/demands/%v/accept-offer", "", demandID(a, cod), 999999},
		{"/api/approvals/%v", `{"approve":true}`, a.Approvals[0].ID, 999999},
		{"/api/conversations/%v/messages", `{"text":"halo"}`, a.Conversations[0].ID, 999999},
		{"/api/conversations/%v/takeover", "", a.Conversations[0].ID, 999999},
		{"/api/conversations/%v/release", "", a.Conversations[0].ID, 999999},
		{"/api/conversations/%v/replies", `{"text":"halo"}`, a.Conversations[0].ID, 999999},
		{"/api/conversations/%v/deal", `{"qty":1,"price":500000,"payment":"transfer"}`, a.Conversations[0].ID, 999999},
		{"/api/simulator/orders/%v/pay", "", orderOf(a, shopify).ID, 999999},
		{"/pay/%v", "", orderOf(a, wa).Token, "TIDAKADA"},
	} {
		got, want := send(fmt.Sprintf(r.path, r.id), r.body), send(fmt.Sprintf(r.path, r.none), r.body)
		if got != want || !strings.HasPrefix(got, "4") {
			t.Errorf("%s dari toko lain: %s, ID yang tidak ada: %s", r.path, got, want)
		}
	}
	c.rush() // reset toko B tidak menyentuh toko A

	c.http = owner
	after := c.state()
	if len(after.Demands) != len(a.Demands) || len(after.Messages) != len(a.Messages) || len(after.Traces) != len(a.Traces) {
		t.Fatal("aksi toko lain meninggalkan bekas di toko A")
	}
	c.check(after, 2, 0, map[string]string{wa: "reserved", shopify: "reserved", cod: "needs_approval"})
}

func TestDatabaseMenolakRelasiLintasToko(t *testing.T) {
	t.Parallel()
	c := start(t)
	s := c.rush()
	c.visitor()
	_, err := c.srv.db.Exec(`INSERT INTO offers (store_id, demand_id, terms, created_at) VALUES (?, ?, '{}', 0)`, c.store, s.Demands[0].ID)
	if err == nil {
		t.Fatal("tawaran toko B boleh menunjuk permintaan toko A")
	}
}

func TestJejakSSEHanyaUntukTokonya(t *testing.T) {
	t.Parallel()
	c := start(t)
	storeA := c.http
	c.visitor()
	res, err := c.http.Get(c.url + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewScanner(res.Body)
	lines.Buffer(nil, 1<<20)
	lines.Scan() // ": terhubung", jadi langganan sudah aktif

	storeB := c.http
	c.http = storeA
	c.post("/api/demands", `{"channel":"whatsapp","buyer":"Punya A","qty":1,"price":500000,"payment":"transfer"}`, 200)
	c.http = storeB
	c.post("/api/demands", `{"channel":"whatsapp","buyer":"Punya B","qty":1,"price":500000,"payment":"transfer"}`, 200)
	for lines.Scan() {
		if strings.Contains(lines.Text(), "Punya A") {
			t.Fatal("jejak toko A terkirim ke toko B")
		}
		if strings.Contains(lines.Text(), "Punya B") {
			return
		}
	}
	t.Fatal("jejak toko B tidak terkirim")
}

func TestSesi(t *testing.T) {
	t.Parallel()
	c := start(t)
	addOwner(t, c.srv)
	guest := c.store
	c.post("/api/demo/session", "", 200)
	if c.get("/api/session").StoreID != guest {
		t.Error("pengunjung yang sama mendapat toko baru")
	}
	c.post("/api/login", `{"email":"owner@contoh.test","password":"salah-sekali-pun"}`, 401)
	c.post("/api/login", `{"email":"tidak@ada.test","password":"kata-sandi-panjang"}`, 401)
	c.post("/api/login", loginBody, 200)
	if c.get("/api/session").StoreID == guest {
		t.Error("login owner masih memakai toko pengunjung")
	}
	jar := c.http.Jar
	res, _ := http.NewRequest("GET", c.url, nil)
	old := jar.Cookies(res.URL)
	c.post("/api/logout", "", 200)
	c.http = &http.Client{}
	req, _ := http.NewRequest("GET", c.url+"/api/state", nil)
	req.AddCookie(old[0])
	c.do(req, "", 401) // cookie lama tidak hidup lagi setelah keluar

	for range 40 {
		req, _ := http.NewRequest("POST", c.url+"/api/login", strings.NewReader(`{"email":"x@y.z","password":"salah"}`))
		res, err := c.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == 429 {
			return
		}
	}
	t.Error("tebakan password tidak dibatasi")
}

func TestTokoPengunjungDihapusSetelahSesiHabis(t *testing.T) {
	t.Parallel()
	c := start(t)
	addOwner(t, c.srv)
	c.rush()
	c.post("/api/conversations", `{"channel":"whatsapp","buyer":"Budi","text":"430rb?"}`, 200)
	if err := c.srv.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.state() // sesi masih berlaku
	c.now = c.now.Add(identity.SessionTTL + time.Second)
	if err := c.srv.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"stores", "users"} {
		var n int
		if err := c.srv.db.QueryRow(`SELECT count(*) FROM ` + q).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s tersisa %d, mau hanya milik owner (%v)", q, n, err)
		}
	}
	for _, q := range []string{"demands", "messages", "audit_traces", "skus", "sessions"} {
		var n int
		if err := c.srv.db.QueryRow(`SELECT count(*) FROM ` + q).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s tersisa %d (%v)", q, n, err)
		}
	}
}

func TestPemilikDivalidasi(t *testing.T) {
	t.Parallel()
	a := start(t).srv
	for _, in := range [][3]string{{"bukan email", "kata-sandi-panjang", "Toko"}, {"a@b.c", "pendek", "Toko"}, {"a@b.c", "kata-sandi-panjang", " "}} {
		if _, err := a.identity.CreateOwner(t.Context(), in[0], in[1], in[2]); err == nil {
			t.Errorf("%v diterima", in)
		}
	}
}

func TestDaftarOwner(t *testing.T) {
	t.Parallel()
	body := func(store, email, password string) string {
		return `{"store_name":"` + store + `","email":"` + email + `","password":"` + password + `"}`
	}
	closed := start(t)
	closed.post("/api/register", body("Toko Ani", "ani@contoh.test", "kata-sandi-panjang"), 403)

	c := startWith(t, Options{Register: true})
	guest := c.store
	c.post("/api/register", body("Toko Ani", "ani", "kata-sandi-panjang"), 400)
	c.post("/api/register", body("Toko Ani", "ani@contoh.test", "pendek"), 400)
	c.post("/api/register", body(" ", "ani@contoh.test", "kata-sandi-panjang"), 400)
	c.post("/api/register", body("Toko Ani", "ani@contoh.test", "kata-sandi-panjang"), 200)
	ani := c.get("/api/session").StoreID
	if ani == guest || len(c.state().SKUs) != 0 {
		t.Error("akun baru harus punya toko kosong sendiri")
	}
	c.post("/api/register", body("Toko Lain", "ANI@contoh.test", "kata-sandi-lain-lagi"), 400) // email sudah dipakai
	c.post("/api/logout", "", 200)
	c.post("/api/login", `{"email":"ani@contoh.test","password":"kata-sandi-panjang"}`, 200)
	if c.get("/api/session").StoreID != ani {
		t.Error("masuk lagi membuka toko lain")
	}
}
