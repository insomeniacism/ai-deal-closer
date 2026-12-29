package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/internal/modules/catalog"
)

// maxListed membatasi daftar produk yang selalu dibaca model; toko yang lebih
// besar tetap mencari dengan search_products.
const maxListed = 25

// storefront adalah daftar produk toko untuk model, beserta harga yang boleh
// disebut langsung. Tanpa ini model hanya tahu kategori dan menjawab mengambang.
func (e *Engine) storefront(ctx context.Context) (text string, prices []domain.Rupiah, err error) {
	f, err := e.cfg.Catalog.Search(ctx, "")
	if err != nil || len(f.Selling) == 0 {
		return "", nil, err
	}
	free, err := e.cfg.Deals.Levels(ctx)
	if err != nil {
		return "", nil, err
	}
	var b strings.Builder
	b.WriteString("\n\nYang dijual toko ini (resmi dari server, boleh disebut langsung):")
	for _, s := range f.Selling[:min(len(f.Selling), maxListed)] {
		fmt.Fprintf(&b, "\n- product_id %d: %s, %s%s", s.ID, s.Name, s.Mandate.ListPrice, stockNote(s, free[s.ID]))
		prices = append(prices, s.Mandate.ListPrice)
	}
	if n := len(f.Selling) - maxListed; n > 0 {
		fmt.Fprintf(&b, "\n- dan %d produk lain, cari dengan search_products", n)
	}
	return b.String(), prices, nil
}

func stockNote(s catalog.SKU, free int) string {
	switch {
	case s.Kind == catalog.Service:
		return " (jasa)"
	case free <= 0:
		return " (sedang habis)"
	}
	return fmt.Sprintf(" (stok %d)", free)
}

// asksOwnerRe mengenali jawaban yang menjanjikan kabar dari admin atau owner.
var asksOwnerRe = regexp.MustCompile(`(?i)\b(admin|owner|pemilik|tim)\b[^.!?\n]*\b(konfirmasi\w*|mengonfirmasi\w*|kabari|mengabari|kabarin|jawab|menjawab|cek|bantu|membantu|hubungi|menghubungi)\b` +
	`|\b(tanya\w*|konfirmasi\w*|cek\w*|pastikan|pastiin|teruskan|minta\w*|meminta\w*|persetujuan|izin|ajukan|sampaikan|balasan|jawaban|kabar)\b[^.!?\n]*\b(admin|owner|pemilik|tim)\b`)

// readProduct melaporkan bahwa keterangan produk sudah dibaca di giliran ini.
func readProduct(ms []llm.Message, skuID int64) bool {
	return slices.ContainsFunc(ms, func(m llm.Message) bool {
		return m.Role == llm.Tool && (m.Name == "choose_product" || m.Name == "search_products" || m.Name == "get_deal_context" && skuID != 0)
	})
}

// noteForOwner meneruskan pertanyaan terakhir buyer ke owner. Server yang
// mencatat, bukan model, jadi janji agen selalu sampai.
func (e *Engine) noteForOwner(ctx context.Context, convID int64) error {
	q, err := e.cfg.Chats.LastSaid(ctx, convID, "buyer")
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return e.cfg.Chats.AskOwner(ctx, convID, q)
}

var (
	noDealRe   = regexp.MustCompile(`(?i)\bharga(nya)?( sudah| masih)? (tetap|pas|mati|final)\b|\b(tidak|belum|nggak|gak|ga) (ada diskon|(bisa|dapat) (kurang|diskon|didiskon|nego|turun|diturunkan))\b|\bdiskon\b[^.!?\n]*\b(admin|owner)\b`)
	fixedRe    = regexp.MustCompile(`(?i)\bpaling (pas|rendah|murah|mentok)\b|\bharga terbaik\b|\bharga(nya)? pasnya\b|\b(sudah|udah) (harga(nya)? )?pas\b|\bmentok\b`)
	cheaperRe  = regexp.MustCompile(`(?i)\b(diskon\w*|nego\w*|kemahalan|mahal\w*|miring\w*|(di)?murahin|korting|kurangi\w*|kurangin|turunin|potongan|lebih murah|murah dikit|(bisa|boleh) (di ?)?(kurang|turun))\b`)
	askPriceRe = regexp.MustCompile(`(?i)\b(berapa|brp)\b`)
	wantRe     = regexp.MustCompile(`(?i)\b(mau (deh|beli|pesan|order|ambil|yang|1|satu)|jadi|ambil|beli|pesan|order|gas|deal|setuju|tf|transfer|cod)\b`)
	// "mau", "mau deh", dan "mau 3" juga berarti jadi membeli.
	wantOnlyRe   = regexp.MustCompile(`(?i)^\s*mau( deh| kak| dong| ya| banget)*[.! ]*$|\bmau \d{1,3}\b`)
	futureLinkRe = regexp.MustCompile(`(?i)\b(saya|kami)( akan| segera)? (buat|kirim|siap)(kan)?( \w+)? (tautan|link)`)
	payWhereRe   = regexp.MustCompile(`(?i)\b(tf|trf|transfer|bayar\w*|kirim uang)( \w+)? (ke ?mana|di ?mana|gimana|bagaimana)\b|\b(rekening|norek|no rek)\b`)
)

// saleHint mencari jawaban yang kemungkinan melepas penjualan: menolak harga
// tanpa memeriksa, mengabaikan buyer yang sudah mau, menyebut kategori saja,
// atau mengulang jawaban sebelumnya. key membedakan jenisnya.
func (e *Engine) saleHint(ctx context.Context, c conversation, reply string) (key, problem string, err error) {
	last, err := e.cfg.Chats.LastSaid(ctx, c.ID, "buyer")
	if err != nil {
		return "", "", err
	}
	f, err := e.cfg.Catalog.Search(ctx, "")
	if err != nil {
		return "", "", err
	}
	before, err := e.cfg.Chats.LastFromStore(ctx, c.ID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return "", "", err
	}
	mine, err := e.cfg.Chats.Said(ctx, c.ID, "agent")
	if err != nil {
		return "", "", err
	}
	wants := payWhereRe.MatchString(last) || (wantRe.MatchString(last) || wantOnlyRe.MatchString(last)) && !doubtRe.MatchString(last) && !paidRe.MatchString(last)
	if wantsCancel(last, before) {
		orders, err := e.unpaid(ctx, c.ID)
		if err != nil {
			return "", "", err
		}
		if len(orders) > 0 {
			return "batal", fmt.Sprintf("buyer minta pesanannya dibatalkan, padahal masih aktif. Panggil cancel_order dengan product_id %d sekarang. Bila maksudnya bukan itu, ulangi jawaban Anda", orders[len(orders)-1].SKUID), nil
		}
	}
	d, err := e.currentDemand(ctx, c)
	if err != nil {
		return "", "", err
	}
	if finished(d) {
		d = nil
	}
	// Harga dibahas dulu, baru pesanannya dicatat.
	bargains := wantsCheaper(last) && !slices.ContainsFunc(mine, asksOfferRe.MatchString)
	wants = wants && !bargains
	if items := missingItems(f.Selling, d, last, reply, before, wants); len(items) > 1 {
		b, err := json.Marshal(items)
		if err != nil {
			return "", "", err
		}
		return "paket", fmt.Sprintf("buyer tampaknya mau beberapa produk sekaligus, tapi pesanannya belum dicatat. Panggil submit_package sekarang dengan items %s dan payment transfer bila tidak disebut. Bila ia belum mau membeli, ulangi jawaban Anda", b), nil
	}
	if ms := left(f.Selling, last, reply, func(id int64) bool { return d != nil && d.Has(id) }); len(ms) > 0 {
		return "lengkap", fmt.Sprintf("buyer juga menyebut %s, tapi jawaban Anda tidak menanggapinya. Tanggapi semua produk yang ia sebut", describeLeft(ms)), nil
	}
	if text, err := e.unshown(ctx, c, reply); err != nil {
		return "", "", err
	} else if text != "" {
		return "syarat", text, nil
	}
	if d != nil && len(d.Items) > 0 && undecided(d.Status) {
		wants = false // isinya sudah dicatat; yang ditunggu tinggal harga atau persetujuan
	}
	if s := talkedProduct(f.Selling, c.SKUID, last, reply, before); s != nil && wants {
		return "produk", fmt.Sprintf("buyer tampaknya mau membeli %s, tapi pesanannya belum dibuat. Panggil choose_product dengan product_id %d, lalu submit_offer dengan harga normal atau harga yang ia minta, dan jumlah yang ia sebut. Bila jumlahnya belum ia sebut, tanyakan mau berapa. Bila ia belum mau membeli, ulangi jawaban Anda", s.Name, s.ID), nil
	}
	if c.SKUID != 0 {
		s, err := e.cfg.Catalog.Load(ctx, c.SKUID)
		if err != nil {
			return "", "", err
		}
		list := s.Mandate.ListPrice
		if d != nil && len(d.Items) > 0 {
			list = d.ListTotal()
		}
		switch {
		case d == nil && wants:
			return "beli", "buyer tampaknya sudah mau membeli, tapi pesanannya belum dibuat. Panggil submit_offer sekarang dengan harga terakhir yang dibahas dan jumlah yang ia sebut. Bila jumlahnya belum ia sebut, tanyakan mau berapa. Bila ia belum mau membeli, ulangi jawaban Anda", nil
		case d != nil && d.Status == "reserved" && d.Payment != domain.PaymentCOD && !paidRe.MatchString(last) && offersLess(last, *d, list):
			return "tawar", "buyer tampaknya menawar lagi pesanan yang belum dibayar. Bila benar, panggil submit_offer (atau submit_package) dengan harga itu. Bila angkanya bukan harga, misalnya alamat atau nomor telepon, ulangi jawaban Anda", nil
		case d != nil && d.Status == "reserved" && willSendLink(reply):
			return "tautan", "tautan bayarnya sudah terkirim di chat ini. Katakan sudah dikirim, jangan bilang akan dibuatkan", nil
		case d != nil && len(d.Items) == 0 && (d.Status == "new" || d.Status == "waitlisted") && saidQty(last) != 0 && saidQty(last) != d.Qty:
			return "jumlah", fmt.Sprintf("buyer tampaknya mengubah jumlahnya menjadi %d, padahal yang tercatat %d. Bila benar, panggil submit_offer dengan jumlah baru. Bila bukan jumlah, ulangi jawaban Anda", saidQty(last), d.Qty), nil
		case d != nil && d.Qty > 1:
			v, err := e.dealContext(ctx, c)
			if err != nil {
				return "", "", err
			}
			if said := domain.ParseAmounts(reply); v.OpenOffer != nil && slices.Contains(said, v.OpenOffer.Price) && !slices.Contains(said, v.OpenOffer.Total) {
				return "total", fmt.Sprintf("%s itu harga satuannya. Sebut juga total untuk %d, yaitu %s, supaya buyer tidak salah paham", v.OpenOffer.Price, d.Qty, v.OpenOffer.Total), nil
			}
		case d != nil && d.Status == "reserved" && d.Payment != domain.PaymentCOD && bargainRe.MatchString(last) && (noDealRe.MatchString(reply) || fixedRe.MatchString(reply) || !askPriceRe.MatchString(reply)):
			made, err := e.cfg.Deals.FinalOfferMade(ctx, d.ID)
			if err != nil {
				return "", "", err
			}
			if !made {
				return "harga", "pesanannya belum dibayar, jadi harganya masih bisa dibahas. Jangan bilang sudah pas. Bila buyer menyebut angka, panggil submit_offer dengan angka itu. Bila tidak, tanyakan maunya berapa, dan sebut pesanan yang tadi tetap berlaku", nil
			}
		case (d == nil || d.Status == "new") && bargains && len(asks(last, d, list)) == 0 && !asksOfferRe.MatchString(reply):
			return "harga", "buyer minta harga lebih murah tanpa menyebut angka. Jangan bilang tidak ada diskon atau langsung memakai harga normal. Tanggapi permintaannya dan tanyakan maunya di harga berapa, tanpa menanyakan jumlah", nil
		case d == nil && (noDealRe.MatchString(reply) || fixedRe.MatchString(reply)):
			return "harga", "Anda menolak menurunkan harga tanpa memeriksa. Bila buyer menyebut angka, panggil submit_offer dengan angka itu. Bila tidak, jangan bilang harganya tetap, tapi tanyakan maunya berapa", nil
		}
	}
	free, err := e.cfg.Deals.Levels(ctx)
	if err != nil {
		return "", "", err
	}
	if name := wronglySoldOut(f.Selling, free, reply); name != "" {
		return "habis", name + " masih ada stoknya menurut data terbaru. Jawaban lama yang bilang habis sudah tidak berlaku, jadi tawarkan produknya", nil
	}
	if onlyCategories(f, reply) {
		return "katalog", "Anda hanya menyebut kategori. Sebut nama produk dan harganya dari daftar toko, satu baris per produk", nil
	}
	if slices.ContainsFunc(mine[:min(len(mine), 8)], func(t string) bool { return sameWords(t, reply) }) {
		return "ulang", "jawaban ini sama dengan yang sudah pernah Anda kirim. Tanggapi pesan terakhir buyer dengan kalimat baru", nil
	}
	return "", "", nil
}

// sameWords membandingkan dua kalimat tanpa tanda baca dan huruf besar.
func sameWords(a, b string) bool {
	return slices.Equal(wordsRe.FindAllString(strings.ToLower(a), -1), wordsRe.FindAllString(strings.ToLower(b), -1))
}

// missingItems adalah beberapa produk yang diminta buyer tetapi belum tercatat
// di pesanan d. Kosong bila yang diminta hanya satu atau belum jelas.
func missingItems(selling []catalog.SKU, d *domain.Demand, last, reply, before string, wants bool) []packItem {
	if paidRe.MatchString(last) {
		return nil
	}
	items, counted := wantedItems(selling, last)
	if len(items) < 2 && bothRe.MatchString(last) && wants {
		if items = named(selling, before); len(items) < 2 {
			items = named(selling, reply)
		}
	} else if !wants && !counted && len(domain.ParseAmounts(last)) == 0 {
		return nil
	}
	if d != nil && !slices.ContainsFunc(items, func(p packItem) bool { return !d.Has(p.ProductID) }) {
		return nil
	}
	return items
}

var (
	soldOutRe = regexp.MustCompile(`(?i)\b(habis|kosong|sold ?out|tidak tersedia)\b`)
	clauseRe  = regexp.MustCompile(`[,;!?\n]+|\.(\s|$)`)
	// Angka besar tanpa satuan, seperti "440 aja", adalah harga.
	saidQtyRe = regexp.MustCompile(`(?i)\b(?:(\d{1,3}|satu|dua|tiga|empat|lima|enam|tujuh|delapan|sembilan|sepuluh) ?(?:pcs|pc|pasang|buah|unit|biji|potong)|(\d|satu|dua|tiga|empat|lima|enam|tujuh|delapan|sembilan|sepuluh) ?(?:aja|saja|doang))\b`)
	numbers   = []string{"", "satu", "dua", "tiga", "empat", "lima", "enam", "tujuh", "delapan", "sembilan", "sepuluh"}
)

// saidQty membaca jumlah dari pesan seperti "satu aja" atau "2 pcs"; 0 bila tidak ada.
func saidQty(text string) int {
	m := saidQtyRe.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	word := strings.ToLower(m[1] + m[2])
	if i := slices.Index(numbers, word); i > 0 {
		return i
	}
	n, _ := strconv.Atoi(word)
	return n
}

// wronglySoldOut mencari produk yang disebut habis padahal stoknya ada. Model
// kadang meniru jawabannya sendiri dari sebelum owner menambah stok.
func wronglySoldOut(selling []catalog.SKU, free map[int64]int, reply string) string {
	for _, part := range clauseRe.Split(reply, -1) {
		if !soldOutRe.MatchString(part) {
			continue
		}
		for _, s := range mentioned(selling, part) {
			if s.Kind == catalog.Service || free[s.ID] > 0 {
				return s.Name
			}
		}
	}
	return ""
}

func onlyCategories(f catalog.Found, reply string) bool {
	low, n := strings.ToLower(reply), 0
	for _, s := range f.Selling {
		if strings.Contains(low, strings.ToLower(s.Name)) {
			return false
		}
	}
	for _, k := range f.Categories {
		if strings.Contains(low, strings.ToLower(k)) {
			n++
		}
	}
	return n > 1
}

// tones adalah contoh nada per keadaan. Model cenderung menyalin contoh, jadi
// variasinya bergilir tiap balasan supaya kalimatnya tidak selalu sama.
var tones = []struct {
	in   phase
	when string
	say  []string
}{
	{phaseDeal, "Minta diskon tanpa angka", []string{
		"Harga normalnya [harga], Kak. Kakak maunya di berapa? Nanti saya coba bantu ya.",
		"Boleh nego kok, Kak. Cocoknya di harga berapa?",
		"Hehe, coba sebut dulu maunya berapa, Kak. Siapa tahu masih bisa.",
	}},
	{phaseDeal, "Tawaran terlalu rendah", []string{
		"Aduh, segitu belum dapat, Kak. Kalau [harga] pakai transfer, saya bisa proses.",
		"Maaf ya Kak, belum bisa di angka itu. Saya bisanya di [harga] kalau transfer, gimana?",
		"Wah, itu masih kejauhan, Kak. Ketemu di [harga] transfer, mau?",
	}},
	{phaseDeal, "Tawaran final", []string{
		"Maaf ya Kak, [harga] ini sudah paling pas dari kami.",
		"Mentoknya di [harga] ya, Kak. Lebih rendah lagi saya belum berani.",
		"[harga] ini sudah harga pasnya, Kak, maaf ya.",
	}},
	{phasePay, "Setelah tautan terkirim", []string{
		"Siap Kak, tautan bayarnya sudah saya kirim di atas ya. Makasih!",
		"Oke Kak, tinggal bayar lewat tautan di atas. Nanti otomatis tercatat.",
		"Beres, Kak. Tautannya ada di atas, silakan dicek ya.",
	}},
	{"", "Tidak ada di data", []string{
		"Wah, soal [hal] saya belum pegang datanya, Kak. Saya tanyakan ke admin dulu ya.",
		"Kalau [hal], saya tanyakan ke admin dulu biar tidak salah ya, Kak.",
		"[hal] belum ada di catatan saya, Kak. Saya tanya admin dulu, nanti dikabari.",
	}},
}

func toneExamples(turn int64, now phase) string {
	var b strings.Builder
	b.WriteString("\n\nContoh nada (tiru rasanya, sesuaikan kalimatnya dengan pesan pembeli):")
	for _, t := range tones {
		if t.in != "" && t.in != now {
			continue
		}
		fmt.Fprintf(&b, "\n- %s: %q", t.when, t.say[int(turn%int64(len(t.say)))])
	}
	return b.String()
}

// willSendLink: jawaban yang baru akan membuat tautan, padahal sudah terkirim.
func willSendLink(reply string) bool {
	return slices.ContainsFunc(sentenceRe.Split(reply, -1), func(s string) bool { return futureLinkRe.MatchString(s) && !doneRe.MatchString(s) })
}
