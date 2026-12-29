package deals

import (
	"context"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/platform/database"
)

type DemandView struct {
	ID              int64                `json:"id"`
	SKUID           int64                `json:"sku_id"`
	Channel         string               `json:"channel"`
	Buyer           string               `json:"buyer"`
	Qty             int                  `json:"qty"`
	Price           domain.Rupiah        `json:"price"`
	Payment         domain.PaymentMethod `json:"payment"`
	Status          string               `json:"status"`
	ConversationID  *int64               `json:"conversation_id"`
	ExternalOrderID *string              `json:"external_order_id"`
	CreatedAt       int64                `json:"created_at"`
	COGS            domain.Rupiah        `json:"cogs"`         // saat terjual, atau yang sekarang bila belum
	Contribution    domain.Rupiah        `json:"contribution"` // per unit, atau per paket
	Items           []domain.Item        `json:"items"`        // isi paket; kosong untuk satu produk
}

type PromiseView struct {
	ID        int64                `json:"id"`
	DemandID  int64                `json:"demand_id"`
	SKUID     int64                `json:"sku_id"`
	Qty       int                  `json:"qty"`
	Price     domain.Rupiah        `json:"price"`
	Payment   domain.PaymentMethod `json:"payment"`
	Status    string               `json:"status"`
	CreatedAt int64                `json:"created_at"`
	ExpiresAt int64                `json:"expires_at"`
}

type ApprovalView struct {
	ID           int64                `json:"id"`
	DemandID     int64                `json:"demand_id"`
	Qty          int                  `json:"qty"`
	Price        domain.Rupiah        `json:"price"`
	Payment      domain.PaymentMethod `json:"payment"`
	Contribution domain.Rupiah        `json:"contribution"`
	Reason       string               `json:"reason"`
	Status       string               `json:"status"`
	Note         string               `json:"note"`
	Counter      *string              `json:"counter"` // JSON domain.Offer bila owner memberi syarat lain
	CreatedAt    int64                `json:"created_at"`
	DecidedAt    *int64               `json:"decided_at"`
}

type OrderView struct {
	ID           int64         `json:"id"`
	PromiseID    int64         `json:"promise_id"`
	DemandID     int64         `json:"demand_id"`
	Number       string        `json:"invoice_number"`
	Amount       domain.Rupiah `json:"amount"`
	Total        domain.Rupiah `json:"total"`
	PaymentToken string        `json:"payment_token"`
	Status       string        `json:"status"`
	PaymentRef   *string       `json:"payment_ref"`
	CreatedAt    int64         `json:"created_at"`
	PaidAt       *int64        `json:"paid_at"`
}

type OfferView struct {
	ID        int64  `json:"id"`
	DemandID  int64  `json:"demand_id"`
	Terms     string `json:"terms"` // JSON domain.Offer
	Status    string `json:"status"`
	CreatedAt int64  `json:"created_at"`
}

// Views adalah data modul ini untuk dashboard, terbaru lebih dulu.
type Views struct {
	Demands   []DemandView   `json:"demands"`
	Promises  []PromiseView  `json:"promises"`
	Approvals []ApprovalView `json:"approvals"`
	Orders    []OrderView    `json:"orders"`
	Offers    []OfferView    `json:"offers"`
}

func LoadViews(ctx context.Context, q database.Querier, store domain.StoreID) (v Views, err error) {
	type row struct {
		DemandView
		sold *domain.Rupiah // modal saat terjual
	}
	rows, err := database.List(ctx, q, func(d *row) []any {
		return []any{&d.ID, &d.SKUID, &d.Channel, &d.Buyer, &d.Qty, &d.Price, &d.Payment, &d.Status, &d.ConversationID, &d.ExternalOrderID, &d.CreatedAt, &d.sold}
	}, `SELECT d.id, d.sku_id, d.channel, d.buyer, d.qty, d.price, d.payment, d.status, d.conversation_id, d.external_order_id, d.created_at, d.sold_cogs
		FROM demands d WHERE d.store_id = ? ORDER BY d.id DESC LIMIT 200`, store)
	if err != nil {
		return v, err
	}
	var ids []int64
	v.Demands = make([]DemandView, len(rows))
	for i, d := range rows {
		v.Demands[i], ids = d.DemandView, append(ids, d.ID)
	}
	items, err := itemsOf(ctx, q, store, ids)
	if err != nil {
		return v, err
	}
	cogs := map[int64]domain.Rupiah{}
	for i := range v.Demands {
		d := &v.Demands[i]
		if d.Items = items[d.ID]; d.Items == nil {
			d.Items = []domain.Item{}
		}
		units := d.Items
		if len(units) == 0 {
			units = []domain.Item{{SKUID: d.SKUID, Qty: 1}}
		}
		for _, it := range units {
			if _, ok := cogs[it.SKUID]; !ok {
				s, err := catalog.Load(ctx, q, store, it.SKUID)
				if err != nil {
					return v, err
				}
				cogs[it.SKUID] = s.COGS
			}
			d.COGS += cogs[it.SKUID] * domain.Rupiah(it.Qty)
		}
		if sold := rows[i].sold; sold != nil {
			d.COGS = *sold
		}
		d.Contribution = domain.Contribution(d.Price, d.COGS)
	}
	if v.Promises, err = database.List(ctx, q, func(p *PromiseView) []any {
		return []any{&p.ID, &p.DemandID, &p.SKUID, &p.Qty, &p.Price, &p.Payment, &p.Status, &p.CreatedAt, &p.ExpiresAt}
	}, `SELECT id, demand_id, sku_id, qty, price, payment, status, created_at, expires_at FROM promises WHERE store_id = ? ORDER BY id DESC LIMIT 200`, store); err != nil {
		return v, err
	}
	if v.Approvals, err = database.List(ctx, q, func(a *ApprovalView) []any {
		return []any{&a.ID, &a.DemandID, &a.Qty, &a.Price, &a.Payment, &a.Contribution, &a.Reason, &a.Status, &a.Note, &a.Counter, &a.CreatedAt, &a.DecidedAt}
	}, `SELECT id, demand_id, qty, price, payment, contribution, reason, status, note, counter, created_at, decided_at FROM approvals WHERE store_id = ? ORDER BY id DESC LIMIT 200`, store); err != nil {
		return v, err
	}
	if v.Orders, err = database.List(ctx, q, func(o *OrderView) []any {
		return []any{&o.ID, &o.PromiseID, &o.DemandID, &o.Number, &o.Amount, &o.Total, &o.PaymentToken, &o.Status, &o.PaymentRef, &o.CreatedAt, &o.PaidAt}
	}, `SELECT o.id, o.promise_id, p.demand_id, o.invoice_number, o.amount, o.total, o.payment_token, o.status, o.payment_ref, o.created_at, o.paid_at
		FROM orders o JOIN promises p ON p.id = o.promise_id WHERE o.store_id = ? ORDER BY o.id DESC LIMIT 200`, store); err != nil {
		return v, err
	}
	v.Offers, err = database.List(ctx, q, func(o *OfferView) []any {
		return []any{&o.ID, &o.DemandID, &o.Terms, &o.Status, &o.CreatedAt}
	}, `SELECT id, demand_id, json(terms), status, created_at FROM offers WHERE store_id = ? ORDER BY id DESC LIMIT 200`, store)
	return v, err
}
