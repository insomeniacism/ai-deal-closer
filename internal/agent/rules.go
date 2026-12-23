package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/llm"
)

// Rules adalah negosiator berbasis aturan yang memakai kontrak yang sama dengan
// LLM. Dipakai untuk demo yang harus selalu sama, dan saat LLM tidak tersedia.
type Rules struct{}

func (Rules) Name() string { return "aturan-tetap" }

var (
	acceptRe = regexp.MustCompile(`(?i)\b(setuju|deal|oke?|ok|sip|boleh|jadi|mau|ya|iya)\b`)
	refuseRe = regexp.MustCompile(`(?i)\b(tidak|nggak|enggak|gak|ga|belum|jangan|batal)\b`)
	qtyRe    = regexp.MustCompile(`(?i)\b(\d{1,3})\s*(pcs|unit|pasang|buah)\b`)
	codRe    = regexp.MustCompile(`(?i)\bcod\b`)
	bankRe   = regexp.MustCompile(`(?i)\btransfer\b`)
)

func (Rules) Generate(_ context.Context, r llm.Request) (llm.Message, error) {
	last := r.Messages[len(r.Messages)-1]
	if last.Role != llm.Tool {
		return use("get_deal_context", nil), nil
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
		Decision string        `json:"decision"`
		Status   string        `json:"status"`
		Amount   domain.Rupiah `json:"amount"`
	}
	// dealView dan offerView tidak punya nama field JSON yang sama.
	if err := json.Unmarshal(res.Data, &d); err != nil {
		return llm.Message{}, err
	}
	switch last.Name {
	case "get_deal_context":
		return decide(d.dealView, lastInbound(r.Messages)), nil
	case "submit_offer":
		switch {
		case d.WithinMandate:
			return use("reserve_stock", nil), nil
		case d.FinalOfferMade:
			return use("request_approval", map[string]any{"reason": "Buyer tetap meminta syarat di luar mandat setelah tawaran final."}), nil
		}
		return use("counteroffer", nil), nil
	case "counteroffer":
		return say(fmt.Sprintf("Untuk syarat itu belum bisa, tapi kami bisa proses di %s dengan pembayaran %s. Setuju?", d.Price, d.Payment)), nil
	case "accept_offer":
		return use("reserve_stock", nil), nil
	case "request_approval":
		if d.Decision == "approved" {
			return use("reserve_stock", nil), nil
		}
		return say("Maaf, owner belum bisa menyetujui syarat itu."), nil
	case "reserve_stock":
		if d.Status == "reserved" {
			return use("create_payment_link", nil), nil
		}
		return say("Stoknya sedang dijanjikan ke buyer lain. Anda masuk daftar tunggu, dan tautan bayar dikirim otomatis begitu ada stok."), nil
	case "create_payment_link":
		return say(fmt.Sprintf("Siap, stoknya sudah diamankan. Totalnya %s, silakan bayar lewat tautan yang dikirim sistem.", d.Amount)), nil
	}
	return llm.Message{}, fmt.Errorf("aturan untuk tool %q belum ada", last.Name)
}

func decide(v dealView, in inbound) llm.Message {
	if in.From == "sistem" {
		if v.Deal != nil && v.Deal.Status == "new" {
			return use("reserve_stock", nil)
		}
		return say("Maaf, owner belum bisa menyetujui syarat itu.")
	}
	qty, price, pay := 1, v.ListPrice, domain.PaymentTransfer
	if v.Deal != nil {
		qty, price, pay = v.Deal.Qty, v.Deal.Price, v.Deal.Payment
	}
	changed := false
	if a := domain.ParseAmounts(in.Text); len(a) > 0 {
		price, changed = a[0], true
	}
	if m := qtyRe.FindStringSubmatch(in.Text); m != nil {
		qty, _ = strconv.Atoi(m[1])
		changed = true
	}
	switch {
	case codRe.MatchString(in.Text):
		pay, changed = domain.PaymentCOD, true
	case bankRe.MatchString(in.Text) && v.OpenOffer == nil:
		pay, changed = domain.PaymentTransfer, true
	}
	agrees := acceptRe.MatchString(in.Text) && !refuseRe.MatchString(in.Text) && !strings.Contains(in.Text, "?")
	switch {
	case changed:
		return use("submit_offer", map[string]any{"qty": qty, "price": price, "payment": pay})
	case agrees && v.OpenOffer != nil:
		return use("accept_offer", nil)
	case agrees && v.Deal == nil:
		return use("submit_offer", map[string]any{"qty": qty, "price": price, "payment": pay})
	case v.OpenOffer != nil:
		return say(fmt.Sprintf("Tawaran kami masih berlaku: %s dengan pembayaran %s. Setuju?", v.OpenOffer.Price, v.OpenOffer.Payment))
	case v.Available == 0:
		return say(fmt.Sprintf("%s sedang habis dipesan. Sebutkan jumlah dan harga yang diinginkan untuk masuk daftar tunggu.", v.Product))
	}
	return say(fmt.Sprintf("%s tersedia, harga normalnya %s. Mau pesan berapa, dan bayar transfer atau COD?", v.Product, v.ListPrice))
}

func lastInbound(ms []llm.Message) (in inbound) {
	for i := len(ms) - 1; i >= 0; i-- {
		if ms[i].Role == llm.User && json.Unmarshal([]byte(ms[i].Text), &in) == nil && in.From != "pemeriksa" {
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
