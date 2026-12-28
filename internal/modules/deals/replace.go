package deals

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

// Buyer boleh menawar lagi setelah tautan bayarnya terkirim, selama belum
// dibayar. Syarat barunya dicatat sebagai permintaan baru, dan pesanan lama
// tetap berlaku sampai yang baru mendapat stok.

// latestDemand mengurutkan permintaan satu produk di satu chat: yang masih
// berjalan dulu, lalu yang terbaru. Pembahasan yang ditinggalkan sebelum
// menjadi pesanan tidak menutupi pesanan yang sudah ada.
const latestDemand = ` ORDER BY d.status IN ('new', 'waitlisted', 'needs_approval', 'reserved') DESC,
	d.status <> 'released' OR EXISTS (SELECT 1 FROM promises p WHERE p.store_id = d.store_id AND p.demand_id = d.id) DESC, d.id DESC LIMIT 1`

// HeldOrder adalah pesanan belum dibayar di chat yang sama, yang akan diganti
// bila permintaan d disepakati, atau domain.ErrNotFound. Pesanan COD tidak
// termasuk, karena barangnya mungkin sudah dikirim.
func (l *Ledger) HeldOrder(ctx context.Context, d domain.Demand) (domain.Demand, error) {
	return heldOrder(ctx, l.db, l.store, d)
}

func heldOrder(ctx context.Context, q database.Querier, store domain.StoreID, d domain.Demand) (domain.Demand, error) {
	if d.ConversationID == 0 {
		return domain.Demand{}, domain.ErrNotFound
	}
	ds, err := loadDemands(ctx, q, store, `d.conversation_id = ? AND d.id <> ? AND d.status = 'reserved' AND d.payment = 'transfer' ORDER BY d.id DESC`, d.ConversationID, d.ID)
	if err != nil {
		return domain.Demand{}, err
	}
	for _, old := range ds {
		if !slices.ContainsFunc(old.Lines(), func(i domain.Item) bool { return !d.Has(i.SKUID) }) {
			return old, nil
		}
	}
	return domain.Demand{}, domain.ErrNotFound
}

// Replace memindahkan stok dari pesanan lama ke syarat yang baru disepakati,
// dalam satu transaksi. Bila syarat barunya ditolak atau stoknya kurang, tidak
// ada yang berubah dan tautan lama tetap bisa dibayar.
func (l *Ledger) Replace(ctx context.Context, demandID int64) (p Promise, err error) {
	if _, err := l.ExpireDue(ctx); err != nil {
		return p, err
	}
	err = l.tx(ctx, func(tx *sql.Tx) error {
		ds, err := loadDemands(ctx, tx, l.store, `d.id = ? AND d.status IN ('new', 'waitlisted', 'needs_approval')`, demandID)
		if err != nil {
			return err
		}
		if len(ds) == 0 {
			return domain.ErrInvalidState
		}
		if o, err := openOffer(ctx, tx, l.store, demandID); err == nil && o.Confirm {
			return domain.ErrInvalidState // buyer belum mengiyakan harganya
		}
		p, err = l.replace(ctx, tx, ds[0])
		return err
	})
	return p, err
}

// replace mereservasi d setelah melepas pesanan yang digantikannya, bila ada.
func (l *Ledger) replace(ctx context.Context, tx *sql.Tx, d domain.Demand) (p Promise, err error) {
	var freed []int64
	old, err := heldOrder(ctx, tx, l.store, d)
	if err == nil {
		freed, err = l.closePromises(ctx, tx, "released", `demand_id = ?`, old.ID)
	} else if errors.Is(err, domain.ErrNotFound) {
		err = nil
	}
	if err != nil {
		return p, err
	}
	s, err := product(ctx, tx, l.store, d)
	if err != nil {
		return p, err
	}
	if p, err = l.reserve(ctx, tx, s, d); err != nil {
		return p, err
	}
	_, err = l.promoteAll(ctx, tx, freed)
	return p, err
}

// leaveReplacements menutup tawaran pengganti yang belum sepakat, karena
// pesanan lamanya sudah dibayar.
func (l *Ledger) leaveReplacements(ctx context.Context, tx *sql.Tx, paidID int64) error {
	ds, err := loadDemands(ctx, tx, l.store, `d.id > ? AND d.status IN ('new', 'waitlisted', 'needs_approval')
		AND d.conversation_id = (SELECT conversation_id FROM demands WHERE id = ? AND store_id = d.store_id)`, paidID, paidID)
	if err != nil || len(ds) == 0 {
		return err
	}
	paid, err := loadDemands(ctx, tx, l.store, `d.id = ?`, paidID)
	if err != nil {
		return err
	}
	for _, d := range ds {
		if !slices.ContainsFunc(paid[0].Lines(), func(i domain.Item) bool { return !d.Has(i.SKUID) }) {
			if err := l.leave(ctx, tx, d.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// bestPrice adalah harga terendah yang pernah kita tawarkan atau sepakati di
// chat ini untuk isi dan jumlah yang sama, atau 0. Tawaran berikutnya tidak
// boleh lebih mahal dari itu.
func (l *Ledger) bestPrice(ctx context.Context, tx *sql.Tx, d domain.Demand) (best domain.Rupiah, err error) {
	if d.ConversationID == 0 {
		return 0, nil
	}
	ds, err := loadDemands(ctx, tx, l.store, `d.conversation_id = ? AND d.sku_id = ? AND d.qty = ?`, d.ConversationID, d.SKUID, d.Qty)
	if err != nil {
		return 0, err
	}
	for _, old := range ds {
		if !slices.Equal(old.Items, d.Items) {
			continue
		}
		prices, err := database.List(ctx, tx, database.Scalar[domain.Rupiah], `SELECT terms ->> 'price' FROM offers
			WHERE demand_id = ?1 AND store_id = ?2 AND terms ->> 'confirm' IS NULL AND terms ->> 'payment' = 'transfer'
			UNION SELECT price FROM promises WHERE demand_id = ?1 AND store_id = ?2 AND payment = 'transfer'`, old.ID, l.store)
		if err != nil {
			return 0, err
		}
		for _, p := range prices {
			if best == 0 || p < best {
				best = p
			}
		}
	}
	return best, nil
}

// withoutHeld membuang permintaan yang sedang menawar ulang pesanan yang sudah
// ditahan, supaya satu buyer tidak menahan stok dua kali.
func withoutHeld(ctx context.Context, tx *sql.Tx, store domain.StoreID, ds []domain.Demand) (out []domain.Demand, err error) {
	for _, d := range ds {
		if _, err := heldOrder(ctx, tx, store, d); errors.Is(err, domain.ErrNotFound) {
			out = append(out, d)
		} else if err != nil {
			return nil, err
		}
	}
	return out, nil
}
