package app

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/channels"
	"ai-deal-closer/internal/modules/conversations"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/modules/followups"
	"ai-deal-closer/internal/modules/reports"
	"ai-deal-closer/internal/platform/config"
	"ai-deal-closer/internal/platform/httpapi"
)

// tenant adalah satu toko yang sedang dipakai. Semua facade di dalamnya sudah
// terikat ke toko itu, dan tiap toko punya agen, kanal, dan SSE sendiri.
type tenant struct {
	app       *App
	store     domain.StoreID
	ledger    *deals.Ledger
	catalog   *catalog.Store
	payments  deals.Payments
	chats     *conversations.Store
	engine    *agent.Engine
	hub       httpapi.Hub
	handlers  map[string]http.HandlerFunc
	used      atomic.Int64 // detik unix permintaan terakhir
	briefing  sync.Mutex
	paying    sync.Mutex // membuat halaman bayar
	sending   sync.Mutex // mengirim balasan ke kanal
	answering sync.Map   // channels.Sender -> *sync.Mutex
}

func (a *App) newTenant(store domain.StoreID) *tenant {
	t := &tenant{app: a, store: store, ledger: deals.New(a.db, store, a.now), catalog: catalog.New(a.db, store), payments: deals.Payments{DB: a.db, Store: store},
		chats: conversations.New(a.db, store, a.now), handlers: map[string]http.HandlerFunc{}}
	t.engine = newEngine(a.db, store, t.ledger, a.env, a.model, a.publicURL, a.now, func(tr agent.Trace) { t.hub.Send(tr) })
	for _, r := range t.routes() {
		t.handlers[r.Pattern()] = r.Handler
	}
	return t
}

// tenant memuat toko saat pertama kali dipakai.
func (a *App) tenant(ctx context.Context, store domain.StoreID) (*tenant, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.tenants[store]; t != nil {
		return t, nil
	}
	guest, err := a.identity.Guest(ctx, store)
	if err != nil {
		return nil, err
	}
	t := a.newTenant(store)
	if a.env.Simulated() {
		// Hanya toko pengunjung yang diisi contoh. Owner mulai dari toko kosong.
		n, err := catalog.Count(ctx, a.db, store)
		if err == nil && n == 0 && guest {
			err = a.fillSample(ctx, store)
		}
		if err != nil {
			return nil, err
		}
		// Stok simulator hanya ada di memori, jadi sinkron ulang setelah restart.
		if err := t.catalog.ForgetSync(ctx); err != nil {
			return nil, err
		}
	}
	if err := t.engine.Tick(ctx); err != nil {
		return nil, err
	}
	a.tenants[store] = t
	return t, nil
}

func (t *tenant) routes() []httpapi.Route {
	d := t.deals()
	var out []httpapi.Route
	for _, m := range []interface{ Routes() []httpapi.Route }{
		t.reports(),
		d,
		catalog.HTTP{Catalog: t.catalog, Save: t.saveProduct, Import: t.importProducts, Archive: t.archiveProduct,
			SavePhoto: t.savePhoto, SaveDefaults: t.saveDefaults},
		conversations.HTTP{Start: t.startChat, Say: t.simulateSay, State: t.state, Handover: t.handover, Reply: t.reply, FollowUp: t.followUp},
		channels.SettingsHTTP{Connect: t.connect, Disconnect: t.disconnect},
		demo.HTTP{Restart: t.refillSample, State: t.state, Ledger: t.ledger, Pay: d.Pay, Direct: t.engine.DirectPayment},
	} {
		out = append(out, m.Routes()...)
	}
	return out
}

func (t *tenant) deals() deals.HTTP {
	return deals.HTTP{Ledger: t.ledger, Act: t.act, State: t.state, Payments: t.payments, Pick: t.catalog.Pick, Resume: t.engine.ResumeApproval, Chat: t.ownedChat}
}

func (t *tenant) reports() reports.Reports {
	return reports.Reports{DB: t.app.db, Store: t.store, Events: &t.hub, Now: t.app.now, FollowUps: t.followUps()}
}

func (t *tenant) followUps() followups.Store {
	return followups.Store{DB: t.app.db, ID: t.store, Now: t.app.now, PublicURL: t.app.publicURL}
}

func (t *tenant) orders() channels.Shop {
	return channels.Shop{Act: t.act, FindSKU: t.catalog.FindExternal, Check: t.payments.Check,
		Commit: func(ctx context.Context, d domain.Demand, id string) (any, error) {
			return t.ledger.CommitOrder(ctx, d, id)
		}}
}

func (t *tenant) state(ctx context.Context) (any, error) {
	return t.reports().State(ctx)
}

func (t *tenant) act(r *http.Request, actor, action string, args any, f func(context.Context) (any, error)) (any, error) {
	// Alur yang sudah dimulai diselesaikan walau browser menutup koneksi.
	ctx := context.WithoutCancel(r.Context())
	if _, err := t.engine.Do(ctx, actor, action, args, f); err != nil {
		return nil, err
	}
	return t.state(ctx)
}

func (t *tenant) startChat(ctx context.Context, skuID int64, channel, buyer, text string) error {
	sku, err := t.catalog.Pick(ctx, skuID)
	if skuID == 0 && errors.Is(err, domain.ErrInvalidInput) {
		sku, err = 0, nil // produknya lebih dari satu, agen mencari dari pesan buyer
	}
	if err != nil {
		return err
	}
	return t.engine.StartConversation(ctx, sku, channel, buyer, text)
}

// active melaporkan apakah dashboard toko ini baru saja dibuka.
func (t *tenant) active() bool { return time.Since(time.Unix(t.used.Load(), 0)) < 10*time.Minute }

// each menjalankan f untuk setiap toko secara paralel, supaya model yang lambat
// di satu toko tidak menahan toko lain.
func (a *App) each(ctx context.Context, stores []domain.StoreID, f func(*tenant) error) error {
	errs := make([]error, len(stores))
	var wg sync.WaitGroup
	for i, id := range stores {
		t, err := a.tenant(ctx, id)
		if err != nil {
			errs[i] = err
			continue
		}
		wg.Go(func() { errs[i] = f(t) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

// Tick dipanggil berkala: melepas reservasi yang lewat waktu di toko mana pun,
// dan menyamakan stok kanal di toko yang sedang dibuka.
func (a *App) Tick(ctx context.Context) error {
	stores, err := deals.StoresToSettle(ctx, a.db, a.now())
	if err != nil {
		return err
	}
	due := map[domain.StoreID]bool{}
	for _, id := range stores {
		due[id] = true
	}
	a.mu.Lock()
	for id, t := range a.tenants {
		if !due[id] && t.active() {
			stores = append(stores, id)
		}
	}
	a.mu.Unlock()
	return a.each(ctx, stores, func(t *tenant) error { return t.engine.Tick(ctx) })
}

// Recover meneruskan percakapan agen yang terputus karena restart. Aman
// dipanggil bertumpuk; percakapan yang sedang berjalan dilewati.
func (a *App) Recover(ctx context.Context) error {
	stores, err := conversations.StoresWithUnfinishedRun(ctx, a.db)
	if err != nil {
		return err
	}
	return a.each(ctx, stores, func(t *tenant) error { return t.engine.Recover(ctx) })
}

// BriefApprovals meminta sub-agent menganalisis approval yang menunggu. Aman
// dipanggil bertumpuk; toko yang sedang dianalisis dilewati.
func (a *App) BriefApprovals(ctx context.Context) error {
	stores, err := deals.StoresWithPendingApproval(ctx, a.db)
	if err != nil {
		return err
	}
	return a.each(ctx, stores, func(t *tenant) error {
		if !t.briefing.TryLock() {
			return nil
		}
		defer t.briefing.Unlock()
		return t.engine.BriefApprovals(ctx)
	})
}

// Sweep menghapus toko pengunjung yang sesinya sudah habis.
func (a *App) Sweep(ctx context.Context) error {
	stores, err := a.identity.AbandonedGuests(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range stores {
		errs = append(errs, a.deleteGuest(ctx, id))
	}
	return errors.Join(errs...)
}

func (a *App) deleteGuest(ctx context.Context, id domain.StoreID) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	wipe := func() error { return deleteStore(ctx, a.db, id) }
	if t := a.tenants[id]; t != nil {
		if err := t.engine.Exclusive(wipe); err != nil {
			return err
		}
		delete(a.tenants, id)
		return nil
	}
	return wipe()
}

func newEngine(db *sql.DB, store domain.StoreID, l *deals.Ledger, env config.Env, model llm.Model, publicURL string, now func() time.Time, notify func(agent.Trace)) *agent.Engine {
	// Production belum punya kanal resmi, jadi agen tidak bisa menghubungi siapa pun.
	var chs []channels.Adapter
	if env.Simulated() {
		chs = demo.Simulators()
	}
	return agent.New(agent.Config{
		Deals: l, Catalog: catalog.New(db, store), Chats: conversations.New(db, store, now),
		Payments: deals.Payments{DB: db, Store: store}, Model: model, Notify: notify, Now: now, PublicURL: publicURL,
	}, chs...)
}
