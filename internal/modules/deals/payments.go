package deals

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
)

// Chat melaporkan apakah kanal ini dilayani lewat chat, jadi toko menawar dan
// menagih langsung. Kanal lain memakai checkout miliknya sendiri.
func Chat(channel string) bool { return channel == "whatsapp" || channel == "telegram" }

// Payments menentukan cara bayar yang berlaku di satu toko.
type Payments struct {
	DB    *sql.DB
	Store domain.StoreID
}

// List adalah cara bayar yang bisa dipilih buyer untuk satu jenis produk. COD
// hanya ada bila owner menerimanya, dan unit tunggal seperti rumah tidak pernah
// dibayar COD.
func (p Payments) List(ctx context.Context, channel string, k catalog.Kind) ([]domain.PaymentMethod, error) {
	if !Chat(channel) {
		if k == catalog.Goods && slices.Contains([]string{"shopify", "shopee", "tokopedia"}, channel) {
			return []domain.PaymentMethod{domain.PaymentChannel}, nil
		}
		return nil, nil
	}
	out := []domain.PaymentMethod{domain.PaymentTransfer}
	if k == catalog.Single {
		return out, nil
	}
	def, err := catalog.LoadDefaults(ctx, p.DB, p.Store)
	if def.AcceptCOD {
		out = append(out, domain.PaymentCOD)
	}
	return out, err
}

// Check menolak cara bayar yang tidak berlaku untuk salah satu isi permintaan.
func (p Payments) Check(ctx context.Context, d domain.Demand, pay domain.PaymentMethod) error {
	for _, it := range d.Lines() {
		s, err := catalog.Load(ctx, p.DB, p.Store, it.SKUID)
		if err != nil {
			return err
		}
		ok, err := p.List(ctx, d.Channel, s.Kind)
		if err != nil {
			return err
		}
		if !slices.Contains(ok, pay) {
			return fmt.Errorf("%w: cara bayar ini tidak tersedia untuk %s", domain.ErrInvalidInput, s.Name)
		}
	}
	return nil
}
