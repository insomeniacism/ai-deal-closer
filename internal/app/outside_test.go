package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"ai-deal-closer/internal/doku"
	"ai-deal-closer/internal/modules/channels"
	"ai-deal-closer/internal/platform/secret"
)

// outside meniru DOKU, Telegram, dan WhatsApp di satu server.
type outside struct {
	*httptest.Server
	mu      sync.Mutex
	created int               // halaman bayar yang dibuat
	status  map[string]string // jawaban cek status per invoice
	sent    []string          // "kanal kontak teks"
	updates []string          // pesan Telegram, sebagai JSON
	refuse  func(channel, contact string) (int, string)
}

const botToken = "777:RAHASIA-BOT"

func newOutside(t *testing.T) *outside {
	o := &outside{status: map[string]string{}}
	o.Server = httptest.NewServer(http.HandlerFunc(o.serve))
	t.Cleanup(o.Close)
	return o
}

func (o *outside) options() Options {
	box, err := secret.New(strings.Repeat("k", 40))
	if err != nil {
		panic(err)
	}
	return Options{PublicURL: "https://toko.contoh", Gateway: &doku.Client{ID: "BRN-1", Secret: "rahasia-doku", Base: o.URL + "/doku"},
		Channels: channels.Accounts{Box: box, Telegram: channels.Telegram{Base: o.URL}, WhatsApp: channels.WhatsApp{Base: o.URL + "/wa"}}}
}

func (o *outside) serve(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	defer o.mu.Unlock()
	var in struct {
		Chat   string `json:"chat_id"`
		To     string `json:"to"`
		Offset int64  `json:"offset"`
		Body   any    `json:"text"`
	}
	b, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(b, &in)
	refused := func(channel, contact string) bool {
		if o.refuse == nil {
			return false
		}
		code, body := o.refuse(channel, contact)
		if code != 0 {
			w.WriteHeader(code)
			io.WriteString(w, body)
		}
		return code != 0
	}
	switch p := r.URL.Path; {
	case p == "/doku/checkout/v1/payment":
		o.created++
		fmt.Fprintf(w, `{"response":{"payment":{"url":"https://sandbox.doku.com/bayar/%d"}}}`, o.created)
	case strings.HasPrefix(p, "/doku/orders/v1/status/"):
		if body := o.status[strings.TrimPrefix(p, "/doku/orders/v1/status/")]; body != "" {
			io.WriteString(w, body)
			return
		}
		w.WriteHeader(404)
	case strings.HasPrefix(p, "/bot") && !strings.HasPrefix(p, "/bot"+botToken+"/"):
		w.WriteHeader(401)
		io.WriteString(w, `{"ok":false,"error_code":401,"description":"Unauthorized"}`)
	case strings.HasSuffix(p, "/getMe"):
		io.WriteString(w, `{"ok":true,"result":{"id":777,"username":"tokouji_bot"}}`)
	case strings.HasSuffix(p, "/deleteWebhook"):
		io.WriteString(w, `{"ok":true,"result":true}`)
	case strings.HasSuffix(p, "/getUpdates"):
		var out []string
		for i, u := range o.updates {
			if int64(i+1) >= in.Offset {
				out = append(out, fmt.Sprintf(`{"update_id":%d,"message":%s}`, i+1, u))
			}
		}
		fmt.Fprintf(w, `{"ok":true,"result":[%s]}`, strings.Join(out, ","))
	case strings.HasSuffix(p, "/sendMessage"):
		if !refused("telegram", in.Chat) {
			o.sent = append(o.sent, fmt.Sprint("telegram ", in.Chat, " ", in.Body))
			io.WriteString(w, `{"ok":true,"result":{"message_id":1}}`)
		}
	case strings.HasPrefix(p, "/wa/") && r.Header.Get("Authorization") != "Bearer token-wa":
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"code":190,"message":"Invalid OAuth access token"}}`)
	case r.URL.Path == "/wa/555":
		io.WriteString(w, `{"display_phone_number":"+1 555-010-0000","verified_name":"Uji"}`)
	case p == "/wa/555/messages":
		if !refused("whatsapp", in.To) {
			o.sent = append(o.sent, fmt.Sprint("whatsapp ", in.To, " ", in.Body.(map[string]any)["body"]))
			io.WriteString(w, `{"messages":[{"id":"wamid.x"}]}`)
		}
	default:
		w.WriteHeader(404)
	}
}

func (o *outside) take() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := o.sent
	o.sent = nil
	return out
}

func (o *outside) telegram(chat int, text string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.updates = append(o.updates, fmt.Sprintf(`{"text":%q,"chat":{"id":%d,"type":"private"},"from":{"first_name":"Rina"}}`, text, chat))
}

func (c *client) dokuPaid(number string, amount int64, want int) {
	c.t.Helper()
	body := fmt.Sprintf(`{"order":{"invoice_number":%q,"amount":%d},"transaction":{"status":"SUCCESS","original_request_id":"R1"}}`, number, amount)
	sum := sha256.Sum256([]byte(body))
	mac := hmac.New(sha256.New, []byte("rahasia-doku"))
	mac.Write([]byte("Client-Id:BRN-1\nRequest-Id:N1\nRequest-Timestamp:2026-12-26T01:02:03Z\nRequest-Target:/api/webhooks/doku\nDigest:" +
		base64.StdEncoding.EncodeToString(sum[:])))
	c.post("/api/webhooks/doku", body, want, "Client-Id", "BRN-1", "Request-Id", "N1", "Request-Timestamp", "2026-12-26T01:02:03Z",
		"Signature", "HMACSHA256="+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
}

// connectWhatsApp mengembalikan alamat webhook toko ini.
func (c *client) connectWhatsApp() string {
	c.t.Helper()
	s := c.post("/api/channels/whatsapp/connect", `{"token":"token-wa","phone_number_id":"555","app_secret":"rahasia-meta"}`, 200)
	return s.Accounts[len(s.Accounts)-1].WebhookPath
}

func (c *client) whatsapp(path, id, from, text string, want int) {
	c.t.Helper()
	body := fmt.Sprintf(`{"object":"whatsapp_business_account","entry":[{"changes":[{"field":"messages","value":{"metadata":{"phone_number_id":"555"},
		"contacts":[{"wa_id":%q,"profile":{"name":"Budi"}}],"messages":[{"id":%q,"from":%q,"type":"text","text":{"body":%q}}]}}]}]}`, from, id, from, text)
	mac := hmac.New(sha256.New, []byte("rahasia-meta"))
	mac.Write([]byte(body))
	c.post(path, body, want, "X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
}

// exchange menjawab semua pesan masuk lalu mengirim balasannya.
func (c *client) exchange() {
	c.t.Helper()
	for range 2 {
		if err := c.srv.Exchange(c.t.Context()); err != nil {
			c.t.Fatal(err)
		}
	}
}

func liveShop(t *testing.T) (*client, *outside) {
	o := newOutside(t)
	c := startWith(t, o.options())
	addOwner(t, c.srv)
	c.post("/api/login", loginBody, 200)
	c.store = c.get("/api/session").StoreID
	c.post("/api/products", `{"code":"SPT-01","name":"Sepatu Lari","physical_stock":5,"safety_stock":0,"cogs":300000,"list_price":500000,"min_price":450000,"hold_minutes":60}`, 200)
	return c, o
}

func TestTelegramSampaiLunas(t *testing.T) {
	t.Parallel()
	c, o := liveShop(t)
	c.post("/api/channels/telegram/connect", `{"token":"123:SALAH"}`, 400)
	s := c.post("/api/channels/telegram/connect", `{"token":" `+botToken+` "}`, 200)
	if len(s.Accounts) != 1 || s.Accounts[0].Name != "@tokouji_bot" {
		t.Fatalf("akun %+v", s.Accounts)
	}
	poll := func() {
		t.Helper()
		bots, err := c.srv.accounts.Bots(t.Context())
		if err != nil || len(bots) != 1 {
			t.Fatal(bots, err)
		}
		if err := c.srv.accounts.Poll(t.Context(), &bots[0]); err != nil {
			t.Fatal(err)
		}
	}
	say := func(texts ...string) string {
		t.Helper()
		for _, x := range texts {
			o.telegram(42, x)
		}
		poll()
		c.exchange()
		return strings.Join(o.take(), "\n")
	}
	if got := say("/start"); !strings.HasPrefix(got, "telegram 42 ") {
		t.Fatalf("sapaan tidak dibalas: %q", got)
	}
	got := say("saya mau sepatu lari 1 pasang", "480rb transfer ya")
	if strings.Count(got, "/i/") != 1 {
		got += say("ya jadi")
	}
	s = c.state()
	if len(s.Conversations) != 1 || s.Conversations[0].Contact != "42" || s.Conversations[0].Buyer != "Rina" || len(s.Orders) != 1 {
		t.Fatalf("chat %+v order %+v\n%s", s.Conversations, s.Orders, got)
	}
	inv := s.Orders[0]
	if !strings.Contains(got, "https://toko.contoh/i/"+inv.Token) || !strings.Contains(got, inv.Number) || !strings.Contains(got, "WIB") {
		t.Errorf("tautan invoice tidak terkirim: %s", got)
	}
	if got := say("sudah saya transfer ya kak"); !strings.Contains(got, "belum tercatat") {
		t.Errorf("pengakuan bayar dijawab %q", got)
	}
	// Bayar lewat halaman invoice; statusnya diketahui dari cek berkala.
	for range 2 {
		c.post("/api/invoices/"+inv.Token+"/pay", "", 200)
	}
	if o.created != 1 {
		t.Errorf("%d halaman bayar dibuat", o.created)
	}
	check := func(want string) {
		t.Helper()
		c.now = c.now.Add(15 * time.Second)
		if err := c.srv.CheckPayments(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := c.state().Orders[0].Status; got != want {
			t.Errorf("status %s, mau %s", got, want)
		}
	}
	check("pending")
	o.mu.Lock()
	o.status[inv.Number] = fmt.Sprintf(`{"order":{"invoice_number":%q,"amount":%d},"transaction":{"status":"SUCCESS"}}`, inv.Number, inv.Amount)
	o.mu.Unlock()
	check("paid")
	c.exchange()
	if got := strings.Join(o.take(), "\n"); !strings.Contains(got, "sudah kami terima") {
		t.Errorf("buyer tidak dikabari: %q", got)
	}
	c.dokuPaid(inv.Number, inv.Amount, 200) // notifikasi susulan tidak menggandakan apa pun
	c.exchange()
	if got := o.take(); len(got) != 0 {
		t.Errorf("kabar terkirim dua kali: %q", got)
	}
	if got := c.state().SKUs[0].PhysicalStock; got != 4 {
		t.Errorf("stok fisik %d", got)
	}
	// Token tidak boleh muncul di mana pun yang bisa dibaca.
	raw := c.raw("GET", "/api/state")
	for _, secret := range []string{"RAHASIA-BOT", "token-wa"} {
		if strings.Contains(raw, secret) {
			t.Error("token kanal terbaca di dashboard")
		}
	}
	c.post("/api/channels/telegram/disconnect", "", 200)
	c.post("/api/channels/telegram/disconnect", "", 404)
}

func (c *client) raw(method, path string) string {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.url+path, nil)
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return strconv.Itoa(res.StatusCode) + " " + string(b)
}

func TestWebhookWhatsApp(t *testing.T) {
	t.Parallel()
	c, o := liveShop(t)
	path := c.connectWhatsApp()
	verify := c.state().Accounts[0].VerifyToken
	q := "?hub.mode=subscribe&hub.challenge=98765&hub.verify_token="
	if got := c.raw("GET", path+q+verify); got != "200 98765" {
		t.Errorf("verifikasi %q", got)
	}
	if got := c.raw("GET", path+q+"salah"); !strings.HasPrefix(got, "401") && !strings.HasPrefix(got, "403") {
		t.Errorf("verify token salah: %q", got)
	}
	for range 3 { // Meta mengirim ulang pesan yang sama
		c.whatsapp(path, "wamid.1", "628111", "halo", 200)
	}
	c.whatsapp(path, "wamid.2", "628222", "halo juga", 200)
	c.exchange()
	if got := o.take(); len(got) != 2 {
		t.Errorf("balasan %q", got)
	}
	s := c.state()
	if len(s.Conversations) != 2 {
		t.Errorf("%d chat", len(s.Conversations))
	}
	for _, m := range s.Messages {
		if want := map[bool]string{true: "", false: "sent"}[m.Sender == "buyer"]; m.Delivery != want {
			t.Errorf("pesan %s: status kirim %q", m.Sender, m.Delivery)
		}
	}
	// Owner membalas sendiri: pesannya ikut terkirim, dan simulator ditolak.
	chat := fmt.Sprintf("/api/conversations/%d", s.Conversations[0].ID)
	c.post(chat+"/messages", `{"text":"pura-pura jadi buyer"}`, 409)
	c.post(chat+"/takeover", "", 200)
	c.post(chat+"/replies", `{"text":"Saya bantu langsung ya"}`, 200)
	c.exchange()
	if got := o.take(); len(got) != 1 || !strings.HasSuffix(got[0], "Saya bantu langsung ya") {
		t.Errorf("balasan owner %q", got)
	}
	// Kiriman yang ditandatangani rahasia lain ditolak.
	req, _ := http.NewRequest("POST", c.url+path, strings.NewReader(`{}`))
	req.Header.Set("X-Hub-Signature-256", "sha256="+strings.Repeat("0", 64))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode == 200 {
		t.Error("tanda tangan palsu diterima")
	}
}

func TestBalasanGagalTerkirim(t *testing.T) {
	t.Parallel()
	c, o := liveShop(t)
	path := c.connectWhatsApp()
	o.refuse = func(_, contact string) (int, string) {
		if contact == "628111" {
			return 400, `{"error":{"code":131030,"message":"Recipient phone number not in allowed list"}}`
		}
		return 500, `{"error":{"code":2,"message":"Service temporarily unavailable"}}`
	}
	c.whatsapp(path, "wamid.1", "628111", "halo", 200)
	c.whatsapp(path, "wamid.2", "628222", "halo", 200)
	c.exchange()
	delivery := func(contact string) (m row) {
		t.Helper()
		s := c.state()
		for _, v := range s.Conversations {
			for _, x := range s.Messages {
				if v.Contact == contact && x.ConvID == v.ID && x.Sender == "agent" {
					m = x
				}
			}
		}
		return m
	}
	if m := delivery("628111"); m.Delivery != "failed" || !strings.Contains(m.DeliveryError, "penerima uji") {
		t.Errorf("gagal permanen: %+v", m)
	}
	if m := delivery("628222"); m.Delivery != "pending" {
		t.Errorf("gagal sementara: %+v", m)
	}
	if c.state().Accounts[0].Error == "" {
		t.Error("masalah kanal tidak terlihat owner")
	}
	o.mu.Lock()
	o.refuse = nil
	o.mu.Unlock()
	c.exchange()
	if got := o.take(); len(got) != 0 {
		t.Errorf("dikirim sebelum jedanya habis: %q", got)
	}
	c.now = c.now.Add(time.Minute)
	c.exchange()
	if m := delivery("628222"); m.Delivery != "sent" || c.state().Accounts[0].Error != "" {
		t.Errorf("setelah pulih: %+v, kanal %q", m, c.state().Accounts[0].Error)
	}
}

func TestKanalSatuTokoSaja(t *testing.T) {
	t.Parallel()
	c, _ := liveShop(t)
	c.connectWhatsApp()
	if _, err := c.srv.identity.CreateOwner(t.Context(), "lain@contoh.test", "kata-sandi-panjang", "Toko Lain"); err != nil {
		t.Fatal(err)
	}
	c.post("/api/login", `{"email":"lain@contoh.test","password":"kata-sandi-panjang"}`, 200)
	c.post("/api/channels/whatsapp/connect", `{"token":"token-wa","phone_number_id":"555","app_secret":"x"}`, 409)
	if s := c.state(); len(s.Accounts) != 0 {
		t.Errorf("akun toko lain terlihat: %+v", s.Accounts)
	}
	c.visitor()
	c.post("/api/channels/telegram/connect", `{"token":"`+botToken+`"}`, 409)
}

func TestInvoiceBookingFeeDanCOD(t *testing.T) {
	t.Parallel()
	c := start(t) // tanpa gateway: pembayaran disimulasikan
	addOwner(t, c.srv)
	c.post("/api/login", loginBody, 200)
	c.store = c.get("/api/session").StoreID
	house := c.post("/api/products", `{"code":"RMH-1","name":"Rumah Contoh","kind":"single","physical_stock":1,"safety_stock":0,"cogs":600000000,"list_price":750000000,"min_price":700000000,"booking_fee":5000000,"hold_minutes":60}`, 200).SKUs[0].ID
	s := c.post("/api/demands", fmt.Sprintf(`{"sku_id":%d,"channel":"whatsapp","buyer":"Ani","qty":1,"price":740000000,"payment":"transfer"}`, house), 200)
	o := orderOf(s, "Ani")
	if o.Amount != 5_000_000 || o.Total != 740_000_000 {
		t.Fatalf("booking fee %+v", o)
	}
	// 503 bila dashboard belum dibangun, seperti di job Go pada CI.
	if got := c.raw("GET", "/i/"+o.Token); !strings.HasPrefix(got, "200 <!") && !strings.HasPrefix(got, "503 Dashboard belum dibangun") {
		t.Errorf("halaman invoice: %.40s", got)
	}
	if got := c.raw("GET", "/api/invoices/"+o.Token); !strings.Contains(got, `"pay_with":"simulation"`) || !strings.Contains(got, `"store":"Toko Uji"`) {
		t.Errorf("isi invoice: %s", got)
	}
	if got := c.raw("GET", "/api/invoices/tidak-ada"); !strings.HasPrefix(got, "404") {
		t.Errorf("token asal: %s", got)
	}
	c.post("/api/invoices/"+o.Token+"/pay", "", 200)
	c.post("/api/invoices/"+o.Token+"/pay", "", 409) // sudah lunas
	c.post(fmt.Sprintf("/api/orders/%d/cancel", o.ID), "", 409)

	bag := c.post("/api/products", `{"code":"TAS-1","name":"Tas","physical_stock":2,"safety_stock":0,"cogs":100000,"list_price":300000,"min_price":250000,"hold_minutes":60}`, 200)
	id := skuOf(t, bag, "Tas").ID
	c.acceptCOD()
	s = c.post("/api/demands", fmt.Sprintf(`{"sku_id":%d,"channel":"whatsapp","buyer":"Cici","qty":1,"price":300000,"payment":"cod"}`, id), 200)
	if len(s.Orders) != 1 { // rumah tadi; harga penuh pun COD menunggu owner
		t.Fatalf("COD ditagih tanpa persetujuan: %+v", s.Orders)
	}
	s = c.post(fmt.Sprintf("/api/approvals/%d", s.Approvals[0].ID), `{"approve":true}`, 200)
	o = orderOf(s, "Cici")
	c.post("/api/invoices/"+o.Token+"/pay", "", 409) // COD tidak dibayar di sini
	c.now = c.now.Add(3 * 24 * time.Hour)
	if err := c.srv.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s := c.post(fmt.Sprintf("/api/orders/%d/received", o.ID), "", 200); orderOf(s, "Cici").Status != "paid" {
		t.Error("COD yang dikirim beberapa hari terlanjur kedaluwarsa")
	}
	s = c.post("/api/demands", fmt.Sprintf(`{"sku_id":%d,"channel":"whatsapp","buyer":"Dodi","qty":1,"price":300000,"payment":"transfer"}`, id), 200)
	o = orderOf(s, "Dodi")
	c.post(fmt.Sprintf("/api/orders/%d/received", o.ID), "", 409) // bukan COD
	s = c.post(fmt.Sprintf("/api/orders/%d/cancel", o.ID), "", 200)
	if got := skuOf(t, s, "Tas").Available; got != 1 {
		t.Errorf("stok setelah batal %d", got)
	}
	if got := c.raw("GET", "/api/invoices/"+o.Token); !strings.Contains(got, `"status":"canceled"`) || !strings.Contains(got, `"pay_with":""`) {
		t.Errorf("invoice batal: %s", got)
	}
}

func TestNotifikasiDokuNominalBerbeda(t *testing.T) {
	t.Parallel()
	c, _ := liveShop(t)
	s := c.post("/api/demands", `{"channel":"whatsapp","buyer":"Ani","qty":1,"price":500000,"payment":"transfer"}`, 200)
	o := orderOf(s, "Ani")
	c.dokuPaid(o.Number, 1000, 400)
	if got := c.state().Orders[0].Status; got != "pending" {
		t.Errorf("nominal salah tetap melunasi: %s", got)
	}
	c.dokuPaid("INVTIDAKADA", 1000, 404)
}
