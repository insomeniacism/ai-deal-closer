package deals_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/modules/identity"
	"ai-deal-closer/internal/platform/database"
)

type env struct {
	*deals.Ledger
	t   *testing.T
	db  *sql.DB
	sku int64
	now time.Time
}

func setup(t *testing.T) *env {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	e := &env{t: t, db: db, now: time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)}
	store, err := identity.CreateStore(t.Context(), db, "Uji", false, e.now)
	e.ok(err)
	e.Ledger = deals.New(db, store, func() time.Time { return e.now })
	e.sku, err = demo.SeedSKU(t.Context(), db, store)
	e.ok(err)
	return e
}

func (e *env) ok(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) is(err, want error) {
	e.t.Helper()
	if !errors.Is(err, want) {
		e.t.Fatalf("error %v, mau %v", err, want)
	}
}

func (e *env) add(d domain.Demand) int64 {
	e.t.Helper()
	id, err := e.AddDemand(e.t.Context(), d)
	e.ok(err)
	return id
}

func (e *env) scenario() (ids []int64) {
	for _, d := range demo.Demands(e.sku) {
		ids = append(ids, e.add(d))
	}
	return ids
}

func (e *env) allocate() map[int64]deals.Decision {
	e.t.Helper()
	ds, err := e.Allocate(e.t.Context(), e.sku)
	e.ok(err)
	m := map[int64]deals.Decision{}
	for _, d := range ds {
		m[d.Demand.ID] = d
	}
	return m
}

func (e *env) stock(physical, available int) {
	e.t.Helper()
	var p int
	e.ok(e.db.QueryRow(`SELECT physical_stock FROM skus WHERE id = ?`, e.sku).Scan(&p))
	a, err := e.Available(e.t.Context(), e.sku)
	e.ok(err)
	if p != physical || a != available {
		e.t.Fatalf("stok fisik/tersedia %d/%d, mau %d/%d", p, a, physical, available)
	}
}

func TestSkenarioEmas(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	ids := e.scenario()
	wa, shopify, shopee, cod := ids[0], ids[1], ids[2], ids[3]

	first := e.allocate()
	for id, want := range map[int64]deals.Outcome{
		wa: deals.Reserved, shopify: deals.Reserved, shopee: deals.Waitlisted, cod: deals.NeedsApproval,
	} {
		if first[id].Outcome != want {
			t.Errorf("permintaan %d: %s, mau %s", id, first[id].Outcome, want)
		}
	}
	e.stock(2, 0)

	// COD pindah ke transfer: peringkat teratas, tetapi janji aktif tidak digeser.
	costs := demo.Demands(e.sku)[3].Costs.ToTransfer(demo.TransferFee)
	e.ok(e.ChangeTerms(ctx, cod, 1, 510_000, domain.PaymentTransfer, costs))
	d := e.allocate()[cod]
	if d.Rank != 1 || d.Evaluation.Contribution != 122_000 || d.Outcome != deals.Waitlisted {
		t.Fatalf("setelah pindah transfer: %+v", d)
	}

	// WA membayar (webhook ganda), Shopify kedaluwarsa: unitnya ke eks-COD.
	e.ok(e.Fulfill(ctx, first[wa].Promise.ID))
	e.ok(e.Fulfill(ctx, first[wa].Promise.ID))
	e.stock(1, 0)
	e.now = e.now.Add(15 * time.Minute)
	promoted, err := e.ExpireDue(ctx)
	e.ok(err)
	if len(promoted) != 1 || promoted[0].DemandID != cod {
		t.Fatalf("promosi waitlist: %+v", promoted)
	}
	e.is(e.Fulfill(ctx, first[shopify].Promise.ID), domain.ErrInvalidState)
	e.stock(1, 0)

	// Pembatalan memberi giliran ke Shopee.
	promoted, err = e.Release(ctx, promoted[0].ID)
	e.ok(err)
	if len(promoted) != 1 || promoted[0].DemandID != shopee {
		t.Fatalf("promosi setelah batal: %+v", promoted)
	}
	e.ok(e.Fulfill(ctx, promoted[0].ID))
	e.stock(0, 0)
}

func TestReservasiBersamaanTidakOversell(t *testing.T) {
	e := setup(t)
	_, err := e.db.Exec(`UPDATE skus SET physical_stock = 3, safety_stock = 2`)
	e.ok(err)
	const buyers = 20
	var ids []int64
	for range buyers {
		ids = append(ids, e.add(demo.Demands(e.sku)[0]))
	}
	errs := make(chan error, buyers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() {
			<-start
			_, err := e.Reserve(context.Background(), id)
			errs <- err
		})
	}
	close(start)
	wg.Wait()
	close(errs)
	won := 0
	for err := range errs {
		if err == nil {
			won++
		} else if !errors.Is(err, domain.ErrInsufficientStock) {
			t.Errorf("error tak terduga: %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d reservasi berhasil, mau tepat 1", won)
	}
	e.stock(3, 0)
}

func TestMandatDitegakkanDanApprovalTerikatSyarat(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	offer := demo.Demands(e.sku)[3]
	id := e.add(offer)
	_, err := e.Reserve(ctx, id)
	e.is(err, domain.ErrOutsideMandate)

	approval, err := e.RequestApproval(ctx, id, "kontribusi 61rb < 70rb")
	e.ok(err)
	_, err = e.Reserve(ctx, id)
	e.is(err, domain.ErrOutsideMandate)
	e.ok(e.DecideApproval(ctx, approval, true, "ok"))
	e.is(e.DecideApproval(ctx, approval, false, ""), domain.ErrInvalidState)

	// Approval untuk 510rb tidak boleh dipakai setelah harga diturunkan.
	e.ok(e.ChangeTerms(ctx, id, 1, 505_000, offer.Payment, offer.Costs))
	_, err = e.Reserve(ctx, id)
	e.is(err, domain.ErrOutsideMandate)
	e.ok(e.ChangeTerms(ctx, id, 1, 510_000, offer.Payment, offer.Costs))
	_, err = e.Reserve(ctx, id)
	e.ok(err)
	e.is(e.ChangeTerms(ctx, id, 1, 600_000, offer.Payment, offer.Costs), domain.ErrInvalidState)

	rejected := e.add(offer)
	approval, err = e.RequestApproval(ctx, rejected, "")
	e.ok(err)
	e.ok(e.DecideApproval(ctx, approval, false, "tidak"))
	_, err = e.Reserve(ctx, rejected)
	e.is(err, domain.ErrInvalidState)
}

func TestBiayaNegatifDitolak(t *testing.T) {
	e := setup(t)
	d := demo.Demands(e.sku)[3]
	d.Costs.Promo = -50_000
	_, err := e.AddDemand(t.Context(), d)
	e.is(err, domain.ErrInvalidInput)
}

func TestPesananMarketplaceFinal(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	_, err := e.db.Exec(`UPDATE skus SET physical_stock = 3, safety_stock = 1`)
	e.ok(err)
	ids := e.scenario()
	e.allocate() // WA dan Shopify memegang 2 unit
	order := demo.Demands(e.sku)[2]
	order.Price = 300_000 // di bawah mandat pun tetap komitmen

	first, err := e.CommitOrder(ctx, order, "SH-1")
	e.ok(err)
	again, err := e.CommitOrder(ctx, order, "SH-1")
	e.ok(err)
	if first.Status != "fulfilled" || again != first {
		t.Fatalf("pesanan final %+v, ulang %+v", first, again)
	}
	e.stock(2, 0) // memakai safety stock, janji WA dan Shopify utuh

	second, err := e.CommitOrder(ctx, order, "SH-2")
	e.ok(err)
	if second.Status != "conflict" {
		t.Fatalf("pesanan tanpa stok: %+v", second)
	}
	e.stock(2, 0)
	for _, id := range ids[:2] {
		var s string
		e.ok(e.db.QueryRow(`SELECT status FROM demands WHERE id = ?`, id).Scan(&s))
		if s != "reserved" {
			t.Errorf("janji %d menjadi %s", id, s)
		}
	}
}
