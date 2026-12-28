package agent

import (
	"slices"
	"testing"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
)

var shelf = []catalog.SKU{
	{ID: 1, Name: "Sepatu Hitam Ukuran 42"}, {ID: 2, Name: "Sepatu Hitam Ukuran 41"},
	{ID: 3, Name: "Stiker"}, {ID: 4, Name: "Stiker hologram"}, {ID: 5, Name: "Rumah Tipe 45", Kind: catalog.Single},
}

func TestJumlahDibacaDariChat(t *testing.T) {
	for text, want := range map[string][]int{
		"kirim ke jl melati no 12 rt 03 ya":             nil,
		"2 pcs, alamat jl melati 12":                    {2},
		"mau 9":                                         {9},
		"satu aja kak":                                  {1},
		"sepatu 42 nya 2 pasang":                        {2},
		"ukuran 42 dong":                                nil,
		"budget 440rb, 1 pasang":                        {1},
		"Dua duanya kak bisa satu satu tiap barang nya": {1, 1},
		"dua2nya":                                       nil,
		"tiga tiganya":                                  nil,
		"mau dua-duanya":                                nil,
		"nanti 2 hari lagi":                             nil,
		"sepasang aja":                                  {1},
		"harga Rp1.250.000 gimana":                      nil,
	} {
		if got := counts(text, shelf); !slices.Equal(got, want) {
			t.Errorf("%q: %v, mau %v", text, got, want)
		}
	}
	if got := shown("Stoknya tinggal 1. Totalnya Rp950.000 untuk 2 pasang, setuju?", shelf); !slices.Equal(got, []int{2}) {
		t.Errorf("jumlah yang ditulis toko: %v", got)
	}
}

func TestJumlahTidakDikarang(t *testing.T) {
	k := known{selling: shelf, said: []int{2}, free: map[int64]int{1: 14}}
	for qty, ok := range map[int]bool{1: true, 2: true, 3: false, 14: false} {
		if err := k.invented([]domain.Item{{SKUID: 1, Qty: qty}}); (err == nil) != ok {
			t.Errorf("jumlah %d: %v", qty, err)
		}
	}
	k.all = true
	if err := k.invented([]domain.Item{{SKUID: 1, Qty: 14}}); err != nil {
		t.Errorf("semua stok: %v", err)
	}
	if !k.qty(domain.Item{SKUID: 5, Qty: 1}) || k.qty(domain.Item{SKUID: 1, Qty: 1}) {
		t.Error("hanya barang satu-satunya yang jumlahnya sudah pasti 1")
	}
}

func TestSemuaProdukYangDisebutTercatat(t *testing.T) {
	has := func(ids ...int64) func(int64) bool { return func(id int64) bool { return slices.Contains(ids, id) } }
	for _, c := range []struct {
		last, reply string
		has         func(int64) bool
		want        int
	}{
		{"mau sepatu dan stiker", "", has(3), 1},                          // sepatunya yang mana?
		{"mau sepatu dan stiker", "Sepatunya mau 41 atau 42?", has(3), 0}, // sudah ditanyakan
		{"mau stiker sama stiker hologram", "", has(3, 4), 0},
		{"mau stiker sama stiker hologram", "", has(3), 1},
		{"batal stikernya, sepatu 42 aja dan kirim", "", has(1), 0},
		{"stiker 2 dan kirim ke rumah ya", "", has(3), 0},
		{"mau stiker", "", has(), 0}, // hanya satu: ditangani pemeriksaan lain
	} {
		if got := left(shelf, c.last, c.reply, c.has); len(got) != c.want {
			t.Errorf("%q: %s", c.last, describeLeft(got))
		}
	}
	if got := mentioned(shelf, "Stiker hologram tersisa 12"); len(got) != 1 || got[0].ID != 4 {
		t.Errorf("nama terpanjang harus didahulukan: %v", got)
	}
}

func TestAnalisStokTidakMenilaiHarga(t *testing.T) {
	for text, ok := range map[string]bool{
		"Stok bebas 14 unit dan tidak ada yang menunggu.": true,
		"Stok cukup, tapi harganya di bawah batas toko.":  false,
		"Sisa bersih terlalu kecil.":                      false,
		"Stok cukup untuk Rp475.000.":                     false,
	} {
		if err := stockOnly(Findings{Summary: text}); (err == nil) != ok {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestNamaMiripTidakTertukar(t *testing.T) {
	got, counted := wantedItems(shelf, "stiker 5 sama stiker hologram 2")
	if want := []packItem{{3, 5}, {4, 2}}; !counted || !slices.Equal(got, want) {
		t.Errorf("%v, mau %v", got, want)
	}
}
