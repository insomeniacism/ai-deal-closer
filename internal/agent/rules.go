package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/internal/modules/catalog"
)

// Rules adalah negosiator berbasis aturan yang memakai kontrak yang sama dengan
// LLM. Dipakai untuk demo yang harus selalu sama, dan saat LLM tidak tersedia.
type Rules struct{}

func (Rules) Name() string { return "aturan-tetap" }

var (
	acceptRe = regexp.MustCompile(`(?i)\b(setuju|deal|oke?|okay|okey|okeh|sip|boleh|jadi|mau|ya|iya|betul|benar|bener|lanjut)\b`)
	askRe    = regexp.MustCompile(`(?i)\b(apa|apakah|berapa|kapan|mana|dimana|gimana|bagaimana|kenapa|siapa)\b`)
	refuseRe = regexp.MustCompile(`(?i)\b(tidak|nggak|enggak|gak|ga|belum|jangan|batal)\b`)
	qtyRe    = regexp.MustCompile(`(?i)\b(\d{1,3})\s*(pcs|unit|pasang|buah)\b`)
	codRe    = regexp.MustCompile(`(?i)\bcod\b`)
	bankRe   = regexp.MustCompile(`(?i)\b(transfer|tf|trf)\b`)
	// Buyer mungkin menanyakan produk lain, bukan sekadar menyebut kata yang sama.
	switchRe = regexp.MustCompile(`(?i)\b(kalau|kalo|ganti|cari|jual|ada|lihat|yang|yg|mau|sepertinya)\b`)
	calmRe   = regexp.MustCompile(`(?i)^\s*(baik|ok|oke|sip|siap|ditunggu|ya|iya)( kak| ya| deh| ditunggu)*[.! ]*$`)
	thanksRe = regexp.MustCompile(`(?i)\b(terima ?kasih|makasih|mksh|thanks?|trims)\b`)
	paidRe   = regexp.MustCompile(`(?i)\b(sudah|udah|dah|sdh)\b.*\b(bayar|dibayar|transfer|tf|lunas)\b`)
	detailRe = regexp.MustCompile(`(?i)\b(detail|info|spesifikasi|spek|deskripsi|jelaskan|keterangan|kondisi\w*|seperti apa|tentang)\b`)
)

func (Rules) Generate(_ context.Context, r llm.Request) (llm.Message, error) {
	last := r.Messages[len(r.Messages)-1]
	switch r.Tools[len(r.Tools)-1].Name {
	case submitVerdict.Name:
		var in struct {
			Text string `json:"jawaban"`
		}
		if err := json.Unmarshal([]byte(last.Text), &in); err != nil {
			return llm.Message{}, err
		}
		v := ruleVerdict(in.Text)
		return use(submitVerdict.Name, map[string]any{"ok": v.OK, "problem": v.Problem}), nil
	case submitFindings.Name:
		return analyseByRule(r.Tools[0].Name, last)
	}
	if last.Role != llm.Tool {
		m := use("set_plan", map[string]any{"steps": []map[string]string{
			{"stage": "cek", "title": "Cek kebutuhan buyer dan stok"},
			{"stage": "nego", "title": "Sepakati harga dan cara bayar sesuai mandat"},
			{"stage": "reservasi", "title": "Amankan stok"},
			{"stage": "bayar", "title": "Kirim tautan bayar"},
		}})
		m.Calls = append(m.Calls, use("get_deal_context", nil).Calls...)
		return m, nil
	}
	var res struct {
		OK   bool            `json:"ok"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(last.Text), &res); err != nil {
		return llm.Message{}, err
	}
	if !res.OK {
		return say("Maaf, permintaan itu belum bisa saya proses. Admin kami akan membantu."), nil
	}
	var d struct {
		dealView
		offerView
		offerCheck
		Decision string               `json:"decision"`
		Status   string               `json:"status"`
		Amount   domain.Rupiah        `json:"amount"`
		Total    domain.Rupiah        `json:"total"`
		PayBy    domain.PaymentMethod `json:"pay_by"`
	}
	// dealView dan offerView tidak punya nama field JSON yang sama.
	if err := json.Unmarshal(res.Data, &d); err != nil {
		return llm.Message{}, err
	}
	switch last.Name {
	case "get_deal_context":
		in := lastInbound(r.Messages)
		if in.From == "buyer" && wantsCancel(in.Text, "") && d.Deal != nil && running(d.Deal.Status) {
			return use("cancel_order", map[string]any{"product_id": d.ProductID}), nil
		}
		if text := afterDeal(d.dealView, in); text != "" {
			return say(text), nil
		}
		if in.From == "buyer" {
			if m, ok := orderSeveral(r.System, in.Text); ok {
				return m, nil
			}
		}
		if ms := mentions(shelfOf(r.System), in.Text); in.From == "buyer" && d.ProductID != 0 && (d.Deal == nil || undecided(d.Deal.Status)) &&
			len(ms) == 1 && len(ms[0].skus) == 1 && ms[0].skus[0].ID != d.ProductID && !dropRe.MatchString(in.Text) {
			return use("choose_product", map[string]any{"product_id": ms[0].skus[0].ID}), nil // "eh aku size 41 deh"
		}
		if in.From != "sistem" && (d.ProductID == 0 || d.OtherProducts > 0 && switchRe.MatchString(in.Text)) {
			return use("search_products", map[string]any{"query": in.Text}), nil
		}
		return decide(d.dealView, in), nil
	case "search_products":
		var found searchResult
		if err := json.Unmarshal(res.Data, &found); err != nil {
			return llm.Message{}, err
		}
		return afterSearch(r.Messages, found), nil
	case "choose_product":
		in := lastInbound(r.Messages)
		if lastContext(r.Messages).ProductID == 0 {
			in.Text = buyerTexts(r.Messages) // harganya mungkin sudah disebut sebelum produknya jelas
		}
		if len(domain.ParseAmounts(in.Text)) == 0 && !codRe.MatchString(in.Text) && !qtyRe.MatchString(in.Text) {
			return describe(d.dealView, in.Text), nil // baru memilih produk, belum memesan
		}
		return decide(d.dealView, in), nil
	case "submit_offer", "submit_package":
		switch {
		case d.Ask != nil && len(d.Ask.Items) > 0:
			return say(fmt.Sprintf("Bisa, Kak. Saya pastikan dulu ya: %s, total %s, bayar %s. Sudah benar?", contents(d.Ask.Items), withShipping(d.Ask.Price.String(), d.Ask.Shipping), d.Ask.Payment)), nil
		case d.Ask != nil:
			return say(fmt.Sprintf("Bisa, Kak. Saya pastikan dulu ya: %s, %d × %s, bayar %s. Sudah benar?", d.Ask.Product, d.Ask.Qty, withShipping(askedPrice(*d.Ask), d.Ask.Shipping), d.Ask.Payment)), nil
		case d.NextTool == "accept_offer" || d.NextTool == "create_payment_link":
			return use(d.NextTool, nil), nil
		case d.NextTool == "reserve_stock":
			return use("reserve_stock", nil), nil
		case d.NextTool == "request_approval":
			return use("request_approval", map[string]any{"reason": "Pembeli tetap meminta syarat ini."}), nil
		}
		return use("counteroffer", nil), nil
	case "counteroffer":
		return say("Untuk syarat itu belum bisa, Kak. Kami bisa proses " + d.offerView.String() + ". Setuju?"), nil
	case "accept_offer":
		return use("reserve_stock", nil), nil
	case "request_approval":
		switch d.Decision {
		case "approved":
			return use("reserve_stock", nil), nil
		case countered:
			return use("counteroffer", nil), nil
		}
		return say("Maaf, owner belum bisa menyetujui syarat itu."), nil
	case "reserve_stock":
		if d.Status == "reserved" {
			return use("create_payment_link", nil), nil
		}
		return say("Stoknya sedang dijanjikan ke buyer lain. Anda masuk daftar tunggu, dan tautan bayar dikirim otomatis begitu ada stok."), nil
	case "cancel_order":
		return say("Siap, Kak. Pesanannya sudah saya batalkan. Kalau nanti berminat lagi, chat saja di sini."), nil
	case "create_payment_link":
		switch {
		case d.PayBy == domain.PaymentCOD:
			return say(fmt.Sprintf("Siap, pesanannya sudah diamankan. Totalnya %s, dibayar ke kurir saat barang tiba.", d.Total)), nil
		case d.Amount < d.Total:
			return say(fmt.Sprintf("Siap, unitnya kami simpan untuk Kakak. Booking fee-nya %s, silakan bayar lewat tautan yang dikirim sistem. Sisa %s diurus dengan toko.", d.Amount, d.Total-d.Amount)), nil
		}
		return say(fmt.Sprintf("Siap, pesanannya sudah diamankan. Totalnya %s, silakan bayar lewat tautan yang dikirim sistem.", d.Amount)), nil
	}
	return llm.Message{}, fmt.Errorf("aturan untuk tool %q belum ada", last.Name)
}

// afterDeal menjawab pesan yang tidak mengubah deal: ucapan terima kasih, dan
// buyer yang menunggu atau mengaku sudah membayar.
func afterDeal(v dealView, in inbound) string {
	if v.Deal != nil && v.Deal.Status == "needs_approval" && in.From != "sistem" && calmRe.MatchString(in.Text) {
		return "Siap, Kak. Saya kabari begitu owner menjawab."
	}
	if in.From != "buyer" || len(askedPrices(in.Text, v.ListPrice)) > 0 || len(domain.ParseAmounts(in.Text)) > 0 {
		return ""
	}
	held := v.Deal != nil && v.Deal.Status == "reserved"
	short := len(strings.Fields(in.Text)) <= 6 && !strings.Contains(in.Text, "?")
	switch {
	case held && v.Deal.Payment == domain.PaymentCOD && short:
		return "Pesanan Kakak sudah kami catat dan dibayar ke kurir saat barang tiba."
	case held && paidRe.MatchString(in.Text):
		return "Pembayarannya belum tercatat di sistem kami. Begitu masuk, kami kabari otomatis di chat ini."
	case held && bargainRe.MatchString(in.Text):
		return "Boleh nego, Kak. Maunya di harga berapa? Pesanan yang tadi tetap saya simpan."
	case thanksRe.MatchString(in.Text) && short:
		return "Sama-sama, Kak."
	case held && short:
		return "Pesanan Kakak sudah kami simpan. Silakan selesaikan pembayarannya lewat tautan yang tadi dikirim."
	}
	return ""
}

// afterSearch memilih produk bila sudah pasti, dan bertanya bila belum.
func afterSearch(ms []llm.Message, res searchResult) llm.Message {
	now, in := lastContext(ms), lastInbound(ms)
	if res.Clear && res.Matches[0].ProductID != now.ProductID {
		return use("choose_product", map[string]any{"product_id": res.Matches[0].ProductID})
	}
	same := slices.ContainsFunc(res.Matches, func(p productView) bool { return p.ProductID == now.ProductID })
	if now.ProductID != 0 && (same || res.Total == 0) {
		return decide(now, in)
	}
	if all := buyerTexts(ms); now.ProductID == 0 && !res.Clear && all != in.Text && searches(ms) == 1 {
		return use("search_products", map[string]any{"query": all}) // "yang 41" menyambung pesan sebelumnya
	}
	if len(res.Matches) == 0 && offCatalogRe.MatchString(in.Text) {
		return say(textAskOwner)
	}
	var names []string
	for _, p := range res.Matches[:min(len(res.Matches), 4)] {
		n := fmt.Sprintf("%s (%s)", p.Name, p.ListPrice)
		if p.Available != nil && *p.Available == 0 {
			n = fmt.Sprintf("%s (sedang habis)", p.Name)
		}
		names = append(names, n)
	}
	sold := strings.Join(res.Selling, ", ")
	switch {
	case len(names) > 0 && res.Total > len(names):
		return say(fmt.Sprintf("Ada %d pilihan, di antaranya %s. Kakak cari yang seperti apa?", res.Total, strings.Join(names, ", ")))
	case len(names) == 1:
		return say(fmt.Sprintf("Yang mendekati ada %s. Mau yang itu?", names[0]))
	case len(names) > 1:
		return say(fmt.Sprintf("Kami punya %s. Kakak mau yang mana?", strings.Join(names, ", ")))
	case len(res.Unmatched) > 0 && sold != "":
		return say(fmt.Sprintf("Maaf, produk itu belum ada di toko kami. Yang kami jual: %s. Ada yang Kakak cari?", sold))
	case len(res.Unmatched) > 0:
		return say("Maaf, produk itu belum ada di toko kami. Ada produk lain yang Kakak cari?")
	case sold != "":
		return say(fmt.Sprintf("Halo Kak, mau cari produk apa? Kami menjual %s.", sold))
	}
	return say("Halo Kak, mau cari produk apa?")
}

// lastContext adalah hasil get_deal_context terakhir di run ini.
func lastContext(ms []llm.Message) (v dealView) {
	for _, m := range slices.Backward(ms) {
		if m.Role == llm.Tool && m.Name == "get_deal_context" {
			var res struct {
				Data *dealView `json:"data"`
			}
			res.Data = &v
			_ = json.Unmarshal([]byte(m.Text), &res) // ditulis toolResult, selalu JSON
			return v
		}
	}
	return v
}

func searches(ms []llm.Message) (n int) {
	for _, m := range slices.Backward(ms) {
		if m.Role == llm.User {
			break
		}
		if m.Role == llm.Tool && m.Name == "search_products" {
			n++
		}
	}
	return n
}

// buyerTexts menggabungkan pesan buyer, terbaru lebih dulu.
func buyerTexts(ms []llm.Message) string {
	var out []string
	for _, m := range slices.Backward(ms) {
		var in inbound
		if m.Role == llm.User && json.Unmarshal([]byte(m.Text), &in) == nil && in.From == "buyer" {
			out = append(out, in.Text)
		}
	}
	return strings.Join(out, " \n ")
}

// offCatalogRe: hal yang tidak pernah ada di katalog, jadi harus dijawab owner.
var offCatalogRe = regexp.MustCompile(`(?i)\b(ongkir|ongkos kirim|garansi|retur|refund|alamat|lokasi|jam buka|buka jam|kapan sampai|sampai kapan|berapa hari)\b`)

const textAskOwner = "Itu belum ada di data saya, Kak. Saya tanyakan dulu ke admin, ya."

// describe menjawab dari keterangan yang ditulis owner di katalog.
func describe(v dealView, asked string) llm.Message {
	low := strings.ToLower(asked)
	var facts []string
	for _, a := range v.Attributes {
		if strings.Contains(low, strings.ToLower(a.Name)) || detailRe.MatchString(asked) {
			facts = append(facts, a.Name+": "+a.Value)
		}
	}
	if len(facts) > 0 || detailRe.MatchString(asked) {
		text := v.Product + ". "
		if detailRe.MatchString(asked) && v.Description != "" {
			text += strings.TrimRight(v.Description, ". ") + ". "
		}
		if len(facts) > 0 {
			text += strings.Join(facts, ", ") + ". "
		}
		return say(text + fmt.Sprintf("Harga normalnya %s.", v.ListPrice))
	}
	if offCatalogRe.MatchString(asked) {
		return say(textAskOwner)
	}
	if v.Available != nil && *v.Available == 0 {
		return say(fmt.Sprintf("%s sedang habis dipesan. Sebutkan jumlah dan harga yang diinginkan untuk masuk daftar tunggu.", v.Product))
	}
	ask := "Mau pesan berapa, dan bayar " + payWords(v.Payments) + "?"
	if v.Kind != catalog.Goods {
		ask = "Kakak berminat? Pembayarannya lewat " + payWords(v.Payments) + "."
	}
	return say(fmt.Sprintf("%s tersedia, harga normalnya %s. %s", v.Product, v.ListPrice, ask))
}

func payWords(ps []domain.PaymentMethod) string {
	if slices.Contains(ps, domain.PaymentCOD) {
		return "transfer atau COD"
	}
	return "transfer"
}

func askedPrice(d deal) string {
	if d.Qty > 1 {
		return fmt.Sprintf("%s, total %s", d.Price, d.Price*domain.Rupiah(d.Qty))
	}
	return d.Price.String()
}

// String selalu menyebut isi dan totalnya, supaya buyer tahu untuk apa ia setuju.
func (o offerView) String() string {
	text := o.Order
	if o.Qty > 1 {
		text += fmt.Sprintf(", %s per buah", o.Price)
	}
	return fmt.Sprintf("%s, total %s, bayar %s", text, o.Total, o.Payment)
}

// normalPrice adalah harga normal yang sedang dibahas: satu produk, atau semua
// isi paketnya.
func (v dealView) normalPrice() domain.Rupiah {
	if v.Deal != nil && len(v.Deal.Items) > 0 {
		return v.Deal.ListTotal
	}
	return v.ListPrice
}

func decide(v dealView, in inbound) llm.Message {
	if in.From == "sistem" {
		if v.OpenOffer != nil {
			return use("counteroffer", nil)
		}
		if v.Deal != nil && v.Deal.Status == "new" {
			return use("reserve_stock", nil)
		}
		return say("Maaf, owner belum bisa menyetujui syarat itu.")
	}
	if codRe.MatchString(in.Text) && !slices.Contains(v.Payments, domain.PaymentCOD) {
		return say(fmt.Sprintf("Maaf, %s tidak bisa dibayar COD. Pembayarannya lewat transfer, ya.", v.Product))
	}
	if wantsCheaper(in.Text) && len(askedPrices(in.Text, v.ListPrice)) == 0 && (v.OpenOffer == nil || v.OpenOffer.Confirm) {
		return say(fmt.Sprintf("Boleh nego kok, Kak. Harga normalnya %s, Kakak maunya di harga berapa?", v.normalPrice()))
	}
	qty, price, pay := 1, v.ListPrice, domain.PaymentTransfer
	if v.Deal != nil {
		qty, price, pay = v.Deal.Qty, v.Deal.Price, v.Deal.Payment
	}
	changed := false
	if a := append(domain.ParseAmounts(in.Text), askedPrices(in.Text, v.ListPrice)...); len(a) > 0 {
		price, changed = a[0], true
	}
	if m := qtyRe.FindStringSubmatch(in.Text); m != nil {
		qty, _ = strconv.Atoi(m[1])
		changed = true
	} else if n := counts(in.Text, []catalog.SKU{{Name: v.Product}}); len(n) == 1 && n[0] > 0 && (v.Available == nil || n[0] <= *v.Available) && price != domain.Rupiah(n[0]) && !strings.Contains(in.Text, "?") {
		qty, changed = n[0], true // "mau 9", "satu aja"
	}
	switch {
	case codRe.MatchString(in.Text):
		pay, changed = domain.PaymentCOD, true
	case bankRe.MatchString(in.Text) && v.OpenOffer == nil:
		pay, changed = domain.PaymentTransfer, true
	}
	picksTransfer := v.OpenOffer != nil && v.OpenOffer.Payment == domain.PaymentTransfer && bankRe.MatchString(in.Text)
	agrees := (acceptRe.MatchString(in.Text) || picksTransfer) && !refuseRe.MatchString(in.Text) && !askRe.MatchString(in.Text) && !strings.Contains(in.Text, "?")
	if v.OpenOffer != nil {
		agrees = saysYes(in.Text)
	}
	if v.Deal != nil && len(v.Deal.Items) > 0 && undecided(v.Deal.Status) && changed {
		var items []packItem
		for _, l := range v.Deal.Items {
			items = append(items, packItem{l.ProductID, l.Qty})
		}
		return use("submit_package", map[string]any{"items": items, "total_price": price, "payment": pay})
	}
	switch {
	case changed:
		return use("submit_offer", map[string]any{"qty": qty, "price": price, "payment": pay})
	case agrees && v.OpenOffer != nil:
		return use("accept_offer", nil)
	case agrees && v.Deal == nil:
		return use("submit_offer", map[string]any{"qty": qty, "price": price, "payment": pay})
	case v.OpenOffer != nil && v.OpenOffer.Confirm:
		return say("Saya pastikan sekali lagi ya, Kak: " + v.OpenOffer.String() + ". Sudah benar?")
	case v.OpenOffer != nil:
		return say("Tawaran kami masih berlaku, Kak: " + v.OpenOffer.String() + ". Setuju?")
	}
	return describe(v, in.Text)
}

var shelfRe = regexp.MustCompile(`(?m)^- product_id (\d+): (.+), Rp`)

func shelfOf(system string) (out []catalog.SKU) {
	for _, l := range shelfRe.FindAllStringSubmatch(system, -1) {
		id, _ := strconv.ParseInt(l[1], 10, 64) // hanya digit
		out = append(out, catalog.SKU{ID: id, Name: l[2]})
	}
	return out
}

// orderSeveral mencatat pesan yang menyebut beberapa produk sekaligus. Daftar
// produknya dibaca dari petunjuk sistem, sama seperti yang dibaca LLM.
func orderSeveral(system, text string) (m llm.Message, ok bool) {
	items, counted := wantedItems(shelfOf(system), text)
	amounts := domain.ParseAmounts(text)
	if len(items) < 2 || !counted && len(amounts) == 0 && !wantRe.MatchString(text) || refuseRe.MatchString(text) {
		return m, false
	}
	pay := domain.PaymentTransfer
	if codRe.MatchString(text) {
		pay = domain.PaymentCOD
	}
	args := map[string]any{"items": items, "payment": pay}
	if len(amounts) == 1 {
		args["total_price"] = amounts[0]
	}
	return use("submit_package", args), true
}

func lastInbound(ms []llm.Message) (in inbound) {
	for i := len(ms) - 1; i >= 0; i-- {
		if ms[i].Role == llm.User && json.Unmarshal([]byte(ms[i].Text), &in) == nil && in.From != "pemeriksa" && in.From != "owner" {
			return in
		}
	}
	return in
}

func say(text string) llm.Message { return llm.Message{Role: llm.Assistant, Text: text} }

func use(name string, args map[string]any) llm.Message {
	b := []byte(`{}`)
	if args != nil {
		b, _ = json.Marshal(args) // hanya string dan angka
	}
	return llm.Message{Role: llm.Assistant, Calls: []llm.Call{{Name: name, Args: b}}}
}

func analyseByRule(tool string, last llm.Message) (llm.Message, error) {
	if last.Role != llm.Tool {
		return use(tool, nil), nil
	}
	var res struct {
		Data struct {
			economics
			stockView
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(last.Text), &res); err != nil {
		return llm.Message{}, err
	}
	f := Findings{Recommendation: "counter"}
	if tool == "get_deal_economics" {
		d := res.Data.economics
		f.Summary = fmt.Sprintf("Harga yang masih sesuai batas Anda: %s dengan pembayaran %s.", d.Alternative.Price, d.Alternative.Payment)
		f.Points = []string{fmt.Sprintf("Untung %s, harga terendah Anda %s.", d.Profit, d.MinPrice)}
		switch {
		case d.Profit <= 0:
			f.Recommendation = "reject"
		case d.Payment != domain.PaymentCOD && d.Shortfall*50 <= d.MinPrice:
			f.Recommendation = "approve"
		}
	} else {
		d := res.Data.stockView
		f.Summary = fmt.Sprintf("Stok bebas %d unit, dan tidak ada buyer lain yang menunggu.", d.Available)
		if d.OtherQty > 0 {
			f.Summary = fmt.Sprintf("Stok bebas %d unit, dan buyer lain menunggu %d unit.", d.Available, d.OtherQty)
		}
		if d.NoStock {
			f.Summary = "Jasa tidak memakai stok, jadi tidak ada unit yang diperebutkan."
		}
		f.Points = []string{fmt.Sprintf("Permintaan yang belum terpenuhi: %d unit.", d.Restock.Qty)}
		switch {
		case d.Available < d.RequestQty:
			f.Recommendation = "reject"
		case d.Available-d.OtherQty >= d.RequestQty:
			f.Recommendation = "approve"
		}
	}
	return use(submitFindings.Name, map[string]any{"recommendation": f.Recommendation, "summary": f.Summary, "points": f.Points}), nil
}
