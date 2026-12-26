package catalog

import (
	"context"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

// SKUView adalah SKU di dashboard. Available diisi modul reports, karena
// bergantung pada janji aktif milik modul deals.
type SKUView struct {
	ID               int64         `json:"id"`
	Code             string        `json:"code"`
	Name             string        `json:"name"`
	PhysicalStock    int           `json:"physical_stock"`
	SafetyStock      int           `json:"safety_stock"`
	COGS             domain.Rupiah `json:"cogs"`
	ListPrice        domain.Rupiah `json:"list_price"`
	MinPrice         domain.Rupiah `json:"min_price"`
	MinContribution  domain.Rupiah `json:"min_contribution"`
	ReservationTTLMS int64         `json:"reservation_ttl_ms"`
	CODNeedsApproval bool          `json:"cod_needs_approval"`
	Available        int           `json:"available"`
}

type ChannelView struct {
	Channel     string `json:"channel"`
	SKUID       int64  `json:"sku_id"`
	ExternalSKU string `json:"external_sku"`
	SyncedStock *int   `json:"synced_stock"` // null: belum pernah tersinkron
}

func SKUViews(ctx context.Context, q database.Querier, store domain.StoreID) ([]SKUView, error) {
	return database.List(ctx, q, func(v *SKUView) []any {
		return []any{&v.ID, &v.Code, &v.Name, &v.PhysicalStock, &v.SafetyStock, &v.COGS, &v.ListPrice, &v.MinPrice, &v.MinContribution, &v.ReservationTTLMS, &v.CODNeedsApproval}
	}, `SELECT s.id, s.code, s.name, s.physical_stock, s.safety_stock, s.cogs, m.list_price, m.min_price, m.min_contribution, m.reservation_ttl_ms, m.cod_needs_approval
		FROM skus s JOIN mandates m ON m.sku_id = s.id WHERE s.store_id = ? ORDER BY s.id`, store)
}

func ChannelViews(ctx context.Context, q database.Querier, store domain.StoreID) ([]ChannelView, error) {
	return database.List(ctx, q, func(v *ChannelView) []any { return []any{&v.Channel, &v.SKUID, &v.ExternalSKU, &v.SyncedStock} },
		`SELECT channel, sku_id, external_sku, synced_stock FROM channel_mappings WHERE store_id = ? ORDER BY channel`, store)
}
