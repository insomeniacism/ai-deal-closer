package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"ai-deal-closer/internal/domain"
)

// MakeOffer membuat tawaran balik untuk syarat saat ini. Bila tawaran untuk
// syarat yang sama masih terbuka, tawaran itu dikembalikan lagi.
func (l *Ledger) MakeOffer(ctx context.Context, demandID int64, transferFee domain.Rupiah) (o domain.Offer, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		o, err = openOffer(ctx, tx, demandID)
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		ds, err := loadDemands(ctx, tx, `d.id = ? AND d.status IN ('new', 'waitlisted', 'needs_approval')`, demandID)
		if err != nil {
			return err
		}
		if len(ds) == 0 {
			return ErrInvalidState
		}
		s, err := loadSKU(ctx, tx, ds[0].SKUID)
		if err != nil {
			return err
		}
		if domain.Evaluate(ds[0], s.cogs, s.mandate).WithinMandate() {
			return fmt.Errorf("%w: syarat buyer sudah sesuai mandat", ErrInvalidState)
		}
		var round int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM offers WHERE demand_id = ?`, demandID).Scan(&round); err != nil {
			return err
		}
		o = domain.Counter(ds[0], s.cogs, s.mandate, transferFee, round)
		b, err := json.Marshal(o)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO offers (demand_id, terms, created_at) VALUES (?,?,?)`,
			demandID, string(b), l.now().UnixMilli())
		return err
	})
	return o, err
}

// AcceptOffer menerapkan tawaran terbuka. Syaratnya diambil dari database,
// bukan dari buyer atau model.
func (l *Ledger) AcceptOffer(ctx context.Context, demandID int64) (o domain.Offer, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		o, err = openOffer(ctx, tx, demandID)
		if errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%w: tidak ada tawaran yang menunggu", ErrInvalidState)
		}
		if err != nil {
			return err
		}
		var qty int
		if err := tx.QueryRowContext(ctx, `UPDATE offers SET status = 'accepted' WHERE demand_id = ? AND status = 'open'
			RETURNING (SELECT qty FROM demands WHERE id = demand_id)`, demandID).Scan(&qty); err != nil {
			return err
		}
		return l.changeTerms(ctx, tx, demandID, qty, o.Price, o.Payment, o.Costs)
	})
	return o, err
}

// OpenOffer mengembalikan tawaran yang menunggu jawaban buyer, atau ErrNotFound.
func (l *Ledger) OpenOffer(ctx context.Context, demandID int64) (domain.Offer, error) {
	return openOffer(ctx, l.db, demandID)
}

// FinalOfferMade melaporkan apakah tawaran di batas mandat sudah pernah dikirim.
func (l *Ledger) FinalOfferMade(ctx context.Context, demandID int64) (made bool, err error) {
	err = l.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM offers WHERE demand_id = ? AND terms ->> 'final')`,
		demandID).Scan(&made)
	return made, err
}

func openOffer(ctx context.Context, q queryer, demandID int64) (o domain.Offer, err error) {
	var b string
	err = q.QueryRowContext(ctx, `SELECT terms FROM offers WHERE demand_id = ? AND status = 'open'`, demandID).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return o, ErrNotFound
	}
	if err != nil {
		return o, err
	}
	return o, json.Unmarshal([]byte(b), &o)
}

type Commitment struct {
	DemandID int64  `json:"demand_id"`
	Status   string `json:"status"` // fulfilled, atau conflict bila stok tidak ada
}

// CommitOrder mencatat pesanan yang sudah final di marketplace. Pesanan ini
// tidak diperingkat, tidak kedaluwarsa, dan tidak bisa dikalahkan buyer lain:
// stok fisik langsung berkurang. Janji aktif ke buyer lain juga tetap utuh,
// jadi bila stoknya tidak cukup, pesanan ditandai conflict untuk admin.
func (l *Ledger) CommitOrder(ctx context.Context, d domain.Demand, externalID string) (c Commitment, err error) {
	if externalID == "" {
		return c, fmt.Errorf("%w: ID pesanan kanal kosong", ErrInvalidInput)
	}
	if err := validTerms(d.Qty, d.Price, d.Payment, d.Costs); err != nil {
		return c, err
	}
	if _, err := l.ExpireDue(ctx); err != nil {
		return c, err
	}
	err = l.tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT id, status FROM demands WHERE channel = ? AND external_order_id = ?`,
			d.Channel, externalID).Scan(&c.DemandID, &c.Status)
		if !errors.Is(err, sql.ErrNoRows) {
			return err // webhook ganda, atau error database
		}
		res, err := tx.ExecContext(ctx, `UPDATE skus SET physical_stock = physical_stock - ?1 WHERE id = ?2 AND ?1 <= physical_stock
			- (SELECT coalesce(sum(qty), 0) FROM promises WHERE sku_id = ?2 AND status = 'active')`, d.Qty, d.SKUID)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		c.Status = "conflict"
		if n == 1 {
			c.Status = "fulfilled"
		}
		res, err = tx.ExecContext(ctx, `INSERT INTO demands
			(sku_id, channel, buyer, qty, price, payment, status, external_order_id, created_at) VALUES (?,?,?,?,?,?,?,?,?)`,
			d.SKUID, d.Channel, d.Buyer, d.Qty, d.Price, d.Payment, c.Status, externalID, l.now().UnixMilli())
		if err != nil {
			return err
		}
		if c.DemandID, err = res.LastInsertId(); err != nil {
			return err
		}
		return saveCosts(ctx, tx, c.DemandID, d.Costs)
	})
	return c, err
}
