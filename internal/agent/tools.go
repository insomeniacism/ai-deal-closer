package agent

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ai-deal-closer/internal/channel"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/ledger"
)

type demandArg struct {
	DemandID int64 `json:"demand_id"`
}

type skuArg struct {
	SKUID int64 `json:"sku_id"`
}

type promiseArg struct {
	PromiseID int64 `json:"promise_id"`
}

type approvalArg struct {
	DemandID int64  `json:"demand_id"`
	Reason   string `json:"reason"`
}

type PaymentLink struct {
	Order  ledger.Order `json:"order"`
	URL    string       `json:"url,omitempty"`
	PayVia string       `json:"pay_via"` // link, atau channel_checkout untuk marketplace
}

type SyncResult struct {
	Available int      `json:"available"`
	Channels  []string `json:"channels"`
}

type Restock struct {
	Qty          int           `json:"qty"`
	Buyers       int           `json:"buyers"`
	Contribution domain.Rupiah `json:"contribution"` // potensi bila semua terpenuhi
}

func (e *Engine) evaluateDemand(ctx context.Context, a demandArg) (domain.Evaluation, error) {
	d, cogs, m, err := e.ledger.Demand(ctx, a.DemandID)
	if err != nil {
		return domain.Evaluation{}, err
	}
	return domain.Evaluate(d, cogs, m), nil
}

func (e *Engine) allocateStock(ctx context.Context, a skuArg) ([]ledger.Decision, error) {
	return e.ledger.Allocate(ctx, a.SKUID)
}

func (e *Engine) reserveStock(ctx context.Context, a demandArg) (ledger.Promise, error) {
	return e.ledger.Reserve(ctx, a.DemandID)
}

func (e *Engine) expireReservation(ctx context.Context, _ struct{}) ([]ledger.Promise, error) {
	return e.ledger.ExpireDue(ctx)
}

func (e *Engine) requestApproval(ctx context.Context, a approvalArg) (int64, error) {
	return e.ledger.RequestApproval(ctx, a.DemandID, a.Reason)
}

func (e *Engine) counteroffer(ctx context.Context, a demandArg) (domain.Offer, error) {
	d, _, _, err := e.ledger.Demand(ctx, a.DemandID)
	if err != nil {
		return domain.Offer{}, err
	}
	ch, err := e.channel(d.Channel)
	if err != nil {
		return domain.Offer{}, err
	}
	if !ch.Policy().DirectNegotiation {
		return domain.Offer{}, fmt.Errorf("%w: nego langsung tidak diizinkan di %s", ledger.ErrInvalidState, d.Channel)
	}
	o, err := e.ledger.MakeOffer(ctx, d.ID, e.cfg.TransferFee)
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

func (e *Engine) promiseChannel(ctx context.Context, promiseID int64) (ch channel.Adapter, convID int64, err error) {
	var name string
	if err := e.db.QueryRowContext(ctx, `SELECT d.channel, coalesce(d.conversation_id, 0) FROM promises p
		JOIN demands d ON d.id = p.demand_id WHERE p.id = ?`, promiseID).Scan(&name, &convID); err != nil {
		return nil, 0, err
	}
	ch, err = e.channel(name)
	return ch, convID, err
}

func (e *Engine) createPaymentLink(ctx context.Context, a promiseArg) (PaymentLink, error) {
	ch, convID, err := e.promiseChannel(ctx, a.PromiseID)
	if err != nil {
		return PaymentLink{}, err
	}
	o, err := e.ledger.CreateOrder(ctx, a.PromiseID)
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
	if convID != 0 && l.URL != "" {
		// Tautan ditulis server, bukan model, dan hanya sekali per order.
		_, err = e.db.ExecContext(ctx, `INSERT INTO messages (conversation_id, sender, text, order_id, created_at)
			VALUES (?, 'system', ?, ?, ?) ON CONFLICT (order_id) DO NOTHING`,
			convID, fmt.Sprintf("Stok sudah direservasi. Total %s, bayar di %s", o.Amount, l.URL), o.ID, time.Now().UnixMilli())
	}
	return l, err
}

func (e *Engine) syncChannelStock(ctx context.Context, a skuArg) (SyncResult, error) {
	n, err := e.ledger.Available(ctx, a.SKUID)
	if err != nil {
		return SyncResult{}, err
	}
	rows, err := e.db.QueryContext(ctx, `SELECT channel, external_sku FROM channel_mappings WHERE sku_id = ? ORDER BY channel`, a.SKUID)
	if err != nil {
		return SyncResult{}, err
	}
	defer rows.Close()
	var targets [][2]string
	for rows.Next() {
		var t [2]string
		if err := rows.Scan(&t[0], &t[1]); err != nil {
			return SyncResult{}, err
		}
		targets = append(targets, t)
	}
	if err := rows.Err(); err != nil {
		return SyncResult{}, err
	}
	res := SyncResult{Available: n, Channels: []string{}}
	var errs []error
	for _, t := range targets {
		ch, err := e.channel(t[0])
		if err == nil {
			err = ch.PushStock(ctx, t[1], n)
		}
		if err == nil {
			_, err = e.db.ExecContext(ctx, `UPDATE channel_mappings SET synced_stock = ? WHERE channel = ? AND sku_id = ?`, n, t[0], a.SKUID)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t[0], err))
			continue
		}
		res.Channels = append(res.Channels, t[0])
	}
	return res, errors.Join(errs...)
}

func (e *Engine) proposeRestock(ctx context.Context, a skuArg) (r Restock, err error) {
	err = e.db.QueryRowContext(ctx, `SELECT coalesce(sum(u.qty), 0), count(*), coalesce(sum(u.qty * (u.price - s.cogs
		- c.channel_fee - c.payment_fee - c.shipping_subsidy - c.promo - c.packing - c.expected_loss)), 0)
		FROM unmet_demands u JOIN skus s ON s.id = u.sku_id JOIN cost_components c ON c.demand_id = u.demand_id
		WHERE u.sku_id = ?`, a.SKUID).Scan(&r.Qty, &r.Buyers, &r.Contribution)
	return r, err
}

// ProposeRestock menghitung usulan restock terkini tanpa mencatat audit.
func (e *Engine) ProposeRestock(ctx context.Context, skuID int64) (Restock, error) {
	return e.proposeRestock(ctx, skuArg{skuID})
}

func (e *Engine) channel(name string) (channel.Adapter, error) {
	ch, ok := e.channels[name]
	if !ok {
		return nil, fmt.Errorf("kanal %q tidak terpasang", name)
	}
	return ch, nil
}
