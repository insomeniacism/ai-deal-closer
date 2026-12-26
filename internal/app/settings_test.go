package app

import (
	"net/http"
	"net/http/cookiejar"
	"testing"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
)

func TestGantiPasswordMengakhiriSesiLain(t *testing.T) {
	t.Parallel()
	c := start(t)
	c.post("/api/settings/password", `{"current":"","next":"kata-sandi-lain-lagi"}`, 409) // pengunjung demo tidak punya password
	addOwner(t, c.srv)
	login := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		c.http = &http.Client{Jar: jar}
		c.post("/api/login", loginBody, 200)
		return c.http
	}
	other, mine := login(), login()

	c.post("/api/settings/password", `{"current":"salah-salah-salah","next":"kata-sandi-lain-lagi"}`, 400)
	c.post("/api/settings/password", `{"current":"kata-sandi-panjang","next":"pendek"}`, 400)
	c.http = other
	c.state() // percobaan gagal tidak mengakhiri sesi mana pun
	c.http = mine
	c.post("/api/settings/password", `{"current":"kata-sandi-panjang","next":"kata-sandi-lain-lagi"}`, 200)
	c.state()

	res, err := other.Get(c.url + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("sesi lain masih menjawab %d", res.StatusCode)
	}
	c.post("/api/login", loginBody, 401)
	c.post("/api/login", `{"email":"owner@contoh.test","password":"kata-sandi-lain-lagi"}`, 200)
}

func TestPengaturanTokoTerpisah(t *testing.T) {
	t.Parallel()
	c := start(t)
	first := c.store
	c.post("/api/settings/store", `{"name":"  "}`, 400)
	c.post("/api/settings/store", `{"name":" Toko Ani "}`, 200)
	c.post("/api/settings/limits", `{"max_discount":95,"min_contribution":0,"hold_minutes":60,"cod_needs_approval":true}`, 400)
	c.post("/api/settings/limits", limitsBody, 200)
	c.post("/api/settings/limits", limitsBody, 200) // menyimpan ulang memperbarui baris yang sama

	c.visitor()
	for store, want := range map[int64]catalog.Defaults{
		first:   {MaxDiscount: 15, MinContribution: 25_000, HoldMinutes: 60},
		c.store: catalog.StandardDefaults,
	} {
		var name string
		if err := c.srv.db.QueryRow(`SELECT name FROM stores WHERE id = ?`, store).Scan(&name); err != nil || (name == "Toko Ani") != (store == first) {
			t.Errorf("toko %d bernama %q (%v)", store, name, err)
		}
		got, err := catalog.LoadDefaults(t.Context(), c.srv.db, domain.StoreID(store))
		if err != nil || got != want {
			t.Errorf("batas toko %d: %+v (%v), seharusnya %+v", store, got, err, want)
		}
	}
}
