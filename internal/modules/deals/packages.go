package deals

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/platform/database"
)

// Paket adalah permintaan berisi beberapa produk. Modal, harga normal, dan
// batas owner dijumlahkan, jadi negosiasi, approval, dan invoice memakai aturan
// yang sama dengan satu produk. Hanya stoknya yang diurai per produk.

// containing memilih permintaan atas sebuah produk, sendiri maupun di dalam paket.
const containing = `(d.sku_id = ? OR EXISTS (SELECT 1 FROM demand_items i WHERE i.store_id = d.store_id AND i.demand_id = d.id AND i.sku_id = ?))`

const notPackage = ` AND NOT EXISTS (SELECT 1 FROM demand_items i WHERE i.store_id = d.store_id AND i.demand_id = d.id)`

// product memuat produk sebuah permintaan. Untuk paket, hasilnya gabungan
// semua isinya.
func product(ctx context.Context, q database.Querier, store domain.StoreID, d domain.Demand) (catalog.SKU, error) {
	if len(d.Items) == 0 {
		return catalog.Load(ctx, q, store, d.SKUID)
	}
	out := catalog.SKU{ID: d.SKUID, Kind: catalog.Goods}
	var names []string
	for i, it := range d.Items {
		s, err := catalog.Load(ctx, q, store, it.SKUID)
		if err != nil {
			return out, err
		}
		n, m := domain.Rupiah(it.Qty), &out.Mandate
		names = append(names, s.Name)
		out.COGS += s.COGS * n
		m.ListPrice += s.Mandate.ListPrice * n
		m.MinPrice += s.Mandate.MinPrice * n
		m.MinContribution += s.Mandate.MinContribution * n
		m.CODNeedsApproval = m.CODNeedsApproval || s.Mandate.CODNeedsApproval
		if i == 0 || s.Mandate.ReservationTTL < m.ReservationTTL {
			m.ReservationTTL = s.Mandate.ReservationTTL
		}
	}
	out.Name = strings.Join(names, " + ")
	return out, nil
}

// fits melaporkan apakah stok bebas cukup untuk semua isi permintaan.
func fits(ctx context.Context, q database.Querier, store domain.StoreID, d domain.Demand) (bool, error) {
	for _, it := range d.Lines() {
		free, err := AvailableIn(ctx, q, store, it.SKUID)
		if err != nil || it.Qty > free {
			return false, err
		}
	}
	return true, nil
}

// attachItems mengisi isi paket untuk permintaan yang sudah dimuat.
func attachItems(ctx context.Context, q database.Querier, store domain.StoreID, ds []domain.Demand) error {
	var ids []int64
	at := map[int64]int{}
	for i, d := range ds {
		ids, at[d.ID] = append(ids, d.ID), i
	}
	items, err := itemsOf(ctx, q, store, ids)
	for id, its := range items {
		ds[at[id]].Items = its
	}
	return err
}

func itemsOf(ctx context.Context, q database.Querier, store domain.StoreID, demandIDs []int64) (map[int64][]domain.Item, error) {
	out := map[int64][]domain.Item{}
	if len(demandIDs) == 0 {
		return out, nil
	}
	b, err := json.Marshal(demandIDs)
	if err != nil {
		return nil, err
	}
	type row struct {
		demand int64
		domain.Item
	}
	rows, err := database.List(ctx, q, func(r *row) []any { return []any{&r.demand, &r.SKUID, &r.Qty, &r.ListPrice} },
		`SELECT demand_id, sku_id, qty, list_price FROM demand_items WHERE store_id = ? AND demand_id IN (SELECT value FROM json_each(?)) ORDER BY rowid`, store, string(b))
	for _, r := range rows {
		out[r.demand] = append(out[r.demand], r.Item)
	}
	return out, err
}

func (l *Ledger) saveItems(ctx context.Context, tx *sql.Tx, demandID int64, items []domain.Item) error {
	for _, it := range items {
		if _, err := tx.ExecContext(ctx, `INSERT INTO demand_items (store_id, demand_id, sku_id, qty, list_price) VALUES (?,?,?,?,?)`,
			l.store, demandID, it.SKUID, it.Qty, it.ListPrice); err != nil {
			return err
		}
	}
	return nil
}

// AllocatePackage memutuskan satu paket. Sisa bersih paket tidak sebanding
// dengan satu unit, jadi paket tidak ikut diperingkat: ia mendapat stok yang
// masih bebas, atau masuk daftar tunggu.
func (l *Ledger) AllocatePackage(ctx context.Context, demandID int64) (dec Decision, err error) {
	if _, err := l.ExpireDue(ctx); err != nil {
		return dec, err
	}
	err = l.tx(ctx, func(tx *sql.Tx) error {
		ds, err := loadDemands(ctx, tx, l.store, `d.id = ? AND d.status IN ('new', 'waitlisted', 'needs_approval')`, demandID)
		if err != nil {
			return err
		}
		if len(ds) == 0 || len(ds[0].Items) == 0 {
			return domain.ErrInvalidState
		}
		if o, err := openOffer(ctx, tx, l.store, demandID); err == nil && o.Confirm {
			return domain.ErrInvalidState // buyer belum mengiyakan harganya
		}
		s, err := product(ctx, tx, l.store, ds[0])
		if err != nil {
			return err
		}
		if dec, err = l.decide(ctx, tx, s, ds[0]); err != nil {
			return err
		}
		dec.Rank = 1
		return l.saveDecision(ctx, tx, dec)
	})
	return dec, err
}

// QuoteDemand menghitung biaya permintaan bila disepakati di harga price. Untuk
// paket, price adalah harga semuanya dan dibagi menurut harga normalnya.
func (s Rates) QuoteDemand(ctx context.Context, d domain.Demand, pay domain.PaymentMethod, price domain.Rupiah) (c domain.Costs, err error) {
	if len(d.Items) == 0 {
		return s.Quote(ctx, d.Channel, pay, d.SKUID, price)
	}
	list := max(1, d.ListTotal())
	for _, it := range d.Items {
		one, err := s.Quote(ctx, d.Channel, pay, it.SKUID, it.ListPrice*price/list)
		if err != nil {
			return c, err
		}
		c = c.Plus(one, it.Qty)
	}
	return c, nil
}
