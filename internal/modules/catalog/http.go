package catalog

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/httpapi"
)

// HTTP menerima produk dan batas agen dari owner.
type HTTP struct {
	// Save membuat produk pertama toko, atau memperbarui yang sudah ada.
	Save         func(r *http.Request, code string, s SKU) (any, error)
	SaveDefaults func(*http.Request, Defaults) (any, error)
}

func (h HTTP) Routes() []httpapi.Route {
	return []httpapi.Route{
		{Method: "POST", Path: "/api/product", Access: httpapi.Owner, Handler: httpapi.Handle(h.save)},
		{Method: "POST", Path: "/api/settings/limits", Access: httpapi.Owner, Handler: httpapi.Handle(h.saveDefaults)},
	}
}

const (
	maxPrice = domain.Rupiah(1_000_000_000)
	maxStock = 100_000
	maxHold  = 7 * 24 * 60 // menit
)

func (h HTTP) save(r *http.Request) (any, error) {
	var in struct {
		Code             string        `json:"code"`
		Name             string        `json:"name"`
		PhysicalStock    int           `json:"physical_stock"`
		SafetyStock      int           `json:"safety_stock"`
		COGS             domain.Rupiah `json:"cogs"`
		ListPrice        domain.Rupiah `json:"list_price"`
		MinPrice         domain.Rupiah `json:"min_price"`
		MinContribution  domain.Rupiah `json:"min_contribution"`
		HoldMinutes      int           `json:"hold_minutes"`
		CODNeedsApproval bool          `json:"cod_needs_approval"`
	}
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	in.Name, in.Code = strings.TrimSpace(in.Name), strings.TrimSpace(in.Code)
	for _, c := range []struct {
		bad bool
		msg string
	}{
		{in.Name == "" || len(in.Name) > 120, "nama produk wajib diisi, maksimal 120 karakter"},
		{in.Code == "" || len(in.Code) > 40, "kode produk wajib diisi, maksimal 40 karakter"},
		{in.PhysicalStock < 0 || in.PhysicalStock > maxStock, "stok harus 0 sampai 100.000"},
		{in.SafetyStock < 0 || in.SafetyStock > maxStock, "stok cadangan harus 0 sampai 100.000"},
		{in.COGS < 0 || in.COGS > maxPrice, "modal tidak valid"},
		{in.ListPrice <= 0 || in.ListPrice > maxPrice, "harga normal wajib diisi"},
		{in.MinPrice <= 0 || in.MinPrice > in.ListPrice, "harga terendah harus di antara nol dan harga normal"},
		{in.MinContribution < 0 || in.MinContribution > maxPrice, "sisa bersih minimal tidak valid"},
		{in.HoldMinutes < 5 || in.HoldMinutes > maxHold, "stok bisa ditahan 5 menit sampai 7 hari"},
	} {
		if c.bad {
			return nil, fmt.Errorf("%w: %s", domain.ErrInvalidInput, c.msg)
		}
	}
	return h.Save(r, in.Code, SKU{Name: in.Name, Physical: in.PhysicalStock, Safety: in.SafetyStock, COGS: in.COGS,
		Mandate: domain.Mandate{ListPrice: in.ListPrice, MinPrice: in.MinPrice, MinContribution: in.MinContribution,
			ReservationTTL: time.Duration(in.HoldMinutes) * time.Minute, CODNeedsApproval: in.CODNeedsApproval}})
}
