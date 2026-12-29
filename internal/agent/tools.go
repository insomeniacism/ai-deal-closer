package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/channels"
	"ai-deal-closer/internal/modules/deals"
)

type demandArg struct {
	DemandID int64 `json:"demand_id"`
}

type skuArg struct {
	SKUID int64 `json:"sku_id"`
}

type skusArg struct {
	SKUIDs []int64 `json:"sku_ids"`
}

type promiseArg struct {
	PromiseID int64 `json:"promise_id"`
}

type approvalArg struct {
	DemandID int64  `json:"demand_id"`
	Reason   string `json:"reason"`
}

type PaymentLink struct {
	Order  deals.Order `json:"order"`
	URL    string      `json:"-"`       // memuat token invoice, jadi tidak ikut jejak audit
	PayVia string      `json:"pay_via"` // link, atau channel_checkout untuk marketplace
}

type SyncResult struct {
	Products int      `json:"products"`
	Channels []string `json:"channels"`
}

func (e *Engine) evaluateDemand(ctx context.Context, a demandArg) (domain.Evaluation, error) {
	d, cogs, m, err := e.cfg.Deals.Demand(ctx, a.DemandID)
	if err != nil {
		return domain.Evaluation{}, err
	}
	return domain.Evaluate(d, cogs, m), nil
}

func (e *Engine) allocateStock(ctx context.Context, a skuArg) ([]deals.Decision, error) {
	return e.cfg.Deals.Allocate(ctx, a.SKUID)
}

func (e *Engine) allocatePackage(ctx context.Context, a demandArg) (deals.Decision, error) {
	return e.cfg.Deals.AllocatePackage(ctx, a.DemandID)
}

func (e *Engine) reserveStock(ctx context.Context, a demandArg) (deals.Promise, error) {
	return e.cfg.Deals.Reserve(ctx, a.DemandID)
}

func (e *Engine) expireReservation(ctx context.Context, _ struct{}) ([]deals.Promise, error) {
	return e.cfg.Deals.ExpireDue(ctx)
}

func (e *Engine) requestApproval(ctx context.Context, a approvalArg) (int64, error) {
	return e.cfg.Deals.RequestApproval(ctx, a.DemandID, a.Reason)
}

func (e *Engine) counteroffer(ctx context.Context, a demandArg) (domain.Offer, error) {
	d, _, _, err := e.cfg.Deals.Demand(ctx, a.DemandID)
	if err != nil {
		return domain.Offer{}, err
	}
	ch, err := e.channel(d.Channel)
	if err != nil {
		return domain.Offer{}, err
	}
	if !ch.Policy().DirectNegotiation {
		return domain.Offer{}, fmt.Errorf("%w: nego langsung tidak diizinkan di %s", domain.ErrInvalidState, d.Channel)
	}
	o, err := e.cfg.Deals.MakeOffer(ctx, d.ID)
	if err != nil {
		return o, err
	}
	return o, ch.SendBuyerMessage(ctx, d.Buyer, fmt.Sprintf("Bisa kami proses di harga %s dengan pembayaran %s.", o.Price, o.Payment))
}

// DirectPayment melaporkan apakah order dibayar lewat tautan kita sendiri,
// bukan lewat checkout kanal.
func (e *Engine) DirectPayment(ctx context.Context, promiseID int64) (bool, error) {
	ch, _, err := e.promiseChannel(ctx, promiseID)
	if err != nil {
		return false, err
	}
	return ch.Policy().DirectPayment, nil
}

func (e *Engine) promiseChannel(ctx context.Context, promiseID int64) (ch channels.Adapter, convID int64, err error) {
	d, err := e.cfg.Deals.PromiseDemand(ctx, promiseID)
	if err != nil {
		return nil, 0, err
	}
	ch, err = e.channel(d.Channel)
	return ch, d.ConversationID, err
}

func (e *Engine) createPaymentLink(ctx context.Context, a promiseArg) (PaymentLink, error) {
	ch, convID, err := e.promiseChannel(ctx, a.PromiseID)
	if err != nil {
		return PaymentLink{}, err
	}
	o, err := e.cfg.Deals.CreateOrder(ctx, a.PromiseID)
	if err != nil {
		return PaymentLink{}, err
	}
	l := PaymentLink{Order: o, PayVia: "link"}
	if l.URL, err = ch.CreateCheckout(ctx, o.Token); err != nil {
		return l, err
	}
	if l.URL == "" {
		l.PayVia = "channel_checkout"
	}
	if convID == 0 || l.URL == "" {
		return l, nil
	}
	inv, err := e.cfg.Deals.Invoice(ctx, o.Token)
	if err != nil {
		return l, err
	}
	ships, err := e.ships(ctx, inv.Lines())
	if err != nil {
		return l, err
	}
	// Tautan ditulis server, bukan model, dan hanya sekali per order.
	return l, e.cfg.Chats.SendLink(ctx, convID, o.ID, linkText(inv, e.cfg.PublicURL+l.URL, ships))
}

func linkText(v deals.Invoice, url string, ships bool) string {
	due := v.ExpiresAt.In(domain.WIB).Format("2/1/2006 15.04") + " WIB"
	switch {
	case v.Payment == domain.PaymentCOD:
		return fmt.Sprintf("Invoice %s. Total %s, dibayar ke kurir saat barang tiba. Rinciannya di %s", v.Number, withShipping(v.Total.String(), ships), url)
	case v.Amount < v.Total:
		return fmt.Sprintf("Invoice %s. Booking fee %s dari total %s. Bayar sebelum %s di %s", v.Number, v.Amount, v.Total, due, url)
	}
	return fmt.Sprintf("Invoice %s. Total %s. Bayar sebelum %s di %s", v.Number, withShipping(v.Total.String(), ships), due, url)
}

// syncChannelStock menyamakan beberapa produk sekaligus, supaya impor CSV
// tercatat sebagai satu langkah.
func (e *Engine) syncChannelStock(ctx context.Context, a skusArg) (SyncResult, error) {
	res := SyncResult{Channels: []string{}}
	levels, err := e.cfg.Deals.Levels(ctx)
	if err != nil {
		return res, err
	}
	var errs []error
	for _, id := range a.SKUIDs {
		targets, err := e.cfg.Catalog.Mappings(ctx, id)
		if err != nil {
			return res, err
		}
		for _, t := range targets {
			ch, err := e.channel(t.Channel)
			if err == nil {
				err = ch.PushStock(ctx, t.ExternalSKU, levels[id])
			}
			if err == nil {
				err = e.cfg.Catalog.SetSynced(ctx, t.Channel, id, levels[id])
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", t.Channel, err))
			} else if !slices.Contains(res.Channels, t.Channel) {
				res.Channels = append(res.Channels, t.Channel)
			}
		}
	}
	res.Products = len(a.SKUIDs)
	return res, errors.Join(errs...)
}

func (e *Engine) proposeRestock(ctx context.Context, a skuArg) (deals.Restock, error) {
	return e.cfg.Deals.Restock(ctx, a.SKUID)
}

func (e *Engine) channel(name string) (channels.Adapter, error) {
	ch, ok := e.channels[name]
	if !ok {
		return nil, fmt.Errorf("kanal %q tidak terpasang", name)
	}
	return ch, nil
}
