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
)

// Paket: beberapa produk dalam satu negosiasi dan satu tautan bayar. Harganya
// satu angka untuk semuanya, dan server memeriksanya terhadap jumlah batas tiap
// produk.

const maxPackage = 8

type packItem struct {
	ProductID int64 `json:"product_id"`
	Qty       int   `json:"qty"`
}

type packOrder struct {
	Items   []packItem           `json:"items"`
	Total   domain.Rupiah        `json:"total_price"` // 0: harga normal
	Payment domain.PaymentMethod `json:"payment"`
}

type lineView struct {
	ProductID int64         `json:"product_id"`
	Name      string        `json:"name"`
	Qty       int           `json:"qty"`
	ListPrice domain.Rupiah `json:"list_price"`
}

func (e *Engine) lineViews(ctx context.Context, items []domain.Item) (out []lineView, err error) {
	for _, it := range items {
		s, err := e.cfg.Catalog.Load(ctx, it.SKUID)
		if err != nil {
			return nil, err
		}
		out = append(out, lineView{s.ID, s.Name, it.Qty, it.ListPrice})
	}
	return out, nil
}

// contents menulis isi paket, mis. "1 x Sepatu Hitam dan 2 x Tas Kanvas".
func contents(ls []lineView) string {
	var out []string
	for _, l := range ls {
		out = append(out, fmt.Sprintf("%d x %s", l.Qty, l.Name))
	}
	if len(out) < 2 {
		return strings.Join(out, "")
	}
	return strings.Join(out[:len(out)-1], ", ") + " dan " + out[len(out)-1]
}

// submitPackage mencatat permintaan beberapa produk sebagai satu deal.
func (e *Engine) submitPackage(ctx context.Context, c conversation, in packOrder) (any, error) {
	d := domain.Demand{Channel: c.Channel, Buyer: c.Buyer, Qty: 1, Payment: in.Payment, ConversationID: c.ID}
	k, err := e.known(ctx, c)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(k.invented(plain(in.Items)), e.checkComplete(ctx, c, k, plain(in.Items))); err != nil {
		return nil, err
	}
	free := k.free
	for _, it := range in.Items {
		d.Items = append(d.Items, domain.Item{SKUID: it.ProductID, Qty: it.Qty})
	}
	held, err := e.heldOrder(ctx, d)
	if err != nil {
		return nil, err
	}
	for _, l := range held.Lines() { // stoknya ikut pindah ke pesanan baru
		free[l.SKUID] += l.Qty
	}
	d.Items = nil
	var short []string
	for _, it := range in.Items {
		if it.Qty < 1 || it.Qty > 1_000 {
			return nil, fmt.Errorf("%w: jumlah tidak didukung", domain.ErrInvalidInput)
		}
		if d.Has(it.ProductID) {
			return nil, fmt.Errorf("%w: product_id %d ditulis dua kali, gabungkan jumlahnya", domain.ErrInvalidInput, it.ProductID)
		}
		s, err := e.cfg.Catalog.Load(ctx, it.ProductID)
		if errors.Is(err, domain.ErrNotFound) || err == nil && s.Archived {
			return nil, fmt.Errorf("%w: product_id %d tidak dijual, pakai yang ada di daftar produk", domain.ErrInvalidInput, it.ProductID)
		}
		if err != nil {
			return nil, err
		}
		if s.Kind == catalog.Single && len(in.Items) > 1 {
			return nil, fmt.Errorf("%w: %s harus dipesan sendiri, pakai choose_product lalu submit_offer", domain.ErrInvalidInput, s.Name)
		}
		if old, err := e.cfg.Deals.ChatDemand(ctx, c.ID, s.ID); err == nil && old.Status == "reserved" && old.ID != held.ID {
			return nil, fmt.Errorf("%w: %s sudah ada di pesanan yang menunggu dibayar. Pesan produk lainnya saja, tautan bayarnya terpisah. Bila buyer membatalkan pesanan itu, panggil cancel_order", domain.ErrInvalidState, s.Name)
		} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
		if s.Kind != catalog.Service && free[s.ID] < it.Qty {
			short = append(short, fmt.Sprintf("%s tinggal %d", s.Name, max(0, free[s.ID])))
		}
		d.Items = append(d.Items, domain.Item{SKUID: s.ID, Qty: it.Qty, ListPrice: s.Mandate.ListPrice})
	}
	if n := len(d.Items); n == 0 || n > maxPackage {
		return nil, fmt.Errorf("%w: isi 1 sampai %d produk", domain.ErrInvalidInput, maxPackage)
	}
	if d.Price = in.Total; d.Price == 0 {
		d.Price = d.ListTotal()
	}
	if len(d.Items) == 1 {
		return e.submitSingle(ctx, c, d)
	}
	if len(short) > 0 {
		return nil, fmt.Errorf("%w: %s. Tawarkan jumlah yang ada, atau pesanan tanpa produk itu", domain.ErrInsufficientStock, strings.Join(short, ", "))
	}
	if d.Price < 1 || d.Price > 100_000_000_000 {
		return nil, fmt.Errorf("%w: harga tidak didukung", domain.ErrInvalidInput)
	}
	if d.Price != d.ListTotal() {
		texts, err := e.cfg.Chats.Said(ctx, c.ID, "buyer")
		if err != nil {
			return nil, err
		}
		if !quoted(strings.Join(texts, " \n "), d, d.Price) {
			return nil, fmt.Errorf("%w: buyer tidak pernah meminta total %s. Kosongkan total_price untuk harga normal %s, atau tanyakan harga yang ia mau", domain.ErrInvalidInput, d.Price, d.ListTotal())
		}
	}
	if err := errors.Join(e.cfg.Payments.Check(ctx, d, d.Payment), e.checkBargain(ctx, c)); err != nil {
		return nil, err
	}
	if held.ID != 0 && sameTerms(held, d) {
		return e.keepHeld(ctx, c.ID)
	}
	d.SKUID = d.Items[0].SKUID
	old, err := e.cfg.Deals.ChatDemand(ctx, c.ID, d.SKUID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	if err == nil && undecided(old.Status) && sameItems(old.Items, d.Items) {
		d.ID = old.ID
		if old.Price != d.Price || old.Payment != d.Payment {
			if err := e.cfg.Deals.ChangeTerms(ctx, d.ID, 1, d.Price, d.Payment); err != nil {
				return nil, err
			}
		}
	} else {
		if err := e.cfg.Deals.LeaveProducts(ctx, c.ID, 0); err != nil {
			return nil, err
		}
		if d.ID, err = e.cfg.Deals.AddDemand(ctx, d); err != nil {
			return nil, err
		}
	}
	if !d.Has(c.SKUID) {
		if err := e.cfg.Chats.SetProduct(ctx, c.ID, d.SKUID); err != nil {
			return nil, err
		}
		c.SKUID = d.SKUID
	}
	return e.checkTerms(ctx, c, d)
}

// submitSingle: isinya tinggal satu produk, jadi dicatat sebagai pesanan biasa.
func (e *Engine) submitSingle(ctx context.Context, c conversation, d domain.Demand) (any, error) {
	it := d.Items[0]
	unit := d.Price / domain.Rupiah(it.Qty)
	if unit*domain.Rupiah(it.Qty) != d.Price {
		return nil, fmt.Errorf("%w: total %s tidak bisa dibagi rata untuk %d. Tanyakan harga satuannya, lalu pakai submit_offer", domain.ErrInvalidInput, d.Price, it.Qty)
	}
	old, err := e.cfg.Deals.ChatDemand(ctx, c.ID, it.SKUID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	keep := it.SKUID
	if len(old.Items) > 0 {
		keep = 0 // paketnya dibubarkan
	}
	if err := errors.Join(e.cfg.Deals.LeaveProducts(ctx, c.ID, keep), e.cfg.Chats.SetProduct(ctx, c.ID, it.SKUID)); err != nil {
		return nil, err
	}
	c.SKUID = it.SKUID
	if err := e.checkBuyerPrice(ctx, c, it.Qty, unit); err != nil {
		return nil, err
	}
	now, err := e.currentDemand(ctx, c)
	if err != nil {
		return nil, err
	}
	return e.submitOffer(ctx, c, now, it.Qty, unit, d.Payment)
}

func undecided(status string) bool {
	return slices.Contains([]string{"new", "waitlisted", "needs_approval"}, status)
}

func sameItems(a, b []domain.Item) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(x domain.Item) bool {
		return !slices.ContainsFunc(b, func(y domain.Item) bool { return x.SKUID == y.SKUID && x.Qty == y.Qty })
	})
}

var discountRe = regexp.MustCompile(`(?i)\b(kurang\w*|diskon\w*|potong\w*|korting)\b`)

// quoted melaporkan bahwa price memang berasal dari nominal di text. Untuk paket,
// buyer juga boleh menyebut harga per produk, atau potongan dari harga normal.
func quoted(text string, d domain.Demand, price domain.Rupiah) bool {
	said := amountsIn(text)
	if contains(said, price) || contains(said, price*domain.Rupiah(d.Qty)) {
		return true
	}
	if len(d.Items) == 0 {
		return false
	}
	if discountRe.MatchString(text) && slices.Contains(said, d.ListTotal()-price) {
		return true
	}
	sums := map[domain.Rupiah]bool{0: true}
	for _, it := range d.Items {
		line := it.ListPrice * domain.Rupiah(it.Qty)
		options := []domain.Rupiah{line}
		for _, a := range said {
			if a*2 >= it.ListPrice && a <= it.ListPrice {
				options = append(options, a*domain.Rupiah(it.Qty))
			}
			if a*2 >= line && a <= line {
				options = append(options, a)
			}
		}
		next := map[domain.Rupiah]bool{}
		for sum := range sums {
			for _, o := range options {
				if sum+o <= price {
					next[sum+o] = true
				}
			}
		}
		if sums = next; len(sums) > 5_000 {
			return false
		}
	}
	return sums[price]
}

// asks membaca harga yang diminta satu pesan buyer untuk permintaan d. Di dalam
// paket, nominal yang bisa jadi harga satu produknya saja diabaikan.
func asks(text string, d *domain.Demand, list domain.Rupiah) []domain.Rupiah {
	out := askedPrices(text, list)
	if d == nil {
		return out
	}
	return slices.DeleteFunc(out, func(r domain.Rupiah) bool {
		return slices.ContainsFunc(d.Items, func(i domain.Item) bool { return r <= i.ListPrice*domain.Rupiah(i.Qty) })
	})
}

var (
	joinRe  = regexp.MustCompile(`(?i)\s*(?:[,;+&\n]|\b(?:dan|sama|dengan|dgn|plus|serta|terus|trus)\b)\s*`)
	wordsRe = regexp.MustCompile(`[\pL\pN]+`)
	countRe = regexp.MustCompile(`(?i)\b(\d{1,3}|satu|dua|tiga|empat|lima|enam|tujuh|delapan|sembilan|sepuluh)\b`)
	bothRe  = regexp.MustCompile(`(?i)\b(dua ?-? ?dua(nya)?|keduanya|dua2(nya)?|tiga ?-? ?tiga(nya)?|ketiganya|semuanya|semua|sekalian|sekaligus)\b`)
)

// wantedItems membaca pesan seperti "sepatu ukuran 42 nya 1 sama 41 nya juga 1".
// Hanya produk yang cocoknya tidak meragukan yang diambil. counted: jumlahnya
// disebut.
func wantedItems(selling []catalog.SKU, text string) (out []packItem, counted bool) {
	for _, part := range joinRe.Split(notMoneyRe.ReplaceAllString(text, " "), -1) {
		words := wordsRe.FindAllString(strings.ToLower(part), -1)
		best, tie := 0, false
		var hit catalog.SKU
		for _, s := range selling {
			n := 0
			for _, w := range wordsRe.FindAllString(strings.ToLower(s.Name), -1) {
				if slices.Contains(words, w) && (len(w) > 1 || len(words) == 1) {
					n++
				}
			}
			if n > 0 && n == len(wordsRe.FindAllString(s.Name, -1)) {
				n += 100 // "stiker" berarti Stiker, bukan Stiker hologram
			}
			switch {
			case n > best:
				best, tie, hit = n, false, s
			case n == best && n > 0:
				tie = true
			}
		}
		if best == 0 || tie || slices.ContainsFunc(out, func(p packItem) bool { return p.ProductID == hit.ID }) {
			continue
		}
		rest := strings.ToLower(part)
		for _, w := range wordsRe.FindAllString(strings.ToLower(hit.Name), -1) {
			if len(w) > 1 {
				rest = regexp.MustCompile(`\b`+regexp.QuoteMeta(w)+`\b`).ReplaceAllString(rest, " ")
			}
		}
		qty := 1
		if m := countRe.FindString(rest); m != "" {
			if qty = slices.Index(numbers, m); qty < 1 {
				qty, _ = strconv.Atoi(m) // paling banyak 3 digit
			}
			qty, counted = max(1, qty), true
		}
		out = append(out, packItem{hit.ID, qty})
	}
	return out, counted
}

// notMoneyRe: nominal bukan ciri produk dan bukan jumlah.
var notMoneyRe = regexp.MustCompile(`(?i)\brp\.? ?[\d.,]+( ?(rb|ribu|k|jt|juta)\b)?|\b\d+([.,]\d+)* ?(rb|ribu|k|jt|juta)\b|\b\d{1,3}(\.\d{3})+\b`)

// named mencari produk yang nama lengkapnya tertulis di text.
func named(selling []catalog.SKU, text string) (out []packItem) {
	for _, s := range mentioned(selling, text) {
		out = append(out, packItem{s.ID, 1})
	}
	return out
}
