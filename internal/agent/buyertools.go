package agent

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/ledger"
	"ai-deal-closer/internal/llm"
)

// Tool percakapan terikat pada satu buyer. Model tidak bisa memilih permintaan
// lain, dan hasilnya tidak memuat HPP, margin, atau batas mandat.

const noArgs = `{"type":"object","properties":{},"additionalProperties":false}`

var buyerToolDefs = []llm.ToolDef{
	{Name: "set_plan", Description: "Susun rencana deal: pilih tahap yang relevan dan beri judul singkat. Kemajuannya ditandai sistem.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"steps":{"type":"array","minItems":1,"maxItems":5,"items":{"type":"object",` +
			`"properties":{"stage":{"type":"string","enum":["cek","nego","approval","reservasi","bayar"]},"title":{"type":"string"}},` +
			`"required":["stage","title"],"additionalProperties":false}}},"required":["steps"],"additionalProperties":false}`)},
	{Name: "get_deal_context", Description: "Produk, harga normal, stok tersedia, dan status deal buyer ini.", Parameters: json.RawMessage(noArgs)},
	{Name: "submit_offer", Description: "Catat permintaan buyer (jumlah, harga per unit, metode bayar) dan periksa terhadap mandat owner.",
		Parameters: json.RawMessage(`{"type":"object","properties":{` +
			`"qty":{"type":"integer","minimum":1},` +
			`"price":{"type":"integer","description":"Harga per unit dalam rupiah utuh, mis. 470000"},` +
			`"payment":{"type":"string","enum":["transfer","cod"]}},` +
			`"required":["qty","price","payment"],"additionalProperties":false}`)},
	{Name: "counteroffer", Description: "Buat tawaran balik yang sesuai mandat. Harga dan syaratnya ditentukan server.", Parameters: json.RawMessage(noArgs)},
	{Name: "accept_offer", Description: "Terapkan tawaran balik terbuka setelah buyer menyetujuinya.", Parameters: json.RawMessage(noArgs)},
	{Name: "request_approval", Description: "Minta persetujuan owner untuk syarat di luar mandat. Percakapan berhenti sampai owner menjawab.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"reason":{"type":"string","description":"Alasan singkat untuk owner"}},` +
			`"required":["reason"],"additionalProperties":false}`)},
	{Name: "reserve_stock", Description: "Minta alokasi stok. Hasil: reserved atau waitlisted.", Parameters: json.RawMessage(noArgs)},
	{Name: "create_payment_link", Description: "Buat tautan bayar untuk stok yang sudah direservasi. Sistem mengirimnya ke buyer.", Parameters: json.RawMessage(noArgs)},
}

type dealView struct {
	Product   string        `json:"product"`
	ListPrice domain.Rupiah `json:"list_price"`
	Available int           `json:"available"`
	Deal      *deal         `json:"deal,omitempty"`
	OpenOffer *offerView    `json:"open_offer,omitempty"`
	LinkSent  bool          `json:"payment_link_sent"`
	HasPlan   bool          `json:"has_plan"`
	Hint      string        `json:"hint"` // langkah yang masuk akal dari keadaan ini
}

type deal struct {
	Qty     int                  `json:"qty"`
	Price   domain.Rupiah        `json:"price"`
	Payment domain.PaymentMethod `json:"payment"`
	Status  string               `json:"status"`
}

type offerView struct {
	Price   domain.Rupiah        `json:"price"`
	Payment domain.PaymentMethod `json:"payment"`
	Final   bool                 `json:"final"`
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
	NextTool       string `json:"next_tool"`
}

// callBuyerTool menjalankan satu panggilan model. approvalID tidak nol berarti
// percakapan harus menunggu owner. Error yang dikembalikan hanya kegagalan
// sistem; kesalahan argumen atau aturan bisnis menjadi hasil tool untuk model.
func (e *Engine) callBuyerTool(ctx context.Context, c conversation, call llm.Call, times int) (m llm.Message, approvalID int64, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	start := time.Now()
	var v any
	var terr error
	// get_deal_context wajar diulang setelah keadaan berubah.
	if times > maxRepeats && call.Name != "get_deal_context" {
		terr = fmt.Errorf("%w: panggilan yang sama sudah diulang %d kali, ganti cara atau jawab buyer", ledger.ErrInvalidState, times)
	} else {
		v, terr = e.buyerTool(ctx, c, call)
	}
	if terr == nil {
		terr = e.progress(ctx, c.id, call.Name, v)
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
	for _, t := range []error{errArgs, ledger.ErrInvalidInput, ledger.ErrInvalidState, ledger.ErrInsufficientStock, ledger.ErrOutsideMandate} {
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
	var target any = &struct{}{}
	switch tc.Name {
	case "submit_offer":
		target = &in
	case "request_approval":
		target = &why
	case "set_plan":
		target = &plan
	case "get_deal_context", "counteroffer", "accept_offer", "reserve_stock", "create_payment_link":
	default:
		return nil, fmt.Errorf("%w: tool %q tidak ada", errArgs, tc.Name)
	}
	if err := decodeArgs(tc.Args, target); err != nil {
		return nil, err
	}
	if tc.Name == "get_deal_context" {
		return e.dealContext(ctx, c)
	}
	if tc.Name == "set_plan" {
		var steps []planStep
		for _, s := range plan.Steps {
			steps = append(steps, planStep{Stage: s.Stage, Title: s.Title})
		}
		return e.setPlan(ctx, c.id, steps)
	}
	d, err := e.currentDemand(ctx, c.id)
	if err != nil {
		return nil, err
	}
	if tc.Name == "submit_offer" {
		if err := e.checkBuyerPrice(ctx, c, in.Qty, in.Price); err != nil {
			return nil, err
		}
		return e.submitOffer(ctx, c, d, in.Qty, in.Price, in.Payment)
	}
	if d == nil {
		return nil, fmt.Errorf("%w: belum ada permintaan, gunakan submit_offer dulu", ledger.ErrInvalidState)
	}
	switch tc.Name {
	case "counteroffer", "request_approval", "reserve_stock":
		if err := e.checkFreshTerms(ctx, c, d); err != nil {
			return nil, err
		}
	}
	switch tc.Name {
	case "counteroffer":
		o, err := e.ledger.MakeOffer(ctx, d.ID, e.cfg.TransferFee)
		return offerView{o.Price, o.Payment, o.Final}, err
	case "accept_offer":
		if err := e.checkOfferSeen(ctx, c, d); err != nil {
			return nil, err
		}
		o, err := e.ledger.AcceptOffer(ctx, d.ID)
		return acceptedOffer{offerView{o.Price, o.Payment, o.Final}, "reserve_stock"}, err
	case "request_approval":
		if r := []rune(why.Reason); len(r) > 500 {
			why.Reason = string(r[:500])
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
	shortPriceRe   = regexp.MustCompile(`\b\d{2,4}\b`)
	bareHundredsRe = regexp.MustCompile(`(?:^|\s)\d{3}(?:\s|$)`)
)

// checkBuyerPrice memastikan harga yang dicatat memang dari buyer: harga normal,
// atau nominal per unit maupun total yang pernah ia tulis. Tanpa ini model bisa
// menawar atas nama buyer.
func (e *Engine) checkBuyerPrice(ctx context.Context, c conversation, qty int, price domain.Rupiah) error {
	v, err := e.dealContext(ctx, c)
	if err != nil {
		return err
	}
	said, err := e.saidAmounts(ctx, c.id, "buyer")
	if err != nil {
		return err
	}
	if price == v.ListPrice || slices.Contains(said, price) || (qty > 0 && slices.Contains(said, price*domain.Rupiah(qty))) {
		return nil
	}
	return fmt.Errorf("%w: buyer tidak pernah menyebut harga %s. Jangan menawar atas namanya, tanyakan harga yang ia mau", ledger.ErrInvalidInput, price)
}

// checkOfferSeen menolak penerimaan tawaran yang belum pernah dikirim ke buyer.
func (e *Engine) checkOfferSeen(ctx context.Context, c conversation, d *domain.Demand) error {
	o, err := e.ledger.OpenOffer(ctx, d.ID)
	if errors.Is(err, ledger.ErrNotFound) {
		return fmt.Errorf("%w: tidak ada tawaran terbuka", ledger.ErrInvalidState)
	}
	if err != nil {
		return err
	}
	// Buyer yang baru saja menyebut harga lain sedang menawar, bukan setuju.
	var last string
	if err := e.db.QueryRowContext(ctx, `SELECT text FROM messages WHERE conversation_id = ? AND sender = 'buyer'
		ORDER BY id DESC LIMIT 1`, c.id).Scan(&last); err != nil {
		return err
	}
	_, _, m, err := e.ledger.Demand(ctx, d.ID)
	if err != nil {
		return err
	}
	asked := askedPrices(last, m.ListPrice)
	if len(asked) > 0 && !slices.Contains(asked, o.Price) && !slices.Contains(asked, o.Price*domain.Rupiah(d.Qty)) {
		return fmt.Errorf("%w: buyer baru saja meminta %s, bukan menyetujui %s. Catat dengan submit_offer", ledger.ErrInvalidState, asked[0], o.Price)
	}
	said, err := e.saidAmounts(ctx, c.id, "agent")
	if err != nil {
		return err
	}
	if slices.Contains(said, o.Price) || slices.Contains(said, o.Price*domain.Rupiah(d.Qty)) {
		return nil
	}
	return fmt.Errorf("%w: buyer belum melihat tawaran %s. Sampaikan dulu dan tunggu jawabannya", ledger.ErrInvalidState, o.Price)
}

// askedPrices membaca harga dari satu pesan buyer, termasuk "440 aja". Nominal
// di bawah setengah harga normal diabaikan karena biasanya ongkir atau DP.
func askedPrices(text string, list domain.Rupiah) []domain.Rupiah {
	out := domain.ParseAmounts(text)
	for _, s := range bareHundredsRe.FindAllString(text, -1) {
		n, _ := strconv.Atoi(strings.TrimSpace(s)) // selalu 3 digit
		out = append(out, domain.Rupiah(n)*1_000)
	}
	return slices.DeleteFunc(out, func(r domain.Rupiah) bool { return r*2 < list })
}

// checkFreshTerms menolak tindakan atas harga lama: harga terakhir yang disebut
// buyer harus sudah tercatat, kecuali deal memakai tawaran yang ia setujui.
func (e *Engine) checkFreshTerms(ctx context.Context, c conversation, d *domain.Demand) error {
	var agreed bool
	if err := e.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM offers WHERE demand_id = ? AND status = 'accepted'
		AND terms ->> 'price' = ?)`, d.ID, d.Price).Scan(&agreed); err != nil || agreed {
		return err
	}
	_, _, m, err := e.ledger.Demand(ctx, d.ID)
	if err != nil {
		return err
	}
	rows, err := e.db.QueryContext(ctx, `SELECT text FROM messages WHERE conversation_id = ? AND sender = 'buyer' ORDER BY id DESC`, c.id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return err
		}
		asked := askedPrices(text, m.ListPrice)
		if len(asked) == 0 {
			continue
		}
		if slices.Contains(asked, d.Price) || slices.Contains(asked, d.Price*domain.Rupiah(d.Qty)) {
			return nil
		}
		return fmt.Errorf("%w: permintaan terakhir buyer %s, tetapi yang tercatat %s. Panggil submit_offer dengan harga terbaru dulu",
			ledger.ErrInvalidState, asked[0], d.Price)
	}
	return rows.Err()
}

// unrecordedPrice melaporkan bahwa pesan terakhir buyer berisi harga baru yang
// belum dicatat, sehingga jawaban model pasti memakai syarat lama.
func (e *Engine) unrecordedPrice(ctx context.Context, c conversation) (bool, error) {
	d, err := e.currentDemand(ctx, c.id)
	if err != nil || d == nil || d.Status != "new" {
		return false, err
	}
	_, _, m, err := e.ledger.Demand(ctx, d.ID)
	if err != nil {
		return false, err
	}
	var last string
	if err := e.db.QueryRowContext(ctx, `SELECT text FROM messages WHERE conversation_id = ? AND sender = 'buyer'
		ORDER BY id DESC LIMIT 1`, c.id).Scan(&last); err != nil {
		return false, err
	}
	asked := askedPrices(last, m.ListPrice)
	known := []domain.Rupiah{d.Price}
	if o, err := e.ledger.OpenOffer(ctx, d.ID); err == nil {
		known = append(known, o.Price)
	} else if !errors.Is(err, ledger.ErrNotFound) {
		return false, err
	}
	for _, k := range known {
		if slices.Contains(asked, k) || slices.Contains(asked, k*domain.Rupiah(d.Qty)) {
			return false, nil
		}
	}
	return len(asked) > 0, nil
}

// saidAmounts mengumpulkan nominal yang pernah ditulis satu pihak di chat ini.
func (e *Engine) saidAmounts(ctx context.Context, convID int64, sender string) (out []domain.Rupiah, err error) {
	rows, err := e.db.QueryContext(ctx, `SELECT text FROM messages WHERE conversation_id = ? AND sender = ?`, convID, sender)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return nil, err
		}
		out = append(out, domain.ParseAmounts(text)...)
		for _, s := range shortPriceRe.FindAllString(text, -1) { // "440 aja" berarti 440 ribu
			n, _ := strconv.Atoi(s) // paling banyak 4 digit
			out = append(out, domain.Rupiah(n)*1_000)
		}
	}
	return out, rows.Err()
}

func (e *Engine) submitOffer(ctx context.Context, c conversation, d *domain.Demand, qty int, price domain.Rupiah, pay domain.PaymentMethod) (any, error) {
	costs, ok := e.cfg.Quote(c.channel, pay)
	if !ok || qty < 1 || qty > 1_000 || price > 1_000_000_000 {
		return nil, fmt.Errorf("%w: jumlah, harga, atau metode bayar tidak didukung", ledger.ErrInvalidInput)
	}
	var id int64
	switch {
	case d != nil && d.Status == "reserved":
		return nil, fmt.Errorf("%w: stok sudah direservasi dengan syarat lama", ledger.ErrInvalidState)
	case d != nil && (d.Status == "new" || d.Status == "waitlisted" || d.Status == "needs_approval"):
		id = d.ID
		if d.Qty != qty || d.Price != price || d.Payment != pay {
			if err := e.ledger.ChangeTerms(ctx, id, qty, price, pay, costs); err != nil {
				return nil, err
			}
		}
	default: // belum ada, atau deal sebelumnya sudah selesai
		var err error
		id, err = e.ledger.AddDemand(ctx, domain.Demand{SKUID: c.skuID, Channel: c.channel, Buyer: c.buyer,
			Qty: qty, Price: price, Payment: pay, Costs: costs, ConversationID: c.id})
		if err != nil {
			return nil, err
		}
	}
	ev, err := call[domain.Evaluation](ctx, e, "evaluate_demand", demandArg{id})
	if err != nil {
		return nil, err
	}
	made, err := e.ledger.FinalOfferMade(ctx, id)
	next := "counteroffer"
	switch {
	case ev.WithinMandate():
		next = "reserve_stock"
	case made:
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
	ds, err := call[[]ledger.Decision](ctx, e, "allocate_stock", skuArg{c.skuID})
	if err != nil {
		return nil, err
	}
	res := reservation{}
	for _, dec := range ds {
		if dec.Demand.ID == d.ID {
			res.Status = string(dec.Outcome)
		}
	}
	if err := e.settle(ctx, c.skuID); err != nil {
		return nil, err
	}
	switch res.Status {
	case "":
		return nil, fmt.Errorf("%w: deal ini berstatus %s", ledger.ErrInvalidState, d.Status)
	case string(ledger.NeedsApproval):
		return nil, ledger.ErrOutsideMandate
	}
	return res, nil
}

func (e *Engine) linkForChat(ctx context.Context, d *domain.Demand) (any, error) {
	var promise int64
	err := e.db.QueryRowContext(ctx, `SELECT id FROM promises WHERE demand_id = ? AND status = 'active'`, d.ID).Scan(&promise)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: stok belum direservasi", ledger.ErrInvalidState)
	}
	if err != nil {
		return nil, err
	}
	l, err := call[PaymentLink](ctx, e, "create_payment_link", promiseArg{promise})
	if err != nil {
		return nil, err
	}
	return map[string]any{"amount": l.Order.Amount, "sent_to_buyer": true}, nil
}

func (e *Engine) dealContext(ctx context.Context, c conversation) (v dealView, err error) {
	if err := e.db.QueryRowContext(ctx, `SELECT s.name, m.list_price FROM skus s JOIN mandates m ON m.sku_id = s.id WHERE s.id = ?`,
		c.skuID).Scan(&v.Product, &v.ListPrice); err != nil {
		return v, err
	}
	if v.Available, err = e.ledger.Available(ctx, c.skuID); err != nil {
		return v, err
	}
	p, err := e.loadPlan(ctx, c.id)
	if err != nil {
		return v, err
	}
	v.HasPlan = len(p) > 0
	v.Hint = "Bila buyer menyebut harga atau ingin membeli, panggil submit_offer. Bila hanya bertanya, jawab saja."
	d, err := e.currentDemand(ctx, c.id)
	if err != nil || d == nil {
		return v, err
	}
	v.Deal = &deal{d.Qty, d.Price, d.Payment, d.Status}
	if err := e.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM messages m JOIN orders o ON o.id = m.order_id
		JOIN promises p ON p.id = o.promise_id WHERE p.demand_id = ?)`, d.ID).Scan(&v.LinkSent); err != nil {
		return v, err
	}
	o, err := e.ledger.OpenOffer(ctx, d.ID)
	if errors.Is(err, ledger.ErrNotFound) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	v.OpenOffer = &offerView{o.Price, o.Payment, o.Final}
	v.Hint = "Tawaran kita masih terbuka. Bila buyer setuju, panggil accept_offer. Bila buyer meminta syarat lain, panggil submit_offer dengan syarat itu."
	if o.Final {
		v.Hint += " Bila buyer menolak tawaran final ini atau meminta owner, panggil request_approval."
	}
	return v, nil
}

// currentDemand adalah permintaan terbaru percakapan ini, atau nil.
func (e *Engine) currentDemand(ctx context.Context, convID int64) (*domain.Demand, error) {
	var id int64
	err := e.db.QueryRowContext(ctx, `SELECT id FROM demands WHERE conversation_id = ? ORDER BY id DESC LIMIT 1`, convID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d, _, _, err := e.ledger.Demand(ctx, id)
	return &d, err
}
