package reports

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/conversations"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/platform/database"
)

// SalesReport adalah perkembangan penjualan selama Days hari terakhir, termasuk
// hari ini. Harinya mengikuti WIB.
type SalesReport struct {
	Days     int              `json:"days"`
	Total    deals.SalesTotal `json:"total"`
	Previous deals.SalesTotal `json:"previous"` // Days hari sebelumnya
	Booking  domain.Rupiah    `json:"booking"`  // bagian omzet yang baru booking fee
	Daily    []SalesDay       `json:"daily"`    // satu baris per hari, yang terlama lebih dulu
	Products []ProductSales   `json:"products"` // omzet terbesar lebih dulu
	Channels []ChannelSales   `json:"channels"`
	Funnel   Funnel           `json:"funnel"`
}

type SalesDay struct {
	Date string `json:"date"` // 2026-12-29
	deals.SalesTotal
}

type ProductSales struct {
	SKUID   int64         `json:"sku_id"`
	Name    string        `json:"name"`
	Qty     int           `json:"qty"`
	Revenue domain.Rupiah `json:"revenue"`
}

type ChannelSales struct {
	Channel string        `json:"channel"`
	Orders  int           `json:"orders"`
	Revenue domain.Rupiah `json:"revenue"`
}

// Funnel menghitung chat yang dimulai di periode ini. Pesanan marketplace tidak
// ikut, karena datangnya sudah terbayar.
type Funnel struct {
	Chats    int `json:"chats"`
	Bids     int `json:"bids"`
	Invoiced int `json:"invoiced"`
	Paid     int `json:"paid"`
}

func (h Reports) sales(r *http.Request) (any, error) {
	days := map[string]int{"": 7, "7": 7, "30": 30}[r.URL.Query().Get("days")]
	if days == 0 {
		return nil, fmt.Errorf("%w: periode harus 7 atau 30 hari", domain.ErrInvalidInput)
	}
	return h.Sales(r.Context(), days)
}

func (h Reports) Sales(ctx context.Context, days int) (r SalesReport, err error) {
	y, m, d := h.Now().In(domain.WIB).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, domain.WIB)
	from := today.AddDate(0, 0, 1-days)
	r = SalesReport{Days: days, Daily: make([]SalesDay, days), Products: []ProductSales{}, Channels: []ChannelSales{}}
	for i := range r.Daily {
		r.Daily[i].Date = from.AddDate(0, 0, i).Format(time.DateOnly)
	}
	err = database.Tx(ctx, h.DB, func(tx *sql.Tx) error {
		sales, err := deals.Sales(ctx, tx, h.Store, from.AddDate(0, 0, -days))
		if err != nil {
			return err
		}
		products, channels := map[int64]*ProductSales{}, map[string]*ChannelSales{}
		for _, s := range sales {
			if s.At.Before(from) {
				add(&r.Previous, s)
				continue
			}
			add(&r.Total, s)
			if i := int(s.At.Sub(from) / (24 * time.Hour)); i < days { // WIB tidak mengenal jam musim panas
				add(&r.Daily[i].SalesTotal, s)
			}
			if s.Booking() {
				r.Booking += s.Amount
			}
			c := channels[s.Channel]
			if c == nil {
				c = &ChannelSales{Channel: s.Channel}
				channels[s.Channel] = c
			}
			c.Orders++
			c.Revenue += s.Amount
			for _, p := range split(s) {
				if products[p.SKUID] == nil {
					products[p.SKUID] = &ProductSales{SKUID: p.SKUID}
				}
				products[p.SKUID].Qty += p.Qty
				products[p.SKUID].Revenue += p.Revenue
			}
		}
		for _, p := range products {
			s, err := catalog.Load(ctx, tx, h.Store, p.SKUID)
			if err != nil {
				return err
			}
			p.Name = s.Name
			r.Products = append(r.Products, *p)
		}
		for _, c := range channels {
			r.Channels = append(r.Channels, *c)
		}
		slices.SortFunc(r.Products, func(a, b ProductSales) int {
			return cmp.Or(cmp.Compare(b.Revenue, a.Revenue), cmp.Compare(a.SKUID, b.SKUID))
		})
		slices.SortFunc(r.Channels, func(a, b ChannelSales) int {
			return cmp.Or(cmp.Compare(b.Revenue, a.Revenue), cmp.Compare(a.Channel, b.Channel))
		})
		r.Funnel, err = h.funnel(ctx, tx, from)
		return err
	})
	return r, err
}

func add(t *deals.SalesTotal, s deals.Sale) {
	t.Revenue += s.Amount
	t.Profit += s.Profit
	t.Orders++
}

// split membagi uang sebuah paket ke produk isinya menurut harga jualnya. Sisa
// pembulatan masuk ke produk terakhir, jadi jumlahnya tetap sama.
func split(s deals.Sale) []ProductSales {
	if len(s.Items) == 0 {
		return []ProductSales{{SKUID: s.SKUID, Qty: s.Qty, Revenue: s.Amount}}
	}
	var list domain.Rupiah
	for _, it := range s.Items {
		list += it.ListPrice * domain.Rupiah(it.Qty)
	}
	left, out := s.Amount, make([]ProductSales, len(s.Items))
	for i, it := range s.Items {
		part := left
		if i < len(s.Items)-1 && list > 0 {
			part = domain.Rupiah(float64(s.Amount) * float64(it.ListPrice*domain.Rupiah(it.Qty)) / float64(list))
		}
		out[i] = ProductSales{SKUID: it.SKUID, Qty: it.Qty, Revenue: part}
		left -= part
	}
	return out
}

func (h Reports) funnel(ctx context.Context, q database.Querier, from time.Time) (f Funnel, err error) {
	chats, err := conversations.StartedSince(ctx, q, h.Store, from)
	if err != nil {
		return f, err
	}
	reached, err := deals.Reached(ctx, q, h.Store, from)
	f.Chats = len(chats)
	for _, id := range chats {
		r, bid := reached[id]
		if bid {
			f.Bids++
		}
		if r.Invoiced {
			f.Invoiced++
		}
		if r.Paid {
			f.Paid++
		}
	}
	return f, err
}
