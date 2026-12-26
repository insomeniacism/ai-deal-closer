package demo

import (
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
)

// Data contoh untuk toko pengunjung. Isinya hanya ucapan buyer dan keputusan
// owner; tawaran, approval, reservasi, dan stoknya dihasilkan mesin yang sama
// dengan yang dipakai toko sungguhan (lihat internal/app/sample.go).

// SampleCode dan SampleSKU adalah produk toko contoh.
const SampleCode = code

var SampleSKU = catalog.SKU{Name: "Sepatu Hitam Ukuran 42", Physical: 14, Safety: 1, COGS: COGS,
	Mandate: domain.Mandate{ListPrice: 500_000, MinPrice: 450_000, MinContribution: 70_000, ReservationTTL: 2 * time.Hour}}

type Ending string

const (
	Open     Ending = ""       // dibiarkan di tahap terakhirnya
	Paid     Ending = "paid"   // buyer membayar tautannya
	Rejected Ending = "reject" // owner menolak approval
)

type SampleDeal struct {
	Ago    time.Duration // sejak chat dimulai
	Buyer  string
	Says   []string
	Ending Ending
	// Channel terisi untuk pesanan yang sudah dibayar di checkout kanal.
	Channel string
	Price   domain.Rupiah
}

// SampleDeals berurutan dari yang paling lama.
var SampleDeals = []SampleDeal{
	{Ago: 27 * time.Hour, Buyer: "Rani", Says: []string{"Kak, sepatu ukuran 42 bisa 430rb? Bayar transfer", "Oke setuju"}, Ending: Paid},
	{Ago: 25 * time.Hour, Buyer: "Dimas", Says: []string{"Mau 2 pasang, 480rb transfer ya"}}, // tidak dibayar sampai waktunya habis
	{Ago: 22 * time.Hour, Buyer: "Fajar", Says: []string{"400rb transfer", "420rb deh", "tetap 420rb"}, Ending: Rejected},
	{Ago: 5 * time.Hour, Buyer: "Pembeli Shopee", Channel: "shopee", Price: 500_000},
	{Ago: 3 * time.Hour, Buyer: "Sari", Says: []string{"Halo, ukuran 42 masih ada?", "Saya ambil 1, 470rb transfer"}, Ending: Paid},
	{Ago: 35 * time.Minute, Buyer: "Budi", Says: []string{"Sepatu ukuran 42 bisa 430rb?", "440rb deh", "mentok 445rb"}},
	{Ago: 24 * time.Minute, Buyer: "Andi", Says: []string{"Bisa 460rb? transfer sekarang"}},
	{Ago: 9 * time.Minute, Buyer: "Maya", Says: []string{"Mau 1, 510rb, COD ya"}},
}
