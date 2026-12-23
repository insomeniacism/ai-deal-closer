// Package reports menyusun potret dashboard. Modul ini tidak punya tabel; isinya
// diambil dari facade modul pemilik data.
package reports

import (
	"context"
	"database/sql"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/conversations"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/platform/database"
	"ai-deal-closer/internal/platform/httpapi"
)

type Snapshot struct {
	SKUs     []catalog.SKUView     `json:"skus"`
	Channels []catalog.ChannelView `json:"channels"`
	deals.Views
	conversations.Activity
	Restock    deals.Restock `json:"restock"`
	Comparison *Comparison   `json:"comparison"` // null di luar mode simulasi
}

type Totals struct {
	Revenue      domain.Rupiah `json:"revenue"`
	Contribution domain.Rupiah `json:"contribution"`
}

// Comparison membandingkan strategi harga tertinggi dengan mesin alokasi pada
// skenario demo.
type Comparison struct {
	Naive  Totals `json:"naive"`
	Engine Totals `json:"engine"`
}

type Reports struct {
	DB         *sql.DB
	Store      domain.StoreID
	Comparison *Comparison
	Events     *httpapi.Hub
}

// State membaca semuanya dalam satu transaksi, supaya angkanya saling cocok.
func (h Reports) State(ctx context.Context) (s Snapshot, err error) {
	s.Comparison = h.Comparison
	err = database.Tx(ctx, h.DB, func(tx *sql.Tx) error {
		if s.SKUs, err = catalog.SKUViews(ctx, tx, h.Store); err != nil {
			return err
		}
		for i := range s.SKUs {
			k := &s.SKUs[i]
			if k.Available, err = deals.AvailableIn(ctx, tx, h.Store, k.ID); err != nil {
				return err
			}
		}
		if len(s.SKUs) > 0 { // MVP hanya menangani satu SKU
			if s.Restock, err = deals.RestockFor(ctx, tx, h.Store, s.SKUs[0].ID); err != nil {
				return err
			}
		}
		if s.Channels, err = catalog.ChannelViews(ctx, tx, h.Store); err != nil {
			return err
		}
		if s.Views, err = deals.LoadViews(ctx, tx, h.Store); err != nil {
			return err
		}
		s.Activity, err = conversations.LoadActivity(ctx, tx, h.Store)
		return err
	})
	return s, err
}
