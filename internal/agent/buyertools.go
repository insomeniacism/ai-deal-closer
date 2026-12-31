package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"regexp"
	"slices"
	"strconv"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/conversations"
	"ai-deal-closer/internal/modules/deals"
)

// Tool percakapan terikat pada satu buyer. Model tidak bisa memilih permintaan
// lain, dan hasilnya tidak memuat HPP, margin, atau batas mandat.

const noArgs = `{"type":"object","properties":{},"additionalProperties":false}`

var buyerToolDefs = []llm.ToolDef{
	{Name: "set_plan", Description: "Susun rencana deal: pilih tahap yang relevan dan beri judul singkat. Kemajuannya ditandai sistem.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"steps":{"type":"array","minItems":1,"maxItems":5,"items":{"type":"object",` +
			`"properties":{"stage":{"type":"string","enum":["cek","nego","approval","reservasi","bayar"]},"title":{"type":"string"}},` +
			`"required":["stage","title"],"additionalProperties":false}}},"required":["steps"],"additionalProperties":false}`)},
	{Name: "search_products", Description: "Cari produk toko dari kata-kata buyer: nama, warna, ukuran, atau jenis. Pakai bila produknya tidak ada di daftar atau perlu keterangan beberapa produk sekaligus.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","description":"Ciri produk yang disebut buyer, mis. sepatu hitam 41"}},` +
			`"required":["query"],"additionalProperties":false}`)},
	{Name: "choose_product", Description: "Tetapkan produk yang dibicarakan, setelah jelas mana yang dimaksud buyer. Hasilnya data lengkap produk itu.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"product_id":{"type":"integer","description":"product_id dari search_products"}},` +
			`"required":["product_id"],"additionalProperties":false}`)},
	{Name: "get_deal_context", Description: "Produk yang dibicarakan beserta keterangannya, harga normal, stok tersedia, cara bayar, dan status deal buyer ini.", Parameters: json.RawMessage(noArgs)},
	{Name: "submit_offer", Description: "Catat permintaan buyer (jumlah, harga per unit, metode bayar) dan periksa terhadap mandat owner.",
		Parameters: json.RawMessage(`{"type":"object","properties":{` +
			`"qty":{"type":"integer","minimum":1,"description":"Jumlah yang ditulis buyer. Isi 1 bila ia belum menyebutnya; server akan meminta Anda memastikannya"},` +
			`"price":{"type":"integer","description":"Harga per unit dalam rupiah utuh, mis. 470000"},` +
			`"payment":{"type":"string","enum":["transfer","cod"]}},` +
			`"required":["qty","price","payment"],"additionalProperties":false}`)},
	{Name: "submit_package", Description: "Catat permintaan beberapa produk sekaligus sebagai satu pesanan dengan satu tautan bayar, lalu periksa totalnya terhadap mandat owner. Tulis semua isinya setiap kali, termasuk yang sudah disebut sebelumnya.",
		Parameters: json.RawMessage(`{"type":"object","properties":{` +
			`"items":{"type":"array","minItems":1,"maxItems":8,"items":{"type":"object","properties":{"product_id":{"type":"integer"},"qty":{"type":"integer","minimum":1}},"required":["product_id","qty"],"additionalProperties":false}},` +
			`"total_price":{"type":"integer","description":"Harga semuanya dalam rupiah utuh bila buyer menawar. Tidak perlu diisi untuk harga normal"},` +
			`"payment":{"type":"string","enum":["transfer","cod"]}},` +
			`"required":["items","payment"],"additionalProperties":false}`)},
	{Name: "counteroffer", Description: "Buat tawaran balik yang sesuai mandat. Harga dan syaratnya ditentukan server.", Parameters: json.RawMessage(noArgs)},
	{Name: "accept_offer", Description: "Terapkan tawaran balik terbuka setelah buyer menyetujuinya.", Parameters: json.RawMessage(noArgs)},
	{Name: "request_approval", Description: "Minta persetujuan owner untuk syarat di luar mandat. Percakapan berhenti sampai owner menjawab.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"reason":{"type":"string","description":"Ringkasan untuk owner, 1-2 kalimat: apa yang diminta pembeli dan alasannya menurut chat, mis. pelanggan lama atau beli untuk hadiah. Jangan menambah hal yang tidak ia katakan."}},` +
			`"required":["reason"],"additionalProperties":false}`)},
	{Name: "reserve_stock", Description: "Minta alokasi stok. Hasil: reserved atau waitlisted.", Parameters: json.RawMessage(noArgs)},
	{Name: "create_payment_link", Description: "Buat tautan bayar untuk stok yang sudah direservasi. Sistem mengirimnya ke buyer.", Parameters: json.RawMessage(noArgs)},
	{Name: "cancel_order", Description: "Batalkan pesanan yang belum dibayar, hanya bila buyer sendiri memintanya. Stoknya dilepas dan tautan bayarnya dimatikan.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"product_id":{"type":"integer","description":"Salah satu produk di pesanan yang dibatalkan"}},` +
			`"required":["product_id"],"additionalProperties":false}`)},
}

type dealView struct {
	// ProductID 0: buyer belum jelas ingin produk yang mana.
	ProductID     int64                  `json:"product_id"`
	Product       string                 `json:"product,omitempty"`
	Kind          catalog.Kind           `json:"kind,omitempty"`
	Description   string                 `json:"description,omitempty"`
	Attributes    []catalog.Attribute    `json:"attributes,omitempty"`
	ListPrice     domain.Rupiah          `json:"list_price,omitempty"`
	BookingFee    domain.Rupiah          `json:"booking_fee,omitempty"` // yang ditagih dulu; sisanya diurus toko
	Available     *int                   `json:"available,omitempty"`   // kosong untuk jasa
	Payments      []domain.PaymentMethod `json:"payment_methods,omitempty"`
	OtherProducts int                    `json:"other_products"` // produk lain yang juga dijual
	Deal          *deal                  `json:"deal,omitempty"`
	OpenOffer     *offerView             `json:"open_offer,omitempty"`
	// Held adalah pesanan belum dibayar yang sedang ditawar ulang. Masih berlaku
	// sampai syarat barunya disepakati.
	Held     *deal  `json:"current_order,omitempty"`
	LinkSent bool   `json:"payment_link_sent"`
	HasPlan  bool   `json:"has_plan"`
	Hint     string `json:"hint"` // langkah yang masuk akal dari keadaan ini
}

type deal struct {
	Product string               `json:"product,omitempty"` // hanya saat memastikan syarat
	Qty     int                  `json:"qty"`
	Price   domain.Rupiah        `json:"price"`
	Payment domain.PaymentMethod `json:"payment"`
	Status  string               `json:"status"`
	// Items terisi bila isinya beberapa produk; price adalah harga semuanya.
	Items     []lineView    `json:"items,omitempty"`
	ListTotal domain.Rupiah `json:"normal_total,omitempty"`
	Shipping  bool          `json:"shipping_not_included,omitempty"` // barang dikirim, dan ongkirnya dibayar terpisah
}

type offerView struct {
	Price   domain.Rupiah        `json:"price"`
	Payment domain.PaymentMethod `json:"payment"`
	Final   bool                 `json:"final"`
	Qty     int                  `json:"qty,omitempty"`
	Total   domain.Rupiah        `json:"total_price,omitempty"`        // harga dikali jumlah
	Confirm bool                 `json:"needs_confirmation,omitempty"` // harga buyer sendiri, tinggal ia iyakan
	Order   string               `json:"order,omitempty"`              // isi pesanannya, mis. "1 x Stiker"
}

func (e *Engine) viewOffer(ctx context.Context, o domain.Offer, d domain.Demand) (offerView, error) {
	ls, err := e.lineViews(ctx, d.Lines())
	return offerView{o.Price, o.Payment, o.Final, d.Qty, o.Price * domain.Rupiah(d.Qty), o.Confirm, contents(ls)}, err
}

// acceptedOffer dan approvalResult menyertakan next_tool: langkah yang harus
// dijalankan sebelum model boleh menjawab buyer (lihat requiredTool).
type acceptedOffer struct {
	offerView
	NextTool string `json:"next_tool"`
}

type approvalResult struct {
	Decision string `json:"decision"`
	NextTool string `json:"next_tool,omitempty"`
}

type offerCheck struct {
	WithinMandate  bool   `json:"within_mandate"`
	FinalOfferMade bool   `json:"final_offer_made"` // tawaran terendah sudah pernah dikirim
	NextTool       string `json:"next_tool,omitempty"`
	Ask            *deal  `json:"confirm_with_buyer,omitempty"` // yang harus diiyakan buyer sebelum stok ditahan
	Step           string `json:"next_step,omitempty"`
}

const confirmHint = "Harganya bisa. Ulangi nama produk, jumlah, harga, dan cara bayarnya dalam satu kalimat, lalu tanyakan apakah sudah benar. Jangan bilang pesanan sudah dibuat. Bila ia mengiyakan, panggil accept_offer."

// callBuyerTool menjalankan satu panggilan model. approvalID tidak nol berarti
// percakapan harus menunggu owner. Error yang dikembalikan hanya kegagalan
// sistem; kesalahan argumen atau aturan bisnis menjadi hasil tool untuk model.
func (e *Engine) callBuyerTool(ctx context.Context, c conversation, call llm.Call, times int) (m llm.Message, approvalID int64, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	// Owner bisa mengambil alih saat model sedang berpikir.
	if now, err := e.cfg.Chats.Load(ctx, c.ID); err != nil {
		return m, 0, err
	} else if now.OwnerHandles {
		return m, 0, conversations.ErrRunClosed
	} else {
		c = now // produknya bisa berganti di tengah run
	}
	start := time.Now()
	var v any
	var terr error
	// get_deal_context wajar diulang setelah keadaan berubah.
	if times > maxRepeats && !slices.Contains([]string{"get_deal_context", "choose_product"}, call.Name) {
		terr = fmt.Errorf("%w: panggilan yang sama sudah diulang %d kali, ganti cara atau jawab buyer", domain.ErrInvalidState, times)
	} else {
		v, terr = e.buyerTool(ctx, c, call)
	}
	if terr == nil {
		terr = e.progress(ctx, c.ID, call.Name, v)
	}
	if id, ok := v.(approvalWait); ok && terr == nil {
		approvalID = int64(id)
	}
	if err := e.record(ctx, "agent", "chat:"+call.Name, call.Args, v, terr, time.Since(start)); err != nil {
		return m, 0, err
	}
	if terr != nil && !isRuleError(terr) {
		log.Printf("tool %s: %v", call.Name, terr)
		terr = errors.New("gangguan sistem, coba lagi atau teruskan ke admin")
	}
	m, err = toolResult(call, v, terr)
	return m, approvalID, err
}

type approvalWait int64

var errArgs = errors.New("argumen tool tidak valid")

func isRuleError(err error) bool {
	for _, t := range []error{errArgs, domain.ErrInvalidInput, domain.ErrInvalidState, domain.ErrInsufficientStock, domain.ErrOutsideMandate} {
		if errors.Is(err, t) {
			return true
		}
	}
	return false
}

func decodeArgs(raw json.RawMessage, v any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage(`{}`)
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("%w: %v", errArgs, err)
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("%w: ada data berlebih", errArgs)
	}
	return nil
}

func (e *Engine) buyerTool(ctx context.Context, c conversation, tc llm.Call) (any, error) {
	var in struct {
		Qty     int                  `json:"qty"`
		Price   domain.Rupiah        `json:"price"`
		Payment domain.PaymentMethod `json:"payment"`
	}
	var why struct {
		Reason string `json:"reason"`
	}
	var plan struct {
		Steps []struct {
			Stage string `json:"stage"`
			Title string `json:"title"`
		} `json:"steps"`
	}
	var search struct {
		Query string `json:"query"`
	}
	var choice struct {
		ProductID int64 `json:"product_id"`
	}
	var pack packOrder
	var target any = &struct{}{}
	switch tc.Name {
	case "submit_offer":
		target = &in
	case "submit_package":
		target = &pack
	case "request_approval":
		target = &why
	case "search_products":
		target = &search
	case "choose_product", "cancel_order":
		target = &choice
	case "set_plan":
		target = &plan
	case "get_deal_context", "counteroffer", "accept_offer", "reserve_stock", "create_payment_link":
	default:
		return nil, fmt.Errorf("%w: tool %q tidak ada", errArgs, tc.Name)
	}
	if err := decodeArgs(tc.Args, target); err != nil {
		return nil, err
	}
	switch tc.Name {
	case "get_deal_context":
		return e.dealContext(ctx, c)
	case "search_products":
		return e.searchProducts(ctx, search.Query)
	case "choose_product":
		return e.chooseProduct(ctx, c, choice.ProductID)
	case "submit_package":
		return e.submitPackage(ctx, c, pack)
	case "cancel_order":
		return e.cancelOrder(ctx, c, choice.ProductID)
	}
	if tc.Name == "set_plan" {
		var steps []planStep
		for _, s := range plan.Steps {
			steps = append(steps, planStep{Stage: s.Stage, Title: s.Title})
		}
		return e.setPlan(ctx, c.ID, steps)
	}
	if c.SKUID == 0 {
		return nil, fmt.Errorf("%w: produknya belum jelas, gunakan search_products lalu choose_product dulu", domain.ErrInvalidState)
	}
	d, err := e.currentDemand(ctx, c)
	if err != nil {
		return nil, err
	}
	if tc.Name == "submit_offer" {
		if d != nil && len(d.Items) > 0 && running(d.Status) {
			return nil, fmt.Errorf("%w: yang sedang dicatat berisi beberapa produk. Pakai submit_package dengan semua isi dan total terbarunya, atau dengan satu isi bila buyer hanya jadi membeli satu produk", domain.ErrInvalidState)
		}
		s, err := e.cfg.Catalog.Load(ctx, c.SKUID)
		if err != nil {
			return nil, err
		}
		in.Price = fullPrice(in.Price, s.Mandate.ListPrice)
		lines := []domain.Item{{SKUID: c.SKUID, Qty: in.Qty}}
		k, err := e.known(ctx, c)
		if err != nil {
			return nil, err
		}
		if err := errors.Join(k.invented(lines), e.checkComplete(ctx, c, k, lines)); err != nil {
			return nil, err
		}
		if err := errors.Join(e.checkBuyerPrice(ctx, c, in.Qty, in.Price), e.checkBargain(ctx, c)); err != nil {
			return nil, err
		}
		return e.submitOffer(ctx, c, d, in.Qty, in.Price, in.Payment)
	}
	if d == nil {
		return nil, fmt.Errorf("%w: belum ada permintaan, gunakan submit_offer dulu", domain.ErrInvalidState)
	}
	switch tc.Name {
	case "counteroffer", "request_approval", "reserve_stock":
		if err := e.checkFreshTerms(ctx, c, d); err != nil {
			return nil, err
		}
	}
	switch tc.Name {
	case "counteroffer":
		if _, err := e.cfg.Deals.OpenOffer(ctx, d.ID); errors.Is(err, domain.ErrNotFound) {
			p, err := e.ownerPrice(ctx, c.ID, d.ID)
			if err != nil {
				return nil, err
			}
			if p > 0 {
				return nil, fmt.Errorf("%w: owner sudah menyebut %s sendiri di chat ini, jadi jangan menawar harga lain. Gunakan request_approval", domain.ErrInvalidState, p)
			}
		} else if err != nil {
			return nil, err
		}
		h, err := e.haggle(ctx, c, *d, "")
		if err != nil {
			return nil, err
		}
		if h.stuck { // tawaran lama sudah ditolak buyer, jadi lanjut ke putaran berikutnya
			if err := e.cfg.Deals.ChangeTerms(ctx, d.ID, d.Qty, d.Price, d.Payment); err != nil {
				return nil, err
			}
		}
		o, err := e.cfg.Deals.MakeOffer(ctx, d.ID)
		if err != nil {
			return nil, err
		}
		return e.viewOffer(ctx, o, *d)
	case "accept_offer":
		if err := e.checkOfferSeen(ctx, c, d); err != nil {
			return nil, err
		}
		if err := e.checkSaidYes(ctx, c, *d); err != nil {
			return nil, err
		}
		o, err := e.cfg.Deals.AcceptOffer(ctx, d.ID)
		if err != nil {
			return nil, err
		}
		view, err := e.viewOffer(ctx, o, *d)
		return acceptedOffer{view, "reserve_stock"}, err
	case "request_approval":
		if err := e.checkAgreed(ctx, c, *d); err != nil {
			return nil, err
		}
		if why.Reason, err = e.ownerSummary(ctx, c, d, why.Reason); err != nil {
			return nil, err
		}
		id, err := call[int64](ctx, e, "request_approval", approvalArg{d.ID, why.Reason})
		return approvalWait(id), err
	case "reserve_stock":
		return e.reserveForChat(ctx, c, d)
	default: // create_payment_link
		return e.linkForChat(ctx, d)
	}
}

var (
	shortPriceRe   = regexp.MustCompile(`\b(\d{2,4})(?:-?an)?\b`) // "400an" berarti sekitar 400 ribu
	bareHundredsRe = regexp.MustCompile(`(?:^|\s)(\d{3})(?:-?an)?(?:[\s,.!?]|$)`)
)

// checkBuyerPrice memastikan harga yang dicatat memang dari buyer: harga normal,
// atau nominal per unit maupun total yang pernah ia tulis. Tanpa ini model bisa
// menawar atas nama buyer.
func (e *Engine) checkBuyerPrice(ctx context.Context, c conversation, qty int, price domain.Rupiah) error {
	v, err := e.dealContext(ctx, c)
	if err != nil {
		return err
	}
	said, err := e.saidAmounts(ctx, c.ID, "buyer")
	if err != nil {
		return err
	}
	if price == v.ListPrice || contains(said, price) || (qty > 0 && contains(said, price*domain.Rupiah(qty))) {
		return nil
	}
	d, err := e.currentDemand(ctx, c)
	if err != nil {
		return err
	}
	if d != nil {
		o, err := e.cfg.Deals.OpenOffer(ctx, d.ID)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		if err == nil && o.Price == price {
			return fmt.Errorf("%w: %s adalah tawaran kita yang masih terbuka, bukan tawaran buyer. Bila ia menyetujuinya, panggil accept_offer. Bila belum, jawab pesannya", domain.ErrInvalidInput, price)
		}
	}
	return fmt.Errorf("%w: buyer tidak pernah menyebut harga %s. Jangan menawar atas namanya, tanyakan harga yang ia mau", domain.ErrInvalidInput, price)
}

// checkOfferSeen menolak penerimaan tawaran yang belum pernah dikirim ke buyer.
func (e *Engine) checkOfferSeen(ctx context.Context, c conversation, d *domain.Demand) error {
	o, err := e.cfg.Deals.OpenOffer(ctx, d.ID)
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("%w: tidak ada tawaran terbuka", domain.ErrInvalidState)
	}
	if err != nil {
		return err
	}
	// Buyer yang baru saja menyebut harga lain sedang menawar, bukan setuju.
	last, err := e.cfg.Chats.LastSaid(ctx, c.ID, "buyer")
	if err != nil {
		return err
	}
	_, _, m, err := e.cfg.Deals.Demand(ctx, d.ID)
	if err != nil {
		return err
	}
	asked := asks(last, d, m.ListPrice)
	if len(asked) > 0 && !quoted(last, *d, o.Price) {
		return fmt.Errorf("%w: buyer baru saja meminta %s, bukan menyetujui %s. Catat dengan submit_offer", domain.ErrInvalidState, asked[0], o.Price)
	}
	said, err := e.storeAmounts(ctx, c.ID)
	if err != nil {
		return err
	}
	if slices.Contains(said, o.Price) || slices.Contains(said, o.Price*domain.Rupiah(d.Qty)) {
		return nil
	}
	return fmt.Errorf("%w: buyer belum melihat tawaran %s. Sampaikan dulu dan tunggu jawabannya", domain.ErrInvalidState, o.Price)
}

// askedPrices membaca harga dari satu pesan buyer, termasuk "440 aja". Nominal
// di bawah setengah harga normal diabaikan karena biasanya ongkir atau DP.
func askedPrices(text string, list domain.Rupiah) []domain.Rupiah {
	out := domain.ParseAmounts(text)
	for _, m := range bareHundredsRe.FindAllStringSubmatch(qtyRe.ReplaceAllString(text, " "), -1) { // "100 pcs" itu jumlah
		n, _ := strconv.Atoi(m[1]) // selalu 3 digit
		out = append(out, domain.Rupiah(n)*1_000)
	}
	for i := range out {
		out[i] = fullPrice(out[i], list)
	}
	return slices.DeleteFunc(out, func(r domain.Rupiah) bool { return r*2 < list })
}

// checkFreshTerms menolak tindakan atas harga lama: harga terakhir yang disebut
// buyer harus sudah tercatat, kecuali deal memakai tawaran yang ia setujui.
func (e *Engine) checkFreshTerms(ctx context.Context, c conversation, d *domain.Demand) error {
	agreed, err := e.cfg.Deals.OfferAccepted(ctx, d.ID, d.Price)
	if err != nil || agreed {
		return err
	}
	_, _, m, err := e.cfg.Deals.Demand(ctx, d.ID)
	if err != nil {
		return err
	}
	texts, err := e.said(ctx, c.ID, "buyer")
	if err != nil {
		return err
	}
	for _, text := range texts {
		asked := asks(text, d, m.ListPrice)
		if len(asked) == 0 {
			continue
		}
		if quoted(text, *d, d.Price) {
			return nil
		}
		return fmt.Errorf("%w: permintaan terakhir buyer %s, tetapi yang tercatat %s. Panggil submit_offer dengan harga terbaru dulu",
			domain.ErrInvalidState, asked[0], d.Price)
	}
	return nil
}

// unrecordedPrice melaporkan bahwa pesan terakhir buyer berisi harga baru yang
// belum dicatat, sehingga jawaban model pasti memakai syarat lama.
func (e *Engine) unrecordedPrice(ctx context.Context, c conversation) (bool, error) {
	d, err := e.currentDemand(ctx, c)
	if finished(d) { // pesanan lama sudah selesai, harga baru berarti pesanan baru
		d = nil
	}
	if err != nil || d != nil && d.Status != "new" || c.SKUID == 0 {
		return false, err
	}
	last, err := e.cfg.Chats.LastSaid(ctx, c.ID, "buyer")
	if err != nil {
		return false, err
	}
	if d == nil { // tawaran pertama
		s, err := e.cfg.Catalog.Load(ctx, c.SKUID)
		return len(askedPrices(last, s.Mandate.ListPrice)) > 0, err
	}
	_, _, m, err := e.cfg.Deals.Demand(ctx, d.ID)
	if err != nil {
		return false, err
	}
	asked := asks(last, d, m.ListPrice)
	known := []domain.Rupiah{d.Price}
	if o, err := e.cfg.Deals.OpenOffer(ctx, d.ID); err == nil {
		known = append(known, o.Price)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return false, err
	}
	for _, k := range known {
		if quoted(last, *d, k) {
			return false, nil
		}
	}
	return len(asked) > 0, nil
}

// haggle adalah keadaan tawar-menawar saat tawaran balik kita belum dijawab setuju.
type haggle struct {
	final bool // tawaran kita sudah di batas terendah
	stuck bool // buyer mengulang harganya setelah membaca tawaran yang belum final
	owner bool // keputusan harganya diminta, atau dijanjikan, dari owner
}

var priceWordRe = regexp.MustCompile(`(?i)\brp ?\d|\b(harga\w*|persetujuan|izin|nego\w*|diskon|potongan)\b`)

// haggle membaca pesan buyer yang belum dibalas dan calon jawabannya. reply
// boleh kosong.
func (e *Engine) haggle(ctx context.Context, c conversation, d domain.Demand, reply string) (h haggle, err error) {
	o, err := e.cfg.Deals.OpenOffer(ctx, d.ID)
	if errors.Is(err, domain.ErrNotFound) || err == nil && o.Confirm {
		return h, nil
	}
	if err != nil {
		return h, err
	}
	last, err := e.cfg.Chats.Unanswered(ctx, c.ID)
	if err != nil {
		return h, err
	}
	h.final = o.Final
	wantsOwner := asksOwnerRe.MatchString(last) && !offCatalogRe.MatchString(last)
	promised := slices.ContainsFunc(sentenceRe.Split(reply, -1), func(s string) bool {
		return asksOwnerRe.MatchString(s) && !offCatalogRe.MatchString(s) && (priceWordRe.MatchString(s) || quoted(reply, d, d.Price))
	})
	h.owner = wantsOwner || promised
	if o.Final || wantsOwner || !quoted(last, d, d.Price) || quoted(last, d, o.Price) {
		return h, nil
	}
	read, err := e.storeAmounts(ctx, c.ID)
	h.stuck = contains(read, o.Price) || contains(read, o.Price*domain.Rupiah(d.Qty))
	return h, err
}

// saidAmounts mengumpulkan nominal yang pernah ditulis satu pihak di chat ini.
func (e *Engine) saidAmounts(ctx context.Context, convID int64, sender string) (out []domain.Rupiah, err error) {
	texts, err := e.said(ctx, convID, sender)
	if err != nil {
		return nil, err
	}
	for _, text := range texts {
		out = append(out, amountsIn(text)...)
	}
	return out, nil
}

// storeAmounts adalah nominal yang sudah dibaca buyer dari toko, baik ditulis
// agen maupun owner.
func (e *Engine) storeAmounts(ctx context.Context, convID int64) ([]domain.Rupiah, error) {
	a, err := e.saidAmounts(ctx, convID, "agent")
	if err != nil {
		return nil, err
	}
	b, err := e.saidAmounts(ctx, convID, "owner")
	return append(a, b...), err
}

// ownerPrice adalah harga di bawah harga normal yang terakhir disebut owner
// sendiri di chat, atau 0. Sesudah itu agen tidak boleh menawar lebih mahal;
// kesepakatannya diputuskan owner lewat kartu persetujuan.
func (e *Engine) ownerPrice(ctx context.Context, convID, demandID int64) (domain.Rupiah, error) {
	d, _, m, err := e.cfg.Deals.Demand(ctx, demandID)
	if err != nil {
		return 0, err
	}
	texts, err := e.said(ctx, convID, "owner")
	if err != nil {
		return 0, err
	}
	for _, text := range texts { // dari yang terbaru
		for _, p := range asks(text, &d, m.ListPrice) {
			if p < m.ListPrice {
				return p, nil
			}
		}
	}
	return 0, nil
}

func amountsIn(text string) []domain.Rupiah {
	out := domain.ParseAmounts(text)
	for _, m := range shortPriceRe.FindAllStringSubmatch(text, -1) { // "440 aja" berarti 440 ribu
		n, _ := strconv.Atoi(m[1]) // paling banyak 4 digit
		out = append(out, domain.Rupiah(n)*1_000)
	}
	return out
}

type productView struct {
	ProductID   int64               `json:"product_id"`
	Name        string              `json:"name"`
	Kind        catalog.Kind        `json:"kind"`
	Category    string              `json:"category,omitempty"`
	Description string              `json:"description,omitempty"`
	Attributes  []catalog.Attribute `json:"attributes,omitempty"`
	ListPrice   domain.Rupiah       `json:"list_price"`
	Available   *int                `json:"available,omitempty"` // kosong untuk jasa
}

type searchResult struct {
	Matches []productView `json:"matches"`
	Total   int           `json:"total"` // jumlah semua yang cocok, matches hanya sebagian
	// Clear: hanya satu produk yang cocok, jadi tidak perlu bertanya lagi.
	Clear      bool     `json:"clear"`
	Unmatched  []string `json:"unmatched_words,omitempty"`
	Categories []string `json:"categories,omitempty"`
	Selling    []string `json:"selling,omitempty"` // beberapa produk yang dijual, bila tidak ada yang cocok
	Hint       string   `json:"hint"`
}

const maxMatches = 6

func (e *Engine) searchProducts(ctx context.Context, query string) (any, error) {
	if len(query) > maxText {
		return nil, fmt.Errorf("%w: query terlalu panjang", errArgs)
	}
	f, err := e.cfg.Catalog.Search(ctx, query)
	if err != nil {
		return nil, err
	}
	free, err := e.cfg.Deals.Levels(ctx)
	if err != nil {
		return nil, err
	}
	r := searchResult{Matches: []productView{}, Total: len(f.Matches), Clear: f.Clear, Unmatched: f.Unmatched}
	if !f.Clear {
		// Yang masih ada stoknya ditawarkan lebih dulu.
		slices.SortStableFunc(f.Matches, func(a, b catalog.SKU) int { return min(free[b.ID], 1) - min(free[a.ID], 1) })
	}
	for _, s := range f.Matches[:min(len(f.Matches), maxMatches)] {
		p := productView{s.ID, s.Name, s.Kind, s.Category, s.Description, s.Attributes, s.Mandate.ListPrice, nil}
		if d := []rune(p.Description); len(d) > 200 {
			p.Description = string(d[:200])
		}
		if n := free[s.ID]; s.Kind != catalog.Service {
			p.Available = &n
		}
		r.Matches = append(r.Matches, p)
	}
	switch {
	case r.Clear:
		r.Hint = "Hanya satu yang cocok. Panggil choose_product."
	case r.Total > 0:
		r.Hint = "Belum jelas yang mana. Sebutkan pilihannya dan tanyakan, jangan menebak."
	default:
		r.Hint = "Tidak ada yang cocok. Katakan apa adanya, lalu sebut yang dijual."
		r.Categories = f.Categories[:min(len(f.Categories), 8)]
		for _, s := range f.Selling[:min(len(f.Selling), 8)] {
			r.Selling = append(r.Selling, fmt.Sprintf("%s (%s)", s.Name, s.Mandate.ListPrice))
		}
	}
	return r, nil
}

// chooseProduct menetapkan produk percakapan. Permintaan atas produk lama yang
// belum sepakat ditutup, supaya agen tidak menahan stok yang tidak jadi dibeli.
func (e *Engine) chooseProduct(ctx context.Context, c conversation, id int64) (any, error) {
	if id != c.SKUID {
		s, err := e.cfg.Catalog.Load(ctx, id)
		if errors.Is(err, domain.ErrNotFound) || err == nil && s.Archived {
			return nil, fmt.Errorf("%w: product_id %d tidak dijual, pakai hasil search_products", domain.ErrInvalidInput, id)
		}
		if err != nil {
			return nil, err
		}
		if err := errors.Join(e.cfg.Deals.LeaveProducts(ctx, c.ID, id), e.cfg.Chats.SetProduct(ctx, c.ID, id)); err != nil {
			return nil, err
		}
		c.SKUID = id
	}
	return e.dealContext(ctx, c)
}

func (e *Engine) submitOffer(ctx context.Context, c conversation, d *domain.Demand, qty int, price domain.Rupiah, pay domain.PaymentMethod) (any, error) {
	if qty < 1 || qty > 1_000 || price > 100_000_000_000 {
		return nil, fmt.Errorf("%w: jumlah atau harga tidak didukung", domain.ErrInvalidInput)
	}
	fresh := domain.Demand{SKUID: c.SKUID, Channel: c.Channel, Buyer: c.Buyer,
		Qty: qty, Price: price, Payment: pay, ConversationID: c.ID}
	if err := e.cfg.Payments.Check(ctx, fresh, pay); err != nil {
		return nil, err
	}
	held, err := e.heldOrder(ctx, fresh)
	if err != nil {
		return nil, err
	}
	if held.ID != 0 && sameTerms(held, fresh) {
		return e.keepHeld(ctx, c.ID)
	}
	var id int64
	switch {
	case d != nil && d.Status == "reserved" && held.ID == 0:
		return nil, errCODFixed
	case d != nil && (d.Status == "new" || d.Status == "waitlisted" || d.Status == "needs_approval"):
		id = d.ID
		if d.Qty != qty || d.Price != price || d.Payment != pay {
			if err := e.cfg.Deals.ChangeTerms(ctx, id, qty, price, pay); err != nil {
				return nil, err
			}
		}
	default: // belum ada, atau deal sebelumnya sudah selesai
		if id, err = e.cfg.Deals.AddDemand(ctx, fresh); err != nil {
			return nil, err
		}
	}
	fresh.ID = id
	return e.checkTerms(ctx, c, fresh)
}

var errCODFixed = fmt.Errorf("%w: pesanan COD yang sudah dicatat hanya bisa diubah admin. Bilang Anda sampaikan ke admin", domain.ErrInvalidState)

// checkTerms menilai syarat yang baru dicatat dan menentukan langkah berikutnya.
func (e *Engine) checkTerms(ctx context.Context, c conversation, d domain.Demand) (any, error) {
	id, qty, price := d.ID, d.Qty, d.Price
	ev, err := call[domain.Evaluation](ctx, e, "evaluate_demand", demandArg{id})
	if err != nil {
		return nil, err
	}
	made, err := e.cfg.Deals.FinalOfferMade(ctx, id)
	if err != nil {
		return nil, err
	}
	if ev.WithinMandate() {
		missing, err := e.unclear(ctx, c, d)
		if err != nil {
			return nil, err
		}
		sure, err := e.confirmed(ctx, c, d, price)
		if err != nil {
			return nil, err
		}
		if !sure || len(missing) > 0 {
			if err := e.cfg.Deals.AskConfirm(ctx, id); err != nil {
				return nil, err
			}
			ask := &deal{Qty: qty, Price: price, Payment: d.Payment, Status: "new", ListTotal: d.ListTotal()}
			if ask.Items, err = e.lineViews(ctx, d.Items); err != nil {
				return nil, err
			}
			if len(ask.Items) == 0 {
				s, err := e.cfg.Catalog.Load(ctx, d.SKUID)
				if err != nil {
					return nil, err
				}
				ask.Product = s.Name
			}
			step := confirmHint
			ships, err := e.ships(ctx, d.Lines())
			if err != nil {
				return nil, err
			}
			if ask.Shipping = ships; ships {
				step += " Sebut juga bahwa ongkir belum termasuk."
			}
			short, err := e.short(ctx, d)
			if err != nil {
				return nil, err
			}
			step += short
			offered, err := e.cfg.Deals.OfferedPrices(ctx, id)
			if err != nil {
				return nil, err
			}
			if len(offered) > 0 && slices.Min(offered) < price {
				step += fmt.Sprintf(" Harga ini lebih tinggi dari %s yang sudah kita tawarkan, jadi mungkin ia salah ketik. Sebutkan itu, dan tanyakan yang mana yang ia maksud.", slices.Min(offered))
			}
			return offerCheck{WithinMandate: true, FinalOfferMade: made, Step: step, Ask: ask}, nil
		}
		if _, err := e.cfg.Deals.OpenOffer(ctx, id); err == nil { // buyer mengiyakan rincian yang baru kita tanyakan
			return offerCheck{WithinMandate: true, FinalOfferMade: made, NextTool: "accept_offer"}, nil
		} else if !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
	}
	next := "counteroffer"
	granted, byOwner := false, domain.Rupiah(0)
	if !ev.WithinMandate() {
		if granted, err = e.cfg.Deals.TermsApproved(ctx, id); err != nil {
			return nil, err
		}
		if byOwner, err = e.ownerPrice(ctx, c.ID, id); err != nil {
			return nil, err
		}
	}
	switch {
	case ev.WithinMandate(), granted:
		next = "reserve_stock"
	case made, byOwner > 0:
		next = "request_approval"
	}
	return offerCheck{WithinMandate: ev.WithinMandate(), FinalOfferMade: made, NextTool: next}, err
}

type reservation struct {
	Status string `json:"status"`
}

// reserveForChat memakai alokasi berperingkat yang sama dengan kanal lain, jadi
// chat tidak bisa menyerobot permintaan yang lebih sehat.
func (e *Engine) reserveForChat(ctx context.Context, c conversation, d *domain.Demand) (any, error) {
	if d.Status == "reserved" {
		return reservation{"reserved"}, nil
	}
	if o, err := e.cfg.Deals.OpenOffer(ctx, d.ID); err == nil && o.Confirm {
		return nil, fmt.Errorf("%w: buyer belum mengiyakan %s. Tanyakan dulu, lalu panggil accept_offer setelah ia setuju", domain.ErrInvalidState, o.Price)
	} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	if held, err := e.heldOrder(ctx, *d); err != nil {
		return nil, err
	} else if held.ID != 0 {
		return e.replaceHeld(ctx, c, d, held)
	}
	var ds []deals.Decision
	if len(d.Items) > 0 {
		dec, err := call[deals.Decision](ctx, e, "allocate_package", demandArg{d.ID})
		if err != nil {
			return nil, err
		}
		ds = append(ds, dec)
	} else {
		all, err := call[[]deals.Decision](ctx, e, "allocate_stock", skuArg{c.SKUID})
		if err != nil {
			return nil, err
		}
		ds = all
	}
	res := reservation{}
	for _, dec := range ds {
		if dec.Demand.ID == d.ID {
			res.Status = string(dec.Outcome)
		}
	}
	if err := e.settle(ctx); err != nil {
		return nil, err
	}
	switch res.Status {
	case "":
		return nil, fmt.Errorf("%w: deal ini berstatus %s", domain.ErrInvalidState, d.Status)
	case string(deals.NeedsApproval):
		return nil, domain.ErrOutsideMandate
	}
	return res, nil
}

type linkResult struct {
	Amount domain.Rupiah        `json:"amount"` // yang ditagih sekarang; lebih kecil dari total bila booking fee
	Total  domain.Rupiah        `json:"total"`
	PayBy  domain.PaymentMethod `json:"pay_by"`
	Sent   bool                 `json:"sent_to_buyer"`
}

func (e *Engine) linkForChat(ctx context.Context, d *domain.Demand) (any, error) {
	promise, err := e.cfg.Deals.ActivePromise(ctx, d.ID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, fmt.Errorf("%w: stok belum direservasi", domain.ErrInvalidState)
	}
	if err != nil {
		return nil, err
	}
	l, err := call[PaymentLink](ctx, e, "create_payment_link", promiseArg{promise})
	if err != nil {
		return nil, err
	}
	return linkResult{l.Order.Amount, l.Order.Total, d.Payment, true}, nil
}

func (e *Engine) dealContext(ctx context.Context, c conversation) (v dealView, err error) {
	if v.OtherProducts, err = e.cfg.Catalog.Selling(ctx); err != nil {
		return v, err
	}
	if c.SKUID == 0 {
		p, err := e.loadPlan(ctx, c.ID)
		v.HasPlan = len(p) > 0
		v.Hint = "Produknya belum jelas. Bila cocok dengan satu produk di daftar, panggil choose_product. Bila buyer mau beberapa produk sekaligus, panggil submit_package. Bila belum jelas, tanyakan yang mana. Bila buyer hanya menyapa, sapa balik dan tanyakan ia mencari apa."
		return v, err
	}
	s, err := e.cfg.Catalog.Load(ctx, c.SKUID)
	if err != nil {
		return v, err
	}
	if !s.Archived {
		v.OtherProducts--
	}
	v.ProductID, v.Product, v.Kind, v.Description, v.Attributes, v.ListPrice, v.BookingFee = s.ID, s.Name, s.Kind, s.Description, s.Attributes, s.Mandate.ListPrice, s.BookingFee
	if v.Payments, err = e.cfg.Payments.List(ctx, c.Channel, s.Kind); err != nil {
		return v, err
	}
	free, err := e.cfg.Deals.Available(ctx, c.SKUID)
	if err != nil {
		return v, err
	}
	if s.Kind != catalog.Service {
		v.Available = &free
	}
	p, err := e.loadPlan(ctx, c.ID)
	if err != nil {
		return v, err
	}
	v.HasPlan = len(p) > 0
	v.Hint = "Bila buyer menyebut harga atau ingin membeli, panggil submit_offer. Bila ia mau beberapa produk sekaligus, panggil submit_package. Bila hanya bertanya, jawab saja."
	d, err := e.currentDemand(ctx, c)
	if err != nil || d == nil {
		return v, err
	}
	v.Deal = &deal{Qty: d.Qty, Price: d.Price, Payment: d.Payment, Status: d.Status, ListTotal: d.ListTotal()}
	if v.Deal.Items, err = e.lineViews(ctx, d.Items); err != nil {
		return v, err
	}
	for _, it := range d.Items { // cara bayar harus berlaku untuk semua isinya
		s, err := e.cfg.Catalog.Load(ctx, it.SKUID)
		if err != nil {
			return v, err
		}
		ps, err := e.cfg.Payments.List(ctx, c.Channel, s.Kind)
		if err != nil {
			return v, err
		}
		v.Payments = slices.DeleteFunc(v.Payments, func(p domain.PaymentMethod) bool { return !slices.Contains(ps, p) })
	}
	switch d.Status {
	case "reserved":
		v.Hint = "Pesanan sudah diamankan dan menunggu pembayaran. Bila buyer mengaku sudah membayar, jangan membenarkannya: sistem mengabari otomatis begitu uangnya masuk."
		if d.Payment != domain.PaymentCOD {
			again := "submit_offer"
			if len(d.Items) > 0 {
				again = "submit_package"
			}
			v.Hint += " Selama belum dibayar masih bisa diubah: bila ia meminta harga atau jumlah lain, panggil " + again + " dengan syarat akhirnya. Pesanan ini tetap berlaku sampai yang baru disepakati. Bila ia minta batal, panggil cancel_order. Bila ia mau produk lain, itu pesanan terpisah: panggil choose_product lalu submit_offer."
		}
	case "fulfilled":
		v.Hint = "Pesanan ini sudah dibayar. Bila buyer ingin memesan lagi, panggil submit_offer."
	}
	if d.Status == "new" {
		if ok, err := e.cfg.Deals.TermsApproved(ctx, d.ID); err != nil {
			return v, err
		} else if ok {
			v.Hint = "Owner sudah menyetujui syarat deal ini. Panggil reserve_stock sekarang, jangan meminta izin lagi."
		}
	}
	orders, err := e.cfg.Deals.DemandOrders(ctx, d.ID)
	if err != nil {
		return v, err
	}
	if undecided(d.Status) {
		held, err := e.heldOrder(ctx, *d)
		if err != nil {
			return v, err
		}
		if held.ID != 0 {
			v.Held = &deal{Qty: held.Qty, Price: held.Price, Payment: held.Payment, Status: held.Status, ListTotal: held.ListTotal()}
			if v.Held.Items, err = e.lineViews(ctx, held.Items); err != nil {
				return v, err
			}
		}
	}
	if v.LinkSent, err = e.cfg.Chats.LinkSent(ctx, orders); err != nil {
		return v, err
	}
	o, err := e.cfg.Deals.OpenOffer(ctx, d.ID)
	if errors.Is(err, domain.ErrNotFound) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	view, err := e.viewOffer(ctx, o, *d)
	if err != nil {
		return v, err
	}
	again := "submit_offer"
	if len(d.Items) > 0 {
		again = "submit_package"
	}
	v.OpenOffer = &view
	v.Hint = "Tawaran kita masih terbuka. Bila buyer setuju, panggil accept_offer. Bila buyer meminta syarat lain, panggil " + again + " dengan syarat itu."
	if o.Confirm {
		v.Hint = "Kita sedang menunggu buyer mengiyakan jumlah dan harganya. Bila ia mengiyakan, panggil accept_offer. Bila ia mengoreksi angkanya, panggil " + again + " dengan angka yang benar."
	}
	if o.Final {
		v.Hint += " Bila buyer menolak tawaran final ini atau meminta owner, panggil request_approval."
	} else if !o.Confirm {
		v.Hint += " Bila buyer bertahan di harganya, panggil counteroffer lagi. Bila ia minta ditanyakan ke owner, panggil request_approval."
	}
	return v, nil
}

// currentDemand adalah permintaan terbaru percakapan ini untuk produk yang
// sedang dibicarakan, atau nil.
func (e *Engine) currentDemand(ctx context.Context, c conversation) (*domain.Demand, error) {
	d, err := e.cfg.Deals.ChatDemand(ctx, c.ID, c.SKUID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}
