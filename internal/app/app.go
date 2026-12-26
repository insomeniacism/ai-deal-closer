// Package app adalah satu-satunya tempat merangkai modul, agen, dan HTTP.
package app

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/doku"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/internal/modules/channels"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/modules/identity"
	"ai-deal-closer/internal/platform/config"
	"ai-deal-closer/internal/platform/database"
	"ai-deal-closer/internal/platform/httpapi"
	"ai-deal-closer/web"
)

type Options struct {
	DB            *sql.DB
	Env           config.Env
	WebhookSecret []byte
	Model         llm.Model
	TrustProxy    bool
	PublicURL     string            // alamat yang bisa dibuka buyer
	Gateway       *doku.Client      // nil: pembayaran disimulasikan
	Channels      channels.Accounts // DB dan Now diisi New
	Now           func() time.Time  // boleh nil
	Register      bool              // pendaftaran owner lewat web dibuka
}

type App struct {
	env       config.Env
	db        *sql.DB
	secret    []byte
	model     llm.Model
	now       func() time.Time
	identity  *identity.Service
	login     identity.HTTP
	publicURL string
	gateway   *doku.Client
	accounts  channels.Accounts
	listeners map[string]context.CancelFunc // hanya disentuh Listen
	invoices  httpapi.Limiter               // per alamat klien, untuk halaman invoice
	buyers    httpapi.Limiter               // pesan per buyer di kanal sungguhan
	clientIP  func(*http.Request) string
	actions   httpapi.Limiter // aksi per toko, supaya satu pengunjung tidak menghabiskan kuota LLM

	mu      sync.Mutex
	tenants map[domain.StoreID]*tenant
}

func New(o Options) (*App, error) {
	if len(o.WebhookSecret) == 0 {
		return nil, errors.New("webhook secret kosong")
	}
	if !o.Env.Simulated() && o.Env != config.Production {
		return nil, errors.New("mode aplikasi tidak dikenal")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	a := &App{env: o.Env, db: o.DB, secret: o.WebhookSecret, model: o.Model, now: o.Now,
		identity: identity.New(o.DB, o.Now), tenants: map[domain.StoreID]*tenant{},
		publicURL: strings.TrimRight(o.PublicURL, "/"), gateway: o.Gateway, accounts: o.Channels, listeners: map[string]context.CancelFunc{},
		clientIP: httpapi.ClientIP(o.TrustProxy), invoices: httpapi.Limiter{Max: 600, Window: 10 * time.Minute}, buyers: httpapi.Limiter{Max: 60, Window: time.Hour},
		actions: httpapi.Limiter{Max: 120, Window: time.Hour}}
	a.accounts.DB, a.accounts.Now = o.DB, o.Now
	a.login = identity.HTTP{Service: a.identity, Guests: o.Env.Simulated(), Secure: o.Env == config.Production, Register: o.Register,
		ClientIP: a.clientIP,
		Logins:   &httpapi.Limiter{Max: 20, Window: 15 * time.Minute},
		Live:     a.accounts.Box != nil, Gateway: a.gateway != nil, PublicURL: a.publicURL,
		Starts: &httpapi.Limiter{Max: 30, Window: time.Hour}}
	return a, nil
}

// NewDemoStore membuat toko demo tanpa HTTP dan tanpa login. Dipakai eval.
// many mengisi katalog contoh, dan ID produknya 0 karena buyer belum memilih.
func NewDemoStore(ctx context.Context, db *sql.DB, model llm.Model, many bool) (*agent.Engine, int64, error) {
	store, err := identity.CreateStore(ctx, db, "Eval", false, time.Now())
	if err != nil {
		return nil, 0, err
	}
	sku, err := demo.Reset(ctx, db, store)
	if many {
		sku = 0
		for _, s := range demo.SampleCatalog {
			_, e := demo.AddSKU(ctx, db, store, s)
			err = errors.Join(err, e)
		}
	}
	return newEngine(db, store, deals.New(db, store, nil), config.Demo, model, "", nil, func(agent.Trace) {}), sku, err
}

func deleteStore(ctx context.Context, db *sql.DB, id domain.StoreID) error {
	return database.Tx(ctx, db, func(tx *sql.Tx) error {
		if err := demo.Wipe(ctx, tx, id); err != nil {
			return err
		}
		return identity.DeleteGuest(ctx, tx, id)
	})
}

// rates: angka awal hanya ilustrasi, jadi tidak pernah dipakai di production.
func rates(db *sql.DB, store domain.StoreID, env config.Env) deals.Rates {
	r := deals.Rates{DB: db, Store: store}
	if env.Simulated() {
		r.Base = demo.Rates
	}
	return r
}

// Routes adalah daftar lengkap rute yang dipasang pada mode ini.
func (a *App) Routes() []httpapi.Route {
	out := []httpapi.Route{
		{Method: "GET", Path: "/health", Access: httpapi.Public, Handler: httpapi.Handle(func(*http.Request) (any, error) {
			return map[string]any{"ok": true, "service": "ai-deal-closer"}, nil
		})},
		{Method: "GET", Path: "/", Access: httpapi.Public, Handler: web.Handler().ServeHTTP},
	}
	out = append(out, a.login.Routes()...)
	out = append(out, a.invoiceRoutes()...)
	out = append(out, channels.WebhookHTTP{Accounts: a.accounts}.Routes()...)
	out = append(out, deals.Webhook{DB: a.db, Secret: a.secret, Open: func(ctx context.Context, id domain.StoreID) (deals.HTTP, error) {
		t, err := a.tenant(ctx, id)
		if err != nil {
			return deals.HTTP{}, err
		}
		return t.deals(), nil
	}}.Routes()...)
	out = append(out, channels.HTTP{Secret: a.secret, Open: func(ctx context.Context, id domain.StoreID) (channels.Shop, error) {
		t, err := a.tenant(ctx, id)
		if err != nil {
			return channels.Shop{}, err
		}
		return t.orders(), nil
	}}.Routes()...)
	// Toko 0 tidak pernah ada; dipakai hanya untuk membaca daftar rutenya.
	for _, r := range a.newTenant(0).routes() {
		r.Handler = a.dispatch(r.Pattern())
		out = append(out, r)
	}
	if a.env.Simulated() {
		return out
	}
	return slices.DeleteFunc(out, func(r httpapi.Route) bool { return r.Access == httpapi.Demo })
}

// dispatch meneruskan permintaan ke handler milik toko pemegang sesi.
func (a *App) dispatch(pattern string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t, err := a.tenant(r.Context(), identity.From(r.Context()).Store)
		if err != nil {
			httpapi.WriteError(w, r, err)
			return
		}
		t.used.Store(time.Now().Unix())
		t.handlers[pattern](w, r)
	}
}

func (a *App) Handler() http.Handler { return httpapi.Mount(a.Routes(), a.allow) }

// allow membuktikan sesi untuk semua rute toko, termasuk simulator.
func (a *App) allow(r *http.Request, access httpapi.Access) (context.Context, error) {
	switch access {
	case httpapi.Public, httpapi.Auth, httpapi.Signed: // Signed memeriksa tanda tangannya sendiri
		return r.Context(), nil
	case httpapi.Token:
		if !a.invoices.Allow(a.clientIP(r)) {
			return r.Context(), httpapi.ErrRateLimited
		}
		return r.Context(), nil
	}
	ctx, err := a.login.Authorize(r)
	if err != nil {
		return ctx, err
	}
	if r.Method != http.MethodGet && a.env.Simulated() && !a.actions.Allow(strconv.FormatInt(int64(identity.From(ctx).Store), 10)) {
		return ctx, httpapi.ErrRateLimited
	}
	return ctx, nil
}
