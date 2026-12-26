package channels

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/httpapi"
)

// Shop adalah aksi satu toko yang dibutuhkan webhook kanal.
type Shop struct {
	Act     httpapi.Act
	FindSKU func(ctx context.Context, channel, externalSKU string) (int64, error)
	// Quote menghitung biaya per unit untuk checkout di kanal.
	Quote  func(ctx context.Context, channel string, pay domain.PaymentMethod, skuID int64, price domain.Rupiah) (domain.Costs, error)
	Commit func(ctx context.Context, d domain.Demand, externalID string) (any, error)
}

// HTTP menerima kejadian dari kanal penjualan.
type HTTP struct {
	Open   func(context.Context, domain.StoreID) (Shop, error)
	Secret []byte
}

func (h HTTP) Routes() []httpapi.Route {
	return []httpapi.Route{
		{Method: "POST", Path: "/api/webhooks/orders", Access: httpapi.Signed, Handler: httpapi.Handle(h.order)},
	}
}

// order menerima pesanan yang sudah final di marketplace.
func (h HTTP) order(r *http.Request) (any, error) {
	var in struct {
		StoreID     domain.StoreID `json:"store_id"` // dijamin tanda tangan, bukan pilihan klien
		Channel     string         `json:"channel"`
		OrderID     string         `json:"order_id"`
		ExternalSKU string         `json:"external_sku"`
		Buyer       string         `json:"buyer"`
		Qty         int            `json:"qty"`
		Price       domain.Rupiah  `json:"price"`
	}
	if err := httpapi.ReadSigned(r, h.Secret, &in); err != nil {
		return nil, err
	}
	shop, err := h.Open(r.Context(), in.StoreID)
	if err != nil {
		return nil, err
	}
	if _, err := shop.Act(r, "channel", "order_confirmed", in, func(ctx context.Context) (any, error) {
		sku, err := shop.FindSKU(ctx, in.Channel, in.ExternalSKU)
		if errors.Is(err, domain.ErrNotFound) {
			return nil, fmt.Errorf("%w: SKU kanal %q belum dipetakan", err, in.ExternalSKU)
		}
		if err != nil {
			return nil, err
		}
		costs, err := shop.Quote(ctx, in.Channel, domain.PaymentChannel, sku, in.Price)
		if err != nil {
			return nil, err
		}
		return shop.Commit(ctx, domain.Demand{SKUID: sku, Channel: in.Channel, Buyer: in.Buyer,
			Qty: in.Qty, Price: in.Price, Payment: domain.PaymentChannel, Costs: costs}, in.OrderID)
	}); err != nil {
		return nil, err
	}
	return httpapi.OK, nil // pengirim webhook tidak perlu melihat isi toko
}
