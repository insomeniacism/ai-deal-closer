package agent

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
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
	return ""
}

// asksOwnerRe mengenali jawaban yang menjanjikan kabar dari admin atau owner.
var asksOwnerRe = regexp.MustCompile(`(?i)\b(admin|owner|pemilik|tim)\b[^.!?\n]*\b(konfirmasi\w*|mengonfirmasi\w*|kabari|mengabari|kabarin|jawab|menjawab|cek|bantu|membantu|hubungi|menghubungi)\b` +
	`|\b(tanya\w*|konfirmasi\w*|cek\w*|pastikan|pastiin|teruskan)\b[^.!?\n]*\b(admin|owner|pemilik|tim)\b`)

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
