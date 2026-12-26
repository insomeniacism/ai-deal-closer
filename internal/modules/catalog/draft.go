package catalog

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"ai-deal-closer/internal/domain"
)

const (
	// Cukup untuk rumah dan mobil.
	maxPrice = domain.Rupiah(100_000_000_000)
	maxStock = 100_000
	maxHold  = 7 * 24 * 60 // menit
	maxAttrs = 20
)

// Draft adalah isi produk dari formulir atau satu baris CSV. Bagian yang tidak
// disebut (nil) memakai nilai lama, atau bawaan toko untuk produk baru.
type Draft struct {
	Code             *string        `json:"code"`
	Name             *string        `json:"name"`
	Kind             *Kind          `json:"kind"`
	Category         *string        `json:"category"`
	Description      *string        `json:"description"`
	Attributes       *[]Attribute   `json:"attributes"`
	PhysicalStock    *int           `json:"physical_stock"`
	SafetyStock      *int           `json:"safety_stock"`
	COGS             *domain.Rupiah `json:"cogs"`
	BookingFee       *domain.Rupiah `json:"booking_fee"`
	ListPrice        *domain.Rupiah `json:"list_price"`
	MinPrice         *domain.Rupiah `json:"min_price"`
	MinContribution  *domain.Rupiah `json:"min_contribution"`
	HoldMinutes      *int           `json:"hold_minutes"`
	CODNeedsApproval *bool          `json:"cod_needs_approval"`
}

// New menyusun produk baru di atas batas bawaan toko.
func (d Draft) New(def Defaults) (SKU, error) {
	s := SKU{Kind: Goods, Mandate: domain.Mandate{MinContribution: def.MinContribution, CODNeedsApproval: def.CODNeedsApproval,
		ReservationTTL: time.Duration(def.HoldMinutes) * time.Minute}}
	if d.COGS == nil {
		return s, fmt.Errorf("%w: modal wajib diisi", domain.ErrInvalidInput)
	}
	if d.ListPrice != nil && d.MinPrice == nil {
		s.Mandate.MinPrice = def.floor(*d.ListPrice)
	}
	if d.PhysicalStock == nil && d.Kind != nil && *d.Kind == Single {
		s.Physical = 1
	}
	return d.Apply(s)
}

// Apply mengganti bagian produk yang disebut di d, lalu memeriksa hasilnya.
func (d Draft) Apply(s SKU) (SKU, error) {
	text := func(dst, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	text(&s.Code, d.Code)
	text(&s.Name, d.Name)
	text(&s.Category, d.Category)
	text(&s.Description, d.Description)
	set(&s.Kind, d.Kind)
	set(&s.Physical, d.PhysicalStock)
	set(&s.Safety, d.SafetyStock)
	set(&s.COGS, d.COGS)
	set(&s.BookingFee, d.BookingFee)
	m := &s.Mandate
	set(&m.ListPrice, d.ListPrice)
	set(&m.MinPrice, d.MinPrice)
	set(&m.MinContribution, d.MinContribution)
	set(&m.CODNeedsApproval, d.CODNeedsApproval)
	if d.HoldMinutes != nil {
		m.ReservationTTL = time.Duration(*d.HoldMinutes) * time.Minute
	}
	if d.Attributes != nil {
		s.Attributes = nil
		for _, a := range *d.Attributes {
			a.Name, a.Value = strings.TrimSpace(a.Name), strings.TrimSpace(a.Value)
			if a.Name != "" && a.Value != "" {
				s.Attributes = append(s.Attributes, a)
			}
		}
	}
	if s.Kind != Single {
		s.BookingFee = 0
	}
	switch s.Kind {
	case Single:
		s.Safety = 0
	case Service:
		s.Physical, s.Safety = 0, 0
	}
	return s, s.check()
}

func set[T any](dst, v *T) {
	if v != nil {
		*dst = *v
	}
}

// floor adalah harga terendah bawaan, dibulatkan ke atas ke ribuan.
func (d Defaults) floor(list domain.Rupiah) domain.Rupiah {
	return min(list, (list*domain.Rupiah(100-d.MaxDiscount)+99_999)/100_000*1000)
}

func (s SKU) check() error {
	long := func(v string, n int) bool { return utf8.RuneCountInString(v) > n }
	m := s.Mandate
	for _, c := range []struct {
		bad bool
		msg string
	}{
		{s.Name == "" || long(s.Name, 120), "nama produk wajib diisi, maksimal 120 karakter"},
		{s.Code == "" || long(s.Code, 40), "kode produk wajib diisi, maksimal 40 karakter"},
		{s.Kind != Goods && s.Kind != Single && s.Kind != Service, "jenis harus barang, unit tunggal, atau jasa"},
		{long(s.Category, 60), "kategori maksimal 60 karakter"},
		{long(s.Description, 2000), "deskripsi maksimal 2.000 karakter"},
		{len(s.Attributes) > maxAttrs, "keterangan tambahan maksimal 20 baris"},
		{s.Physical < 0 || s.Physical > maxStock, "stok harus 0 sampai 100.000"},
		{s.Kind == Single && s.Physical > 1, "unit tunggal paling banyak berstok 1"},
		{s.Safety < 0 || s.Safety > maxStock, "stok cadangan harus 0 sampai 100.000"},
		{s.COGS < 0 || s.COGS > maxPrice, "modal tidak valid"},
		{s.BookingFee < 0 || s.BookingFee > m.ListPrice, "booking fee harus di antara nol dan harga normal"},
		{m.ListPrice <= 0 || m.ListPrice > maxPrice, "harga normal wajib diisi"},
		{m.MinPrice <= 0 || m.MinPrice > m.ListPrice, "harga terendah harus di antara nol dan harga normal"},
		{m.MinContribution < 0 || m.MinContribution > maxPrice, "sisa bersih minimal tidak valid"},
		{m.ReservationTTL < 5*time.Minute || m.ReservationTTL > maxHold*time.Minute, "stok bisa ditahan 5 menit sampai 7 hari"},
	} {
		if c.bad {
			return fmt.Errorf("%w: %s", domain.ErrInvalidInput, c.msg)
		}
	}
	for _, a := range s.Attributes {
		if long(a.Name, 40) || long(a.Value, 120) {
			return fmt.Errorf("%w: keterangan %q terlalu panjang", domain.ErrInvalidInput, a.Name)
		}
	}
	return nil
}
