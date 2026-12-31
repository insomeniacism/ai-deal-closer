package agent

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/deals"
)

// Catatan pesanan: apa yang benar-benar sudah disebut buyer, dibaca server dari
// chat. Yang belum disebut harus ditanyakan. Model tidak boleh mengisinya
// sendiri, dan tool menolak bila ia tetap mencoba.

var (
	dozenRe = regexp.MustCompile(`(?i)\blusin\b`)
	oneOfRe = regexp.MustCompile(`(?i)\bse(pasang|buah|potong|biji|lembar)\b`)
	spanRe  = regexp.MustCompile(`(?i)\b\d+ ?(menit|jam|hari|minggu|bulan|tahun|persen)\b|\d+ ?%`)
	unitRe  = regexp.MustCompile(`(?i)^ ?(pcs|pc|unit|pasang|psg|buah|biji|potong|lembar)\b`)
	// addressRe: angka di pesan beralamat hanya jumlah bila diikuti satuannya.
	addressRe = regexp.MustCompile(`(?i)\b(jl|jln|jalan|alamat\w*|rt|rw|blok|gang|gg|kode ?pos|kec|kel|kab|desa|perum\w*)\b`)
	bigRe     = regexp.MustCompile(`(?i)\b(\d{1,4}|satu|dua|tiga|empat|lima|enam|tujuh|delapan|sembilan|sepuluh)\b`)
	placeRe   = regexp.MustCompile(`(?i)\b((ke|di|dari|sampai|depan|dalam) rumah|rumah (saya|aku|ku|kami|gw|gue|teman))\b`) // tempat, bukan produk
	dropRe    = regexp.MustCompile(`(?i)\b((ng|g|n)?gajadi|(tidak|nggak|gak|ga|gk) (jadi|usah)|batal\w*|cancel|jangan|bukan|ganti|pindah|tukar|selain)\b`)
)

// counts membaca angka yang bisa berarti jumlah. Harga, ukuran, angka di nama
// produk, "dua-duanya", dan lama waktu dilewati.
func counts(text string, selling []catalog.SKU) (out []int) {
	inName := map[string]bool{}
	for _, s := range selling {
		for _, w := range wordsRe.FindAllString(strings.ToLower(s.Name), -1) {
			inName[w] = true
		}
	}
	for _, re := range []*regexp.Regexp{notMoneyRe, notStockRe, spanRe, bothRe} {
		text = re.ReplaceAllString(text, " x ")
	}
	address := addressRe.MatchString(text)
	for _, at := range bigRe.FindAllStringIndex(text, -1) {
		w := strings.ToLower(text[at[0]:at[1]])
		if (inName[w] || address) && !unitRe.MatchString(text[at[1]:]) {
			continue
		}
		n := slices.Index(numbers, w)
		if n < 1 {
			n, _ = strconv.Atoi(w) // paling banyak 4 digit
		}
		out = append(out, n)
	}
	if oneOfRe.MatchString(text) {
		out = append(out, 1)
	}
	if dozenRe.MatchString(text) {
		out = append(out, 12)
	}
	return out
}

// shown adalah jumlah yang sudah ditulis toko bersama harga atau pertanyaan,
// mis. "1 pasang Rp475.000, setuju?". Jumlah stok tidak dihitung.
func shown(text string, selling []catalog.SKU) (out []int) {
	for _, s := range wholeSentence.FindAllString(thousandsRe.ReplaceAllString(text, "$1$2"), -1) {
		if (strings.Contains(s, "?") || rupiahRe.MatchString(s)) && !stockWordRe.MatchString(s) {
			out = append(out, counts(s, selling)...)
		} else if m := forQtyRe.FindString(s); m != "" && !stockWordRe.MatchString(s) {
			out = append(out, counts(m, nil)...) // "Itu untuk 1 pasang ya."
		}
	}
	return out
}

var (
	rupiahRe    = regexp.MustCompile(`(?i)\brp ?\d`)
	forQtyRe    = regexp.MustCompile(`(?i)\b(untuk|buat) (\d{1,3}|satu|dua|tiga|empat|lima|enam|tujuh|delapan|sembilan|sepuluh) ?(pcs|pc|unit|pasang|psg|buah|biji|potong|lembar)\b`)
	thousandsRe = regexp.MustCompile(`(\d)\.(\d{3})\b`) // titik ribuan bukan akhir kalimat
)

// known adalah yang sudah jelas dari chat ini.
type known struct {
	selling  []catalog.SKU
	free     map[int64]int
	said     []int // ditulis buyer
	shown    []int // ditulis toko dan sudah dibaca buyer
	all      bool  // buyer mau semua stoknya
	recorded domain.Demand
	held     domain.Demand
}

func (e *Engine) known(ctx context.Context, c conversation) (k known, err error) {
	f, err := e.cfg.Catalog.Search(ctx, "")
	if err != nil {
		return k, err
	}
	k.selling = f.Selling
	if k.free, err = e.cfg.Deals.Levels(ctx); err != nil {
		return k, err
	}
	for _, who := range []string{"buyer", "agent", "owner"} {
		texts, err := e.said(ctx, c.ID, who)
		if err != nil {
			return k, err
		}
		for _, t := range texts {
			if who == "buyer" {
				k.said, k.all = append(k.said, counts(t, k.selling)...), k.all || bothRe.MatchString(t)
			} else {
				k.shown = append(k.shown, shown(t, k.selling)...)
			}
		}
	}
	d, err := e.currentDemand(ctx, c)
	if err != nil || d == nil {
		return k, err
	}
	k.recorded = *d
	k.held, err = e.heldOrder(ctx, *d)
	return k, err
}

// qty melaporkan apakah jumlah satu produk berasal dari chat, bukan tebakan.
func (k known) qty(l domain.Item) bool {
	for _, s := range k.selling {
		if s.ID == l.SKUID && s.Kind == catalog.Single {
			return true // hanya ada satu
		}
	}
	return slices.Contains(k.said, l.Qty) || slices.Contains(k.shown, l.Qty) || k.all && l.Qty > 1 && k.free[l.SKUID] == l.Qty
}

// invented menolak jumlah lebih dari satu yang tidak pernah muncul di chat.
// Angka 1 boleh dicatat selagi menawar, tetapi ditanyakan sebelum disepakati.
func (k known) invented(lines []domain.Item) error {
	for _, l := range lines {
		same := func(d domain.Demand) bool { return d.ID != 0 && slices.Contains(d.Lines(), l) }
		if l.Qty > 1 && !k.qty(l) && (finished(&k.recorded) || !same(k.recorded)) && !same(k.held) {
			return fmt.Errorf("%w: buyer tidak pernah menyebut jumlah %d. Pakai jumlah yang ia tulis untuk tiap produk, atau tanyakan", domain.ErrInvalidInput, l.Qty)
		}
	}
	return nil
}

func plain(items []packItem) (out []domain.Item) {
	for _, i := range items {
		out = append(out, domain.Item{SKUID: i.ProductID, Qty: i.Qty})
	}
	return out
}

// unclear adalah hal yang belum disebut buyer untuk permintaan d: jumlah, cara bayar.
func (e *Engine) unclear(ctx context.Context, c conversation, d domain.Demand) (out []string, err error) {
	k, err := e.known(ctx, c)
	if err != nil {
		return nil, err
	}
	held := k.held
	if held.ID == 0 {
		if held, err = e.heldOrder(ctx, d); err != nil {
			return nil, err
		}
	}
	for _, l := range d.Lines() {
		if held.ID == 0 && !k.qty(domain.Item{SKUID: l.SKUID, Qty: l.Qty}) {
			out = append(out, "jumlah")
			break
		}
	}
	sure, err := e.payIsSure(ctx, c, d, held.ID != 0)
	if err != nil || sure {
		return out, err
	}
	re := saysTransferRe
	if d.Payment == domain.PaymentCOD {
		re = codRe
	}
	for _, who := range []string{"agent", "owner"} {
		texts, err := e.said(ctx, c.ID, who)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(texts, re.MatchString) {
			return out, nil // sudah dibaca buyer dan ia tetap melanjutkan
		}
	}
	return append(out, "cara bayar"), nil
}

// checkAgreed dijalankan sebelum tawaran diterapkan: buyer harus sudah membaca
// jumlah dan cara bayarnya, jadi model tidak bisa mengiyakan atas namanya.
func (e *Engine) checkAgreed(ctx context.Context, c conversation, d domain.Demand) error {
	missing, err := e.unclear(ctx, c, d)
	if err != nil || len(missing) == 0 {
		return err
	}
	return fmt.Errorf("%w: %s belum pernah disebut di chat. Tanyakan dulu ke buyer dalam satu kalimat (%s), lalu tunggu jawabannya",
		domain.ErrInvalidState, strings.Join(missing, " dan "), e.terms(ctx, d))
}

func (e *Engine) terms(ctx context.Context, d domain.Demand) string {
	ls, err := e.lineViews(ctx, d.Lines())
	if err != nil {
		return fmt.Sprintf("%s, %s", d.Price, d.Payment)
	}
	return fmt.Sprintf("%s, %s, %s", contents(ls), d.Price*domain.Rupiah(d.Qty), d.Payment)
}

// insistKey menandai panggilan yang sama persis sudah pernah ditolak di run ini.
type insistKey struct{}

// mention adalah satu hal yang disebut buyer. Lebih dari satu SKU berarti belum
// jelas yang mana.
type mention struct {
	word string // kata buyer yang cocok
	skus []catalog.SKU
}

// mentions memecah pesan seperti "sepatu dan stiker" menjadi tiap produknya.
func mentions(selling []catalog.SKU, text string) (out []mention) {
	text = placeRe.ReplaceAllString(text, " ")
	for _, part := range joinRe.Split(notMoneyRe.ReplaceAllString(text, " "), -1) {
		words := wordsRe.FindAllString(strings.ToLower(part), -1)
		best := 0
		var m mention
		for _, s := range selling {
			n, hit := 0, ""
			name := wordsRe.FindAllString(strings.ToLower(s.Name), -1)
			for _, w := range name {
				if len(w) > 1 && slices.Contains(words, w) {
					if n++; len(w) > len(hit) {
						hit = w
					}
				}
			}
			if n > 0 && n == len(name) {
				n += 100 // seluruh namanya disebut
			}
			switch {
			case n > best:
				best, m = n, mention{hit, []catalog.SKU{s}}
			case n == best && n > 0:
				m.skus = append(m.skus, s)
			}
		}
		if best > 0 && !slices.ContainsFunc(out, func(o mention) bool { return o.skus[0].ID == m.skus[0].ID }) {
			out = append(out, m)
		}
	}
	return out
}

// left adalah produk yang disebut di pesan buyer tetapi tidak ada di isi
// pesanan maupun di jawaban. Kosong bila ia hanya menyebut satu, atau sedang
// mengganti dan membatalkan.
func left(selling []catalog.SKU, last, reply string, has func(int64) bool) (out []mention) {
	ms := mentions(selling, last)
	if len(ms) < 2 || dropRe.MatchString(last) {
		return nil
	}
	low := strings.ToLower(reply)
	return slices.DeleteFunc(ms, func(m mention) bool {
		return low != "" && strings.Contains(low, m.word) || slices.ContainsFunc(m.skus, func(s catalog.SKU) bool { return has(s.ID) })
	})
}

// askLeft menyusun pertanyaan untuk produk yang tetap tidak ditanggapi model.
func (e *Engine) askLeft(ctx context.Context, c conversation, reply string) (out string, err error) {
	last, err := e.cfg.Chats.LastSaid(ctx, c.ID, "buyer")
	if err != nil {
		return "", err
	}
	f, err := e.cfg.Catalog.Search(ctx, "")
	if err != nil {
		return "", err
	}
	free, err := e.cfg.Deals.Levels(ctx)
	if err != nil {
		return "", err
	}
	d, err := e.currentDemand(ctx, c)
	if err != nil {
		return "", err
	}
	for _, m := range left(f.Selling, last, reply, func(id int64) bool { return d != nil && !finished(d) && d.Has(id) }) {
		if len(m.skus) == 1 {
			out += fmt.Sprintf(" Untuk %s, mau berapa, Kak?", m.skus[0].Name)
			continue
		}
		var names []string
		for _, s := range m.skus {
			if (s.Kind == catalog.Service || free[s.ID] > 0) && len(names) < 4 {
				names = append(names, s.Name)
			}
		}
		if len(names) == 0 {
			out += fmt.Sprintf(" Untuk %s, stoknya sedang habis, Kak.", m.word)
			continue
		}
		out += fmt.Sprintf(" Untuk %s, mau yang mana, Kak: %s?", m.word, strings.Join(names, ", "))
	}
	return out, nil
}

func describeLeft(ms []mention) string {
	var out []string
	for _, m := range ms {
		if len(m.skus) == 1 {
			out = append(out, fmt.Sprintf("%s (product_id %d)", m.skus[0].Name, m.skus[0].ID))
			continue
		}
		var names []string
		for _, s := range m.skus[:min(len(m.skus), 4)] {
			names = append(names, s.Name)
		}
		out = append(out, fmt.Sprintf("%q yang belum jelas, pilihannya %s", m.word, strings.Join(names, " atau ")))
	}
	return strings.Join(out, "; ")
}

// checkComplete menolak pencatatan yang melewatkan produk di pesan terakhir buyer.
// Kecocokan kata bisa keliru, jadi panggilan yang sama untuk kedua kalinya lolos.
func (e *Engine) checkComplete(ctx context.Context, c conversation, k known, lines []domain.Item) error {
	if insisted, _ := ctx.Value(insistKey{}).(bool); insisted {
		return nil
	}
	last, err := e.cfg.Chats.LastSaid(ctx, c.ID, "buyer")
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	orders, err := e.unpaid(ctx, c.ID)
	if err != nil {
		return err
	}
	in := func(id int64) bool {
		return slices.ContainsFunc(lines, func(l domain.Item) bool { return l.SKUID == id })
	}
	if ms := mentions(k.selling, last); len(ms) == 1 && len(ms[0].skus) == 1 && !in(ms[0].skus[0].ID) && !dropRe.MatchString(last) {
		return fmt.Errorf("%w: buyer menyebut %s, bukan produk ini. Panggil choose_product dengan produk itu dulu. Bila maksudnya bukan itu, ulangi panggilan ini", domain.ErrInvalidInput, describeLeft(ms))
	}
	missing := left(k.selling, last, "", func(id int64) bool {
		return in(id) ||
			slices.ContainsFunc(orders, func(o deals.ChatOrder) bool { return (domain.Demand{SKUID: o.SKUID, Items: o.Items}).Has(id) })
	})
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("%w: buyer juga menyebut %s. Bila semuanya jelas, pakai submit_package dengan semuanya. Bila ada yang belum jelas, tanyakan dulu dan sebut juga produk lainnya. Bila ia tidak mau membelinya, ulangi panggilan ini", domain.ErrInvalidInput, describeLeft(missing))
}

// sheet adalah catatan pesanan yang dibaca model di setiap langkah.
func (e *Engine) sheet(ctx context.Context, c conversation) (string, error) {
	last, err := e.cfg.Chats.LastSaid(ctx, c.ID, "buyer")
	if errors.Is(err, domain.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	k, err := e.known(ctx, c)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if ms := mentions(k.selling, last); len(ms) > 1 && !dropRe.MatchString(last) {
		fmt.Fprintf(&b, "\n- Pesan terakhir pembeli menyebut %d hal: %s. Tanggapi semuanya di jawaban yang sama.", len(ms), describeLeft(ms))
	}
	q, err := e.cfg.Chats.Question(ctx, c.ID)
	if err != nil {
		return "", err
	}
	if q != "" && q != last {
		fmt.Fprintf(&b, "\n- Masih menunggu jawaban admin: %q. Bila ia melanjutkan memesan sebelum dijawab, ingatkan singkat bahwa yang itu belum ada jawabannya. Jangan menjawabnya sendiri.", q)
	}
	d := k.recorded
	if d.ID == 0 || finished(&d) || d.Status == "reserved" {
		switch {
		case len(k.said) > 0 || c.SKUID == 0:
		case finished(&d):
			b.WriteString("\n- Pesanan sebelumnya sudah selesai. Bila ia memesan lagi, jangan memakai jumlah atau harga yang lama. Tanyakan mau berapa dan cara bayarnya.")
		default:
			b.WriteString("\n- Jumlah belum disebut pembeli. Tanyakan mau berapa sebelum mencatat pesanan.")
		}
		return b.String(), nil
	}
	missing, err := e.unclear(ctx, c, d)
	if err != nil {
		return "", err
	}
	if len(missing) > 0 {
		fmt.Fprintf(&b, "\n- Belum disebut pembeli: %s. Sebutkan dan pastikan saat menjawab (%s).", strings.Join(missing, " dan "), e.terms(ctx, d))
	}
	return b.String(), nil
}

// unshown memeriksa jawaban yang menyodorkan harga untuk disetujui: jumlah dan
// cara bayar yang belum pernah disebut harus tertulis di jawaban itu juga.
func (e *Engine) unshown(ctx context.Context, c conversation, reply string) (string, error) {
	d, err := e.currentDemand(ctx, c)
	if err != nil || d == nil || d.Status != "new" {
		return "", err
	}
	o, err := e.cfg.Deals.OpenOffer(ctx, d.ID)
	if errors.Is(err, domain.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	said := domain.ParseAmounts(reply)
	if !slices.Contains(said, o.Price) && !slices.Contains(said, o.Price*domain.Rupiah(d.Qty)) {
		return "", nil
	}
	missing, err := e.unclear(ctx, c, *d)
	if err != nil {
		return "", err
	}
	f, err := e.cfg.Catalog.Search(ctx, "")
	if err != nil {
		return "", err
	}
	in := shown(reply, f.Selling)
	missing = slices.DeleteFunc(missing, func(m string) bool {
		if m == "jumlah" {
			return !slices.ContainsFunc(d.Lines(), func(l domain.Item) bool { return !slices.Contains(in, l.Qty) })
		}
		return saysTransferRe.MatchString(reply) || codRe.MatchString(reply)
	})
	if len(missing) == 0 {
		return "", nil
	}
	return fmt.Sprintf("buyer belum pernah menyebut %s. Tulis juga di jawaban ini supaya ia tahu apa yang disetujui: %s", strings.Join(missing, " dan "), e.terms(ctx, *d)), nil
}

// mentioned mencari produk yang nama lengkapnya tertulis di text. Nama terpanjang
// lebih dulu, supaya "Stiker hologram" tidak ikut dihitung sebagai "Stiker".
func mentioned(selling []catalog.SKU, text string) (out []catalog.SKU) {
	low := strings.ToLower(text)
	byLength := slices.Clone(selling)
	slices.SortStableFunc(byLength, func(a, b catalog.SKU) int { return len(b.Name) - len(a.Name) })
	found := map[int64]bool{}
	for _, s := range byLength {
		if name := strings.ToLower(s.Name); strings.Contains(low, name) {
			found[s.ID], low = true, strings.ReplaceAll(low, name, "\x00")
		}
	}
	return slices.DeleteFunc(slices.Clone(selling), func(s catalog.SKU) bool { return !found[s.ID] })
}
