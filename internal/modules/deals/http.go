package deals

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/httpapi"
)

// HTTP melayani permintaan dan approval satu toko.
type HTTP struct {
	Ledger *Ledger
	Act    httpapi.Act
	State  func(context.Context) (any, error)
	// Quote menghitung biaya per unit; false bila kombinasinya tidak didukung.
	Quote  func(channel string, pay domain.PaymentMethod) (domain.Costs, bool)
	Resume func(ctx context.Context, approvalID int64) error // meneruskan chat yang menunggu
}

func (h HTTP) Routes() []httpapi.Route {
	return []httpapi.Route{
		{Method: "POST", Path: "/api/demands", Access: httpapi.Owner, Handler: httpapi.Handle(h.addDemand)},
		{Method: "POST", Path: "/api/demands/{id}/accept-offer", Access: httpapi.Owner, Handler: httpapi.Handle(h.acceptOffer)},
		{Method: "POST", Path: "/api/approvals/{id}", Access: httpapi.Owner, Handler: httpapi.Handle(h.decideApproval)},
	}
}

func (h HTTP) addDemand(r *http.Request) (any, error) {
	var in struct {
		Channel string               `json:"channel"`
		Buyer   string               `json:"buyer"`
		Qty     int                  `json:"qty"`
		Price   domain.Rupiah        `json:"price"`
		Payment domain.PaymentMethod `json:"payment"`
	}
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	costs, ok := h.Quote(in.Channel, in.Payment)
	if !ok || in.Buyer == "" || len(in.Buyer) > 80 || in.Qty > 1_000 || in.Price > 1_000_000_000 {
		return nil, fmt.Errorf("%w: periksa kanal, pembayaran, nama buyer, qty, dan harga", domain.ErrInvalidInput)
	}
	return h.Act(r, "buyer", "demand_received", in, func(ctx context.Context, sku int64) (any, error) {
		return h.Ledger.AddDemand(ctx, domain.Demand{SKUID: sku, Channel: in.Channel, Buyer: in.Buyer,
			Qty: in.Qty, Price: in.Price, Payment: in.Payment, Costs: costs})
	})
}

func (h HTTP) acceptOffer(r *http.Request) (any, error) {
	id, err := httpapi.PathID(r)
	if err != nil {
		return nil, err
	}
	return h.Act(r, "buyer", "offer_accepted", map[string]any{"demand_id": id}, func(ctx context.Context, _ int64) (any, error) {
		return h.Ledger.AcceptOffer(ctx, id)
	})
}

func (h HTTP) decideApproval(r *http.Request) (any, error) {
	id, err := httpapi.PathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Approve *bool  `json:"approve"`
		Note    string `json:"note"`
	}
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	if in.Approve == nil {
		return nil, fmt.Errorf("%w: approve wajib diisi", domain.ErrInvalidInput)
	}
	args := map[string]any{"approval_id": id, "approve": *in.Approve, "note": in.Note}
	if _, err := h.Act(r, "owner", "approval_decided", args, func(ctx context.Context, _ int64) (any, error) {
		return nil, h.Ledger.DecideApproval(ctx, id, *in.Approve, in.Note)
	}); err != nil {
		return nil, err
	}
	ctx := context.WithoutCancel(r.Context())
	if err := h.Resume(ctx, id); err != nil {
		// Keputusan owner sudah tersimpan; Recover akan mencoba lagi.
		log.Printf("melanjutkan percakapan setelah approval %d: %v", id, err)
	}
	return h.State(ctx)
}

type Payment struct {
	Token  string        `json:"token"`
	Ref    string        `json:"ref"`
	Amount domain.Rupiah `json:"amount"`
}

// Webhook menerima kabar pembayaran. Tokonya ditentukan dari token bayar.
type Webhook struct {
	DB     *sql.DB
	Secret []byte
	Open   func(context.Context, domain.StoreID) (HTTP, error)
}

func (h Webhook) Routes() []httpapi.Route {
	return []httpapi.Route{
		{Method: "POST", Path: "/api/webhooks/payment", Access: httpapi.Signed, Handler: httpapi.Handle(h.payment)},
	}
}

func (h Webhook) payment(r *http.Request) (any, error) {
	var p Payment
	if err := httpapi.ReadSigned(r, h.Secret, &p); err != nil {
		return nil, err
	}
	store, err := OrderStore(r.Context(), h.DB, p.Token)
	if err != nil {
		return nil, err
	}
	shop, err := h.Open(r.Context(), store)
	if err != nil {
		return nil, err
	}
	if _, err := shop.Pay(r, p); err != nil {
		return nil, err
	}
	return httpapi.OK, nil // pengirim webhook tidak perlu melihat isi toko
}

// Pay mencatat pembayaran yang sudah dibuktikan pemanggilnya.
func (h HTTP) Pay(r *http.Request, p Payment) (any, error) {
	return h.Act(r, "payment", "payment_received", p, func(ctx context.Context, _ int64) (any, error) {
		return h.Ledger.ConfirmPayment(ctx, p.Token, p.Ref, p.Amount)
	})
}
