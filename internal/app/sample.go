package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/conversations"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/modules/identity"
	"ai-deal-closer/internal/platform/config"
	"ai-deal-closer/internal/platform/database"
)

// fillSample mengisi toko dengan data contoh. Setiap deal dijalankan lewat
// ledger dan agen yang asli, hanya jamnya yang dimundurkan. Negosiatornya aturan
// tetap, supaya cepat, selalu sama, dan tidak memakai kuota LLM.
func (a *App) fillSample(ctx context.Context, store domain.StoreID) error {
	ids := map[string]int64{}
	if err := database.Tx(ctx, a.db, func(tx *sql.Tx) (err error) {
		if err := demo.Wipe(ctx, tx, store); err != nil {
			return err
		}
		for _, s := range append([]catalog.SKU{demo.SampleSKU}, demo.SampleCatalog...) {
			s.Physical += demo.Sold(s.Code)
			if ids[s.Code], err = demo.AddSKU(ctx, tx, store, s); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	end := a.now()
	at := end
	clock := func() time.Time { return at }
	ledger, chats := deals.New(a.db, store, clock), conversations.New(a.db, store, clock)
	e := newEngine(a.db, store, ledger, a.env, agent.Rules{}, a.publicURL, clock, func(agent.Trace) {})

	// Riwayat dicatat sekali jalan, supaya stok kanal tidak disamakan ulang untuk tiap pesanan lama.
	if _, err := e.Do(ctx, "channel", "order_confirmed", map[string]int{"history": len(demo.SampleHistory)}, func(ctx context.Context) (any, error) {
		for i, s := range demo.SampleHistory {
			at = end.Add(-s.Ago)
			order := domain.Demand{SKUID: ids[s.Code], Channel: s.Channel, Buyer: "Pembeli " + strings.ToUpper(s.Channel[:1]) + s.Channel[1:], Qty: s.Qty, Price: s.Price, Payment: domain.PaymentChannel}
			if c, err := ledger.CommitOrder(ctx, order, fmt.Sprintf("RIWAYAT-%d", i+1)); err != nil {
				return nil, fmt.Errorf("riwayat contoh %d: %w", i+1, err)
			} else if c.Status != "fulfilled" {
				return nil, fmt.Errorf("riwayat contoh %d: stok kurang", i+1)
			}
		}
		return nil, nil
	}); err != nil {
		return err
	}
	for i, d := range demo.SampleDeals {
		at = end.Add(-d.Ago)
		// Reservasi yang lewat waktu sebelum deal ini dimulai dilepas lebih dulu.
		if err := e.Tick(ctx); err != nil {
			return err
		}
		if err := playSample(ctx, e, ledger, chats, ids[demo.SampleSKU.Code], fmt.Sprintf("CONTOH-%d", i+1), d, func(t time.Duration) { at = at.Add(t) }); err != nil {
			return fmt.Errorf("data contoh %s: %w", d.Buyer, err)
		}
	}
	at = end
	return errors.Join(e.Tick(ctx), e.BriefApprovals(ctx))
}

// AddSampleOwner membuat akun owner yang tokonya langsung berisi data contoh,
// untuk mencoba aplikasi di komputer sendiri.
func AddSampleOwner(ctx context.Context, db *sql.DB, env config.Env, email, password, storeName string) error {
	if !env.Simulated() {
		return fmt.Errorf("%w: data contoh tidak dipakai di production", domain.ErrInvalidState)
	}
	a := &App{env: env, db: db, now: time.Now, identity: identity.New(db, nil)}
	store, err := a.identity.CreateOwner(ctx, email, password, storeName)
	if err != nil {
		return err
	}
	return a.fillSample(ctx, store)
}

func commitSample(ctx context.Context, e *agent.Engine, l *deals.Ledger, order domain.Demand, ref string) error {
	_, err := e.Do(ctx, "channel", "order_confirmed", map[string]string{"order_id": ref}, func(ctx context.Context) (any, error) {
		return l.CommitOrder(ctx, order, ref)
	})
	return err
}

func playSample(ctx context.Context, e *agent.Engine, l *deals.Ledger, chats *conversations.Store, sku int64, ref string, d demo.SampleDeal, wait func(time.Duration)) error {
	if d.Channel != "" {
		return commitSample(ctx, e, l, domain.Demand{SKUID: sku, Channel: d.Channel, Buyer: d.Buyer, Qty: 1, Price: d.Price, Payment: domain.PaymentChannel}, ref)
	}
	conv, err := chats.Open(ctx, sku, "whatsapp", d.Buyer)
	if err != nil {
		return err
	}
	for _, text := range d.Says {
		if err := e.Say(ctx, conv, text); err != nil {
			return err
		}
		wait(2 * time.Minute)
	}
	if d.Ending == demo.Open {
		return nil
	}
	demand, err := l.ChatDemand(ctx, conv, sku)
	if err != nil {
		return err
	}
	if d.Ending == demo.Paid {
		orders, err := l.DemandOrders(ctx, demand.ID)
		if err != nil {
			return err
		}
		token, err := l.OrderToken(ctx, slices.Max(append(orders, 0)))
		if err != nil {
			return err
		}
		_, err = e.Do(ctx, "payment", "payment_received", map[string]string{"ref": ref}, func(ctx context.Context) (any, error) {
			return l.ConfirmPayment(ctx, token, ref, demand.Price*domain.Rupiah(demand.Qty))
		})
		return err
	}
	pending, err := l.PendingApprovals(ctx)
	if err != nil || len(pending) == 0 {
		return errors.Join(err, errors.New("tidak ada approval untuk ditolak"))
	}
	id := pending[len(pending)-1]
	if _, err := e.Do(ctx, "owner", "approval_decided", map[string]any{"approval_id": id, "approve": false}, func(ctx context.Context) (any, error) {
		return nil, l.DecideApproval(ctx, id, false, "")
	}); err != nil {
		return err
	}
	return e.ResumeApproval(ctx, id)
}

// refillSample mengembalikan toko pengunjung ke data contoh.
func (t *tenant) refillSample(ctx context.Context) error {
	guest, err := t.app.identity.Guest(ctx, t.store)
	if err != nil {
		return err
	}
	if !guest {
		return fmt.Errorf("%w: hanya toko demo yang bisa diisi ulang", domain.ErrInvalidState)
	}
	ctx = context.WithoutCancel(ctx)
	if err := t.engine.Exclusive(func() error {
		if err := t.app.fillSample(ctx, t.store); err != nil {
			return err
		}
		return t.catalog.ForgetSync(ctx)
	}); err != nil {
		return err
	}
	return t.engine.Tick(ctx)
}
