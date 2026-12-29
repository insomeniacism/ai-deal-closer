package agent

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
)

// Invoice hanya terbit setelah buyer mengiyakan rincian yang baru saja ditulis
// toko. Alamat, jumlah baru, atau pertanyaan bukan persetujuan.

var (
	// "ya" di ujung kalimat ("kirim ke jl melati ya") hanya penghalus, jadi baru
	// dihitung bila membuka kalimatnya.
	yesRe = regexp.MustCompile(`(?i)\b(iya+|yup|yoi|yes|setuju|deal|o+ke+[hy]?|okay|ok|sip|siap|betul|benar|bener|bnr|cocok|sesuai|acc|lanjut\w*|gas\w*|proses\w*|ambil|[ei]?nggih|muhun|mangga|monggo)\b` +
		`|(?:^|[.,!\n])\s*(ya|y|mau|boleh|jadi|bisa)\b`)
	// asksOfferRe: toko menanyakan harga yang diinginkan buyer.
	asksOfferRe = regexp.MustCompile(`(?i)\b(maunya|budget\w*|cocoknya)\b|\b(di|harga|angka|nego|tawar\w*) (harga |angka )?(berapa|brp)\b`)
)

func saysYes(text string) bool {
	return (yesRe.MatchString(text) || saysTransferRe.MatchString(text)) && !doubtRe.MatchString(text) && !wantsCheaper(text)
}

// wantsCheaper: buyer minta harga turun tanpa menyebut angkanya.
func wantsCheaper(text string) bool {
	return cheaperRe.MatchString(text) && len(domain.ParseAmounts(text)) == 0 && !bareHundredsRe.MatchString(text)
}

// confirmed melaporkan apakah buyer mengiyakan jumlah dan harga ini, yang
// tertulis di balasan terakhir toko.
func (e *Engine) confirmed(ctx context.Context, c conversation, d domain.Demand, price domain.Rupiah) (bool, error) {
	last, err := e.cfg.Chats.Unanswered(ctx, c.ID)
	if err != nil || !saysYes(last) {
		return false, err
	}
	_, before, err := e.lastWords(ctx, c.ID)
	if err != nil {
		return false, err
	}
	said, total := domain.ParseAmounts(before), price*domain.Rupiah(d.Qty)
	if len(d.Items) > 0 {
		return contains(said, total), nil
	}
	f, err := e.cfg.Catalog.Search(ctx, "")
	if err != nil {
		return false, err
	}
	n := shown(before, f.Selling)
	return slices.Contains(n, d.Qty) && (contains(said, price) || contains(said, total)) || len(n) == 0 && contains(said, total), nil
}

// checkSaidYes dijalankan sebelum tawaran terbuka diterapkan.
func (e *Engine) checkSaidYes(ctx context.Context, c conversation, d domain.Demand) error {
	if err := e.checkAgreed(ctx, c, d); err != nil {
		return err
	}
	o, err := e.cfg.Deals.OpenOffer(ctx, d.ID)
	if err != nil {
		return err
	}
	if ok, err := e.confirmed(ctx, c, d, o.Price); err != nil || ok {
		return err
	}
	d.Price, d.Payment = o.Price, o.Payment
	return fmt.Errorf("%w: buyer belum mengiyakan rinciannya. Tanggapi dulu isi pesannya, lalu tanyakan sekali lagi apakah sudah benar: %s. Bila ia mengubah jumlah atau harganya, catat dengan submit_offer atau submit_package",
		domain.ErrInvalidState, e.terms(ctx, d))
}

// checkBargain menahan pencatatan pesanan bila buyer minta lebih murah tanpa
// angka dan toko belum pernah menanyakan maunya berapa.
func (e *Engine) checkBargain(ctx context.Context, c conversation) error {
	last, err := e.cfg.Chats.Unanswered(ctx, c.ID)
	if err != nil || !wantsCheaper(last) {
		return err
	}
	mine, err := e.cfg.Chats.Said(ctx, c.ID, "agent")
	if err != nil || slices.ContainsFunc(mine, asksOfferRe.MatchString) {
		return err
	}
	return fmt.Errorf("%w: buyer minta lebih murah dan belum menyebut angka. Jangan catat di harga normal. Tanggapi permintaannya, lalu tanyakan maunya di harga berapa", domain.ErrInvalidState)
}

// ships melaporkan apakah ada barang yang dikirim, jadi ongkirnya terpisah.
func (e *Engine) ships(ctx context.Context, lines []domain.Item) (bool, error) {
	for _, l := range lines {
		s, err := e.cfg.Catalog.Load(ctx, l.SKUID)
		if err != nil || s.Kind == catalog.Goods {
			return err == nil, err
		}
	}
	return false, nil
}

// short memberi tahu model bila stoknya kurang, supaya buyer tidak diminta
// mengiyakan jumlah yang tidak bisa dipenuhi.
func (e *Engine) short(ctx context.Context, d domain.Demand) (out string, err error) {
	free, err := e.cfg.Deals.Levels(ctx)
	if err != nil {
		return "", err
	}
	held, err := e.heldOrder(ctx, d)
	if err != nil {
		return "", err
	}
	for _, l := range held.Lines() {
		if held.ID != 0 {
			free[l.SKUID] += l.Qty // stok pesanan lama pindah ke yang baru
		}
	}
	for _, l := range d.Lines() {
		s, err := e.cfg.Catalog.Load(ctx, l.SKUID)
		if err != nil {
			return "", err
		}
		if s.Kind != catalog.Service && free[l.SKUID] < l.Qty {
			out += fmt.Sprintf(" Stok %s sekarang hanya %d, jadi sampaikan itu dan tanyakan apakah jumlahnya mau disesuaikan.", s.Name, free[l.SKUID])
		}
	}
	return out, nil
}

const shippingNote = "belum termasuk ongkir"

// withShipping menambahkan keterangan ongkir hanya untuk barang.
func withShipping(text string, ships bool) string {
	if !ships || strings.Contains(text, shippingNote) {
		return text
	}
	return text + ", " + shippingNote
}
