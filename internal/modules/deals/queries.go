package deals

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/platform/database"
)

type Approval struct {
	ID             int64
	DemandID       int64
	ConversationID int64 // 0 bila bukan dari chat
	Reason         string
	Status         string
	Countered      bool // disetujui, tetapi dengan syarat lain dari owner
}

func (l *Ledger) Approval(ctx context.Context, id int64) (a Approval, err error) {
	err = database.One(ctx, l.db, []any{&a.ID, &a.DemandID, &a.ConversationID, &a.Reason, &a.Status, &a.Countered},
		`SELECT a.id, a.demand_id, coalesce(d.conversation_id, 0), a.reason, a.status, a.counter IS NOT NULL
		FROM approvals a JOIN demands d ON d.id = a.demand_id WHERE a.id = ? AND a.store_id = ?`, id, l.store)
	return a, err
}

// PendingApprovals mengembalikan ID approval yang menunggu owner.
func (l *Ledger) PendingApprovals(ctx context.Context) ([]int64, error) {
	return database.List(ctx, l.db, database.Scalar[int64], `SELECT id FROM approvals WHERE store_id = ? AND status = 'pending' ORDER BY id`, l.store)
}

// ChatDemand adalah permintaan terbaru satu percakapan yang memuat satu produk,
// sendiri maupun di dalam paket, atau domain.ErrNotFound.
func (l *Ledger) ChatDemand(ctx context.Context, convID, skuID int64) (domain.Demand, error) {
	ds, err := loadDemands(ctx, l.db, l.store, `d.conversation_id = ? AND `+containing+latestDemand, convID, skuID, skuID)
	if err != nil {
		return domain.Demand{}, err
	}
	if len(ds) == 0 {
		return domain.Demand{}, domain.ErrNotFound
	}
	return ds[0], nil
}

// PromiseDemand mengembalikan permintaan pemilik sebuah janji.
func (l *Ledger) PromiseDemand(ctx context.Context, promiseID int64) (domain.Demand, error) {
	ds, err := loadDemands(ctx, l.db, l.store, `d.id = (SELECT demand_id FROM promises WHERE id = ? AND store_id = ?)`, promiseID, l.store)
	if err != nil {
		return domain.Demand{}, err
	}
	if len(ds) == 0 {
		return domain.Demand{}, domain.ErrNotFound
	}
	return ds[0], nil
}

// ActivePromise mengembalikan ID janji aktif, atau domain.ErrNotFound.
func (l *Ledger) ActivePromise(ctx context.Context, demandID int64) (id int64, err error) {
	err = database.One(ctx, l.db, []any{&id}, `SELECT id FROM promises WHERE demand_id = ? AND store_id = ? AND status = 'active'`, demandID, l.store)
	return id, err
}

// DemandOrders mengembalikan ID semua order yang pernah dibuat untuk permintaan.
func (l *Ledger) DemandOrders(ctx context.Context, demandID int64) ([]int64, error) {
	return database.List(ctx, l.db, database.Scalar[int64],
		`SELECT o.id FROM orders o JOIN promises p ON p.id = o.promise_id WHERE p.demand_id = ? AND p.store_id = ?`, demandID, l.store)
}

// OrderToken mengembalikan token bayar sebuah order.
func (l *Ledger) OrderToken(ctx context.Context, orderID int64) (token string, err error) {
	err = database.One(ctx, l.db, []any{&token}, `SELECT payment_token FROM orders WHERE id = ? AND store_id = ?`, orderID, l.store)
	return token, err
}

// OfferAccepted melaporkan apakah buyer pernah menyetujui tawaran di harga ini.
func (l *Ledger) OfferAccepted(ctx context.Context, demandID int64, price domain.Rupiah) (ok bool, err error) {
	err = l.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM offers WHERE demand_id = ? AND store_id = ? AND status = 'accepted'
		AND terms ->> 'price' = ?)`, demandID, l.store, price).Scan(&ok)
	return ok, err
}

// Position adalah keadaan stok dan permintaan yang belum terkomitmen.
type Position struct {
	SKU       catalog.SKU
	Held      int
	Available int
	Open      []domain.Demand
}

func (l *Ledger) Position(ctx context.Context, skuID int64) (p Position, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		if p.SKU, err = catalog.Load(ctx, tx, l.store, skuID); err != nil {
			return err
		}
		if p.Held, err = Held(ctx, tx, l.store, skuID); err != nil {
			return err
		}
		p.Available = p.SKU.Free(p.Held)
		p.Open, err = loadDemands(ctx, tx, l.store, `d.sku_id = ? AND d.status IN ('new', 'waitlisted', 'needs_approval')`+notPackage, skuID)
		return err
	})
	return p, err
}

// Restock adalah usulan dari permintaan yang belum terpenuhi karena stok.
type Restock struct {
	Qty          int           `json:"qty"`
	Buyers       int           `json:"buyers"`
	Contribution domain.Rupiah `json:"contribution"` // potensi bila semua terpenuhi
}

func (l *Ledger) Restock(ctx context.Context, skuID int64) (Restock, error) {
	return restock(ctx, l.db, l.store, skuID, containing+` AND d.status = 'waitlisted'`, skuID, skuID)
}

// RestockAll menjumlahkan usulan semua produk toko.
func RestockAll(ctx context.Context, q database.Querier, store domain.StoreID) (Restock, error) {
	return restock(ctx, q, store, 0, `d.status = 'waitlisted'`)
}

// restock menghitung unit satu produk, atau semua produk bila only 0. Dari paket
// yang menunggu, hanya isi yang stoknya kurang yang dihitung.
func restock(ctx context.Context, q database.Querier, store domain.StoreID, only int64, where string, args ...any) (r Restock, err error) {
	ds, err := loadDemands(ctx, q, store, where, args...)
	for _, d := range ds {
		s, err := product(ctx, q, store, d)
		if err != nil {
			return r, err
		}
		short := 0
		for _, it := range d.Lines() {
			if only != 0 && it.SKUID != only {
				continue
			}
			if len(d.Items) > 0 {
				if free, err := AvailableIn(ctx, q, store, it.SKUID); err != nil {
					return r, err
				} else if it.Qty <= free {
					continue
				}
			}
			short += it.Qty
		}
		if short == 0 {
			continue
		}
		r.Qty += short
		r.Buyers++
		r.Contribution += domain.Contribution(d.Price, s.COGS, d.Costs) * domain.Rupiah(d.Qty)
	}
	return r, err
}

// OrderStore menemukan toko pemilik token bayar. Token itu sendiri rahasia, jadi
// pencarian ini satu-satunya yang tidak dibatasi toko.
func OrderStore(ctx context.Context, q database.Querier, token string) (store domain.StoreID, err error) {
	err = database.One(ctx, q, []any{&store}, `SELECT store_id FROM orders WHERE payment_token = ?`, token)
	return store, err
}

// StoresToSettle adalah toko dengan reservasi lewat waktu atau janji tanpa
// tautan bayar.
func StoresToSettle(ctx context.Context, q database.Querier, now time.Time) ([]domain.StoreID, error) {
	return database.List(ctx, q, database.Scalar[domain.StoreID], `SELECT DISTINCT p.store_id FROM promises p
		LEFT JOIN orders o ON o.promise_id = p.id WHERE p.status = 'active' AND (p.expires_at <= ? OR o.id IS NULL)`, now.UnixMilli())
}

// StoresWithPendingApproval adalah toko yang ownernya sedang ditunggu.
func StoresWithPendingApproval(ctx context.Context, q database.Querier) ([]domain.StoreID, error) {
	return database.List(ctx, q, database.Scalar[domain.StoreID], `SELECT DISTINCT store_id FROM approvals WHERE status = 'pending'`)
}

// Clear mengosongkan data satu toko.
func Clear(ctx context.Context, q database.Querier, store domain.StoreID) error {
	return database.DeleteStore(ctx, q, store, "orders", "offers", "approvals", "promises", "allocations", "cost_components", "demand_items", "demands", "channel_costs")
}

// ChatOrder adalah satu pesanan dari sebuah chat, untuk ingatan agen.
type ChatOrder struct {
	ID            int64
	SKUID         int64
	Qty           int
	Price         domain.Rupiah
	Amount, Total domain.Rupiah
	Payment       domain.PaymentMethod
	State         string // seperti Invoice.State
	Items         []domain.Item
}

// ChatOrders mengembalikan pesanan terbaru sebuah chat, yang terlama lebih dulu.
func (l *Ledger) ChatOrders(ctx context.Context, convID int64, limit int) ([]ChatOrder, error) {
	type row struct {
		ChatOrder
		hold   string
		demand int64
	}
	rows, err := database.List(ctx, l.db, func(r *row) []any {
		return []any{&r.ID, &r.SKUID, &r.Qty, &r.Price, &r.Amount, &r.Total, &r.Payment, &r.State, &r.hold, &r.demand}
	}, `SELECT o.id, p.sku_id, p.qty, p.price, o.amount, o.total, p.payment, o.status, p.status, p.demand_id
		FROM orders o JOIN promises p ON p.id = o.promise_id JOIN demands d ON d.id = p.demand_id
		WHERE d.conversation_id = ? AND o.store_id = ? ORDER BY o.id DESC LIMIT ?`, convID, l.store, limit)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, r := range rows {
		ids = append(ids, r.demand)
	}
	items, err := itemsOf(ctx, l.db, l.store, ids)
	var out []ChatOrder
	for _, r := range slices.Backward(rows) {
		r.State, r.Items = invoiceState(r.State, r.hold), items[r.demand]
		out = append(out, r.ChatOrder)
	}
	return out, err
}

// OfferedPrices mengembalikan harga yang sudah kita tawarkan, berurutan.
func (l *Ledger) OfferedPrices(ctx context.Context, demandID int64) ([]domain.Rupiah, error) {
	return database.List(ctx, l.db, database.Scalar[domain.Rupiah], `SELECT terms ->> 'price' FROM offers
		WHERE demand_id = ? AND store_id = ? AND NOT coalesce(terms ->> 'confirm', 0) ORDER BY id`, demandID, l.store)
}
