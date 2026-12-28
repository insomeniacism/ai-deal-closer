package deals

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/platform/database"
)

// MakeOffer membuat tawaran balik untuk syarat saat ini. Bila tawaran untuk
// syarat yang sama masih terbuka, tawaran itu dikembalikan lagi.
func (l *Ledger) MakeOffer(ctx context.Context, demandID int64, transferFee domain.Rupiah) (o domain.Offer, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		o, err = openOffer(ctx, tx, l.store, demandID)
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		ds, err := loadDemands(ctx, tx, l.store, `d.id = ? AND d.status IN ('new', 'waitlisted', 'needs_approval')`, demandID)
		if err != nil {
			return err
		}
		if len(ds) == 0 {
			return domain.ErrInvalidState
		}
		s, err := product(ctx, tx, l.store, ds[0])
		if err != nil {
			return err
		}
		if domain.Evaluate(ds[0], s.COGS, s.Mandate).WithinMandate() {
			return fmt.Errorf("%w: syarat buyer sudah sesuai mandat", domain.ErrInvalidState)
		}
		var round int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM offers WHERE demand_id = ? AND store_id = ? AND terms ->> 'confirm' IS NULL`, demandID, l.store).Scan(&round); err != nil {
			return err
		}
		best, err := l.bestPrice(ctx, tx, ds[0])
		if err != nil {
			return err
		}
		o = domain.Counter(ds[0], s.COGS, s.Mandate, transferFee, round).NoMoreThan(best, ds[0], s.COGS, s.Mandate)
		if o.Overpriced(ds[0], s.Mandate) {
			return fmt.Errorf("%w: harga normal produk ini di bawah batas toko, gunakan request_approval", domain.ErrInvalidState)
		}
		b, err := json.Marshal(o)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO offers (store_id, demand_id, terms, created_at) VALUES (?,?,?,?)`,
			l.store, demandID, string(b), l.now().UnixMilli())
		return err
	})
	return o, err
}

// AskConfirm menahan syarat buyer yang sudah sesuai mandat sampai ia
// mengiyakannya, supaya salah ketik tidak langsung menjadi tagihan. Selama
// belum diiyakan, Allocate melewatinya.
func (l *Ledger) AskConfirm(ctx context.Context, demandID int64) error {
	return l.tx(ctx, func(tx *sql.Tx) error {
		if _, err := openOffer(ctx, tx, l.store, demandID); !errors.Is(err, domain.ErrNotFound) {
			return err // sudah ditanyakan, atau error database
		}
		ds, err := loadDemands(ctx, tx, l.store, `d.id = ? AND d.status IN ('new', 'waitlisted', 'needs_approval')`, demandID)
		if err != nil {
			return err
		}
		if len(ds) == 0 {
			return domain.ErrInvalidState
		}
		d := ds[0]
		s, err := product(ctx, tx, l.store, d)
		if err != nil {
			return err
		}
		b, err := json.Marshal(domain.Offer{Price: d.Price, Payment: d.Payment, Costs: d.Costs,
			Contribution: domain.Contribution(d.Price, s.COGS, d.Costs), Confirm: true})
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO offers (store_id, demand_id, terms, created_at) VALUES (?,?,?,?)`,
			l.store, demandID, string(b), l.now().UnixMilli())
		return err
	})
}

// AcceptOffer menerapkan tawaran terbuka. Syaratnya diambil dari database,
// bukan dari buyer atau model.
func (l *Ledger) AcceptOffer(ctx context.Context, demandID int64) (o domain.Offer, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		o, err = openOffer(ctx, tx, l.store, demandID)
		if errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("%w: tidak ada tawaran yang menunggu", domain.ErrInvalidState)
		}
		if err != nil {
			return err
		}
		var qty int
		if err := tx.QueryRowContext(ctx, `UPDATE offers SET status = 'accepted' WHERE demand_id = ? AND store_id = ? AND status = 'open'
			RETURNING (SELECT qty FROM demands WHERE id = demand_id)`, demandID, l.store).Scan(&qty); err != nil {
			return err
		}
		return l.changeTerms(ctx, tx, demandID, qty, o.Price, o.Payment, o.Costs)
	})
	return o, err
}

// OpenOffer mengembalikan tawaran yang menunggu jawaban buyer, atau domain.ErrNotFound.
func (l *Ledger) OpenOffer(ctx context.Context, demandID int64) (domain.Offer, error) {
	return openOffer(ctx, l.db, l.store, demandID)
}

// FinalOfferMade melaporkan apakah tawaran di batas mandat sudah pernah dikirim.
func (l *Ledger) FinalOfferMade(ctx context.Context, demandID int64) (made bool, err error) {
	err = l.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM offers WHERE demand_id = ? AND store_id = ? AND terms ->> 'final')`,
		demandID, l.store).Scan(&made)
	return made, err
}

func openOffer(ctx context.Context, q database.Querier, store domain.StoreID, demandID int64) (o domain.Offer, err error) {
	var b string
	err = q.QueryRowContext(ctx, `SELECT terms FROM offers WHERE demand_id = ? AND store_id = ? AND status = 'open'`, demandID, store).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return o, domain.ErrNotFound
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
		return c, fmt.Errorf("%w: ID pesanan kanal kosong", domain.ErrInvalidInput)
	}
	if err := validTerms(d.Qty, d.Price, d.Payment, d.Costs); err != nil {
		return c, err
	}
	if _, err := l.ExpireDue(ctx); err != nil {
		return c, err
	}
	err = l.tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT id, status FROM demands WHERE store_id = ? AND channel = ? AND external_order_id = ?`,
			l.store, d.Channel, externalID).Scan(&c.DemandID, &c.Status)
		if !errors.Is(err, sql.ErrNoRows) {
			return err // webhook ganda, atau error database
		}
		held, err := Held(ctx, tx, l.store, d.SKUID)
		if err != nil {
			return err
		}
		taken, err := catalog.TakeStock(ctx, tx, l.store, d.SKUID, d.Qty, held)
		if err != nil {
			return err
		}
		c.Status = "conflict"
		if taken {
			c.Status = "fulfilled"
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO demands
			(store_id, sku_id, channel, buyer, qty, price, payment, status, external_order_id, created_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
			l.store, d.SKUID, d.Channel, d.Buyer, d.Qty, d.Price, d.Payment, c.Status, externalID, l.now().UnixMilli())
		if err != nil {
			return err
		}
		if c.DemandID, err = res.LastInsertId(); err != nil {
			return err
		}
		return l.saveCosts(ctx, tx, c.DemandID, d.Costs)
	})
	return c, err
}

// LeaveProducts menutup permintaan yang belum sepakat atas produk selain keep,
// karena buyer di chat ini memilih produk lain. Deal yang stoknya sudah ditahan
// tetap berjalan sampai dibayar atau lewat waktu, dan paket yang memuat keep
// tetap dibahas. keep 0 menutup semuanya.
func (l *Ledger) LeaveProducts(ctx context.Context, convID, keep int64) error {
	return l.tx(ctx, func(tx *sql.Tx) error {
		ds, err := loadDemands(ctx, tx, l.store, `d.conversation_id = ? AND NOT `+containing+` AND d.status IN ('new', 'waitlisted', 'needs_approval')`, convID, keep, keep)
		if err != nil {
			return err
		}
		for _, d := range ds {
			if err := l.leave(ctx, tx, d.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

// leave menutup satu permintaan yang belum sepakat.
func (l *Ledger) leave(ctx context.Context, tx *sql.Tx, demandID int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE approvals SET status = 'superseded', note = 'Buyer batal atau memilih produk lain', decided_at = ?
		WHERE demand_id = ? AND store_id = ? AND status = 'pending'`, l.now().UnixMilli(), demandID, l.store); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE offers SET status = 'superseded' WHERE demand_id = ? AND store_id = ? AND status = 'open'`, demandID, l.store); err != nil {
		return err
	}
	return l.setStatus(ctx, tx, demandID, "released")
}
