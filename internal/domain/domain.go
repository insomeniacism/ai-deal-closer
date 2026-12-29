// Package domain berisi aturan bisnis murni (tanpa I/O): kontribusi bersih,
// mandat owner, dan pemeringkatan permintaan.
package domain

import (
	"cmp"
	"slices"
	"time"
)

// Rupiah adalah nominal uang dalam rupiah utuh.
type Rupiah int64

// StoreID adalah batas data. Nilainya berasal dari sesi login atau webhook
// bertanda tangan, tidak pernah dari body atau header biasa.
type StoreID int64

// WIB dipakai untuk jam yang ditulis ke buyer.
var WIB = time.FixedZone("WIB", 7*3600)

type PaymentMethod string

const (
	PaymentTransfer PaymentMethod = "transfer"
	PaymentCOD      PaymentMethod = "cod"
	PaymentChannel  PaymentMethod = "channel" // dibayar lewat checkout kanal
)

// Contribution adalah untung toko: harga dikurangi modal. Kemasan dan biaya lain
// sudah masuk ke modal atau harga yang diisi owner, dan ongkir dibayar buyer.
func Contribution(price, cogs Rupiah) Rupiah { return price - cogs }

// Mandate adalah batas wewenang agen untuk satu SKU.
type Mandate struct {
	ListPrice      Rupiah // harga normal, titik awal negosiasi
	MinPrice       Rupiah
	ReservationTTL time.Duration
}

type Violation string

const (
	BelowMinPrice       Violation = "below_min_price"
	BelowCost           Violation = "below_cost"
	CODRequiresApproval Violation = "cod_requires_approval"
)

// String adalah alasan yang dibaca owner; nilai aslinya tetap dipakai di JSON.
func (v Violation) String() string {
	switch v {
	case BelowMinPrice:
		return "harga di bawah batas terendah"
	case BelowCost:
		return "harga di bawah modal"
	case CODRequiresApproval:
		return "COD wajib disetujui"
	}
	return string(v)
}

// Demand adalah permintaan buyer beserta syarat deal saat ini.
type Demand struct {
	ID        int64         `json:"id"`
	SKUID     int64         `json:"sku_id"`
	Channel   string        `json:"channel"`
	Buyer     string        `json:"buyer"`
	Qty       int           `json:"qty"`
	Price     Rupiah        `json:"price"` // per unit
	Payment   PaymentMethod `json:"payment"`
	Status    string        `json:"status"`
	CreatedAt time.Time     `json:"created_at"`
	// ConversationID bernilai 0 bila permintaan tidak berasal dari chat.
	ConversationID int64 `json:"conversation_id,omitempty"`
	// Items terisi untuk paket beberapa produk. Qty-nya 1, dan Price
	// serta untungnya berlaku untuk seluruh paket.
	Items []Item `json:"items,omitempty"`
}

// Item adalah satu produk di dalam paket.
type Item struct {
	SKUID     int64  `json:"sku_id"`
	Qty       int    `json:"qty"`
	ListPrice Rupiah `json:"list_price"` // harga normal per unit saat dipesan
}

// Lines adalah stok yang dibutuhkan permintaan ini, per produk.
func (d Demand) Lines() []Item {
	if len(d.Items) > 0 {
		return d.Items
	}
	return []Item{{SKUID: d.SKUID, Qty: d.Qty}}
}

func (d Demand) Has(skuID int64) bool {
	return slices.ContainsFunc(d.Lines(), func(i Item) bool { return i.SKUID == skuID })
}

// ListTotal adalah harga normal seluruh isi paket.
func (d Demand) ListTotal() (sum Rupiah) {
	for _, i := range d.Items {
		sum += i.ListPrice * Rupiah(i.Qty)
	}
	return sum
}

// Offer adalah tawaran balik yang dijamin memenuhi mandat.
type Offer struct {
	Price        Rupiah        `json:"price"`
	Payment      PaymentMethod `json:"payment"`
	Contribution Rupiah        `json:"contribution"`
	Final        bool          `json:"final"` // sudah di batas terendah mandat
	// Confirm: harga dari buyer sendiri, menunggu ia mengiyakan sebelum ditagih.
	Confirm bool `json:"confirm,omitempty"`
}

// Counter menyusun tawaran balik: COD diminta pindah ke transfer, dan harga
// hanya dinaikkan bila syarat barunya masih di bawah mandat. Tawaran pertama
// (round 0) berada di tengah harga normal dan batas mandat, supaya batas
// terendah tidak langsung terbuka; tawaran berikutnya tepat di batas mandat.
func Counter(d Demand, cogs Rupiah, m Mandate, round int) Offer {
	o := Offer{Payment: d.Payment}
	if d.Payment == PaymentCOD {
		o.Payment = PaymentTransfer
	}
	floor := m.floor(cogs)
	switch {
	case d.Price >= floor:
		o.Price = d.Price
	case round == 0 && m.ListPrice > floor:
		o.Price = min(m.ListPrice, (floor+(m.ListPrice-floor)/2+999)/1000*1000)
	default:
		o.Price = floor
	}
	o.Final = o.Price <= floor
	o.Contribution = Contribution(o.Price, cogs)
	return o
}

// NoMoreThan menurunkan tawaran ke harga yang pernah kita sebut ke buyer yang
// sama, sejauh masih di dalam mandat. best 0 berarti belum pernah ada.
func (o Offer) NoMoreThan(best Rupiah, d Demand, cogs Rupiah, m Mandate) Offer {
	if best == 0 || best >= o.Price {
		return o
	}
	floor := m.floor(cogs)
	o.Price = max(floor, d.Price, best)
	o.Final = o.Price <= floor
	o.Contribution = Contribution(o.Price, cogs)
	return o
}

// floor adalah harga terendah yang boleh ditawarkan agen. Tidak pernah di atas
// harga normal: harga yang sudah dilihat buyer tidak boleh dinaikkan, walau
// owner salah mengisi modal.
func (m Mandate) floor(cogs Rupiah) Rupiah {
	return min(max(m.MinPrice, cogs), max(m.MinPrice, m.ListPrice))
}

type Evaluation struct {
	Contribution Rupiah      `json:"contribution"` // per unit
	Violations   []Violation `json:"violations,omitempty"`
}

func (e Evaluation) WithinMandate() bool { return len(e.Violations) == 0 }

func Evaluate(d Demand, cogs Rupiah, m Mandate) Evaluation {
	e := Evaluation{Contribution: Contribution(d.Price, cogs)}
	if d.Price < m.MinPrice {
		e.Violations = append(e.Violations, BelowMinPrice)
	}
	// Harga normal ditetapkan owner sendiri, jadi buyer yang membayarnya penuh
	// tidak perlu menunggu izin. Owner diperingatkan di halaman produk.
	full := d.Payment == PaymentTransfer && d.Price >= m.ListPrice
	if e.Contribution < 0 && !full {
		e.Violations = append(e.Violations, BelowCost)
	}
	if d.Payment == PaymentCOD { // paket bisa ditolak di alamat, jadi owner yang memutuskan
		e.Violations = append(e.Violations, CODRequiresApproval)
	}
	return e
}

// Rank mengurutkan salinan permintaan: untung per unit tertinggi, lalu yang
// bukan COD, lalu yang datang lebih dulu.
func Rank(ds []Demand, cogs Rupiah) []Demand {
	cod := func(d Demand) int {
		if d.Payment == PaymentCOD {
			return 1
		}
		return 0
	}
	out := slices.Clone(ds)
	slices.SortStableFunc(out, func(a, b Demand) int {
		return cmp.Or(
			cmp.Compare(Contribution(b.Price, cogs), Contribution(a.Price, cogs)),
			cmp.Compare(cod(a), cod(b)),
			a.CreatedAt.Compare(b.CreatedAt),
			cmp.Compare(a.ID, b.ID),
		)
	})
	return out
}
