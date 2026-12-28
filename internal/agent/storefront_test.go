package agent

import (
	"testing"

	"ai-deal-closer/internal/modules/catalog"
)

func TestJanjiAdminDikenali(t *testing.T) {
	for text, want := range map[string]bool{
		"Admin akan mengonfirmasinya, ya Kak.":            true,
		"Saya tanyakan dulu ke admin ya, Kak.":            true,
		"Untuk ongkir ke Papua, saya cek dulu ke admin.":  true,
		"Nanti owner yang kabari Kakak.":                  true,
		"Saya minta persetujuan owner untuk harga itu.":   true,
		"Tunggu balasan dari owner ya, Kak.":              true,
		"Tas Kanvas Krem masih ada, Kak.":                 false,
		"Mau yang ukuran berapa? Nanti saya cek stoknya.": false,
		"Siap, tautan pembayarannya sudah saya kirim.":    false,
	} {
		if got := asksOwnerRe.MatchString(text); got != want {
			t.Errorf("%q: %v, harusnya %v", text, got, want)
		}
	}
}

func TestJawabanYangMelepasPenjualan(t *testing.T) {
	for text, want := range map[string]bool{
		"Maaf, tidak bisa. Harga tetap Rp90.000. Mau pesan?":     true,
		"Maaf, tidak ada diskon untuk jasa cuci sepatu.":         true,
		"Untuk diskon silakan tanya ke admin.":                   true,
		"Cuci Sepatu Premium, Rp90.000. Harga sudah final, Kak.": true,
		"Bisa dibantu, Kak. Maunya di harga berapa?":             false,
	} {
		if got := noDealRe.MatchString(text); got != want {
			t.Errorf("menolak harga, %q: %v", text, got)
		}
	}
	for text, want := range map[string]bool{
		"Baik, silakan transfer Rp90.000 untuk Cuci Sepatu Premium.": true,
		"Silakan lakukan transfer.":                                  true,
		"Pembayaran bisa transfer atau COD.":                         false,
	} {
		if got := payNowRe.MatchString(text); got != want {
			t.Errorf("menyuruh bayar, %q: %v", text, got)
		}
	}
	for _, text := range []string{"tf kemana?", "transfer ke mana kak", "minta nomor rekening dong", "bayarnya gimana?"} {
		if !payWhereRe.MatchString(text) {
			t.Errorf("tidak dikenali menanyakan cara bayar: %q", text)
		}
	}
	if v := ruleVerdict("Silakan selesaikan pembayarannya lewat tautan yang tadi dikirim."); !v.OK {
		t.Errorf("tautan yang sudah dikirim dianggap janji: %+v", v)
	}
	if toolNameRe.MatchString("Tautan bayarnya sudah saya kirim, Kak.") || !toolNameRe.MatchString("lalu reserve_stock dulu") {
		t.Error("nama tool")
	}
}

// Contoh nada tidak boleh memancing jawaban yang ditolak pemeriksa sendiri.
func TestContohNadaAman(t *testing.T) {
	for _, tone := range tones {
		for _, s := range tone.say {
			if v := ruleVerdict(s); !v.OK {
				t.Errorf("%q: %s", s, v.Problem)
			}
			if tone.when == "Tidak ada di data" && !asksOwnerRe.MatchString(s) {
				t.Errorf("janji tidak dikenali: %q", s)
			}
		}
	}
	if toneExamples(1, phaseDeal) == toneExamples(2, phaseDeal) {
		t.Error("contoh nada tidak bergilir")
	}
}

func TestJumlahDanStokDariKalimat(t *testing.T) {
	for text, want := range map[string]int{"gajadi, aku mau satu aja": 1, "2 aja deh": 2, "440 aja": 0, "mau 12 pcs": 12, "10": 0, "ukuran 42 ada?": 0} {
		if got := saidQty(text); got != want {
			t.Errorf("%q: %d, mau %d", text, got, want)
		}
	}
	selling := []catalog.SKU{{ID: 1, Name: "Sepatu Hitam Ukuran 42", Kind: catalog.Goods}, {ID: 2, Name: "Baju putih ukuran M", Kind: catalog.Goods}}
	free := map[int64]int{1: 0, 2: 900}
	for reply, want := range map[string]string{
		"Maaf, baju putih ukuran M sedang habis. Ada yang lain?":                             "Baju putih ukuran M",
		"Sepatu hitam ukuran 42 sedang habis, tapi baju putih ukuran M masih ada.":           "",
		"Baju putih ukuran M Rp10, sepatu hitam ukuran 42 yang sedang habis. Mau yang mana?": "",
	} {
		if got := wronglySoldOut(selling, free, reply); got != want {
			t.Errorf("%q: %q, mau %q", reply, got, want)
		}
	}
}

// Kalimat dari chat sungguhan yang tidak pernah ditepati, dan yang memang boleh.
func TestJanjiKosongDikenali(t *testing.T) {
	for text, want := range map[string]bool{
		"Saya cek dulu stoknya ya Kak.":                                 true,
		"Saya cek dulu ya Kak.":                                         true,
		"Mohon tunggu sebentar ya, Kak. Saya cek dulu stoknya.":         true,
		"Baik, saya catat dulu ya, Kak. Tunggu sebentar.":               true,
		"Stiker sedang habis dan belum ada jadwal restock terdekat.":    true,
		"Nanti saya kabari kalau barangnya sudah ada ya.":               true,
		"Untuk ongkir, saya cek dulu ke admin ya, Kak.":                 false,
		"Soal restock saya tanyakan ke admin dulu ya, Kak.":             false,
		"Sudah saya cek, stoknya masih ada.":                            false,
		"Boleh dicek dulu tautannya, Kak.":                              false,
		"Saya pastikan dulu ya: 2 stiker, total Rp58.000. Sudah benar?": false,
	} {
		if got := emptyPromise(text, "") != ""; got != want {
			t.Errorf("%q: %v, mau %v", text, got, want)
		}
	}
	if emptyPromise("Restock tiap Senin, Kak.", "Restock tiap Senin") != "" {
		t.Error("jadwal yang ditulis owner di keterangan boleh disebut")
	}
}

func TestStokKaranganDikenali(t *testing.T) {
	selling := []catalog.SKU{{ID: 1, Name: "Sepatu Hitam Ukuran 42", Kind: catalog.Goods}, {ID: 20, Name: "stiker", Kind: catalog.Goods}}
	free := map[int64]int{1: 3, 20: 8889}
	for reply, wrong := range map[string]bool{
		"Maaf ya Kak, stiker stoknya hanya 1. Bisa beli 1 atau cari produk lain.": true,
		"Iya, Kak. Stiker yang tersisa cuma 1 saja.":                              true,
		"Stiker Rp29.000, stoknya cuma 1, Kak.":                                   true,
		"Data stok yang saya lihat cuma satu saja.":                               true,
		"Stok stiker masih 8889, Kak.":                                            false,
		"Stok stiker ada 8.889, Kak.":                                             false,
		"Sepatu Hitam Ukuran 42 Rp500.000, stok tinggal 3.":                       false,
		"Stok sepatu hitam ukuran 42 masih ada, Rp500.000.":                       false,
		"Maaf ya Kak, stok stiker memang 1. Mau?":                                 true,
		"Stoknya di data kami itu 1, Kak.":                                        true,
		"Maaf ya Kak, stiker yang tersedia ada 9. Mau beli berapa?":               true,
		"Stiker ready 9, Kak.":                                                    true,
		"Stiker tersedia 3 warna, Kak.":                                           false,
		"Stok cukup untuk 3, Kak.":                                                false,
		"Stok stiker ada 8889, Kakak mau beli 3?":                                 false,
		"Stoknya masih ada. Mau beli 2?":                                          false,
	} {
		if got := wrongStock(selling, free, 20, reply) != ""; got != wrong {
			t.Errorf("%q: %v, mau %v", reply, got, wrong)
		}
	}
}

func TestSetujuDikenali(t *testing.T) {
	for text, want := range map[string]bool{"okay mau deh, aku tf yak": true, "oke setuju": true, "boleh kak": true, "mau tapi mahal": false, "boleh kurang?": false, "nanti dulu": false} {
		if got := assentRe.MatchString(text) && !doubtRe.MatchString(text); got != want {
			t.Errorf("%q: %v, mau %v", text, got, want)
		}
	}
}

func TestTautanYangSudahTerkirim(t *testing.T) {
	for text, want := range map[string]bool{
		"Bisa, Kak. Stok sudah saya reservasi. Saya buat tautan bayarnya ya.": true,
		"Stok sudah tersedia, Kak. Saya buatkan tautan bayarnya ya.":          true,
		"Beres, Kak. Tautannya sudah saya kirim di atas.":                     false,
		"Sudah saya kirim tautan bayarnya, Kak.":                              false,
	} {
		if got := willSendLink(text); got != want {
			t.Errorf("%q: %v, mau %v", text, got, want)
		}
	}
}
