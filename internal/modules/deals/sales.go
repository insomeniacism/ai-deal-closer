package deals

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

// Penjualan adalah permintaan yang sudah dibayar: lewat invoice kita, atau di
// checkout marketplace yang waktunya sama dengan saat pesanannya masuk.

// saleSQL: amount adalah uang yang diterima. Untuk booking fee, amount lebih
// kecil dari nilai dealnya dan untungnya belum dihitung.
const saleSQL = ` FROM (SELECT d.id, d.sku_id, d.channel, d.qty, coalesce(o.paid_at, d.created_at) AS at,
	coalesce(o.amount, d.price * d.qty) AS amount, coalesce(o.total, d.price * d.qty) AS total,
	iif(o.amount < o.total, 0, (d.price - d.sold_cogs) * d.qty) AS profit
	FROM demands d LEFT JOIN promises p ON p.demand_id = d.id AND p.status = 'fulfilled'
	LEFT JOIN orders o ON o.promise_id = p.id AND o.status = 'paid'
	WHERE d.store_id = ? AND d.status = 'fulfilled')`

type Sale struct {
	DemandID, SKUID       int64
	Channel               string
	Qty                   int
	Amount, Total, Profit domain.Rupiah
	At                    time.Time
	Items                 []domain.Item // isi paket; kosong untuk satu produk
}

// Booking melaporkan apakah yang dibayar baru booking fee-nya.
func (s Sale) Booking() bool { return s.Amount < s.Total }

// Sales mengembalikan penjualan sejak from, yang terlama lebih dulu.
func Sales(ctx context.Context, q database.Querier, store domain.StoreID, from time.Time) ([]Sale, error) {
	type row struct {
		Sale
		at int64
	}
	rows, err := database.List(ctx, q, func(r *row) []any {
		return []any{&r.DemandID, &r.SKUID, &r.Channel, &r.Qty, &r.at, &r.Amount, &r.Total, &r.Profit}
	}, `SELECT id, sku_id, channel, qty, at, amount, total, profit`+saleSQL+` WHERE at >= ? ORDER BY at, id`, store, from.UnixMilli())
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, r := range rows {
		ids = append(ids, r.DemandID)
	}
	items, err := itemsOf(ctx, q, store, ids)
	out := make([]Sale, len(rows))
	for i, r := range rows {
		r.At, r.Items = time.UnixMilli(r.at), items[r.DemandID]
		out[i] = r.Sale
	}
	return out, err
}

// SalesTotal adalah jumlah semua penjualan toko.
type SalesTotal struct {
	Revenue domain.Rupiah `json:"revenue"` // uang yang diterima
	Profit  domain.Rupiah `json:"profit"`
	Orders  int           `json:"orders"`
}

func SalesTotals(ctx context.Context, q database.Querier, store domain.StoreID) (t SalesTotal, err error) {
	err = q.QueryRowContext(ctx, `SELECT coalesce(sum(amount), 0), coalesce(sum(profit), 0), count(*)`+saleSQL, store).Scan(&t.Revenue, &t.Profit, &t.Orders)
	return t, err
}

// Reach adalah sejauh mana satu chat berjalan.
type Reach struct{ Invoiced, Paid bool }

// Reached memetakan chat yang pernah berisi tawaran sejak from ke tahap terjauhnya.
func Reached(ctx context.Context, q database.Querier, store domain.StoreID, from time.Time) (map[int64]Reach, error) {
	type row struct {
		conv int64
		Reach
	}
	rows, err := database.List(ctx, q, func(r *row) []any { return []any{&r.conv, &r.Invoiced, &r.Paid} },
		`SELECT d.conversation_id, max(EXISTS (SELECT 1 FROM promises p JOIN orders o ON o.promise_id = p.id WHERE p.demand_id = d.id)),
		max(d.status = 'fulfilled') FROM demands d WHERE d.store_id = ? AND d.conversation_id IS NOT NULL AND d.created_at >= ? GROUP BY d.conversation_id`,
		store, from.UnixMilli())
	out := map[int64]Reach{}
	for _, r := range rows {
		out[r.conv] = r.Reach
	}
	return out, err
}

// Standing adalah permintaan terbaru sebuah chat beserta tawaran yang masih
// terbuka atau tagihan yang belum dibayar.
type Standing struct {
	domain.Demand
	Offer *domain.Offer
	Bill  *Bill
	Asked bool // menunggu izin owner
}

type Bill struct {
	Token         string
	Amount, Total domain.Rupiah
	HeldAt, DueAt time.Time
}

// Standings memetakan chat ke permintaan terbarunya. Chat tanpa permintaan
// tidak ada di hasilnya.
func Standings(ctx context.Context, q database.Querier, store domain.StoreID, convIDs []int64) (map[int64]Standing, error) {
	out := map[int64]Standing{}
	b, err := json.Marshal(convIDs)
	if err != nil || len(convIDs) == 0 {
		return out, err
	}
	ds, err := loadDemands(ctx, q, store, `d.id IN (SELECT max(m.id) FROM demands m
		WHERE m.store_id = d.store_id AND m.conversation_id IN (SELECT value FROM json_each(?)) GROUP BY m.conversation_id)`, string(b))
	if err != nil {
		return nil, err
	}
	for _, d := range ds {
		s := Standing{Demand: d}
		if o, err := openOffer(ctx, q, store, d.ID); err == nil {
			s.Offer = &o
		} else if !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
		if err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM approvals WHERE demand_id = ? AND store_id = ? AND status = 'pending')`, d.ID, store).Scan(&s.Asked); err != nil {
			return nil, err
		}
		var bill Bill
		var held, due int64
		err := database.One(ctx, q, []any{&bill.Token, &bill.Amount, &bill.Total, &held, &due}, `SELECT o.payment_token, o.amount, o.total, p.created_at, p.expires_at
			FROM promises p JOIN orders o ON o.promise_id = p.id WHERE p.demand_id = ? AND p.store_id = ? AND p.status = 'active' AND o.status = 'pending'`, d.ID, store)
		if err == nil {
			bill.HeldAt, bill.DueAt = time.UnixMilli(held), time.UnixMilli(due)
			s.Bill = &bill
		} else if !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
		out[d.ConversationID] = s
	}
	return out, nil
}
