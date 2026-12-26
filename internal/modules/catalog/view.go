package catalog

import (
	"context"
	"encoding/json"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

// SKUView adalah SKU di dashboard. Available diisi modul reports, karena
// bergantung pada janji aktif milik modul deals.
type SKUView struct {
	ID               int64         `json:"id"`
	Code             string        `json:"code"`
	Name             string        `json:"name"`
	Kind             Kind          `json:"kind"`
	Category         string        `json:"category"`
	Description      string        `json:"description"`
	Attributes       []Attribute   `json:"attributes"`
	Archived         bool          `json:"archived"`
	PhotoVersion     int64         `json:"photo_version"` // 0: belum ada foto
	PhysicalStock    int           `json:"physical_stock"`
	SafetyStock      int           `json:"safety_stock"`
	COGS             domain.Rupiah `json:"cogs"`
	BookingFee       domain.Rupiah `json:"booking_fee"`
	ListPrice        domain.Rupiah `json:"list_price"`
	MinPrice         domain.Rupiah `json:"min_price"`
	MinContribution  domain.Rupiah `json:"min_contribution"`
	ReservationTTLMS int64         `json:"reservation_ttl_ms"`
	CODNeedsApproval bool          `json:"cod_needs_approval"`
	Available        int           `json:"available"` // jasa: Unlimited
}

type ChannelView struct {
	Channel     string `json:"channel"`
	SKUID       int64  `json:"sku_id"`
	ExternalSKU string `json:"external_sku"`
	SyncedStock *int   `json:"synced_stock"` // null: belum pernah tersinkron
}

func SKUViews(ctx context.Context, q database.Querier, store domain.StoreID) ([]SKUView, error) {
	type row struct {
		SKUView
		attrs string
	}
	rows, err := database.List(ctx, q, func(v *row) []any {
		return []any{&v.ID, &v.Code, &v.Name, &v.Kind, &v.Category, &v.Description, &v.attrs, &v.Archived, &v.PhotoVersion, &v.PhysicalStock, &v.SafetyStock, &v.COGS, &v.BookingFee, &v.ListPrice, &v.MinPrice, &v.MinContribution, &v.ReservationTTLMS, &v.CODNeedsApproval}
	}, `SELECT s.id, s.code, s.name, s.kind, s.category, s.description, s.attributes, s.archived, coalesce(p.updated_at, 0), s.physical_stock, s.safety_stock, s.cogs, s.booking_fee, m.list_price, m.min_price, m.min_contribution, m.reservation_ttl_ms, m.cod_needs_approval
		FROM skus s JOIN mandates m ON m.sku_id = s.id LEFT JOIN product_photos p ON p.sku_id = s.id WHERE s.store_id = ? ORDER BY s.id`, store)
	out := make([]SKUView, len(rows))
	for i, r := range rows {
		if err := json.Unmarshal([]byte(r.attrs), &r.Attributes); err != nil {
			return nil, err
		}
		out[i] = r.SKUView
	}
	return out, err
}

func ChannelViews(ctx context.Context, q database.Querier, store domain.StoreID) ([]ChannelView, error) {
	return database.List(ctx, q, func(v *ChannelView) []any { return []any{&v.Channel, &v.SKUID, &v.ExternalSKU, &v.SyncedStock} },
		`SELECT channel, sku_id, external_sku, synced_stock FROM channel_mappings WHERE store_id = ? ORDER BY channel`, store)
}
