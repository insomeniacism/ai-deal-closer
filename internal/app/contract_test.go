package app

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/platform/config"
	"ai-deal-closer/internal/platform/database"
	"ai-deal-closer/internal/platform/httpapi"
)

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()
	spec, err := openapi3.NewLoader().LoadFromFile("../../openapi/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Validate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return spec
}

// contract memeriksa setiap permintaan sukses dan setiap jawaban terhadap
// OpenAPI. Semua tes HTTP di paket ini lewat sini.
type contract struct {
	spec *openapi3.T
	mux  *http.ServeMux
	seen map[string]bool // pola rute yang pernah menjawab 200
}

func newContract(t *testing.T, routes []httpapi.Route) *contract {
	c := &contract{spec: loadSpec(t), mux: http.NewServeMux(), seen: map[string]bool{}}
	for _, r := range routes {
		c.mux.HandleFunc(r.Pattern(), func(http.ResponseWriter, *http.Request) {})
	}
	return c
}

func (c *contract) check(req *http.Request, sent string, res *http.Response, got []byte) error {
	_, pattern := c.mux.Handler(req)
	method, path, _ := strings.Cut(pattern, " ")
	item := c.spec.Paths.Value(path)
	if item == nil || item.GetOperation(method) == nil {
		return fmt.Errorf("%s %s tidak ada di OpenAPI", req.Method, req.URL.Path)
	}
	op := item.GetOperation(method)
	if res.StatusCode == http.StatusOK {
		c.seen[pattern] = true
		if op.RequestBody != nil {
			if err := visit(op.RequestBody.Value.Content, "application/json", []byte(sent)); err != nil {
				return fmt.Errorf("body %s: %w", pattern, err)
			}
		}
	}
	want := op.Responses.Status(res.StatusCode)
	if want == nil {
		return fmt.Errorf("%s menjawab %d, tidak ada di OpenAPI", pattern, res.StatusCode)
	}
	media, _, _ := strings.Cut(res.Header.Get("Content-Type"), ";")
	if err := visit(want.Value.Content, media, got); err != nil {
		return fmt.Errorf("respons %s %d: %w", pattern, res.StatusCode, err)
	}
	if res.StatusCode != http.StatusOK {
		var e httpapi.Error
		if err := json.Unmarshal(got, &e); err != nil || e.RequestID == "" || e.RequestID != res.Header.Get("X-Request-ID") {
			return fmt.Errorf("%s: request_id %q tidak cocok dengan header", pattern, e.RequestID)
		}
	}
	return nil
}

func visit(content openapi3.Content, media string, body []byte) error {
	m := content.Get(media)
	if m == nil {
		return fmt.Errorf("jenis isi %q tidak ada di OpenAPI", media)
	}
	if media != "application/json" {
		return nil
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return err
	}
	return m.Schema.Value.VisitJSON(v)
}

func TestSemuaRuteTerdokumentasiDenganAksesnya(t *testing.T) {
	t.Parallel()
	documented := map[string]string{}
	for path, item := range loadSpec(t).Paths.Map() {
		for method, op := range item.Operations() {
			access, _ := op.Extensions["x-access"].(string)
			documented[method+" "+path] = access
		}
	}
	registered := map[string]string{}
	for _, r := range start(t).srv.Routes() {
		registered[r.Pattern()] = string(r.Access)
		if !slices.Contains([]httpapi.Access{httpapi.Public, httpapi.Auth, httpapi.Owner, httpapi.Signed, httpapi.Token, httpapi.Demo}, r.Access) {
			t.Errorf("%s tidak punya klasifikasi akses", r.Pattern())
		}
		if r.Access == httpapi.Public && r.Method != "GET" {
			t.Errorf("%s mengubah data tetapi publik", r.Pattern())
		}
	}
	if !maps.Equal(documented, registered) {
		t.Errorf("OpenAPI dan rute terpasang berbeda\n  OpenAPI %v\n  server  %v", documented, registered)
	}
}

const limitsBody = `{"max_discount":15,"hold_minutes":60,"accept_cod":true}`

const productBody = `{"code":"KMJ-01","name":"Kemeja Flanel","physical_stock":3,"safety_stock":0,"cogs":120000,"list_price":200000,
	"min_price":170000,"hold_minutes":60}`

// Setiap rute JSON harus pernah menjawab 200 sesuai skema.
func TestSetiapRuteMemenuhiKontrak(t *testing.T) {
	t.Parallel()
	out := newOutside(t)
	opts := out.options()
	opts.Register = true
	c := startWith(t, opts)
	c.get("/health")
	c.post("/api/demo/reset", "", 200)
	addOwner(t, c.srv)
	c.get("/api/register")
	c.post("/api/register", `{"store_name":"Toko Ani","email":"ani@contoh.test","password":"kata-sandi-panjang"}`, 200)
	c.post("/api/login", loginBody, 200)
	c.store = c.get("/api/session").StoreID
	c.post("/api/demo/reset", "", 409) // toko owner tidak boleh tertimpa data contoh
	c.post("/api/settings/store", `{"name":"Toko Baru"}`, 200)
	c.post("/api/settings/password", `{"current":"kata-sandi-panjang","next":"kata-sandi-lain-lagi"}`, 200)
	c.post("/api/settings/limits", limitsBody, 200)
	p := fmt.Sprintf("/api/products/%d", c.post("/api/products", productBody, 200).SKUs[0].ID)
	c.post(p, `{"category":"Baju"}`, 200)
	c.post(p+"/photo", photoBody(t), 200)
	c.get(p + "/photo")
	c.post(p+"/archive", `{"archived":true}`, 200)
	c.post("/api/products/import", `{"dry_run":true,"rows":[{"code":"A"}]}`, 200)
	s := c.rush()
	c.post(fmt.Sprintf("/api/demands/%d/accept-offer", demandID(s, cod)), "", 200)
	c.get("/api/invoices/" + orderOf(s, wa).Token)
	c.post("/api/invoices/"+orderOf(s, wa).Token+"/pay", "", 200)
	c.dokuPaid(orderOf(s, wa).Number, int64(orderOf(s, wa).Amount), 200)
	c.post(fmt.Sprintf("/api/simulator/orders/%d/pay", orderOf(s, shopify).ID), "", 200)
	c.clean()
	order := fmt.Sprintf(`{"store_id":%d,"channel":"shopee","order_id":"S-1","external_sku":"shopee-SPT-HTM-42","buyer":"Tono","qty":1,"price":500000}`, c.store)
	c.post("/api/webhooks/orders", order, 200, "X-Signature", sign(order))
	c.acceptCOD()
	s = c.post("/api/demands", `{"channel":"whatsapp","buyer":"Ani","qty":1,"price":510000,"payment":"cod"}`, 200)
	if err := c.srv.BriefApprovals(t.Context()); err != nil {
		t.Fatal(err)
	}
	s = c.post(fmt.Sprintf("/api/approvals/%d", s.Approvals[0].ID), `{"approve":true}`, 200)
	c.post(fmt.Sprintf("/api/orders/%d/received", orderOf(s, "Ani").ID), "", 200)
	c.post("/api/products/"+fmt.Sprint(s.SKUs[0].ID), `{"physical_stock":9}`, 200)
	s = c.post("/api/demands", `{"channel":"whatsapp","buyer":"Fani","qty":1,"price":510000,"payment":"transfer"}`, 200)
	o := orderOf(s, "Fani")
	paid := fmt.Sprintf(`{"token":%q,"ref":"TX-9","amount":%d}`, o.Token, o.Amount)
	c.post("/api/webhooks/payment", paid, 200, "X-Signature", sign(paid))
	s = c.post("/api/demands", `{"channel":"whatsapp","buyer":"Dedi","qty":1,"price":510000,"payment":"transfer"}`, 200)
	c.post("/pay/"+orderOf(s, "Dedi").Token, "", 200)
	s = c.post("/api/demands", `{"channel":"whatsapp","buyer":"Eka","qty":1,"price":510000,"payment":"transfer"}`, 200)
	c.post(fmt.Sprintf("/api/orders/%d/cancel", orderOf(s, "Eka").ID), "", 200)
	key := c.connectWhatsApp()
	c.whatsapp(key, "wamid.1", "628111", "halo", 200)
	c.post("/api/channels/whatsapp/disconnect", "", 200)
	s = c.post("/api/conversations", `{"channel":"whatsapp","buyer":"Budi","text":"halo"}`, 200)
	c.post(fmt.Sprintf("/api/conversations/%d/messages", s.Conversations[0].ID), `{"text":"halo lagi"}`, 200)
	chat := fmt.Sprintf("/api/conversations/%d", s.Conversations[0].ID)
	c.post(fmt.Sprintf("/api/products/%d", s.SKUs[0].ID), `{"physical_stock":9}`, 200)
	c.post(chat+"/takeover", "", 200)
	c.post(chat+"/replies", `{"text":"Saya bantu langsung ya"}`, 200)
	c.post(chat+"/deal", `{"qty":1,"price":440000,"payment":"transfer"}`, 200)
	c.post(chat+"/release", "", 200)
	for _, buyer := range []string{"Rina", "Tono"} {
		_, chat := c.quietChat(buyer, "Sepatu ukuran 42 bisa 430rb? Transfer", 4*time.Hour)
		if buyer == "Rina" {
			c.post(chat+"/follow-up", `{"text":"Masih berminat?"}`, 200)
		} else {
			c.post(chat+"/follow-up/skip", "", 200)
		}
	}
	c.get("/api/sales?days=30")
	c.state()
	c.post("/api/logout", "", 200)

	for _, r := range c.srv.Routes() {
		// Halaman, SSE, dan jawaban teks ke Meta bukan JSON; diuji terpisah.
		plain := r.Path == "/" || r.Path == "/i/{token}" || r.Path == "/api/events" || r.Pattern() == "GET /api/webhooks/whatsapp/{key}"
		if !plain && !c.contract.seen[r.Pattern()] {
			t.Errorf("%s tidak diuji", r.Pattern())
		}
	}
}

func TestAlamatTakDikenalMenjawabJSON(t *testing.T) {
	t.Parallel()
	c := start(t)
	for _, m := range []string{"GET", "POST"} {
		req, _ := http.NewRequest(m, c.url+"/api/tidak-ada", nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var e httpapi.Error
		err = json.NewDecoder(res.Body).Decode(&e)
		res.Body.Close()
		if err != nil || res.StatusCode != 404 || e.Code != "not_found" || e.RequestID == "" {
			t.Errorf("%s: %d %+v %v", m, res.StatusCode, e, err)
		}
	}
}

func TestProductionTanpaDemoDanMenutupRuteOwner(t *testing.T) {
	t.Parallel()
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	o := Options{DB: db, Env: config.Production, WebhookSecret: []byte("rahasia"), Model: agent.Rules{}}
	a, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	h := a.Handler()
	for _, r := range start(t).srv.Routes() {
		want := map[httpapi.Access]int{httpapi.Owner: 401, httpapi.Signed: 401, httpapi.Demo: 404}[r.Access]
		if r.Path == "/api/demo/session" {
			want = 404
		}
		if want == 0 {
			continue
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(r.Method, strings.NewReplacer("{id}", "1", "{token}", "x").Replace(r.Path), strings.NewReader(`{}`)))
		if w.Code != want {
			t.Errorf("%s: %s, mau %d", r.Pattern(), strconv.Itoa(w.Code), want)
		}
	}
	// Owner sungguhan bisa masuk; tokonya kosong, tanpa produk demo.
	addOwner(t, a)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/login", strings.NewReader(loginBody)))
	cookies := w.Result().Cookies()
	if w.Code != 200 || len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("login production: %d %+v", w.Code, cookies)
	}
	req := httptest.NewRequest("GET", "/api/state", nil)
	req.AddCookie(cookies[0])
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if !strings.Contains(w.Body.String(), `"skus":[]`) || !strings.Contains(w.Body.String(), `"accept_cod":false`) {
		t.Errorf("toko production: %d %s", w.Code, w.Body)
	}
	o.WebhookSecret = nil
	if _, err := New(o); err == nil {
		t.Error("secret kosong diterima")
	}
}
