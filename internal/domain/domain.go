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

// Costs adalah komponen biaya per unit selain HPP.
type Costs struct {
	ChannelFee      Rupiah `json:"channel_fee"`
	PaymentFee      Rupiah `json:"payment_fee"` // termasuk fee COD
	ShippingSubsidy Rupiah `json:"shipping_subsidy"`
	Promo           Rupiah `json:"promo"`
	Packing         Rupiah `json:"packing"`
	ExpectedLoss    Rupiah `json:"expected_loss"`
}

func (c Costs) Total() Rupiah {
	return c.ChannelFee + c.PaymentFee + c.ShippingSubsidy + c.Promo + c.Packing + c.ExpectedLoss
}

// Plus menambahkan biaya n unit, untuk paket berisi beberapa produk.
func (c Costs) Plus(one Costs, n int) Costs {
	k := Rupiah(n)
	c.ChannelFee += one.ChannelFee * k
	c.PaymentFee += one.PaymentFee * k
	c.ShippingSubsidy += one.ShippingSubsidy * k
	c.Promo += one.Promo * k
	c.Packing += one.Packing * k
	c.ExpectedLoss += one.ExpectedLoss * k
	return c
}

// Valid menolak biaya negatif, yang bisa dipakai untuk memalsukan kontribusi.
func (c Costs) Valid() bool {
	return min(c.ChannelFee, c.PaymentFee, c.ShippingSubsidy, c.Promo, c.Packing, c.ExpectedLoss) >= 0
}

// ToTransfer menghitung biaya setelah buyer COD pindah ke transfer penuh:
// fee COD diganti biaya transfer dan risiko gagal bayar hilang.
func (c Costs) ToTransfer(transferFee Rupiah) Costs {
	c.PaymentFee = transferFee
	c.ExpectedLoss = 0
	return c
}

// ExpectedLoss = peluang gagal (persen) x biaya saat gagal.
func ExpectedLoss(failurePercent int, lossOnFailure Rupiah) Rupiah {
	return Rupiah(failurePercent) * lossOnFailure / 100
}

// Contribution adalah kontribusi bersih per unit.
func Contribution(price, cogs Rupiah, c Costs) Rupiah {
	return price - cogs - c.Total()
}

// Mandate adalah batas wewenang agen untuk satu SKU.
type Mandate struct {
	ListPrice        Rupiah // harga normal, titik awal negosiasi
	MinPrice         Rupiah
	MinContribution  Rupiah
	ReservationTTL   time.Duration
	CODNeedsApproval bool
}

type Violation string

const (
	BelowMinPrice        Violation = "below_min_price"
	BelowMinContribution Violation = "below_min_contribution"
	CODRequiresApproval  Violation = "cod_requires_approval"
)

// String adalah alasan yang dibaca owner; nilai aslinya tetap dipakai di JSON.
func (v Violation) String() string {
	switch v {
	case BelowMinPrice:
		return "harga di bawah minimum"
	case BelowMinContribution:
		return "sisa bersih di bawah batas"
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
	Costs     Costs         `json:"costs"` // per unit
	Status    string        `json:"status"`
	CreatedAt time.Time     `json:"created_at"`
	// ConversationID bernilai 0 bila permintaan tidak berasal dari chat.
	ConversationID int64 `json:"conversation_id,omitempty"`
	// Items terisi untuk paket beberapa produk. Qty-nya 1, dan Price, Costs, serta
	// kontribusinya berlaku untuk seluruh paket.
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

// Units adalah pengali biaya per unit: jumlah barang di paket, atau 1.
func (d Demand) Units() Rupiah {
	n := 0
	for _, i := range d.Items {
		n += i.Qty
	}
	return Rupiah(max(1, n))
}

// Offer adalah tawaran balik yang dijamin memenuhi mandat.
type Offer struct {
	Price        Rupiah        `json:"price"`
	Payment      PaymentMethod `json:"payment"`
	Costs        Costs         `json:"costs"`
	Contribution Rupiah        `json:"contribution"`
	Final        bool          `json:"final"` // sudah di batas terendah mandat
	// Confirm: harga dari buyer sendiri, menunggu ia mengiyakan sebelum ditagih.
	Confirm bool `json:"confirm,omitempty"`
}

// Counter menyusun tawaran balik: COD diminta pindah ke transfer, dan harga
// hanya dinaikkan bila syarat barunya masih di bawah mandat. Tawaran pertama
// (round 0) berada di tengah harga normal dan batas mandat, supaya batas
// terendah tidak langsung terbuka; tawaran berikutnya tepat di batas mandat.
func Counter(d Demand, cogs Rupiah, m Mandate, transferFee Rupiah, round int) Offer {
	o := Offer{Payment: d.Payment, Costs: d.Costs}
	if d.Payment == PaymentCOD {
		o.Payment, o.Costs = PaymentTransfer, d.Costs.ToTransfer(transferFee*d.Units())
	}
	floor := m.floor(cogs, o)
	switch {
	case d.Price >= floor:
		o.Price = d.Price
	case round == 0 && m.ListPrice > floor:
		o.Price = min(m.ListPrice, (floor+(m.ListPrice-floor)/2+999)/1000*1000)
	default:
		o.Price = floor
	}
	o.Final = o.Price <= floor
	o.Contribution = Contribution(o.Price, cogs, o.Costs)
	return o
}

// NoMoreThan menurunkan tawaran ke harga yang pernah kita sebut ke buyer yang
// sama, sejauh masih di dalam mandat. best 0 berarti belum pernah ada.
func (o Offer) NoMoreThan(best Rupiah, d Demand, cogs Rupiah, m Mandate) Offer {
	if best == 0 || best >= o.Price {
		return o
	}
	floor := m.floor(cogs, o)
	o.Price = max(floor, d.Price, best)
	o.Final = o.Price <= floor
	o.Contribution = Contribution(o.Price, cogs, o.Costs)
	return o
}

// floor adalah harga terendah untuk syarat o. Tidak pernah di atas harga normal:
// harga yang sudah dilihat buyer tidak boleh dinaikkan, walau owner salah hitung.
func (m Mandate) floor(cogs Rupiah, o Offer) Rupiah {
	return min(max(m.MinPrice, cogs+o.Costs.Total()+m.MinContribution), max(m.MinPrice, m.ListPrice))
}

type Evaluation struct {
	Contribution Rupiah      `json:"contribution"` // per unit
	Violations   []Violation `json:"violations,omitempty"`
}

func (e Evaluation) WithinMandate() bool { return len(e.Violations) == 0 }

func Evaluate(d Demand, cogs Rupiah, m Mandate) Evaluation {
	e := Evaluation{Contribution: Contribution(d.Price, cogs, d.Costs)}
	if d.Price < m.MinPrice {
		e.Violations = append(e.Violations, BelowMinPrice)
	}
	// Harga normal ditetapkan owner sendiri, jadi buyer yang membayarnya penuh
	// tidak perlu menunggu izin. Owner diperingatkan di halaman produk.
	full := d.Payment == PaymentTransfer && d.Price >= m.ListPrice
	if e.Contribution < m.MinContribution && !full {
		e.Violations = append(e.Violations, BelowMinContribution)
	}
	if d.Payment == PaymentCOD && m.CODNeedsApproval {
		e.Violations = append(e.Violations, CODRequiresApproval)
	}
	return e
}

// Rank mengurutkan salinan permintaan: kontribusi per unit tertinggi, lalu
// risiko terendah, lalu yang datang lebih dulu.
func Rank(ds []Demand, cogs Rupiah) []Demand {
	return sorted(ds, func(a, b Demand) int {
		return cmp.Or(
			cmp.Compare(Contribution(b.Price, cogs, b.Costs), Contribution(a.Price, cogs, a.Costs)),
			cmp.Compare(a.Costs.ExpectedLoss, b.Costs.ExpectedLoss),
			a.CreatedAt.Compare(b.CreatedAt),
			cmp.Compare(a.ID, b.ID),
		)
	})
}

// RankByPrice adalah strategi naif pembanding: harga tertinggi menang.
func RankByPrice(ds []Demand) []Demand {
	return sorted(ds, func(a, b Demand) int {
		return cmp.Or(cmp.Compare(b.Price, a.Price), cmp.Compare(a.ID, b.ID))
	})
}

func sorted(ds []Demand, f func(a, b Demand) int) []Demand {
	out := slices.Clone(ds)
	slices.SortStableFunc(out, f)
	return out
}

// Totals menjumlahkan omzet dan kontribusi dari permintaan yang terpenuhi
// berurutan sampai stok habis.
func Totals(ranked []Demand, cogs Rupiah, stock int) (revenue, contribution Rupiah) {
	for _, d := range ranked {
		if d.Qty > stock {
			continue
		}
		stock -= d.Qty
		revenue += d.Price * Rupiah(d.Qty)
		contribution += Contribution(d.Price, cogs, d.Costs) * Rupiah(d.Qty)
	}
	return revenue, contribution
}
