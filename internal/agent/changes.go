package agent

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/deals"
)

// Perubahan setelah tautan bayar terkirim: buyer membatalkan, atau menawar lagi.
// Keduanya hanya untuk pesanan yang belum dibayar, dan pembatalan hanya bila
// buyer sendiri yang memintanya.

var (
	cancelRe = regexp.MustCompile(`(?i)\b(di)?batal(in|kan|kn|an)?\b|\b(cancel|cansel|kensel)(in|kan)?\b|\b(tidak|tdk|nggak|enggak|ngga|gak|gk|ga|ndak) (jadi|jd)( deh| kak| aja| dulu| beli| pesan| order| ya| dong)*\s*([.,!\n]|$)`)
	// Menanyakan statusnya, mengandaikan, atau justru menolak dibatalkan.
	notCancelRe    = regexp.MustCompile(`(?i)\b(jangan|jgn|kenapa|knp|kok|kapan|kalau|kalo|klo|jika|bila)\b|\b(sudah|udah|udh|dah|sdh|belum|blm)\b.*\bdi ?(batal|cancel)`)
	carryOnRe      = regexp.MustCompile(`(?i)\b(lanjut\w*|jadi|tetap|bayar)\b`)
	cancelClaimRe  = regexp.MustCompile(`(?i)\b((di)?batal(kan)?|dibatalin|batalin|dicancel)\b`)
	notClaimRe     = regexp.MustCompile(`(?i)\b(tidak|belum|nggak|gak|ga|bisa|mau|ingin|yakin|apakah|jika|bila|kalau|kalo|supaya|agar|otomatis)\b|\?`)
	olderOrderRe   = regexp.MustCompile(`(?i)\b(lama|sebelumnya|diganti|digantikan)\b`)
	wholeSentence  = regexp.MustCompile(`[^.!?\n]+[.!?\n]?`)
	bargainRe      = regexp.MustCompile(`(?i)\b(kurang\w*|kurangi\w*|turun\w*|diskon\w*|nego\w*|kemahalan|mahal\w*)\b`)
	saysTransferRe = regexp.MustCompile(`(?i)\b(di)?(transfer|tf|trf)\b|\b(qris|va|virtual account|m-?banking|bank)\b`)
)

// wantsCancel melaporkan bahwa pesan terakhir buyer meminta pembatalan, langsung
// atau dengan mengiyakan pertanyaan toko.
func wantsCancel(last, before string) bool {
	if cancelRe.MatchString(last) {
		return !notCancelRe.MatchString(last)
	}
	return cancelClaimRe.MatchString(before) && strings.Contains(before, "?") &&
		assentRe.MatchString(last) && !doubtRe.MatchString(last) && !carryOnRe.MatchString(last)
}

type canceled struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

// lastWords adalah pesan terakhir buyer dan pesan terakhir toko.
func (e *Engine) lastWords(ctx context.Context, convID int64) (last, before string, err error) {
	if last, err = e.cfg.Chats.LastSaid(ctx, convID, "buyer"); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return "", "", err
	}
	if before, err = e.cfg.Chats.LastFromStore(ctx, convID); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return "", "", err
	}
	return last, before, nil
}

func (e *Engine) unpaid(ctx context.Context, convID int64) ([]deals.ChatOrder, error) {
	orders, err := e.cfg.Deals.ChatOrders(ctx, convID, 20)
	return slices.DeleteFunc(orders, func(o deals.ChatOrder) bool { return o.State != "pending" }), err
}

// cancelOrder membatalkan satu pesanan atas permintaan buyer. productID 0
// berarti buyer tidak menyebut produknya.
func (e *Engine) cancelOrder(ctx context.Context, c conversation, productID int64) (any, error) {
	last, before, err := e.lastWords(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	if !wantsCancel(last, before) {
		return nil, fmt.Errorf("%w: pesan terakhir buyer tidak jelas meminta pembatalan. Tanyakan dulu apakah pesanannya mau dibatalkan", domain.ErrInvalidState)
	}
	orders, err := e.unpaid(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	d, err := e.currentDemand(ctx, c)
	if err != nil {
		return nil, err
	}
	f, err := e.cfg.Catalog.Search(ctx, "")
	if err != nil {
		return nil, err
	}
	talking := d != nil && undecided(d.Status)
	hits := aimedAt(orders, f.Selling, last, before, productID)
	var held domain.Demand
	if talking {
		if held, err = e.heldOrder(ctx, *d); err != nil {
			return nil, err
		}
		named := len(wanted(f.Selling, last)) > 0
		switch {
		case held.ID != 0: // menawar ulang pesanan yang dibatalkan, ditutup bersamanya di bawah
		case len(orders) == 0, named && len(hits) == 0:
			return canceled{"canceled", "Yang dibatalkan baru pembahasan, belum ada tagihannya."}, e.cfg.Deals.LeaveProducts(ctx, c.ID, 0)
		case !named && !bothRe.MatchString(last):
			return nil, fmt.Errorf("%w: ada pesanan yang belum dibayar dan ada produk yang sedang dibahas. Tanyakan yang mana yang batal", domain.ErrInvalidState)
		}
	}
	switch {
	case len(orders) == 0:
		return nil, fmt.Errorf("%w: tidak ada pesanan belum dibayar di chat ini. Bila sudah dibayar, pembatalannya diurus admin", domain.ErrInvalidState)
	case len(hits) == 0:
		return nil, fmt.Errorf("%w: produk itu tidak ada di pesanan yang belum dibayar. Tanyakan pesanan mana yang batal", domain.ErrInvalidState)
	case len(hits) > 1 && !bothRe.MatchString(last):
		return nil, fmt.Errorf("%w: ada %d pesanan yang belum dibayar. Tanyakan yang mana yang batal", domain.ErrInvalidState, len(hits))
	}
	for _, o := range hits {
		if o.Payment == domain.PaymentCOD {
			return nil, fmt.Errorf("%w: pesanan COD hanya bisa dibatalkan admin karena barangnya mungkin sudah dikirim. Bilang Anda sampaikan ke admin", domain.ErrInvalidState)
		}
	}
	if talking && held.ID != 0 {
		if err := e.cfg.Deals.LeaveProducts(ctx, c.ID, 0); err != nil {
			return nil, err
		}
	}
	for _, o := range hits {
		if err := e.cfg.Deals.CancelOrder(ctx, o.ID); err != nil {
			return nil, err
		}
	}
	return canceled{"canceled", "Stoknya sudah dilepas dan tautan bayarnya tidak berlaku lagi."}, e.settle(ctx)
}

func wanted(selling []catalog.SKU, text string) []packItem {
	items, _ := wantedItems(selling, text)
	return items
}

// aimedAt memilih pesanan yang dimaksud buyer: dari produk yang ia sebut, lalu
// dari pesan toko yang ia jawab, lalu dari pilihan model bila hanya itu petunjuknya.
func aimedAt(orders []deals.ChatOrder, selling []catalog.SKU, last, before string, productID int64) []deals.ChatOrder {
	with := func(items []packItem) []deals.ChatOrder {
		return slices.DeleteFunc(slices.Clone(orders), func(o deals.ChatOrder) bool {
			d := domain.Demand{SKUID: o.SKUID, Qty: o.Qty, Items: o.Items}
			return !slices.ContainsFunc(items, func(i packItem) bool { return d.Has(i.ProductID) })
		})
	}
	if items := wanted(selling, last); len(items) > 0 {
		return with(items)
	}
	if hits := with(named(selling, before)); len(orders) > 1 && len(hits) == 1 {
		return hits
	}
	if productID != 0 && len(orders) == 1 {
		return with([]packItem{{ProductID: productID}})
	}
	return orders
}

// falseCancel mencari jawaban yang mengaku sudah membatalkan pesanan yang
// ternyata masih aktif. Buyer yang percaya bisa tetap ditagih.
func falseCancel(orders []deals.ChatOrder, text string) bool {
	if len(orders) == 0 || orders[len(orders)-1].State != "pending" {
		return false
	}
	replaced := slices.ContainsFunc(orders, func(o deals.ChatOrder) bool { return o.State == "canceled" })
	return slices.ContainsFunc(wholeSentence.FindAllString(text, -1), func(s string) bool {
		return cancelClaimRe.MatchString(s) && !notClaimRe.MatchString(s) && !(replaced && olderOrderRe.MatchString(s))
	})
}

// heldOrder adalah pesanan belum dibayar yang akan diganti oleh d. ID 0: tidak ada.
func (e *Engine) heldOrder(ctx context.Context, d domain.Demand) (domain.Demand, error) {
	old, err := e.cfg.Deals.HeldOrder(ctx, d)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.Demand{}, nil
	}
	return old, err
}

// sameTerms: isi, jumlah, harga, dan cara bayarnya sama, jadi tidak ada yang diganti.
func sameTerms(a, b domain.Demand) bool {
	return a.Qty == b.Qty && a.Price == b.Price && a.Payment == b.Payment && sameItems(a.Items, b.Items)
}

// keepHeld menutup tawar-menawar yang berakhir di syarat semula.
func (e *Engine) keepHeld(ctx context.Context, convID int64) (offerCheck, error) {
	return offerCheck{WithinMandate: true, NextTool: "create_payment_link", Step: "Syaratnya sama dengan pesanan yang sudah ada. Pesanan dan tautan bayar yang tadi tetap berlaku."},
		e.cfg.Deals.LeaveProducts(ctx, convID, 0)
}

// replaceHeld mengganti pesanan lama dengan syarat yang baru disepakati.
func (e *Engine) replaceHeld(ctx context.Context, c conversation, d *domain.Demand, held domain.Demand) (any, error) {
	if sameTerms(*d, held) {
		if err := e.cfg.Deals.LeaveProducts(ctx, c.ID, 0); err != nil {
			return nil, err
		}
		return reservation{"reserved"}, nil
	}
	_, err := call[deals.Promise](ctx, e, "replace_order", demandArg{d.ID})
	if errors.Is(err, domain.ErrInsufficientStock) {
		return nil, fmt.Errorf("%w: stok bebasnya kurang untuk jumlah baru. Pesanan dan tautan yang lama tetap berlaku", domain.ErrInsufficientStock)
	}
	if err != nil {
		return nil, err
	}
	return reservation{"reserved"}, e.settle(ctx)
}

func (e *Engine) replaceOrder(ctx context.Context, a demandArg) (deals.Promise, error) {
	return e.cfg.Deals.Replace(ctx, a.DemandID)
}

// payIsSure melaporkan bahwa cara bayarnya memang dari buyer, bukan tebakan
// model. Pesanan yang sedang ditawar ulang sudah jelas cara bayarnya.
func (e *Engine) payIsSure(ctx context.Context, c conversation, d domain.Demand, held bool) (bool, error) {
	re := saysTransferRe
	if d.Payment == domain.PaymentCOD {
		re = codRe
	} else if held {
		return true, nil
	}
	texts, err := e.said(ctx, c.ID, "buyer")
	if err != nil || slices.ContainsFunc(texts, re.MatchString) {
		return err == nil, err
	}
	orders, err := e.cfg.Deals.ChatOrders(ctx, c.ID, maxChatOrders)
	if err != nil || slices.ContainsFunc(orders, func(o deals.ChatOrder) bool { return o.Payment == d.Payment && o.State == "pending" }) {
		return err == nil, err // cara bayar pesanan yang masih berjalan
	}
	last, before, err := e.lastWords(ctx, c.ID)
	return assentRe.MatchString(last) && !doubtRe.MatchString(last) && re.MatchString(before) && !(saysTransferRe.MatchString(before) && codRe.MatchString(before)), err
}

// fullPrice membaca singkatan harga barang mahal: "707.499" untuk rumah
// Rp725 juta berarti Rp707.499.000. Hasilnya tetap ditanyakan dulu ke buyer
// sebelum ditagih, karena angka itu tidak pernah ditulis toko.
func fullPrice(price, list domain.Rupiah) domain.Rupiah {
	if full := price * 1_000; price > 0 && price*20 < list && full*2 >= list && full <= list {
		return full
	}
	return price
}

// contains melaporkan apakah price tertulis di said, utuh atau disingkat ribuannya.
func contains(said []domain.Rupiah, price domain.Rupiah) bool {
	return slices.Contains(said, price) || price >= 10_000_000 && price%1_000 == 0 && slices.Contains(said, price/1_000)
}

// offersLess melaporkan bahwa buyer menyebut harga di bawah pesanan yang sudah
// ditahan. Angka setelah tautan terkirim juga bisa berupa alamat, jadi ini
// hanya petunjuk.
func offersLess(text string, d domain.Demand, list domain.Rupiah) bool {
	asked := asks(text, &d, list)
	return len(asked) > 0 && asked[0] < d.Price && !quoted(text, d, d.Price)
}
