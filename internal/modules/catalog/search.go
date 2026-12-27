package catalog

import (
	"cmp"
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"ai-deal-closer/internal/platform/database"
)

// Found adalah hasil pencarian produk dari kalimat buyer.
type Found struct {
	Matches []SKU // yang paling cocok lebih dulu; hanya bagian yang boleh dilihat buyer yang terisi
	// Clear: hanya satu produk yang cocok dengan semua kata yang dikenal.
	Clear bool
	// Unmatched adalah kata yang tidak ada di produk mana pun, mis. ukuran yang tidak dijual.
	Unmatched  []string
	Selling    []SKU    // semua yang dijual, urut sesuai katalog
	Categories []string // semua kategori yang dijual, untuk ditawarkan bila tidak ada yang cocok
}

var (
	wordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)
	// Harga dan jumlah bukan ciri produk.
	termsRe = regexp.MustCompile(`(?i)\brp\.?\s*[\d.,]+|\b\d[\d.,]*\s*(rb|ribu|k|jt|juta|miliar|milyar|pcs|unit|pasang|buah)\b`)
	digitRe = regexp.MustCompile(`^\d+$`)
)

// Kata yang tidak membedakan produk.
var common = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`ada adakah aja saja apa apakah apaan atau bang beli bayar berapa bisa boleh buat cari cod dan dari deh di dong dengan
		ga gak nggak enggak gan gimana halo hai hi harga harganya ini itu jadi jual jualan dijual juga ka kak kakak kalau kalo kan ke kok kita kamu lagi lain
		lihat mas masih mau mbak min minta mohon nya nih nego ok oke pagi pak pakai pesan permisi produk punya ready sama saya aku siang sis sore stok
		stoknya tanya tersedia tidak toko transfer tolong tuh ukuran untuk warna ya yang yg yuk malam selamat barang jenis tipe model kode order
		tentang info detail kasih kurang murah lebih cuma satu dua tiga`) {
		m[w] = true
	}
	return m
}()

func words(s string) []string { return wordRe.FindAllString(strings.ToLower(s), -1) }

func queryWords(q string) (out []string) {
	for _, w := range words(termsRe.ReplaceAllString(q, " ")) {
		if len(w) > 5 {
			w = strings.TrimSuffix(w, "nya")
		}
		if !common[w] && len(w) > 1 && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// weight adalah kuatnya satu kata menunjuk ke produk; 0 berarti tidak ada.
func weight(w string, names, details []string) int {
	if slices.Contains(names, w) {
		return 3
	}
	if len(w) >= 3 && !digitRe.MatchString(w) && slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, w) }) {
		return 2
	}
	if slices.Contains(details, w) {
		return 1
	}
	return 0
}

// Search mencari produk yang dijual. Yang dihitung lebih dulu adalah berapa kata
// buyer yang cocok, lalu di mana kata itu ditemukan.
func (s *Store) Search(ctx context.Context, query string) (f Found, err error) {
	type row struct {
		SKU
		attrs string
	}
	rows, err := database.List(ctx, s.db, func(r *row) []any {
		return []any{&r.ID, &r.Code, &r.Name, &r.Kind, &r.Category, &r.Description, &r.attrs, &r.Mandate.ListPrice}
	}, `SELECT s.id, s.code, s.name, s.kind, s.category, s.description, s.attributes, m.list_price
		FROM skus s JOIN mandates m ON m.sku_id = s.id WHERE s.store_id = ? AND s.archived = 0 ORDER BY s.id`, s.id)
	if err != nil {
		return f, err
	}
	type hit struct {
		SKU
		covered, score int
	}
	asked := queryWords(query)
	known := map[string]bool{}
	var hits []hit
	for _, r := range rows {
		if err := json.Unmarshal([]byte(r.attrs), &r.Attributes); err != nil {
			return f, err
		}
		f.Selling = append(f.Selling, r.SKU)
		if r.Category != "" && !slices.Contains(f.Categories, r.Category) {
			f.Categories = append(f.Categories, r.Category)
		}
		names := words(r.Name + " " + r.Code + " " + r.Category)
		for _, a := range r.Attributes {
			names = append(names, words(a.Value)...)
		}
		details := words(r.Description)
		h := hit{SKU: r.SKU}
		for _, w := range asked {
			if n := weight(w, names, details); n > 0 {
				known[w] = true
				h.covered++
				h.score += n
			}
		}
		if h.covered > 0 {
			hits = append(hits, h)
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Or(b.covered-a.covered, b.score-a.score) })
	size := false // buyer menyebut ukuran yang tidak dijual sama sekali
	for _, w := range asked {
		if !known[w] {
			f.Unmatched = append(f.Unmatched, w)
			size = size || len(w) == 2 && digitRe.MatchString(w)
		}
	}
	for _, h := range hits {
		if h.covered == hits[0].covered {
			f.Matches = append(f.Matches, h.SKU)
		}
	}
	f.Clear = len(hits) > 0 && !size && hits[0].covered == len(known) &&
		(len(hits) == 1 || hits[1].covered < hits[0].covered || hits[1].score < hits[0].score)
	return f, nil
}

// Selling adalah jumlah produk yang sedang dijual.
func (s *Store) Selling(ctx context.Context) (n int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM skus WHERE store_id = ? AND archived = 0`, s.id).Scan(&n)
	return n, err
}
