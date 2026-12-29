package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/config"
	"ai-deal-closer/internal/platform/database"
)

type row struct {
	ID            int64  `json:"id"`
	DemandID      int64  `json:"demand_id"`
	SKUID         int64  `json:"sku_id"`
	Name          string `json:"name"`
	MinPrice      int64  `json:"min_price"`
	Archived      bool   `json:"archived"`
	PhotoVersion  int64  `json:"photo_version"`
	Buyer         string `json:"buyer"`
	Status        string `json:"status"`
	Contribution  int64  `json:"contribution"`
	Token         string `json:"payment_token"`
	Amount        int64  `json:"amount"`
	Tool          string `json:"tool"`
	Text          string `json:"text"`
	PhysicalStock int    `json:"physical_stock"`
	Available     int    `json:"available"`
	Synced        *int   `json:"synced_stock"`
	Sender        string `json:"sender"`
	OwnerHandles  bool   `json:"owner_handles"`
	Question      string `json:"question"`
	Price         int64  `json:"price"`
	Number        string `json:"invoice_number"`
	Total         int64  `json:"total"`
	Contact       string `json:"contact"`
	Delivery      string `json:"delivery"`
	DeliveryError string `json:"delivery_error"`
	Channel       string `json:"channel"`
	Error         string `json:"error"`
	WebhookPath   string `json:"webhook_path"`
	VerifyToken   string `json:"verify_token"`
	ConvID        int64  `json:"conversation_id"`
	Kind          string `json:"kind"`
	DueAt         int64  `json:"due_at"`
}

type snapshot struct {
	SKUs, Demands, Promises, Approvals, Orders, Channels, Traces []row
	Conversations, Messages, Runs, Tasks, Accounts               []row
	StoreID                                                      int64 `json:"store_id"`
	FollowUps                                                    []row `json:"follow_ups"`
	Sales                                                        salesTotal
	Restock                                                      struct{ Qty int }
}

type client struct {
	t        *testing.T
	url      string
	srv      *App
	now      time.Time
	contract *contract
	http     *http.Client
	store    int64
}

func start(t *testing.T) *client { return startWith(t, Options{}) }

func startWith(t *testing.T, o Options) *client {
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	c := &client{t: t, now: time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)}
	o.DB, o.Env, o.WebhookSecret, o.Model = db, config.Demo, []byte("rahasia"), agent.Rules{}
	o.Now = func() time.Time { return c.now }
	c.srv, err = New(o)
	if err != nil {
		t.Fatal(err)
	}
	c.contract = newContract(t, c.srv.Routes())
	ts := httptest.NewServer(c.srv.Handler())
	t.Cleanup(ts.Close)
	c.url = ts.URL
	c.visitor()
	return c
}

// visitor mengganti sesi client dengan pengunjung baru yang punya toko sendiri.
func (c *client) visitor() {
	c.t.Helper()
	jar, _ := cookiejar.New(nil)
	c.http = &http.Client{Jar: jar}
	c.post("/api/demo/session", "", 200)
	c.store = c.get("/api/session").StoreID
	c.clean()
}

// clean mengganti data contoh dengan toko berisi dua unit dan tanpa deal.
func (c *client) clean() {
	c.t.Helper()
	s, err := c.srv.tenant(c.t.Context(), domain.StoreID(c.store))
	if err == nil {
		err = s.engine.Exclusive(func() error {
			_, err := demo.Reset(c.t.Context(), c.srv.db, s.store)
			return err
		})
	}
	if err == nil {
		err = s.engine.Tick(c.t.Context())
	}
	if err != nil {
		c.t.Fatal(err)
	}
}

// acceptCOD menyalakan saklar COD toko client.
func (c *client) acceptCOD() {
	c.t.Helper()
	c.post("/api/settings/limits", `{"max_discount":10,"hold_minutes":60,"accept_cod":true}`, 200)
}

// rush menjalankan skenario stok rebutan PRD bagian 4 dari toko bersih: empat
// permintaan datang bersamaan untuk dua unit.
func (c *client) rush() snapshot {
	c.t.Helper()
	c.clean()
	ctx := c.t.Context()
	s, err := c.srv.tenant(ctx, domain.StoreID(c.store))
	if err != nil {
		c.t.Fatal(err)
	}
	sku, err := s.catalog.Pick(ctx, 0)
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := s.engine.Do(ctx, "buyer", "demands_received", nil, func(ctx context.Context) (any, error) {
		for _, d := range demo.Demands(sku) {
			if _, err := s.ledger.AddDemand(ctx, d); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}); err != nil {
		c.t.Fatal(err)
	}
	return c.state()
}

func (c *client) post(path, body string, want int, headers ...string) (s snapshot) {
	c.t.Helper()
	req, _ := http.NewRequest("POST", c.url+path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	return c.do(req, body, want)
}

func (c *client) state() snapshot { return c.get("/api/state") }

func (c *client) get(path string) snapshot {
	c.t.Helper()
	req, _ := http.NewRequest("GET", c.url+path, nil)
	return c.do(req, "", 200)
}

func (c *client) do(req *http.Request, sent string, want int) (s snapshot) {
	c.t.Helper()
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var b bytes.Buffer
	b.ReadFrom(res.Body)
	if res.StatusCode != want {
		c.t.Fatalf("%s %s: %d, mau %d: %s", req.Method, req.URL.Path, res.StatusCode, want, b.String())
	}
	if err := c.contract.check(req, sent, res, b.Bytes()); err != nil {
		c.t.Fatal(err)
	}
	if want != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
		return s
	}
	if err := json.Unmarshal(b.Bytes(), &s); err != nil {
		c.t.Fatal(err)
	}
	return s
}

func (c *client) check(s snapshot, physical, available int, statuses map[string]string) {
	c.t.Helper()
	if s.SKUs[0].PhysicalStock != physical || s.SKUs[0].Available != available {
		c.t.Fatalf("stok %+v, mau %d/%d", s.SKUs[0], physical, available)
	}
	channels := 0
	for _, ch := range s.Channels {
		if ch.SKUID != s.SKUs[0].ID {
			continue
		}
		channels++
		if ch.Synced == nil || *ch.Synced != available {
			c.t.Fatalf("kanal belum sinkron: %+v", ch)
		}
	}
	if channels != 4 {
		c.t.Fatalf("%d kanal", channels)
	}
	for _, d := range s.Demands {
		if want, ok := statuses[d.Buyer]; ok && d.Status != want {
			c.t.Errorf("%s: %s, mau %s", d.Buyer, d.Status, want)
		}
	}
}

func demandID(s snapshot, buyer string) int64 {
	for _, d := range s.Demands {
		if d.Buyer == buyer {
			return d.ID
		}
	}
	return 0
}

func orderOf(s snapshot, buyer string) row {
	for _, o := range s.Orders {
		if o.DemandID == demandID(s, buyer) {
			return o
		}
	}
	return row{}
}

const wa, shopify, shopee, cod = "Buyer lama", "Buyer Shopify", "Buyer Shopee", "Buyer baru (COD)"

func TestStokRebutan(t *testing.T) {
	t.Parallel()
	c := start(t)
	c.check(c.state(), 2, 2, nil)

	s := c.rush()
	c.check(s, 2, 0, map[string]string{wa: "reserved", shopify: "reserved", shopee: "waitlisted", cod: "needs_approval"})
	if len(s.Approvals) != 1 || len(s.Orders) != 2 || s.Restock.Qty != 1 {
		t.Fatalf("approval %d, order %d, restock %d", len(s.Approvals), len(s.Orders), s.Restock.Qty)
	}

	s = c.post(fmt.Sprintf("/api/demands/%d/accept-offer", demandID(s, cod)), "", 200)
	c.check(s, 2, 0, map[string]string{wa: "reserved", shopify: "reserved", cod: "waitlisted"})
	if s.Approvals[0].Status != "superseded" || s.Restock.Qty != 2 {
		t.Errorf("setelah pindah transfer: %+v restock %d", s.Approvals, s.Restock.Qty)
	}
	c.post(fmt.Sprintf("/api/demands/%d/accept-offer", demandID(s, cod)), "", 409)

	// WA lewat sandbox, Shopify lewat webhook bertanda tangan yang terkirim dua kali.
	c.post("/pay/"+orderOf(s, wa).Token, "", 200)
	o := orderOf(s, shopify)
	body := fmt.Sprintf(`{"token":%q,"ref":"TX-1","amount":%d}`, o.Token, o.Amount)
	sig := sign(body)
	c.post("/api/webhooks/payment", body, 401, "X-Signature", "00")
	c.post("/api/webhooks/payment", body+" ", 401, "X-Signature", sig)
	c.post("/api/webhooks/payment", body, 200, "X-Signature", sig)
	c.post("/api/webhooks/payment", body, 200, "X-Signature", sig)
	s = c.state()
	c.check(s, 0, 0, map[string]string{wa: "fulfilled", shopify: "fulfilled", shopee: "waitlisted", cod: "waitlisted"})

	// Skenario bisa diulang.
	c.check(c.rush(), 2, 0, map[string]string{wa: "reserved"})
}

func TestKedaluwarsaMemberiTautanKeWaitlist(t *testing.T) {
	t.Parallel()
	c := start(t)
	s := c.rush()
	late := orderOf(s, wa)
	c.post("/pay/"+orderOf(s, shopify).Token, "", 409) // Shopify dibayar di checkout-nya sendiri
	c.post(fmt.Sprintf("/api/simulator/orders/%d/pay", orderOf(s, shopify).ID), "", 200)
	c.post(fmt.Sprintf("/api/simulator/orders/%d/pay", late.ID), "", 409)
	c.now = c.now.Add(15 * time.Minute)
	if err := c.srv.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	s = c.state()
	c.check(s, 1, 0, map[string]string{wa: "expired", shopee: "reserved"})
	if orderOf(s, shopee).Token == "" {
		t.Fatal("waitlist yang dipromosikan tidak mendapat tautan bayar")
	}
	s = c.post("/pay/"+late.Token, "", 200)
	if got := orderOf(s, wa).Status; got != "refund_due" {
		t.Errorf("bayar terlambat: %s, mau refund_due", got)
	}
	c.check(s, 1, 0, map[string]string{shopee: "reserved"})
}

func TestApprovalOwner(t *testing.T) {
	t.Parallel()
	c := start(t)
	c.acceptCOD()
	add := `{"channel":"whatsapp","buyer":"Budi","qty":1,"price":510000,"payment":"cod"}`
	s := c.post("/api/demands", add, 200)
	c.check(s, 2, 2, map[string]string{"Budi": "needs_approval"})
	path := fmt.Sprintf("/api/approvals/%d", s.Approvals[0].ID)
	c.post(path, `{}`, 400)
	s = c.post(path, `{"approve":true,"note":"pelanggan dikenal"}`, 200)
	c.check(s, 2, 1, map[string]string{"Budi": "reserved"})
	c.post(path, `{"approve":false}`, 409)

	s = c.post("/api/demands", strings.Replace(add, "Budi", "Sari", 1), 200)
	s = c.post(fmt.Sprintf("/api/approvals/%d", s.Approvals[0].ID), `{"approve":false}`, 200)
	c.check(s, 2, 1, map[string]string{"Sari": "rejected"})

	c.post("/api/demands", `{"channel":"shopee","buyer":"X","qty":1,"price":500000,"payment":"cod"}`, 400)
	c.post("/api/demands", `{"channel":"shopee","buyer":"X","qty":-1,"price":500000,"payment":"channel"}`, 400)
	c.post("/api/demo/reset", "", 403, "Sec-Fetch-Site", "cross-site")
}

func TestSSEMengirimJejak(t *testing.T) {
	t.Parallel()
	c := start(t)
	res, err := c.http.Get(c.url + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewScanner(res.Body)
	lines.Buffer(nil, 1<<20)
	lines.Scan() // ": terhubung", jadi langganan sudah aktif
	c.rush()
	for lines.Scan() {
		if strings.Contains(lines.Text(), `"tool":"create_payment_link"`) {
			return
		}
	}
	t.Fatal("jejak create_payment_link tidak terkirim")
}

func sign(body string) string {
	mac := hmac.New(sha256.New, []byte("rahasia"))
	mac.Write([]byte(body))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestPesananFinalMarketplace(t *testing.T) {
	t.Parallel()
	c := start(t)
	c.rush()
	body := fmt.Sprintf(`{"store_id":%d,"channel":"tokopedia","order_id":"T-1","external_sku":"tokopedia-SPT-HTM-42","buyer":"Tono","qty":1,"price":500000}`, c.store)
	c.post("/api/webhooks/orders", body, 401)
	c.post("/api/webhooks/orders", body, 200, "X-Signature", sign(body))
	s := c.state()
	// Kedua unit sudah dijanjikan: tidak ada janji yang digeser diam-diam.
	c.check(s, 2, 0, map[string]string{wa: "reserved", shopify: "reserved", "Tono": "conflict"})

	c.clean()
	c.post("/api/webhooks/orders", body, 200, "X-Signature", sign(body))
	s = c.state()
	c.check(s, 1, 1, map[string]string{"Tono": "fulfilled"})
	c.post("/api/webhooks/orders", body, 200, "X-Signature", sign(body))
	s = c.state()
	c.check(s, 1, 1, nil)
}

func TestChatSampaiLunas(t *testing.T) {
	t.Parallel()
	c := start(t)
	s := c.post("/api/conversations", `{"channel":"whatsapp","buyer":"Budi","text":"Sepatu ukuran 42 bisa 430rb?"}`, 200)
	if !strings.Contains(s.Messages[0].Text, "Rp475.000") {
		t.Fatalf("tawaran pertama: %q", s.Messages[0].Text)
	}
	say := fmt.Sprintf("/api/conversations/%d/messages", s.Conversations[0].ID)
	s = c.post(say, `{"text":"440rb deh"}`, 200)
	if !strings.Contains(s.Messages[0].Text, "Rp450.000") {
		t.Fatalf("tawaran final: %q", s.Messages[0].Text)
	}
	s = c.post(say, `{"text":"tetap 440rb ya"}`, 200)
	if s.Runs[0].Status != "done" && s.Runs[0].Status != "waiting_approval" {
		t.Fatalf("run %+v", s.Runs[0])
	}
	s = c.post(say, `{"text":"mentok 445rb"}`, 200)
	if s.Runs[0].Status != "waiting_approval" || s.Approvals[0].Status != "pending" {
		t.Fatalf("run %+v approval %+v", s.Runs[0], s.Approvals[0])
	}
	if err := c.srv.BriefApprovals(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ts := c.state().Tasks; len(ts) != 2 || ts[0].Status != "done" || ts[1].Status != "done" {
		t.Fatalf("analis: %+v", ts)
	}
	s = c.post(fmt.Sprintf("/api/approvals/%d", s.Approvals[0].ID), `{"approve":true}`, 200)
	c.check(s, 2, 1, map[string]string{"Budi": "reserved"})
	o := orderOf(s, "Budi")
	links := 0
	for _, m := range s.Messages {
		if strings.Contains(m.Text, "/i/"+o.Token) {
			links++
		}
	}
	if o.Amount != 445_000 || links != 1 || s.Runs[0].Status != "done" {
		t.Fatalf("order %+v, tautan %d, run %+v", o, links, s.Runs[0])
	}
	c.check(c.post("/pay/"+o.Token, "", 200), 1, 1, map[string]string{"Budi": "fulfilled"})

	c.post("/api/conversations", `{"channel":"shopee","buyer":"X","text":"nego dong"}`, 400)
	c.post(say, `{"text":""}`, 400)
	c.post("/api/conversations/999/messages", `{"text":"halo"}`, 404)
}
