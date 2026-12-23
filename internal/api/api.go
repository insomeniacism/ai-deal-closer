// Package api menyediakan REST API dan SSE untuk dashboard.
package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/channel"
	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/ledger"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/web"
)

type Server struct {
	db     *sql.DB
	ledger *ledger.Ledger
	engine *agent.Engine
	secret []byte
	hub    hub
}

// New merangkai ledger, simulator kanal, dan agen. now boleh nil.
func New(ctx context.Context, db *sql.DB, webhookSecret []byte, model llm.Model, now func() time.Time) (*Server, error) {
	if len(webhookSecret) == 0 {
		return nil, errors.New("webhook secret kosong")
	}
	s := &Server{db: db, ledger: ledger.New(db, now), secret: webhookSecret}
	var chs []channel.Adapter
	for _, name := range demo.Channels {
		chs = append(chs, channel.NewSimulator(name, channel.Policy{
			DirectNegotiation: demo.DirectChannel(name), DirectPayment: demo.DirectChannel(name)}))
	}
	s.engine = agent.New(db, s.ledger, agent.Config{
		TransferFee: demo.TransferFee,
		Quote:       demo.QuoteCosts,
		Model:       model,
		Notify:      func(t agent.Trace) { s.hub.send(t) },
	}, chs...)
	if _, err := s.skuID(ctx); errors.Is(err, sql.ErrNoRows) {
		if _, err := demo.Reset(ctx, db); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	// Stok simulator hanya ada di memori, jadi sinkron ulang setelah restart.
	if _, err := db.ExecContext(ctx, `UPDATE channel_mappings SET synced_stock = NULL`); err != nil {
		return nil, err
	}
	return s, s.Tick(ctx)
}

// Tick dipanggil berkala untuk melepas reservasi yang lewat waktu.
func (s *Server) Tick(ctx context.Context) error {
	id, err := s.skuID(ctx)
	if err != nil {
		return err
	}
	return s.engine.Tick(ctx, id)
}

// Recover meneruskan percakapan agen yang terputus karena restart.
func (s *Server) Recover(ctx context.Context) error { return s.engine.Recover(ctx) }

// BriefApprovals meminta sub-agent menganalisis approval yang menunggu.
func (s *Server) BriefApprovals(ctx context.Context) error { return s.engine.BriefApprovals(ctx) }

// skuID: MVP hanya menangani satu SKU demo.
func (s *Server) skuID(ctx context.Context) (id int64, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT id FROM skus ORDER BY id LIMIT 1`).Scan(&id)
	return id, err
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "ai-deal-closer"})
	})
	mux.HandleFunc("GET /api/events", s.events)
	mux.HandleFunc("GET /api/state", handle(func(r *http.Request) (any, error) { return s.state(r.Context()) }))
	mux.HandleFunc("POST /api/demo/reset", handle(s.reset))
	mux.HandleFunc("POST /api/demo/run", handle(s.runDemo))
	mux.HandleFunc("POST /api/demands", handle(s.addDemand))
	mux.HandleFunc("POST /api/demands/{id}/accept-offer", handle(s.acceptOffer))
	mux.HandleFunc("POST /api/approvals/{id}", handle(s.decideApproval))
	mux.HandleFunc("POST /api/webhooks/payment", handle(s.paymentWebhook))
	mux.HandleFunc("POST /pay/{token}", handle(s.sandboxPay))
	mux.HandleFunc("POST /api/webhooks/orders", handle(s.orderWebhook))
	mux.HandleFunc("POST /api/simulator/orders/{id}/pay", handle(s.channelPay))
	mux.HandleFunc("POST /api/conversations", handle(s.startConversation))
	mux.HandleFunc("POST /api/conversations/{id}/messages", handle(s.say))
	mux.Handle("GET /", web.Handler())
	// Menolak POST lintas situs dari browser; webhook server tidak terpengaruh.
	return http.NewCrossOriginProtection().Handler(mux)
}

func (s *Server) reset(r *http.Request) (any, error) {
	err := s.engine.Exclusive(func() error {
		_, err := demo.Reset(r.Context(), s.db)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := s.Tick(r.Context()); err != nil {
		return nil, err
	}
	return s.state(r.Context())
}

func (s *Server) runDemo(r *http.Request) (any, error) {
	if _, err := s.reset(r); err != nil {
		return nil, err
	}
	return s.act(r, "buyer", "demands_received", nil, func(ctx context.Context, sku int64) (any, error) {
		var ids []int64
		for _, d := range demo.Demands(sku) {
			id, err := s.ledger.AddDemand(ctx, d)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		return ids, nil
	})
}

func (s *Server) addDemand(r *http.Request) (any, error) {
	var in struct {
		Channel string               `json:"channel"`
		Buyer   string               `json:"buyer"`
		Qty     int                  `json:"qty"`
		Price   domain.Rupiah        `json:"price"`
		Payment domain.PaymentMethod `json:"payment"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	costs, ok := demo.QuoteCosts(in.Channel, in.Payment)
	if !ok || in.Buyer == "" || len(in.Buyer) > 80 || in.Qty > 1_000 || in.Price > 1_000_000_000 {
		return nil, fmt.Errorf("%w: periksa kanal, pembayaran, nama buyer, qty, dan harga", ledger.ErrInvalidInput)
	}
	return s.act(r, "buyer", "demand_received", in, func(ctx context.Context, sku int64) (any, error) {
		return s.ledger.AddDemand(ctx, domain.Demand{SKUID: sku, Channel: in.Channel, Buyer: in.Buyer,
			Qty: in.Qty, Price: in.Price, Payment: in.Payment, Costs: costs})
	})
}

func (s *Server) acceptOffer(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return s.act(r, "buyer", "offer_accepted", map[string]any{"demand_id": id}, func(ctx context.Context, _ int64) (any, error) {
		return s.ledger.AcceptOffer(ctx, id)
	})
}

func (s *Server) decideApproval(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Approve *bool  `json:"approve"`
		Note    string `json:"note"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if in.Approve == nil {
		return nil, fmt.Errorf("%w: approve wajib diisi", ledger.ErrInvalidInput)
	}
	args := map[string]any{"approval_id": id, "approve": *in.Approve, "note": in.Note}
	if _, err := s.act(r, "owner", "approval_decided", args, func(ctx context.Context, _ int64) (any, error) {
		return nil, s.ledger.DecideApproval(ctx, id, *in.Approve, in.Note)
	}); err != nil {
		return nil, err
	}
	ctx := context.WithoutCancel(r.Context())
	if err := s.engine.ResumeApproval(ctx, id); err != nil {
		// Keputusan owner sudah tersimpan; Recover akan mencoba lagi.
		log.Printf("melanjutkan percakapan setelah approval %d: %v", id, err)
	}
	return s.state(ctx)
}

type payment struct {
	Token  string        `json:"token"`
	Ref    string        `json:"ref"`
	Amount domain.Rupiah `json:"amount"`
}

// paymentWebhook menerima notifikasi bertanda tangan: header X-Signature berisi
// hex HMAC-SHA256 dari body mentah.
func (s *Server) paymentWebhook(r *http.Request) (any, error) {
	var p payment
	if err := s.readSigned(r, &p); err != nil {
		return nil, err
	}
	return s.pay(r, p)
}

func (s *Server) readSigned(r *http.Request, v any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if err != nil {
		return err
	}
	sig, err := hex.DecodeString(r.Header.Get("X-Signature"))
	mac := hmac.New(sha256.New, s.secret)
	mac.Write(body)
	if err != nil || !hmac.Equal(sig, mac.Sum(nil)) {
		return errSignature
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("%w: %v", ledger.ErrInvalidInput, err)
	}
	return nil
}

// orderWebhook menerima pesanan yang sudah final di marketplace.
func (s *Server) orderWebhook(r *http.Request) (any, error) {
	var in struct {
		Channel     string        `json:"channel"`
		OrderID     string        `json:"order_id"`
		ExternalSKU string        `json:"external_sku"`
		Buyer       string        `json:"buyer"`
		Qty         int           `json:"qty"`
		Price       domain.Rupiah `json:"price"`
	}
	if err := s.readSigned(r, &in); err != nil {
		return nil, err
	}
	costs, ok := demo.QuoteCosts(in.Channel, domain.PaymentChannel)
	if !ok {
		return nil, fmt.Errorf("%w: kanal %q tidak menerima checkout", ledger.ErrInvalidInput, in.Channel)
	}
	return s.act(r, "channel", "order_confirmed", in, func(ctx context.Context, _ int64) (any, error) {
		var sku int64
		err := s.db.QueryRowContext(ctx, `SELECT sku_id FROM channel_mappings WHERE channel = ? AND external_sku = ?`,
			in.Channel, in.ExternalSKU).Scan(&sku)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: SKU kanal %q belum dipetakan", ledger.ErrNotFound, in.ExternalSKU)
		}
		if err != nil {
			return nil, err
		}
		return s.ledger.CommitOrder(ctx, domain.Demand{SKUID: sku, Channel: in.Channel, Buyer: in.Buyer,
			Qty: in.Qty, Price: in.Price, Payment: domain.PaymentChannel, Costs: costs}, in.OrderID)
	})
}

// channelPay mensimulasikan buyer membayar lewat checkout marketplace.
func (s *Server) channelPay(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var token string
	err = s.db.QueryRowContext(r.Context(), `SELECT payment_token FROM orders WHERE id = ?`, id).Scan(&token)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ledger.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.simulatePayment(r, token, false)
}

func (s *Server) startConversation(r *http.Request) (any, error) {
	var in struct {
		Channel string `json:"channel"`
		Buyer   string `json:"buyer"`
		Text    string `json:"text"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if in.Buyer == "" || len(in.Buyer) > 80 {
		return nil, fmt.Errorf("%w: nama buyer wajib diisi, maksimal 80 karakter", ledger.ErrInvalidInput)
	}
	ctx := context.WithoutCancel(r.Context())
	sku, err := s.skuID(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.engine.StartConversation(ctx, sku, in.Channel, in.Buyer, in.Text); err != nil {
		return nil, err
	}
	return s.state(ctx)
}

func (s *Server) say(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	ctx := context.WithoutCancel(r.Context())
	if err := s.engine.Say(ctx, id, in.Text); err != nil {
		return nil, err
	}
	return s.state(ctx)
}

// sandboxPay menggantikan halaman bayar gateway: tidak ada uang sungguhan.
func (s *Server) sandboxPay(r *http.Request) (any, error) {
	return s.simulatePayment(r, r.PathValue("token"), true)
}

func (s *Server) simulatePayment(r *http.Request, token string, direct bool) (any, error) {
	o, err := s.ledger.FindOrder(r.Context(), token)
	if err != nil {
		return nil, err
	}
	got, err := s.engine.DirectPayment(r.Context(), o.PromiseID)
	if err != nil {
		return nil, err
	}
	if got != direct {
		return nil, fmt.Errorf("%w: order ini dibayar lewat jalur kanal yang lain", ledger.ErrInvalidState)
	}
	return s.pay(r, payment{Token: o.Token, Ref: fmt.Sprintf("SANDBOX-%d", o.ID), Amount: o.Amount})
}

func (s *Server) pay(r *http.Request, p payment) (any, error) {
	return s.act(r, "payment", "payment_received", p, func(ctx context.Context, _ int64) (any, error) {
		return s.ledger.ConfirmPayment(ctx, p.Token, p.Ref, p.Amount)
	})
}

// act menjalankan aksi, membiarkan agen menanggapi, lalu mengembalikan state.
func (s *Server) act(r *http.Request, actor, action string, args any, f func(context.Context, int64) (any, error)) (any, error) {
	// Alur yang sudah dimulai diselesaikan walau browser menutup koneksi.
	ctx := context.WithoutCancel(r.Context())
	sku, err := s.skuID(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.engine.Do(ctx, sku, actor, action, args, func(ctx context.Context) (any, error) { return f(ctx, sku) }); err != nil {
		return nil, err
	}
	return s.state(ctx)
}

var errSignature = errors.New("tanda tangan webhook tidak valid")

func handle(f func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := f(r)
		if err == nil {
			writeJSON(w, http.StatusOK, v)
			return
		}
		code := http.StatusInternalServerError
		switch {
		case errors.Is(err, errSignature):
			code = http.StatusUnauthorized
		case errors.Is(err, ledger.ErrInvalidInput):
			code = http.StatusBadRequest
		case errors.Is(err, ledger.ErrNotFound):
			code = http.StatusNotFound
		case errors.Is(err, ledger.ErrInvalidState), errors.Is(err, ledger.ErrInsufficientStock), errors.Is(err, ledger.ErrOutsideMandate):
			code = http.StatusConflict
		}
		msg := err.Error()
		if code == http.StatusInternalServerError {
			log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
			msg = "terjadi kesalahan di server"
		}
		writeJSON(w, code, map[string]string{"error": msg})
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(v); err != nil {
		return fmt.Errorf("%w: %v", ledger.ErrInvalidInput, err)
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: id", ledger.ErrInvalidInput)
	}
	return id, nil
}

// hub menyiarkan jejak audit ke semua koneksi SSE.
type hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

func (h *hub) send(t agent.Trace) {
	b, err := json.Marshal(t)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- b:
		default: // klien lambat memuat ulang lewat /api/state
		}
	}
}

func (h *hub) subscribe() (chan []byte, func()) {
	c := make(chan []byte, 64)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[chan []byte]struct{}{}
	}
	h.subs[c] = struct{}{}
	return c, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs, c)
	}
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	c, cancel := s.hub.subscribe()
	defer cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	fmt.Fprint(w, ": terhubung\n\n")
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		if err := rc.Flush(); err != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case b := <-c:
			fmt.Fprintf(w, "event: trace\ndata: %s\n\n", b)
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
		}
	}
}
