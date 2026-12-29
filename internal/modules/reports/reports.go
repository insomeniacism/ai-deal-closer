// Package reports menyusun potret dashboard. Modul ini tidak punya tabel; isinya
// diambil dari facade modul pemilik data.
package reports

import (
	"context"
	"database/sql"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/channels"
	"ai-deal-closer/internal/modules/conversations"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/modules/followups"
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
	// Defaults mengisi formulir produk baru dan menentukan apakah COD diterima.
	Defaults catalog.Defaults `json:"defaults"`
	// Sales adalah total sejak awal, tidak dibatasi jumlah deal yang dimuat di atas.
	Sales     deals.SalesTotal `json:"sales"`
	FollowUps []followups.View `json:"follow_ups"` // usulan yang menunggu keputusan owner
}

type Reports struct {
	DB        *sql.DB
	Store     domain.StoreID
	Events    *httpapi.Hub
	Now       func() time.Time
	FollowUps followups.Store
}

// State membaca semuanya dalam satu transaksi, supaya angkanya saling cocok.
func (h Reports) State(ctx context.Context) (s Snapshot, err error) {
	err = database.Tx(ctx, h.DB, func(tx *sql.Tx) error {
		if s.SKUs, err = catalog.SKUViews(ctx, tx, h.Store); err != nil {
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
		if s.Sales, err = deals.SalesTotals(ctx, tx, h.Store); err != nil {
			return err
		}
		if s.FollowUps, err = h.FollowUps.List(ctx, tx); err != nil {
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
