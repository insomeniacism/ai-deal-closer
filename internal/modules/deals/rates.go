package deals

import (
	"context"
	"database/sql"
	"fmt"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/platform/database"
)

// Rate adalah biaya per unit untuk satu cara jual: kanal dan cara bayarnya.
type Rate struct {
	Channel         string               `json:"channel"`
	Payment         domain.PaymentMethod `json:"payment"`
	Active          bool                 `json:"active"`
	ChannelFeeBPS   int64                `json:"channel_fee_bps"` // potongan kanal; 100 = 1% dari harga
	PaymentFee      domain.Rupiah        `json:"payment_fee"`
	ShippingSubsidy domain.Rupiah        `json:"shipping_subsidy"`
	Promo           domain.Rupiah        `json:"promo"`
	Packing         domain.Rupiah        `json:"packing"`
	ExpectedLoss    domain.Rupiah        `json:"expected_loss"`
}

// Allows melaporkan apakah cara jual ini berlaku untuk jenis produknya. Unit
// tunggal dan jasa hanya dijual lewat chat, dan rumah tidak dibayar COD.
func (r Rate) Allows(k catalog.Kind) bool {
	switch k {
	case catalog.Single:
		return r.Active && r.Payment == domain.PaymentTransfer
	case catalog.Service:
		return r.Active && r.Payment != domain.PaymentChannel
	}
	return r.Active
}

// Costs menghitung biaya satu unit. Hanya barang yang dikemas dan dikirim, jadi
// hanya barang yang kena ongkir, kemasan, dan risiko paket kembali.
func (r Rate) Costs(k catalog.Kind, price domain.Rupiah) domain.Costs {
	c := domain.Costs{ChannelFee: price * domain.Rupiah(r.ChannelFeeBPS) / 10_000, PaymentFee: r.PaymentFee, Promo: r.Promo}
	if k == catalog.Goods {
		c.ShippingSubsidy, c.Packing, c.ExpectedLoss = r.ShippingSubsidy, r.Packing, r.ExpectedLoss
	}
	return c
}

// Rates menghitung biaya untuk satu toko. Base adalah cara jual yang didukung
// beserta angka awalnya; angka yang disimpan owner menggantikannya.
type Rates struct {
	DB    *sql.DB
	Store domain.StoreID
	Base  []Rate
}

// Load mengembalikan semua cara jual dengan angka yang berlaku sekarang.
func (s Rates) Load(ctx context.Context, q database.Querier) ([]Rate, error) {
	own, err := database.List(ctx, q, func(r *Rate) []any {
		return []any{&r.Channel, &r.Payment, &r.Active, &r.ChannelFeeBPS, &r.PaymentFee, &r.ShippingSubsidy, &r.Promo, &r.Packing, &r.ExpectedLoss}
	}, `SELECT channel, payment, active, channel_fee_bps, payment_fee, shipping_subsidy, promo, packing, expected_loss
		FROM channel_costs WHERE store_id = ?`, s.Store)
	out := append([]Rate{}, s.Base...)
	for _, r := range own {
		if i := s.find(r); i >= 0 {
			out[i] = r
		}
	}
	return out, err
}

func (s Rates) find(r Rate) int {
	for i, b := range s.Base {
		if b.Channel == r.Channel && b.Payment == r.Payment {
			return i
		}
	}
	return -1
}

// Save menyimpan angka owner. Cara jual yang tidak disebut tidak berubah.
func (s Rates) Save(ctx context.Context, rs []Rate) error {
	for _, r := range rs {
		switch {
		case s.find(r) < 0:
			return fmt.Errorf("%w: cara jual %s %s tidak dikenal", domain.ErrInvalidInput, r.Channel, r.Payment)
		case r.Payment != domain.PaymentCOD && !r.Active:
			return fmt.Errorf("%w: hanya COD yang bisa dimatikan", domain.ErrInvalidInput)
		case r.ChannelFeeBPS < 0 || r.ChannelFeeBPS > 5_000:
			return fmt.Errorf("%w: potongan kanal 0 sampai 50 persen", domain.ErrInvalidInput)
		case r.ChannelFeeBPS > 0 && r.Payment != domain.PaymentChannel:
			return fmt.Errorf("%w: potongan kanal hanya untuk checkout di kanal", domain.ErrInvalidInput)
		}
		for _, v := range []domain.Rupiah{r.PaymentFee, r.ShippingSubsidy, r.Promo, r.Packing, r.ExpectedLoss} {
			if v < 0 || v > 100_000_000 {
				return fmt.Errorf("%w: biaya harus Rp0 sampai Rp100.000.000", domain.ErrInvalidInput)
			}
		}
	}
	return database.Tx(ctx, s.DB, func(tx *sql.Tx) error {
		for _, r := range rs {
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO channel_costs
				(store_id, channel, payment, active, channel_fee_bps, payment_fee, shipping_subsidy, promo, packing, expected_loss) VALUES (?,?,?,?,?,?,?,?,?,?)`,
				s.Store, r.Channel, r.Payment, r.Active, r.ChannelFeeBPS, r.PaymentFee, r.ShippingSubsidy, r.Promo, r.Packing, r.ExpectedLoss); err != nil {
				return err
			}
		}
		return nil
	})
}

// Quote menghitung biaya per unit bila produk ini dijual di harga price.
func (s Rates) Quote(ctx context.Context, channel string, pay domain.PaymentMethod, skuID int64, price domain.Rupiah) (domain.Costs, error) {
	p, err := catalog.Load(ctx, s.DB, s.Store, skuID)
	if err != nil {
		return domain.Costs{}, err
	}
	rs, err := s.Load(ctx, s.DB)
	if err != nil {
		return domain.Costs{}, err
	}
	for _, r := range rs {
		if r.Channel == channel && r.Payment == pay && r.Allows(p.Kind) {
			return r.Costs(p.Kind, price), nil
		}
	}
	return domain.Costs{}, fmt.Errorf("%w: cara bayar ini tidak tersedia untuk %s", domain.ErrInvalidInput, p.Name)
}

// Payments adalah cara bayar yang bisa dipilih buyer di satu kanal.
func (s Rates) Payments(ctx context.Context, channel string, k catalog.Kind) (out []domain.PaymentMethod, err error) {
	rs, err := s.Load(ctx, s.DB)
	for _, r := range rs {
		if r.Channel == channel && r.Allows(k) {
			out = append(out, r.Payment)
		}
	}
	return out, err
}

// TransferFee adalah biaya pembayaran saat buyer COD pindah ke transfer.
func (s Rates) TransferFee(ctx context.Context, channel string) (domain.Rupiah, error) {
	rs, err := s.Load(ctx, s.DB)
	for _, r := range rs {
		if r.Channel == channel && r.Payment == domain.PaymentTransfer {
			return r.PaymentFee, err
		}
	}
	return 0, err
}
