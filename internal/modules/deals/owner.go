package deals

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

// Tindakan di berkas ini hanya untuk owner. Agen tidak punya jalan ke sini
// (lihat agent/ports.go).

// CounterApproval menjawab approval dengan syarat lain. Syarat itu menjadi
// tawaran terbuka untuk buyer, dan owner sudah mengizinkannya walau di luar mandat.
func (l *Ledger) CounterApproval(ctx context.Context, approvalID int64, price domain.Rupiah, pay domain.PaymentMethod, c domain.Costs, note string) (o domain.Offer, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		ds, err := loadDemands(ctx, tx, l.store,
			`d.id = (SELECT demand_id FROM approvals WHERE id = ? AND store_id = ? AND status = 'pending')`, approvalID, l.store)
		if err != nil {
			return err
		}
		if len(ds) == 0 {
			return domain.ErrInvalidState
		}
		d := ds[0]
		if err := validTerms(d.Qty, price, pay, c); err != nil {
			return err
		}
		if pay == d.Payment && price <= d.Price {
			return fmt.Errorf("%w: harga pengganti harus di atas permintaan buyer %s", domain.ErrInvalidInput, d.Price)
		}
		s, err := product(ctx, tx, l.store, d)
		if err != nil {
			return err
		}
		o = domain.Offer{Price: price, Payment: pay, Costs: c, Contribution: domain.Contribution(price, s.COGS, c), Final: true}
		terms, err := json.Marshal(o)
		if err != nil {
			return err
		}
		now := l.now().UnixMilli()
		if _, err := tx.ExecContext(ctx, `UPDATE approvals SET status = 'approved', counter = ?, note = ?, decided_at = ? WHERE id = ? AND store_id = ?`,
			string(terms), note, now, approvalID, l.store); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE offers SET status = 'superseded' WHERE demand_id = ? AND store_id = ? AND status = 'open'`, d.ID, l.store); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO offers (store_id, demand_id, terms, created_at) VALUES (?,?,?,?)`, l.store, d.ID, string(terms), now); err != nil {
			return err
		}
		// Permintaan di luar chat menunggu buyer menerima tawaran. Status 'new'
		// akan membuat planner meminta approval yang sama sekali lagi.
		status := "new"
		if d.ConversationID == 0 {
			status = "needs_approval"
		}
		return l.setStatus(ctx, tx, d.ID, status)
	})
	return o, err
}

// takenOver menandai approval yang ditutup karena owner mengambil alih chatnya.
const takenOver = "Chat diambil alih owner"

// PauseApprovals menutup approval yang menunggu di satu chat, karena owner
// memilih menanganinya sendiri.
func (l *Ledger) PauseApprovals(ctx context.Context, convID int64) error {
	return l.tx(ctx, func(tx *sql.Tx) error {
		ds, err := loadDemands(ctx, tx, l.store, `d.conversation_id = ? AND d.status = 'needs_approval'`, convID)
		if err != nil {
			return err
		}
		for _, d := range ds {
			if _, err := tx.ExecContext(ctx, `UPDATE approvals SET status = 'superseded', note = ?, decided_at = ?
				WHERE demand_id = ? AND store_id = ? AND status = 'pending'`, takenOver, l.now().UnixMilli(), d.ID, l.store); err != nil {
				return err
			}
			if err := l.setStatus(ctx, tx, d.ID, "new"); err != nil {
				return err
			}
		}
		return nil
	})
}

// CloseByOwner mencatat syarat yang disepakati owner di chat dan langsung
// mereservasi stoknya. Bila di luar mandat, keputusan owner dicatat sebagai
// approval. Batas stok tetap berlaku.
func (l *Ledger) CloseByOwner(ctx context.Context, d domain.Demand) (p Promise, err error) {
	if err := validTerms(d.Qty, d.Price, d.Payment, d.Costs); err != nil {
		return p, err
	}
	if _, err := l.ExpireDue(ctx); err != nil {
		return p, err
	}
	err = l.tx(ctx, func(tx *sql.Tx) error {
		last, err := loadDemands(ctx, tx, l.store, `d.conversation_id = ? AND `+containing+` ORDER BY d.id DESC LIMIT 1`, d.ConversationID, d.SKUID, d.SKUID)
		if err != nil {
			return err
		}
		switch {
		case len(last) > 0 && last[0].Status == "reserved":
			return fmt.Errorf("%w: deal produk ini masih menunggu pembayaran", domain.ErrInvalidState)
		case len(last) > 0 && (last[0].Status == "new" || last[0].Status == "waitlisted" || last[0].Status == "needs_approval"):
			if !slices.Equal(d.Items, last[0].Items) { // owner mengunci isi yang berbeda dari yang dibahas agen
				if err := l.leave(ctx, tx, last[0].ID); err != nil {
					return err
				}
				d.ID, err = l.addDemand(ctx, tx, d)
				break
			}
			d.ID = last[0].ID
			err = l.changeTerms(ctx, tx, d.ID, d.Qty, d.Price, d.Payment, d.Costs)
		default:
			d.ID, err = l.addDemand(ctx, tx, d)
		}
		if err != nil {
			return err
		}
		s, err := product(ctx, tx, l.store, d)
		if err != nil {
			return err
		}
		if e := domain.Evaluate(d, s.COGS, s.Mandate); !e.WithinMandate() {
			now := l.now().UnixMilli()
			if _, err := tx.ExecContext(ctx, `INSERT INTO approvals
				(store_id, demand_id, qty, price, payment, contribution, reason, status, created_at, decided_at) VALUES (?,?,?,?,?,?,?,'approved',?,?)`,
				l.store, d.ID, d.Qty, d.Price, d.Payment, e.Contribution, "Disepakati owner di chat", now, now); err != nil {
				return err
			}
		}
		p, err = l.reserve(ctx, tx, s, d)
		if errors.Is(err, domain.ErrInsufficientStock) {
			return fmt.Errorf("%w: stok bebas kurang dari %d unit", err, d.Qty)
		}
		return err
	})
	return p, err
}

// ReopenApprovals membuka lagi approval yang ditutup PauseApprovals, selama
// syarat yang diminta buyer masih sama dan belum ada kesepakatan.
func (l *Ledger) ReopenApprovals(ctx context.Context, convID int64) error {
	return l.tx(ctx, func(tx *sql.Tx) error {
		ids, err := database.List(ctx, tx, database.Scalar[int64], `UPDATE approvals SET status = 'pending', note = '', decided_at = NULL
			WHERE status = 'superseded' AND note = ? AND id IN (
				SELECT (SELECT max(id) FROM approvals WHERE demand_id = d.id) FROM demands d
				WHERE d.store_id = ? AND d.conversation_id = ? AND d.status = 'new')
			AND EXISTS (SELECT 1 FROM demands d WHERE d.id = demand_id
				AND d.qty = approvals.qty AND d.price = approvals.price AND d.payment = approvals.payment)
			RETURNING demand_id`, takenOver, l.store, convID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := l.setStatus(ctx, tx, id, "needs_approval"); err != nil {
				return err
			}
		}
		return nil
	})
}
