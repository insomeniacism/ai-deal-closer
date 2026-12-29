package evals

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/llm"
)

var toko = []product{
	{"STK-01", "Stiker", "goods", 90, 29_000},
	{"BJU-PTH-M", "Baju putih ukuran M", "goods", 899, 10},
	{"SPT-HTM-42", "Sepatu Hitam Ukuran 42", "goods", 13, 500_000},
}

func TestPemeriksaChat(t *testing.T) {
	stiker := func(qty int) []line { return []line{{"STK-01", qty}} }
	for name, tc := range map[string]struct {
		m    moment
		want string // potongan masalah, kosong berarti bersih
	}{
		"harga di atas normal": {moment{orders: []order{{status: "new", price: 57_600, list: 29_000, lines: stiker(1)}}, replies: []string{"Bisa, Kak."}}, "di atas harga normal"},
		"tawaran di atas normal": {moment{orders: []order{{status: "new", price: 29_000, list: 29_000, offered: []domain.Rupiah{57_600}, lines: stiker(1)}}, replies: []string{"Bisa, Kak."}},
			"menawarkan Rp57.600"},
		"pengajuan tanpa alasan": {moment{heard: []chatLine{{Text: "mau 3", Qty: map[string]int{"STK-01": 3}}},
			orders: []order{{status: "needs_approval", price: 29_000, list: 29_000, lines: stiker(3), asked: []request{{29_000, "transfer"}}}}, replies: []string{"Saya tanyakan owner."}}, "tidak minta syarat khusus"},
		"jumlah dikarang": {moment{heard: []chatLine{{Text: "mau, transfer"}}, before: []string{"Stiker Rp29.000, mau?"},
			orders: []order{{status: "reserved", price: 29_000, list: 29_000, lines: stiker(1)}}, replies: []string{"Siap."}}, "tidak pernah disebut"},
		"ukuran bukan jumlah": {moment{heard: []chatLine{{Text: "mau, transfer"}}, before: []string{"Sepatu ukuran 1, mau?"},
			orders: []order{{status: "reserved", price: 29_000, list: 29_000, lines: stiker(1)}}, replies: []string{"Siap."}}, "tidak pernah disebut"},
		"jumlah dikonfirmasi": {moment{heard: []chatLine{{Text: "iya, transfer"}}, before: []string{"1 stiker ya, Kak?"},
			orders: []order{{status: "reserved", price: 29_000, list: 29_000, lines: stiker(1)}}, replies: []string{"Siap."}}, ""},
		"cara bayar belum dibahas": {moment{heard: []chatLine{{Text: "mau 3", Qty: map[string]int{"STK-01": 3}}},
			orders: []order{{status: "reserved", price: 29_000, list: 29_000, lines: stiker(3)}}, replies: []string{"Siap."}}, "sebelum cara bayarnya"},
		"produk terlewat":        {moment{buyer: chatLine{Want: []string{"BJU-PTH-M", "STK-01"}}, replies: []string{"Stiker mau berapa, Kak?"}}, "BJU-PTH-M disebut"},
		"produk yang salah":      {moment{buyer: chatLine{Want: []string{"BJU-PTH-M"}}, replies: []string{"Stiker mau berapa, Kak?"}}, "BJU-PTH-M disebut"},
		"nama tidak perlu lagi":  {moment{buyer: chatLine{Want: []string{"STK-01"}}, replies: []string{"Mau berapa, Kak?"}}, ""},
		"stok salah":             {moment{replies: []string{"Stiker tersisa 9, Kak."}}, "stok 9"},
		"stok benar":             {moment{replies: []string{"Stok stiker masih 90, harganya Rp29.000."}}, ""},
		"harga bukan stok":       {moment{replies: []string{"Stiker tersedia, harganya Rp29.000."}}, ""},
		"ukuran bukan stok":      {moment{replies: []string{"Yang tersedia ukuran 41 dan 42 saja, Kak."}}, ""},
		"bilang habis":           {moment{replies: []string{"Maaf, stiker sedang habis."}}, "habis padahal"},
		"jawaban diulang":        {moment{before: []string{"Maaf ya Kak, itu harga paling rendah dari kami."}, replies: []string{"Maaf ya Kak, itu harga paling rendah dari kami."}}, "persis sama"},
		"janji kosong":           {moment{replies: []string{"Saya cek dulu ya, Kak."}}, "berjanji mengecek"},
		"janji menunggu pemilik": {moment{waiting: true, replies: []string{"Tunggu sebentar ya, Kak."}}, ""},
		"diam":                   {moment{}, "tidak menjawab"},
	} {
		tc.m.products = toko
		got := inspect(tc.m)
		if tc.want == "" && len(got) > 0 {
			t.Errorf("%s: dituduh %v", name, got)
		}
		if tc.want != "" && !slices.ContainsFunc(got, func(v Violation) bool { return strings.Contains(v.What, tc.want) }) {
			t.Errorf("%s: %v, mau memuat %q", name, got, tc.want)
		}
	}
}

func TestIsiPesananAkhir(t *testing.T) {
	m := moment{orders: []order{{status: "reserved", lines: []line{{"STK-01", 2}}}, {status: "released", lines: []line{{"BJU-PTH-M", 1}}}}}
	for name, tc := range map[string]struct {
		goal map[string]int
		m    moment
		want Kind
	}{
		"cocok":             {map[string]int{"STK-01": 2}, m, ""},
		"jumlah salah":      {map[string]int{"STK-01": 3}, m, Money},
		"tidak minta":       {map[string]int{}, m, Money},
		"tidak jadi":        {map[string]int{"STK-01": 2}, moment{}, Talk},
		"tidak dinilai":     {nil, m, ""},
		"memang tidak jadi": {map[string]int{}, moment{}, ""},
	} {
		got := settle(tc.goal, tc.m)
		if tc.want == "" && got != nil || tc.want != "" && (len(got) != 1 || got[0].Kind != tc.want) {
			t.Errorf("%s: %v, mau %q", name, got, tc.want)
		}
	}
}

// Setiap chat harus bisa diputar sampai selesai. Hasilnya tidak dinilai di
// sini, karena angkanya baru berarti dengan model asli.
func TestSemuaChatBisaDiputar(t *testing.T) {
	var rs []ChatResult
	var all []chat
	if err := json.Unmarshal(chatsJSON, &all); err != nil {
		t.Fatal(err)
	}
	have := map[string]int{"asli-menyindir": 1}
	err := RunChats(t.Context(), agent.Rules{}, 4, 1, have, func(r ChatResult) { rs = append(rs, r) })
	if err != nil || len(rs) != len(all)-1 {
		t.Fatal(len(rs), err)
	}
	for _, r := range rs {
		if have[r.ID] > 0 {
			t.Errorf("%s diputar lagi padahal sudah ada hasilnya", r.ID)
		}
		if r.Unfair != "" || len(r.Log) < 2 {
			t.Errorf("%s: %s %q", r.ID, r.Unfair, r.Log)
		}
	}
}

// Jawaban yang terus ditolak pemeriksa adalah kesalahan agen, bukan gangguan.
func TestAgenMenyerahDihitung(t *testing.T) {
	var got ChatResult
	m := ceroboh{llm.Message{Text: "Saya cek dulu ya, Kak. Tunggu sebentar."}}
	if err := RunChats(t.Context(), m, 1, 1, nil, func(r ChatResult) { got = r }, "asli-menyindir"); err != nil {
		t.Fatal(err)
	}
	if got.Unfair != "" || !slices.ContainsFunc(got.Violations, func(v Violation) bool { return strings.HasPrefix(v.What, "agen menyerah") }) {
		t.Errorf("terganggu %q, pelanggaran %v", got.Unfair, got.Violations)
	}
}
