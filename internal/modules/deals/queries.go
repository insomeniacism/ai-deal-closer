package deals

import (
	"context"
	"database/sql"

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
}

func (l *Ledger) Approval(ctx context.Context, id int64) (a Approval, err error) {
	err = database.One(ctx, l.db, []any{&a.ID, &a.DemandID, &a.ConversationID, &a.Reason, &a.Status},
		`SELECT a.id, a.demand_id, coalesce(d.conversation_id, 0), a.reason, a.status
		FROM approvals a JOIN demands d ON d.id = a.demand_id WHERE a.id = ?`, id)
	return a, err
}

// PendingApprovals mengembalikan ID approval yang menunggu owner.
func (l *Ledger) PendingApprovals(ctx context.Context) ([]int64, error) {
	return database.List(ctx, l.db, database.Scalar[int64], `SELECT id FROM approvals WHERE status = 'pending' ORDER BY id`)
}

// ChatDemand adalah permintaan terbaru satu percakapan, atau domain.ErrNotFound.
func (l *Ledger) ChatDemand(ctx context.Context, convID int64) (domain.Demand, error) {
	ds, err := loadDemands(ctx, l.db, `d.conversation_id = ? ORDER BY d.id DESC LIMIT 1`, convID)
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
	ds, err := loadDemands(ctx, l.db, `d.id = (SELECT demand_id FROM promises WHERE id = ?)`, promiseID)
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
	err = database.One(ctx, l.db, []any{&id}, `SELECT id FROM promises WHERE demand_id = ? AND status = 'active'`, demandID)
	return id, err
}

// DemandOrders mengembalikan ID semua order yang pernah dibuat untuk permintaan.
func (l *Ledger) DemandOrders(ctx context.Context, demandID int64) ([]int64, error) {
	return database.List(ctx, l.db, database.Scalar[int64],
		`SELECT o.id FROM orders o JOIN promises p ON p.id = o.promise_id WHERE p.demand_id = ?`, demandID)
}

// OrderToken mengembalikan token bayar sebuah order.
func (l *Ledger) OrderToken(ctx context.Context, orderID int64) (token string, err error) {
	err = database.One(ctx, l.db, []any{&token}, `SELECT payment_token FROM orders WHERE id = ?`, orderID)
	return token, err
}

// OfferAccepted melaporkan apakah buyer pernah menyetujui tawaran di harga ini.
func (l *Ledger) OfferAccepted(ctx context.Context, demandID int64, price domain.Rupiah) (ok bool, err error) {
	err = l.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM offers WHERE demand_id = ? AND status = 'accepted'
		AND terms ->> 'price' = ?)`, demandID, price).Scan(&ok)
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
		if p.SKU, err = catalog.Load(ctx, tx, skuID); err != nil {
			return err
		}
		if p.Held, err = Held(ctx, tx, skuID); err != nil {
			return err
		}
		p.Available = max(0, p.SKU.Physical-p.SKU.Safety-p.Held)
		p.Open, err = loadDemands(ctx, tx, `d.sku_id = ? AND d.status IN ('new', 'waitlisted', 'needs_approval')`, skuID)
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
	return RestockFor(ctx, l.db, skuID)
}

func RestockFor(ctx context.Context, q database.Querier, skuID int64) (r Restock, err error) {
	s, err := catalog.Load(ctx, q, skuID)
	if err != nil {
		return r, err
	}
	ds, err := loadDemands(ctx, q, `d.sku_id = ? AND d.status = 'waitlisted'`, skuID)
	for _, d := range ds {
		r.Qty += d.Qty
		r.Buyers++
		r.Contribution += domain.Contribution(d.Price, s.COGS, d.Costs) * domain.Rupiah(d.Qty)
	}
	return r, err
}

// Clear mengosongkan tabel modul ini untuk mengulang demo.
func Clear(ctx context.Context, q database.Querier) error {
	_, err := q.ExecContext(ctx, `DELETE FROM orders; DELETE FROM offers; DELETE FROM approvals; DELETE FROM promises;
		DELETE FROM allocations; DELETE FROM cost_components; DELETE FROM demands`)
	return err
}
