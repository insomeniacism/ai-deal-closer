package deals

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/httpapi"
)

const maxPrice = domain.Rupiah(100_000_000_000)

// HTTP melayani permintaan dan approval satu toko.
type HTTP struct {
	Ledger *Ledger
	Act    httpapi.Act
	State  func(context.Context) (any, error)
	Rates  Rates
	Resume func(ctx context.Context, approvalID int64) error // meneruskan chat yang menunggu
	// Pick memeriksa produk yang diminta; 0 berarti satu-satunya produk toko.
	Pick func(ctx context.Context, skuID int64) (int64, error)
	// Chat mengisi SKU, kanal, dan buyer dari chat yang sedang dipegang owner.
	// skuID tidak nol mengganti produk yang dibicarakan.
	Chat func(ctx context.Context, convID, skuID int64) (domain.Demand, error)
}

func (h HTTP) Routes() []httpapi.Route {
	return []httpapi.Route{
		{Method: "POST", Path: "/api/demands", Access: httpapi.Owner, Handler: httpapi.Handle(h.addDemand)},
		{Method: "POST", Path: "/api/demands/{id}/accept-offer", Access: httpapi.Owner, Handler: httpapi.Handle(h.acceptOffer)},
		{Method: "POST", Path: "/api/approvals/{id}", Access: httpapi.Owner, Handler: httpapi.Handle(h.decideApproval)},
		{Method: "POST", Path: "/api/conversations/{id}/deal", Access: httpapi.Owner, Handler: httpapi.Handle(h.closeDeal)},
		{Method: "POST", Path: "/api/orders/{id}/received", Access: httpapi.Owner, Handler: httpapi.Handle(h.receiveCOD)},
		{Method: "POST", Path: "/api/orders/{id}/cancel", Access: httpapi.Owner, Handler: httpapi.Handle(h.cancelOrder)},
		{Method: "POST", Path: "/api/settings/costs", Access: httpapi.Owner, Handler: httpapi.Handle(h.saveCosts)},
	}
}

func (h HTTP) addDemand(r *http.Request) (any, error) {
	var in struct {
		SKUID   int64                `json:"sku_id,omitempty"`
		Channel string               `json:"channel"`
		Buyer   string               `json:"buyer"`
		Qty     int                  `json:"qty"`
		Price   domain.Rupiah        `json:"price"`
		Payment domain.PaymentMethod `json:"payment"`
	}
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	if in.Buyer == "" || len(in.Buyer) > 80 || in.Qty > 1_000 || in.Price > maxPrice {
		return nil, fmt.Errorf("%w: periksa nama buyer, jumlah, dan harga", domain.ErrInvalidInput)
	}
	sku, err := h.Pick(r.Context(), in.SKUID)
	if err != nil {
		return nil, err
	}
	costs, err := h.Rates.Quote(r.Context(), in.Channel, in.Payment, sku, in.Price)
	if err != nil {
		return nil, err
	}
	return h.Act(r, "buyer", "demand_received", in, func(ctx context.Context) (any, error) {
		return h.Ledger.AddDemand(ctx, domain.Demand{SKUID: sku, Channel: in.Channel, Buyer: in.Buyer,
			Qty: in.Qty, Price: in.Price, Payment: in.Payment, Costs: costs})
	})
}

func (h HTTP) acceptOffer(r *http.Request) (any, error) {
	id, err := httpapi.PathID(r)
	if err != nil {
		return nil, err
	}
	return h.Act(r, "buyer", "offer_accepted", map[string]any{"demand_id": id}, func(ctx context.Context) (any, error) {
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
		// Counter adalah syarat pengganti dari owner; hanya bersama approve false.
		Counter *struct {
			Price   domain.Rupiah        `json:"price"`
			Payment domain.PaymentMethod `json:"payment"`
		} `json:"counter"`
	}
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	if in.Approve == nil || (*in.Approve && in.Counter != nil) || len(in.Note) > 500 {
		return nil, fmt.Errorf("%w: pilih setuju, tolak, atau tawarkan syarat lain", domain.ErrInvalidInput)
	}
	args := map[string]any{"approval_id": id, "approve": *in.Approve, "note": in.Note}
	if in.Counter != nil {
		args["counter"] = in.Counter
	}
	if _, err := h.Act(r, "owner", "approval_decided", args, func(ctx context.Context) (any, error) {
		if in.Counter == nil {
			return nil, h.Ledger.DecideApproval(ctx, id, *in.Approve, in.Note)
		}
		a, err := h.Ledger.Approval(ctx, id)
		if errors.Is(err, domain.ErrNotFound) {
			err = domain.ErrInvalidState // sama dengan jawaban untuk approval yang sudah diputus
		}
		if err != nil {
			return nil, err
		}
		d, _, _, err := h.Ledger.Demand(ctx, a.DemandID)
		if err != nil {
			return nil, err
		}
		if in.Counter.Price > maxPrice {
			return nil, fmt.Errorf("%w: harga terlalu besar", domain.ErrInvalidInput)
		}
		costs, err := h.Rates.QuoteDemand(ctx, d, in.Counter.Payment, in.Counter.Price)
		if err != nil {
			return nil, err
		}
		return h.Ledger.CounterApproval(ctx, id, in.Counter.Price, in.Counter.Payment, costs, in.Note)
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

// closeDeal mengunci syarat yang disepakati owner sendiri di chat yang ia pegang.
func (h HTTP) closeDeal(r *http.Request) (any, error) {
	id, err := httpapi.PathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		SKUID   int64                `json:"sku_id"`  // wajib bila produk di chat ini belum jelas
		Package bool                 `json:"package"` // kunci paket yang sedang dibahas; price adalah harga semuanya
		Qty     int                  `json:"qty"`
		Price   domain.Rupiah        `json:"price"`
		Payment domain.PaymentMethod `json:"payment"`
	}
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	args := map[string]any{"conversation_id": id, "sku_id": in.SKUID, "package": in.Package, "qty": in.Qty, "price": in.Price, "payment": in.Payment}
	return h.Act(r, "owner", "deal_closed", args, func(ctx context.Context) (any, error) {
		if in.Qty > 1_000 || in.Price > maxPrice {
			return nil, fmt.Errorf("%w: periksa jumlah dan harga", domain.ErrInvalidInput)
		}
		d, err := h.Chat(ctx, id, in.SKUID)
		if err != nil {
			return nil, err
		}
		if d.SKUID == 0 {
			return nil, fmt.Errorf("%w: pilih produknya dulu", domain.ErrInvalidInput)
		}
		if in.Package {
			now, err := h.Ledger.ChatDemand(ctx, id, d.SKUID)
			if err != nil && !errors.Is(err, domain.ErrNotFound) {
				return nil, err
			}
			if len(now.Items) == 0 || in.Qty != 1 {
				return nil, fmt.Errorf("%w: chat ini tidak sedang membahas paket", domain.ErrInvalidState)
			}
			d.SKUID, d.Items = now.SKUID, now.Items
		}
		costs, err := h.Rates.QuoteDemand(ctx, d, in.Payment, in.Price)
		if err != nil {
			return nil, err
		}
		d.Qty, d.Price, d.Payment, d.Costs = in.Qty, in.Price, in.Payment, costs
		return h.Ledger.CloseByOwner(ctx, d)
	})
}

func (h HTTP) receiveCOD(r *http.Request) (any, error) {
	return h.orderAction(r, "cod_received", func(ctx context.Context, id int64) (any, error) { return h.Ledger.ConfirmCOD(ctx, id) })
}

func (h HTTP) cancelOrder(r *http.Request) (any, error) {
	return h.orderAction(r, "order_canceled", func(ctx context.Context, id int64) (any, error) { return nil, h.Ledger.CancelOrder(ctx, id) })
}

func (h HTTP) orderAction(r *http.Request, action string, f func(context.Context, int64) (any, error)) (any, error) {
	id, err := httpapi.PathID(r)
	if err != nil {
		return nil, err
	}
	return h.Act(r, "owner", action, map[string]int64{"order_id": id}, func(ctx context.Context) (any, error) { return f(ctx, id) })
}

// saveCosts menyimpan biaya dan cara bayar. Deal yang sudah berjalan memakai
// biaya saat syaratnya dicatat.
func (h HTTP) saveCosts(r *http.Request) (any, error) {
	var in struct {
		Costs []Rate `json:"costs"`
	}
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	return h.Act(r, "owner", "costs_saved", in, func(ctx context.Context) (any, error) {
		return nil, h.Rates.Save(ctx, in.Costs)
	})
}

type Payment struct {
	Token  string        `json:"token"` // tidak ikut jejak audit, lihat Pay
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
	args := map[string]any{"ref": p.Ref, "amount": p.Amount}
	return h.Act(r, "payment", "payment_received", args, func(ctx context.Context) (any, error) {
		return h.Ledger.ConfirmPayment(ctx, p.Token, p.Ref, p.Amount)
	})
}
