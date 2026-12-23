package demo

import (
	"context"
	"fmt"
	"net/http"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/platform/httpapi"
)

// HTTP berisi tombol demo dan pembayaran sandbox: tidak ada uang sungguhan.
// Hanya dipasang internal/app pada mode simulasi.
type HTTP struct {
	Restart func(context.Context) error // Reset tanpa ada alur agen lain
	Act     httpapi.Act
	State   func(context.Context) (any, error)
	Ledger  *deals.Ledger
	Pay     func(*http.Request, deals.Payment) (any, error)
	// Direct melaporkan apakah janji dibayar lewat tautan kita sendiri.
	Direct func(ctx context.Context, promiseID int64) (bool, error)
}

func (h HTTP) Routes() []httpapi.Route {
	return []httpapi.Route{
		{Method: "POST", Path: "/api/demo/reset", Access: httpapi.Demo, Handler: httpapi.Handle(h.reset)},
		{Method: "POST", Path: "/api/demo/run", Access: httpapi.Demo, Handler: httpapi.Handle(h.run)},
		{Method: "POST", Path: "/pay/{token}", Access: httpapi.Demo, Handler: httpapi.Handle(h.sandboxPay)},
		{Method: "POST", Path: "/api/simulator/orders/{id}/pay", Access: httpapi.Demo, Handler: httpapi.Handle(h.channelPay)},
	}
}

func (h HTTP) reset(r *http.Request) (any, error) {
	if err := h.Restart(r.Context()); err != nil {
		return nil, err
	}
	return h.State(r.Context())
}

func (h HTTP) run(r *http.Request) (any, error) {
	if err := h.Restart(r.Context()); err != nil {
		return nil, err
	}
	return h.Act(r, "buyer", "demands_received", nil, func(ctx context.Context, sku int64) (any, error) {
		var ids []int64
		for _, d := range Demands(sku) {
			id, err := h.Ledger.AddDemand(ctx, d)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		return ids, nil
	})
}

// sandboxPay menggantikan halaman bayar gateway.
func (h HTTP) sandboxPay(r *http.Request) (any, error) {
	return h.pay(r, r.PathValue("token"), true)
}

// channelPay mensimulasikan buyer membayar lewat checkout marketplace.
func (h HTTP) channelPay(r *http.Request) (any, error) {
	id, err := httpapi.PathID(r)
	if err != nil {
		return nil, err
	}
	token, err := h.Ledger.OrderToken(r.Context(), id)
	if err != nil {
		return nil, err
	}
	return h.pay(r, token, false)
}

func (h HTTP) pay(r *http.Request, token string, direct bool) (any, error) {
	o, err := h.Ledger.FindOrder(r.Context(), token)
	if err != nil {
		return nil, err
	}
	got, err := h.Direct(r.Context(), o.PromiseID)
	if err != nil {
		return nil, err
	}
	if got != direct {
		return nil, fmt.Errorf("%w: order ini dibayar lewat jalur kanal yang lain", domain.ErrInvalidState)
	}
	return h.Pay(r, deals.Payment{Token: o.Token, Ref: fmt.Sprintf("SANDBOX-%d", o.ID), Amount: o.Amount})
}
