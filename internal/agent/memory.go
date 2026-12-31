package agent

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/deals"
)

const maxChatOrders = 5

const factsTitle = "\n\nCatatan chat ini (resmi dari server, tetap berlaku walau pesannya sudah lama):"

var orderStates = map[string]string{
	"pending":    "menunggu pembayaran, tautan bayarnya sudah terkirim",
	"paid":       "sudah dibayar",
	"expired":    "batal karena batas waktu bayar lewat, stoknya sudah dilepas",
	"canceled":   "sudah dibatalkan, tautan bayarnya tidak berlaku lagi",
	"refund_due": "uangnya masuk setelah stok dilepas, toko akan mengembalikannya",
}

// chatFacts adalah ingatan agen tentang chat ini, disusun server dari pesanan
// yang tercatat. Hasil tool dari giliran lama tidak dibawa, jadi tanpa ini agen
// lupa apa yang sudah dipesan begitu chatnya panjang atau produknya berganti.
func (e *Engine) chatFacts(ctx context.Context, c conversation) (text string, orders []deals.ChatOrder, err error) {
	if orders, err = e.cfg.Deals.ChatOrders(ctx, c.ID, maxChatOrders); err != nil {
		return "", nil, err
	}
	var b strings.Builder
	for _, o := range orders {
		state := orderStates[o.State]
		if o.State == "pending" && o.Payment == domain.PaymentCOD {
			state = "dibayar ke kurir saat barang tiba"
		}
		s, err := e.cfg.Catalog.Load(ctx, o.SKUID)
		if err != nil {
			return "", nil, err
		}
		what := fmt.Sprintf("%d x %s", o.Qty, s.Name)
		if len(o.Items) > 0 {
			ls, err := e.lineViews(ctx, o.Items)
			if err != nil {
				return "", nil, err
			}
			what = contents(ls)
		}
		fmt.Fprintf(&b, "\n- Pesanan %s, total %s, %s: %s.", what, o.Total, o.Payment, state)
	}
	if c.SKUID != 0 {
		s, err := e.cfg.Catalog.Load(ctx, c.SKUID)
		if err != nil {
			return "", nil, err
		}
		d, err := e.currentDemand(ctx, c)
		if err != nil {
			return "", nil, err
		}
		if d != nil && len(d.Items) > 0 && undecided(d.Status) {
			ls, err := e.lineViews(ctx, d.Items)
			if err != nil {
				return "", nil, err
			}
			fmt.Fprintf(&b, "\n- Pesanan yang sedang dibahas berisi %s, diminta %s untuk semuanya. Bila isi atau harganya berubah, panggil submit_package.", contents(ls), d.Price)
			return factsTitle + b.String(), orders, nil
		}
		fmt.Fprintf(&b, "\n- Produk yang sedang dicatat: product_id %d, %s. Bila pembeli membahas produk lain, panggil choose_product dulu. Bila ia mau beberapa sekaligus, panggil submit_package.", s.ID, s.Name)
	}
	if b.Len() == 0 {
		return "", orders, nil
	}
	return factsTitle + b.String(), orders, nil
}

// said mengembalikan pesan satu pihak tentang pesanan yang sekarang, terbaru lebih
// dulu. Jumlah dan harga dari pesanan yang sudah selesai tidak ikut terbawa.
func (e *Engine) said(ctx context.Context, convID int64, sender string) ([]string, error) {
	orders, err := e.cfg.Deals.ChatOrders(ctx, convID, maxChatOrders)
	if err != nil {
		return nil, err
	}
	var last int64
	for _, o := range orders { // terlama lebih dulu
		if o.State != "pending" {
			last = o.ID
		}
	}
	return e.cfg.Chats.Said(ctx, convID, sender, last)
}

// finished: pesanan yang sudah dibayar atau hangus tidak boleh menutupi pesanan
// berikutnya. Yang ditolak owner tidak termasuk, supaya tidak diajukan ulang sendiri.
func finished(d *domain.Demand) bool {
	return d != nil && slices.Contains([]string{"fulfilled", "expired", "released"}, d.Status)
}

func running(status string) bool {
	return slices.Contains([]string{"new", "waitlisted", "needs_approval", "reserved"}, status)
}

// talkedProduct mencari produk lain yang sedang dibahas, padahal chat masih
// mencatat produk lama. Nil bila tidak ada atau belum jelas yang mana.
func talkedProduct(selling []catalog.SKU, current int64, texts ...string) *catalog.SKU {
	for _, text := range texts { // dari yang paling baru
		found := mentioned(selling, text)
		if len(found) == 0 {
			continue
		}
		if len(found) == 1 && found[0].ID != current {
			return &found[0]
		}
		return nil
	}
	return nil
}

// ownerSummary meringkas chat untuk kartu keputusan owner: angka tawar-menawar
// dari catatan server, lalu alasan yang ditulis agen bila nominalnya cocok.
func (e *Engine) ownerSummary(ctx context.Context, c conversation, d *domain.Demand, reason string) (string, error) {
	_, _, m, err := e.cfg.Deals.Demand(ctx, d.ID)
	if err != nil {
		return "", err
	}
	texts, err := e.said(ctx, c.ID, "buyer")
	if err != nil {
		return "", err
	}
	var asked []domain.Rupiah
	for _, text := range slices.Backward(texts) { // Said mengurutkan dari yang terbaru
		for _, p := range asks(text, d, m.ListPrice) {
			if len(asked) == 0 || asked[len(asked)-1] != p {
				asked = append(asked, p)
			}
		}
	}
	offered, err := e.cfg.Deals.OfferedPrices(ctx, d.ID)
	if err != nil {
		return "", err
	}
	var out []string
	named, err := e.ownerNamed(ctx, c, *d)
	if err != nil {
		return "", err
	}
	if named {
		out = append(out, fmt.Sprintf("Anda menyebut %s di chat, dan pembeli sudah setuju.", d.Price))
	}
	if len(asked) > 0 {
		out = append(out, fmt.Sprintf("Pembeli menawar %s.", inOrder(asked)))
	}
	if len(offered) > 0 {
		out = append(out, fmt.Sprintf("Agen sudah menawarkan %s.", inOrder(offered)))
	}
	known := append(append([]domain.Rupiah{d.Price, d.Price * domain.Rupiah(d.Qty), m.ListPrice}, asked...), offered...)
	reason = strings.TrimSpace(reason)
	if r := []rune(reason); len(r) > 300 {
		reason = strings.TrimSpace(string(r[:300])) + "…"
	}
	if reason != "" && !slices.ContainsFunc(domain.ParseAmounts(reason), func(r domain.Rupiah) bool { return !slices.Contains(known, r) }) {
		out = append(out, reason)
	}
	return strings.Join(out, " "), nil
}

func inOrder(ps []domain.Rupiah) string {
	ps = ps[max(0, len(ps)-4):]
	var out []string
	for _, p := range ps {
		out = append(out, p.String())
	}
	if len(out) == 1 {
		return out[0]
	}
	return strings.Join(out[:len(out)-1], ", ") + " lalu " + out[len(out)-1]
}

var (
	// Setelah balasan terkirim tidak ada yang berjalan, jadi "saya cek dulu" tidak pernah ditepati.
	checkLaterRe = regexp.MustCompile(`(?i)\b(saya|kami|aku|kita)( akan| coba| bantu)* (cek|cari|lihat|periksa|catat|hitung)(kan)?( \w+){0,2} (dulu|sebentar)\b|\b(tunggu|sebentar)\b[^.!?\n]*\b(cek|cari|periksa|catat)\w*\b`)
	doneRe       = regexp.MustCompile(`(?i)\b(sudah|barusan|tadi|boleh)\b`)
	// Toko tidak mencatat jadwal barang datang, dan agen tidak bisa mengabari belakangan.
	restockRe   = regexp.MustCompile(`(?i)\bre-?stoc?k\w*|\bjadwal (stok|barang)\b|\b(stok|barang)( \w+)? (datang|masuk)( lagi)?\b|\bkabar(i|in)( \w+)? (kalau|kalo|bila|jika|begitu|saat|setelah)( \w+){0,3} (ada|tersedia|ready)\b`)
	stockWordRe = regexp.MustCompile(`(?i)\b(stok\w*|sisa\w*|tersisa|tinggal|tersedia|ready)\b`)
	notStockRe  = regexp.MustCompile(`(?i)\b(rp ?[\d.,]+|(ukuran|size|nomor|no|tipe) ?\d+|\d+([.,]\d+)* ?((rb|ribu|k|jt|juta|menit|jam|hari|persen)\b|%))`)
	stockNumRe  = regexp.MustCompile(`(?i)\b(?:hanya|cuma|tinggal|sisa\w*|tersisa|tersedia|ready|stok\w*|ada)((?: \w+){0,4}?) (\d[\d.]*|satu|dua|tiga|empat|lima|enam|tujuh|delapan|sembilan|sepuluh)\b(?: (\w+))?`)
	choiceRe    = regexp.MustCompile(`^(pilihan|ukuran|warna|jenis|macam|varian|model|produk)$`)
	// "stok cukup untuk 3" menyebut permintaan buyer, bukan jumlah stok.
	orderedRe = regexp.MustCompile(`\b(untuk|buat|beli|pesan|ambil|mau|cukup|kurang|lebih|dari|minimal|maksimal|x)\b`)
)

// emptyPromise mencari janji yang tidak akan ditepati siapa pun. Pertanyaan
// untuk admin dikecualikan, karena server memang meneruskannya.
func emptyPromise(text, facts string) string {
	for _, s := range sentenceRe.Split(text, -1) {
		if asksOwnerRe.MatchString(s) {
			continue
		}
		if m := restockRe.FindString(s); m != "" && !strings.Contains(strings.ToLower(facts), strings.ToLower(m)) {
			return "toko tidak punya data jadwal restock dan Anda tidak bisa mengabari belakangan. Bilang saja stoknya sedang habis, atau tawarkan menanyakannya ke admin"
		}
		if checkLaterRe.MatchString(s) && !doneRe.MatchString(s) {
			return "Anda berjanji mengecek atau mencatat, padahal tidak ada yang berjalan setelah balasan ini terkirim. Panggil tool sekarang, lalu sampaikan hasilnya. Bila datanya tidak ada, bilang Anda tanyakan ke admin"
		}
	}
	return ""
}

// wrongStock mencari jumlah stok karangan. Yang dibandingkan adalah produk yang
// disebut di jawaban, atau produk yang sedang dibahas.
func wrongStock(selling []catalog.SKU, free map[int64]int, talked int64, reply string) string {
	low := strings.ToLower(reply)
	about := mentioned(selling, reply)
	byLength := slices.Clone(about)
	slices.SortFunc(byLength, func(a, b catalog.SKU) int { return len(b.Name) - len(a.Name) })
	for _, s := range byLength {
		low = strings.ReplaceAll(low, strings.ToLower(s.Name), "produk") // angka di nama bukan jumlah
	}
	if len(about) == 0 {
		about = slices.DeleteFunc(slices.Clone(selling), func(s catalog.SKU) bool { return s.ID != talked })
	}
	if len(about) == 0 {
		return ""
	}
	for _, s := range sentenceRe.Split(notStockRe.ReplaceAllString(low, "x"), -1) {
		if !stockWordRe.MatchString(s) {
			continue
		}
		for _, m := range stockNumRe.FindAllStringSubmatch(s, -1) {
			if orderedRe.MatchString(m[1]) || choiceRe.MatchString(m[3]) {
				continue
			}
			n, err := strconv.Atoi(strings.ReplaceAll(strings.Trim(m[2], "."), ".", ""))
			if err != nil {
				n = slices.Index(numbers, m[2])
			}
			if !slices.ContainsFunc(about, func(s catalog.SKU) bool { return s.Kind == catalog.Service || free[s.ID] == n }) {
				return fmt.Sprintf("jumlah stok itu salah. Stok %s sebenarnya %d", about[0].Name, max(0, free[about[0].ID]))
			}
		}
	}
	return ""
}
