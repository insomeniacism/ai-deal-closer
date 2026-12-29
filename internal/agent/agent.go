// Package agent menjalankan alur keputusan lewat tool yang teraudit.
//
// Ada dua jalur. Alokasi antar-permintaan memakai planner deterministik.
// Percakapan buyer dijalankan model bahasa lewat loop di loop.go. Keduanya
// memakai ledger yang sama, sehingga mandat tetap ditegakkan di server.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/internal/modules/channels"
	"ai-deal-closer/internal/modules/conversations"
	"ai-deal-closer/internal/modules/deals"
)

type Config struct {
	Deals    Deals
	Catalog  Catalog
	Chats    Chats
	Payments Payments
	Model    llm.Model
	Notify   func(Trace)      // dipanggil untuk setiap jejak audit
	Now      func() time.Time // boleh nil
	// PublicURL adalah alamat aplikasi yang bisa dibuka buyer, tanpa garis miring di akhir.
	PublicURL string
}

type Engine struct {
	// mu membuat satu aksi atau tool selesai sebelum yang lain mulai. Tidak
	// dipegang saat menunggu model. Urutan kunci: convLocks, lalu mu.
	mu        sync.Mutex
	convLocks sync.Map // ID percakapan -> *sync.Mutex
	cfg       Config
	model     llm.Model
	channels  map[string]channels.Adapter
	tools     map[string]tool
}

type Trace = conversations.Trace

type tool func(context.Context, json.RawMessage) (any, error)

func New(cfg Config, chs ...channels.Adapter) *Engine {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	e := &Engine{channels: map[string]channels.Adapter{}, cfg: cfg, model: cfg.Model}
	for _, c := range chs {
		e.channels[c.Name()] = c
	}
	e.tools = map[string]tool{
		"evaluate_demand":                   typed(e.evaluateDemand),
		"allocate_stock":                    typed(e.allocateStock),
		"allocate_package":                  typed(e.allocatePackage),
		"counteroffer":                      typed(e.counteroffer),
		"reserve_stock":                     typed(e.reserveStock),
		"replace_order":                     typed(e.replaceOrder),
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
	t := Trace{Actor: actor, Tool: name, Args: a, Result: r, DurationUS: took.Microseconds(), CreatedAt: e.cfg.Now().UnixMilli()}
	t.RunID, _ = ctx.Value(runKey{}).(int64)
	if callErr != nil {
		t.Error = callErr.Error()
	}
	if t.ID, err = e.cfg.Chats.AddTrace(ctx, t); err != nil {
		return err
	}
	e.cfg.Notify(t)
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
func (e *Engine) Do(ctx context.Context, actor, action string, args any, f func(context.Context) (any, error)) (any, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	start := time.Now()
	res, err := f(ctx)
	if err := errors.Join(err, e.record(ctx, actor, action, args, res, err, time.Since(start))); err != nil {
		return nil, err
	}
	return res, e.run(ctx)
}

// Exclusive menjalankan f tanpa ada alur agen lain yang berjalan.
func (e *Engine) Exclusive(f func() error) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return f()
}

// Tick melepas reservasi kedaluwarsa dan menindaklanjuti hasil promosinya.
func (e *Engine) Tick(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	due, err := e.cfg.Deals.HasDue(ctx)
	if err != nil {
		return err
	}
	if due {
		if _, err := call[[]deals.Promise](ctx, e, "expire_reservation", struct{}{}); err != nil {
			return err
		}
	}
	return e.settle(ctx)
}

func (e *Engine) run(ctx context.Context) error {
	fresh, err := e.cfg.Deals.NewDemands(ctx)
	if err != nil {
		return err
	}
	var skus []int64 // produk yang punya permintaan baru; stoknya dibagi per produk
	for _, d := range fresh {
		if _, err := call[domain.Evaluation](ctx, e, "evaluate_demand", demandArg{d.ID}); err != nil {
			return err
		}
		if len(d.Items) == 0 && !slices.Contains(skus, d.SKUID) { // paket hanya datang dari chat, agennya yang meneruskan
			skus = append(skus, d.SKUID)
		}
	}
	for _, skuID := range skus {
		ds, err := call[[]deals.Decision](ctx, e, "allocate_stock", skuArg{skuID})
		if err != nil {
			return err
		}
		waitlisted := false
		for _, d := range ds {
			if string(d.Outcome) == d.Demand.Status || d.Demand.ConversationID != 0 {
				continue // sudah ditindaklanjuti, atau ditangani agen percakapan
			}
			switch d.Outcome {
			case deals.NeedsApproval:
				ch, err := e.channel(d.Demand.Channel)
				if err != nil {
					return err
				}
				if ch.Policy().DirectNegotiation {
					if _, err := call[domain.Offer](ctx, e, "counteroffer", demandArg{d.Demand.ID}); err != nil {
						return err
					}
				}
				if _, err := call[int64](ctx, e, "request_approval", approvalArg{d.Demand.ID, d.Reason}); err != nil {
					return err
				}
			case deals.Waitlisted:
				waitlisted = true
			}
		}
		if waitlisted {
			if _, err := call[deals.Restock](ctx, e, "propose_restock_from_unmet_demand", skuArg{skuID}); err != nil {
				return err
			}
		}
	}
	return e.settle(ctx)
}

// settle mengabarkan pembayaran dan pembatalan ke buyer, melengkapi tautan bayar
// yang belum ada, dan menyamakan stok kanal.
// Aman diulang, jadi kegagalan kanal dicoba lagi pada Tick berikutnya.
func (e *Engine) settle(ctx context.Context) error {
	notices, err := e.cfg.Deals.Notices(ctx)
	if err != nil {
		return err
	}
	for _, n := range notices {
		if err := e.cfg.Chats.AddMessage(ctx, n.ConversationID, "system", noticeText(n)); err != nil {
			return err
		}
		if err := e.cfg.Deals.SetNoticed(ctx, n.ID, n.State); err != nil {
			return err
		}
	}
	ids, err := e.cfg.Deals.PromisesWithoutOrder(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := call[PaymentLink](ctx, e, "create_payment_link", promiseArg{id}); err != nil {
			return err
		}
	}
	levels, err := e.cfg.Deals.Levels(ctx)
	if err != nil {
		return err
	}
	stale, err := e.cfg.Catalog.Unsynced(ctx, levels)
	if err != nil {
		return err
	}
	if len(stale) > 0 {
		// Gangguan kanal tidak membatalkan keputusan yang sudah tersimpan.
		_, _ = call[SyncResult](ctx, e, "sync_channel_stock", skusArg{stale})
	}
	return nil
}

// noticeText adalah kabar invoice untuk buyer. Ditulis server, bukan model.
func noticeText(n deals.Notice) string {
	switch n.State {
	case "paid":
		if rest := n.Total - n.Amount; rest > 0 {
			return fmt.Sprintf("Booking fee %s untuk invoice %s sudah kami terima. Unitnya kami simpan untuk Anda. Sisa %s dibayar sesuai kesepakatan dengan toko.", n.Amount, n.Number, rest)
		}
		return fmt.Sprintf("Pembayaran %s untuk invoice %s sudah kami terima. Terima kasih!", n.Amount, n.Number)
	case "refund_due":
		return fmt.Sprintf("Pembayaran %s untuk invoice %s masuk setelah stoknya dilepas. Toko akan menghubungi Anda untuk pengembalian dana.", n.Amount, n.Number)
	case "canceled":
		return fmt.Sprintf("Pesanan dengan invoice %s dibatalkan. Tautan bayarnya tidak berlaku lagi.", n.Number)
	}
	return fmt.Sprintf("Batas waktu bayar invoice %s sudah lewat, jadi stoknya kami lepas. Balas chat ini bila masih berminat.", n.Number)
}
