// Package reports menyusun potret dashboard. Modul ini tidak punya tabel; isinya
// diambil dari facade modul pemilik data.
package reports

import (
	"context"
	"database/sql"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/channels"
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
	Accounts []channels.AccountView `json:"accounts"` // kanal sungguhan yang tersambung
	Restock  deals.Restock          `json:"restock"`
	Costs    []deals.Rate           `json:"costs"`
	// Defaults mengisi formulir produk baru.
	Defaults catalog.Defaults `json:"defaults"`
}

type Reports struct {
	DB     *sql.DB
	Store  domain.StoreID
	Rates  deals.Rates
	Events *httpapi.Hub
}

// State membaca semuanya dalam satu transaksi, supaya angkanya saling cocok.
func (h Reports) State(ctx context.Context) (s Snapshot, err error) {
	err = database.Tx(ctx, h.DB, func(tx *sql.Tx) error {
		if s.SKUs, err = catalog.SKUViews(ctx, tx, h.Store); err != nil {
			return err
		}
		if s.Costs, err = h.Rates.Load(ctx, tx); err != nil {
			return err
		}
		free, err := deals.LevelsIn(ctx, tx, h.Store)
		if err != nil {
			return err
		}
		for i := range s.SKUs {
			s.SKUs[i].Available = free[s.SKUs[i].ID]
		}
		if s.Restock, err = deals.RestockAll(ctx, tx, h.Store); err != nil {
			return err
		}
		if s.Defaults, err = catalog.LoadDefaults(ctx, tx, h.Store); err != nil {
			return err
		}
		if s.Accounts, err = channels.AccountViews(ctx, tx, h.Store); err != nil {
			return err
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
