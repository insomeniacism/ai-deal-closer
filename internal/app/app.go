// Package app adalah satu-satunya tempat merangkai modul, agen, dan HTTP.
package app

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/channels"
	"ai-deal-closer/internal/modules/conversations"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/modules/reports"
	"ai-deal-closer/internal/platform/config"
	"ai-deal-closer/internal/platform/httpapi"
	"ai-deal-closer/web"
)

type Options struct {
	DB            *sql.DB
	Env           config.Env
	WebhookSecret []byte
	Model         llm.Model
	Now           func() time.Time // boleh nil
}

type App struct {
	env     config.Env
	db      *sql.DB
	secret  []byte
	ledger  *deals.Ledger
	catalog *catalog.Store
	engine  *agent.Engine
	reports reports.Reports
	hub     httpapi.Hub
}

func New(ctx context.Context, o Options) (*App, error) {
	if len(o.WebhookSecret) == 0 {
		return nil, errors.New("webhook secret kosong")
	}
	if !o.Env.Simulated() && o.Env != config.Production {
		return nil, errors.New("mode aplikasi tidak dikenal")
	}
	a := &App{env: o.Env, db: o.DB, secret: o.WebhookSecret, ledger: deals.New(o.DB, o.Now), catalog: catalog.New(o.DB)}
	a.engine = newEngine(o.DB, a.ledger, o.Env, o.Model, func(t agent.Trace) { a.hub.Send(t) })
	a.reports = reports.Reports{DB: o.DB, Events: &a.hub}
	if o.Env.Simulated() {
		a.reports.Comparison = demo.Compare()
		if _, err := a.catalog.Default(ctx); errors.Is(err, domain.ErrNotFound) {
			if _, err := demo.Reset(ctx, o.DB); err != nil {
				return nil, err
			}
		} else if err != nil {
			return nil, err
		}
		// Stok simulator hanya ada di memori, jadi sinkron ulang setelah restart.
		if err := a.catalog.ForgetSync(ctx); err != nil {
			return nil, err
		}
	}
	return a, a.Tick(ctx)
}

// NewEngine merangkai agen di atas kanal simulator, tanpa HTTP. Dipakai eval.
func NewEngine(db *sql.DB, model llm.Model) *agent.Engine {
	return newEngine(db, deals.New(db, nil), config.Demo, model, func(agent.Trace) {})
}

func newEngine(db *sql.DB, l *deals.Ledger, env config.Env, model llm.Model, notify func(agent.Trace)) *agent.Engine {
	// Production belum punya kanal resmi, jadi agen tidak bisa menghubungi siapa pun.
	var chs []channels.Adapter
	if env.Simulated() {
		chs = demo.Simulators()
	}
	return agent.New(agent.Config{
		Deals: l, Catalog: catalog.New(db), Chats: conversations.New(db),
		TransferFee: demo.TransferFee, Quote: quote(env), Model: model, Notify: notify,
	}, chs...)
}

// quote: biaya demo hanya ilustrasi, jadi tidak pernah dipakai di production.
func quote(env config.Env) func(string, domain.PaymentMethod) (domain.Costs, bool) {
	if env.Simulated() {
		return demo.QuoteCosts
	}
	return func(string, domain.PaymentMethod) (domain.Costs, bool) { return domain.Costs{}, false }
}

// Tick dipanggil berkala untuk melepas reservasi yang lewat waktu.
func (a *App) Tick(ctx context.Context) error {
	id, err := a.catalog.Default(ctx)
	if errors.Is(err, domain.ErrNotFound) {
		return nil // toko belum punya produk
	}
	if err != nil {
		return err
	}
	return a.engine.Tick(ctx, id)
}

// Recover meneruskan percakapan agen yang terputus karena restart.
func (a *App) Recover(ctx context.Context) error { return a.engine.Recover(ctx) }

// BriefApprovals meminta sub-agent menganalisis approval yang menunggu.
func (a *App) BriefApprovals(ctx context.Context) error { return a.engine.BriefApprovals(ctx) }

// Routes adalah daftar lengkap rute yang dipasang pada mode ini.
func (a *App) Routes() []httpapi.Route {
	dealsHTTP := deals.HTTP{Ledger: a.ledger, Act: a.act, State: a.state, Quote: quote(a.env),
		Resume: a.engine.ResumeApproval, Secret: a.secret}
	channelsHTTP := channels.HTTP{Act: a.act, Quote: quote(a.env), FindSKU: a.catalog.FindExternal, Secret: a.secret,
		Commit: func(ctx context.Context, d domain.Demand, id string) (any, error) {
			return a.ledger.CommitOrder(ctx, d, id)
		}}
	chatHTTP := conversations.HTTP{Start: a.startChat, Say: a.engine.Say, State: a.state}
	demoHTTP := demo.HTTP{Restart: a.restartDemo, Act: a.act, State: a.state, Ledger: a.ledger,
		Pay: dealsHTTP.Pay, Direct: a.engine.DirectPayment}

	all := []httpapi.Route{
		{Method: "GET", Path: "/health", Access: httpapi.Public, Handler: httpapi.Handle(func(*http.Request) (any, error) {
			return map[string]any{"ok": true, "service": "ai-deal-closer"}, nil
		})},
		{Method: "GET", Path: "/", Access: httpapi.Public, Handler: web.Handler().ServeHTTP},
	}
	for _, m := range []interface{ Routes() []httpapi.Route }{a.reports, dealsHTTP, channelsHTTP, chatHTTP, demoHTTP} {
		all = append(all, m.Routes()...)
	}
	if a.env.Simulated() {
		return all
	}
	var out []httpapi.Route
	for _, r := range all {
		if r.Access != httpapi.Demo {
			out = append(out, r)
		}
	}
	return out
}

func (a *App) Handler() http.Handler { return httpapi.Mount(a.Routes(), a.allow) }

// allow: login owner belum ada. Sampai modul identity dibuat, production
// menutup semua rute owner; mode simulasi membukanya untuk demo.
func (a *App) allow(_ *http.Request, access httpapi.Access) error {
	if access == httpapi.Owner && !a.env.Simulated() {
		return httpapi.ErrLogin
	}
	return nil
}

func (a *App) state(ctx context.Context) (any, error) { return a.reports.State(ctx) }

func (a *App) act(r *http.Request, actor, action string, args any, f func(context.Context, int64) (any, error)) (any, error) {
	// Alur yang sudah dimulai diselesaikan walau browser menutup koneksi.
	ctx := context.WithoutCancel(r.Context())
	sku, err := a.catalog.Default(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := a.engine.Do(ctx, sku, actor, action, args, func(ctx context.Context) (any, error) { return f(ctx, sku) }); err != nil {
		return nil, err
	}
	return a.state(ctx)
}

func (a *App) startChat(ctx context.Context, channel, buyer, text string) error {
	sku, err := a.catalog.Default(ctx)
	if err != nil {
		return err
	}
	return a.engine.StartConversation(ctx, sku, channel, buyer, text)
}

func (a *App) restartDemo(ctx context.Context) error {
	if err := a.engine.Exclusive(func() error {
		_, err := demo.Reset(ctx, a.db)
		return err
	}); err != nil {
		return err
	}
	return a.Tick(ctx)
}
