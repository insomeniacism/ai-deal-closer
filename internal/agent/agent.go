// Package agent menjalankan alur keputusan lewat tool yang teraudit.
//
// Planner saat ini deterministik (mode replay demo). Planner LLM nantinya
// memanggil Execute yang sama, sehingga mandat tetap ditegakkan oleh ledger.
package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"ai-deal-closer/internal/channel"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/ledger"
)

type Engine struct {
	// mu membuat satu alur selesai sebelum alur lain mulai.
	mu          sync.Mutex
	db          *sql.DB
	ledger      *ledger.Ledger
	channels    map[string]channel.Adapter
	transferFee domain.Rupiah
	tools       map[string]tool
	notify      func(Trace)
}

type Trace struct {
	ID         int64           `json:"id"`
	Actor      string          `json:"actor"`
	Tool       string          `json:"tool"`
	Args       json.RawMessage `json:"args"`
	Result     json.RawMessage `json:"result"`
	Error      string          `json:"error,omitempty"`
	DurationUS int64           `json:"duration_us"`
	CreatedAt  int64           `json:"created_at"`
}

type tool func(context.Context, json.RawMessage) (any, error)

// New membuat engine. notify dipanggil untuk setiap jejak audit.
func New(db *sql.DB, l *ledger.Ledger, transferFee domain.Rupiah, notify func(Trace), chs ...channel.Adapter) *Engine {
	e := &Engine{db: db, ledger: l, channels: map[string]channel.Adapter{}, transferFee: transferFee, notify: notify}
	for _, c := range chs {
		e.channels[c.Name()] = c
	}
	e.tools = map[string]tool{
		"evaluate_demand":                   typed(e.evaluateDemand),
		"allocate_stock":                    typed(e.allocateStock),
		"counteroffer":                      typed(e.counteroffer),
		"reserve_stock":                     typed(e.reserveStock),
		"expire_reservation":                typed(e.expireReservation),
		"request_approval":                  typed(e.requestApproval),
		"create_payment_link":               typed(e.createPaymentLink),
		"sync_channel_stock":                typed(e.syncChannelStock),
		"propose_restock_from_unmet_demand": typed(e.proposeRestock),
	}
	return e
}

func typed[A, R any](f func(context.Context, A) (R, error)) tool {
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		var a A
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, fmt.Errorf("argumen tool tidak valid: %w", err)
		}
		return f(ctx, a)
	}
}

// Execute menjalankan satu tool dan mencatat jejak auditnya, sukses atau gagal.
func (e *Engine) Execute(ctx context.Context, name string, args json.RawMessage) (any, error) {
	t, ok := e.tools[name]
	if !ok {
		return nil, fmt.Errorf("tool %q tidak dikenal", name)
	}
	start := time.Now()
	res, err := t(ctx, args)
	return res, errors.Join(err, e.record(ctx, "agent", name, args, res, err, time.Since(start)))
}

func (e *Engine) record(ctx context.Context, actor, name string, args, res any, callErr error, took time.Duration) error {
	a, err := json.Marshal(args)
	if err != nil {
		return err
	}
	r, err := json.Marshal(res)
	if err != nil {
		return err
	}
	t := Trace{Actor: actor, Tool: name, Args: a, Result: r, DurationUS: took.Microseconds(), CreatedAt: time.Now().UnixMilli()}
	if callErr != nil {
		t.Error = callErr.Error()
	}
	out, err := e.db.ExecContext(ctx, `INSERT INTO audit_traces (actor, tool, args, result, error, duration_us, created_at)
		VALUES (?,?,?,?,?,?,?)`, t.Actor, t.Tool, string(a), string(r), t.Error, t.DurationUS, t.CreatedAt)
	if err != nil {
		return fmt.Errorf("mencatat audit: %w", err)
	}
	if t.ID, err = out.LastInsertId(); err != nil {
		return err
	}
	e.notify(t)
	return nil
}

// call menjalankan tool dari planner internal dengan hasil bertipe.
func call[R any](ctx context.Context, e *Engine, name string, args any) (R, error) {
	var zero R
	raw, err := json.Marshal(args)
	if err != nil {
		return zero, err
	}
	res, err := e.Execute(ctx, name, raw)
	if err != nil {
		return zero, err
	}
	return res.(R), nil
}

// Do menjalankan aksi manusia atau sistem luar (buyer, owner, pembayaran),
// mencatatnya, lalu menjalankan agen untuk menanggapi perubahan.
func (e *Engine) Do(ctx context.Context, skuID int64, actor, action string, args any, f func(context.Context) (any, error)) (any, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	start := time.Now()
	res, err := f(ctx)
	if err := errors.Join(err, e.record(ctx, actor, action, args, res, err, time.Since(start))); err != nil {
		return nil, err
	}
	return res, e.run(ctx, skuID)
}

// Exclusive menjalankan f tanpa ada alur agen lain yang berjalan.
func (e *Engine) Exclusive(f func() error) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return f()
}

// Tick melepas reservasi kedaluwarsa dan menindaklanjuti hasil promosinya.
func (e *Engine) Tick(ctx context.Context, skuID int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	due, err := e.ledger.HasDue(ctx)
	if err != nil {
		return err
	}
	if due {
		if _, err := call[[]ledger.Promise](ctx, e, "expire_reservation", struct{}{}); err != nil {
			return err
		}
	}
	return e.settle(ctx, skuID)
}

func (e *Engine) run(ctx context.Context, skuID int64) error {
	ids, err := e.ledger.NewDemands(ctx, skuID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := call[domain.Evaluation](ctx, e, "evaluate_demand", demandArg{id}); err != nil {
			return err
		}
	}
	if len(ids) > 0 {
		ds, err := call[[]ledger.Decision](ctx, e, "allocate_stock", skuArg{skuID})
		if err != nil {
			return err
		}
		waitlisted := false
		for _, d := range ds {
			if string(d.Outcome) == d.Demand.Status {
				continue // sudah ditindaklanjuti pada putaran sebelumnya
			}
			switch d.Outcome {
			case ledger.NeedsApproval:
				if _, err := call[domain.Offer](ctx, e, "counteroffer", demandArg{d.Demand.ID}); err != nil {
					return err
				}
				if _, err := call[int64](ctx, e, "request_approval", approvalArg{d.Demand.ID, d.Reason}); err != nil {
					return err
				}
			case ledger.Waitlisted:
				waitlisted = true
			}
		}
		if waitlisted {
			if _, err := call[Restock](ctx, e, "propose_restock_from_unmet_demand", skuArg{skuID}); err != nil {
				return err
			}
		}
	}
	return e.settle(ctx, skuID)
}

// settle melengkapi tautan bayar yang belum ada dan menyamakan stok kanal.
// Aman diulang, jadi kegagalan kanal dicoba lagi pada Tick berikutnya.
func (e *Engine) settle(ctx context.Context, skuID int64) error {
	ids, err := e.ledger.PromisesWithoutOrder(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := call[PaymentLink](ctx, e, "create_payment_link", promiseArg{id}); err != nil {
			return err
		}
	}
	n, err := e.ledger.Available(ctx, skuID)
	if err != nil {
		return err
	}
	var stale bool
	if err := e.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM channel_mappings
		WHERE sku_id = ? AND synced_stock IS NOT ?)`, skuID, n).Scan(&stale); err != nil {
		return err
	}
	if stale {
		// Gangguan kanal tidak membatalkan keputusan yang sudah tersimpan.
		_, _ = call[SyncResult](ctx, e, "sync_channel_stock", skuArg{skuID})
	}
	return nil
}
