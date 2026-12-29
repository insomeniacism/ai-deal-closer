package demo

import (
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
)

// Data contoh untuk toko pengunjung. Isinya hanya ucapan buyer dan keputusan
// owner; tawaran, approval, reservasi, dan stoknya dihasilkan mesin yang sama
// dengan yang dipakai toko sungguhan (lihat internal/app/sample.go).

// SampleSKU adalah produk yang ditawar di deal contoh.
var SampleSKU = catalog.SKU{Code: code, Kind: catalog.Goods, Category: "Sepatu",
	Description: "Sepatu kulit sintetis warna hitam, sol karet, bisa untuk kerja dan acara resmi.",
	Attributes:  []catalog.Attribute{{Name: "Ukuran", Value: "42"}, {Name: "Warna", Value: "Hitam"}}, Name: "Sepatu Hitam Ukuran 42", Physical: 14, Safety: 1, COGS: COGS,
	Mandate: domain.Mandate{ListPrice: 500_000, MinPrice: 450_000, ReservationTTL: 2 * time.Hour}}

// SampleCatalog melengkapi katalog contoh dengan ketiga jenis produk.
var SampleCatalog = []catalog.SKU{
	{Code: "SPT-HTM-41", Kind: catalog.Goods, Category: "Sepatu", Name: "Sepatu Hitam Ukuran 41", Physical: 6, Safety: 1, COGS: COGS,
		Attributes: []catalog.Attribute{{Name: "Ukuran", Value: "41"}, {Name: "Warna", Value: "Hitam"}}, Mandate: SampleSKU.Mandate},
	{Code: "SPT-PTH-40", Kind: catalog.Goods, Category: "Sepatu", Name: "Sepatu Putih Ukuran 40", Physical: 0, COGS: 310_000,
		Attributes: []catalog.Attribute{{Name: "Ukuran", Value: "40"}, {Name: "Warna", Value: "Putih"}},
		Mandate:    domain.Mandate{ListPrice: 450_000, MinPrice: 405_000, ReservationTTL: 2 * time.Hour}},
	{Code: "TAS-KNV-01", Kind: catalog.Goods, Category: "Tas", Name: "Tas Kanvas Krem", Physical: 21, Safety: 2, COGS: 95_000,
		Mandate: domain.Mandate{ListPrice: 185_000, MinPrice: 165_000, ReservationTTL: 2 * time.Hour}},
	{Code: "JSA-CUCI", Kind: catalog.Service, Category: "Jasa", Name: "Cuci Sepatu Premium", COGS: 25_000,
		Description: "Cuci luar dalam, selesai dua hari kerja.",
		Mandate:     domain.Mandate{ListPrice: 90_000, MinPrice: 80_000, ReservationTTL: 24 * time.Hour}},
	{Code: "RMH-T45-01", Kind: catalog.Single, Category: "Properti", Name: "Rumah Tipe 45, Cimahi", Physical: 1, COGS: 610_000_000, BookingFee: 5_000_000,
		Description: "Rumah satu lantai siap huni, sertifikat hak milik.",
		Attributes:  []catalog.Attribute{{Name: "Luas tanah", Value: "72 m²"}, {Name: "Luas bangunan", Value: "45 m²"}, {Name: "Kamar tidur", Value: "2"}},
		Mandate:     domain.Mandate{ListPrice: 725_000_000, MinPrice: 690_000_000, ReservationTTL: 72 * time.Hour}},
}

// SampleSale adalah pesanan lama yang sudah dibayar di checkout kanal, supaya
// laporan penjualan toko contoh punya riwayat.
type SampleSale struct {
	Ago     time.Duration
	Channel string
	Code    string
	Qty     int
	Price   domain.Rupiah // per unit
}

const day = 24 * time.Hour

// SampleHistory berurutan dari yang paling lama, semuanya sebelum SampleDeals.
// Stok awal di atas adalah sisa setelah riwayat ini.
var SampleHistory = []SampleSale{
	{58*day + 3*time.Hour, "shopee", "TAS-KNV-01", 1, 185_000},
	{56*day + 6*time.Hour, "shopee", code, 1, 500_000},
	{53*day + 2*time.Hour, "tokopedia", "SPT-HTM-41", 1, 500_000},
	{51*day + 5*time.Hour, "shopify", "TAS-KNV-01", 2, 185_000},
	{48*day + 4*time.Hour, "shopee", "SPT-PTH-40", 1, 450_000},
	{46*day + 7*time.Hour, "shopee", "TAS-KNV-01", 1, 185_000},
	{44*day + 1*time.Hour, "tokopedia", code, 2, 485_000},
	{41*day + 3*time.Hour, "shopee", code, 1, 500_000},
	{39*day + 6*time.Hour, "shopify", "SPT-PTH-40", 1, 450_000},
	{37*day + 5*time.Hour, "shopee", "SPT-HTM-41", 1, 500_000},
	{35*day + 2*time.Hour, "tokopedia", "TAS-KNV-01", 2, 180_000},
	{34*day + 2*time.Hour, "shopee", code, 1, 500_000},
	{32*day + 7*time.Hour, "shopee", code, 1, 485_000},
	{31*day + 4*time.Hour, "shopee", "TAS-KNV-01", 1, 185_000},
	{29*day + 3*time.Hour, "shopee", "TAS-KNV-01", 2, 185_000},
	{27*day + 6*time.Hour, "tokopedia", code, 1, 500_000},
	{25*day + 1*time.Hour, "shopify", "SPT-PTH-40", 1, 450_000},
	{24*day + 8*time.Hour, "shopee", code, 1, 500_000},
	{22*day + 4*time.Hour, "shopee", "TAS-KNV-01", 1, 175_000},
	{20*day + 2*time.Hour, "tokopedia", "SPT-HTM-41", 1, 490_000},
	{18*day + 5*time.Hour, "shopee", "SPT-PTH-40", 2, 440_000},
	{16*day + 3*time.Hour, "shopify", "TAS-KNV-01", 1, 185_000},
	{15*day + 6*time.Hour, "shopee", code, 1, 500_000},
	{13*day + 5*time.Hour, "shopee", code, 1, 490_000},
	{12*day + 2*time.Hour, "tokopedia", "TAS-KNV-01", 2, 180_000},
	{11*day + 7*time.Hour, "shopee", "SPT-HTM-41", 1, 500_000},
	{10*day + 3*time.Hour, "shopify", code, 1, 500_000},
	{9*day + 4*time.Hour, "shopee", "SPT-PTH-40", 1, 450_000},
	{8*day + 1*time.Hour, "tokopedia", code, 1, 500_000},
	{6*day + 3*time.Hour, "shopee", code, 2, 490_000},
	{5*day + 5*time.Hour, "shopify", "TAS-KNV-01", 1, 185_000},
	{4*day + 2*time.Hour, "shopee", "SPT-PTH-40", 1, 450_000},
	{3*day + 6*time.Hour, "tokopedia", "SPT-HTM-41", 1, 500_000},
	{2*day + 4*time.Hour, "shopee", "TAS-KNV-01", 3, 180_000},
}

// Sold adalah jumlah produk yang terjual di riwayat contoh.
func Sold(code string) (n int) {
	for _, s := range SampleHistory {
		if s.Code == code {
			n += s.Qty
		}
	}
	return n
}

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
	{Ago: 25 * time.Hour, Buyer: "Dimas", Says: []string{"Mau 2 pasang, 480rb transfer ya", "Iya benar"}}, // tidak dibayar sampai waktunya habis
	{Ago: 22 * time.Hour, Buyer: "Fajar", Says: []string{"400rb transfer", "420rb deh", "tetap 420rb"}, Ending: Rejected},
	{Ago: 5 * time.Hour, Buyer: "Pembeli Shopee", Channel: "shopee", Price: 500_000},
	{Ago: 4 * time.Hour, Buyer: "Rina", Says: []string{"Sepatu hitam ukuran 42 bisa 430rb? Transfer"}}, // berhenti membalas setelah ditawar balik
	{Ago: 3 * time.Hour, Buyer: "Sari", Says: []string{"Halo, ukuran 42 masih ada?", "Saya ambil 1, 470rb transfer", "Iya, benar Kak"}, Ending: Paid},
	{Ago: 35 * time.Minute, Buyer: "Budi", Says: []string{"Sepatu ukuran 42 bisa 430rb?", "440rb deh", "mentok 445rb"}},
	{Ago: 24 * time.Minute, Buyer: "Andi", Says: []string{"Bisa 460rb? transfer sekarang", "Benar Kak"}},
	{Ago: 9 * time.Minute, Buyer: "Maya", Says: []string{"Sepatu ukuran 42 masih ada? Bisa COD?", "Oh gitu, kalau transfer 440rb boleh?"}},
}

// ExtraProducts melengkapi katalog contoh dengan barang murah. odd meniru data
// toko asli yang merugi di harga normal.
func ExtraProducts(odd bool) []catalog.SKU {
	item := func(code, name string, stock int, cogs, list, low domain.Rupiah) catalog.SKU {
		return catalog.SKU{Code: code, Kind: catalog.Goods, Category: "Lainnya", Name: name, Physical: stock, COGS: cogs,
			Mandate: domain.Mandate{ListPrice: list, MinPrice: low, ReservationTTL: 2 * time.Hour}}
	}
	if odd {
		return []catalog.SKU{item("BJU-PTH-M", "Baju putih ukuran M", 899, 15, 10, 1), item("STK-01", "Stiker", 90, 29_500, 29_000, 29_000)}
	}
	return []catalog.SKU{
		item("BJU-PTH-M", "Baju putih ukuran M", 60, 5_000, 45_000, 42_000), item("STK-01", "Stiker", 90, 500, 29_000, 28_700),
		item("STK-02", "Stiker hologram", 12, 3_000, 35_000, 33_000), item("TPI-HTM", "Topi hitam", 8, 25_000, 75_000, 68_000),
	}
}
