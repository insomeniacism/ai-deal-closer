package deals_test

import (
	"testing"
	"time"

	"ai-deal-closer/internal/domain"
)

func (e *env) second(physical int) int64 {
	e.t.Helper()
	for _, q := range []string{
		`INSERT INTO skus (id, store_id, code, name, physical_stock, safety_stock, cogs) SELECT 92, store_id, 'TAS', 'Tas', 0, 0, 95000 FROM skus LIMIT 1`,
		`INSERT INTO mandates (sku_id, store_id, list_price, min_price, min_contribution, reservation_ttl_ms) SELECT 92, store_id, 185000, 165000, 25000, 600000 FROM skus WHERE id = 92`,
	} {
		_, err := e.db.Exec(q)
		e.ok(err)
	}
	_, err := e.db.Exec(`UPDATE skus SET physical_stock = ? WHERE id = 92`, physical)
	e.ok(err)
	return 92
}

func (e *env) free(id int64, want int) {
	e.t.Helper()
	n, err := e.Available(e.t.Context(), id)
	e.ok(err)
	all, err := e.Levels(e.t.Context())
	e.ok(err)
	if n != want || all[id] != want {
		e.t.Fatalf("stok bebas produk %d: %d dan %d, mau %d", id, n, all[id], want)
	}
}

func pack(a, b int64, qa, qb int, price domain.Rupiah) domain.Demand {
	return domain.Demand{SKUID: a, Channel: "whatsapp", Buyer: "Fali", Qty: 1, Price: price, Payment: domain.PaymentTransfer,
		Items: []domain.Item{{SKUID: a, Qty: qa, ListPrice: 500_000}, {SKUID: b, Qty: qb, ListPrice: 185_000}}}
}

func TestPaketMenahanDanMelepasSemuaIsinya(t *testing.T) {
	e := setup(t)
	bag := e.second(5)
	shoes, err := e.Available(t.Context(), e.sku)
	e.ok(err)
	id := e.add(pack(e.sku, bag, 1, 2, 870_000))
	dec, err := e.AllocatePackage(t.Context(), id)
	e.ok(err)
	if dec.Outcome != "reserved" {
		t.Fatalf("hasil %+v", dec)
	}
	e.free(e.sku, shoes-1)
	e.free(bag, 3)

	// Dibatalkan: semua isinya kembali.
	p, err := e.ActivePromise(t.Context(), id)
	e.ok(err)
	o, err := e.CreateOrder(t.Context(), p)
	e.ok(err)
	if o.Total != 870_000 || o.Amount != 870_000 {
		t.Fatalf("tagihan %+v", o)
	}
	inv, err := e.Invoice(t.Context(), o.Token)
	e.ok(err)
	if len(inv.Items) != 2 || inv.Items[1].Qty != 2 {
		t.Fatalf("isi invoice %+v", inv.Items)
	}
	e.ok(e.CancelOrder(t.Context(), o.ID))
	e.free(e.sku, shoes)
	e.free(bag, 5)

	// Dibayar: stok fisik keduanya berkurang.
	id = e.add(pack(e.sku, bag, 1, 2, 870_000))
	_, err = e.AllocatePackage(t.Context(), id)
	e.ok(err)
	p, err = e.ActivePromise(t.Context(), id)
	e.ok(err)
	o, err = e.CreateOrder(t.Context(), p)
	e.ok(err)
	_, err = e.ConfirmPayment(t.Context(), o.Token, "uji", 870_000)
	e.ok(err)
	e.free(e.sku, shoes-1)
	e.free(bag, 3)
}

func TestPaketTidakOversellDanMenunggu(t *testing.T) {
	e := setup(t)
	bag := e.second(2)
	one := domain.Demand{SKUID: bag, Channel: "whatsapp", Buyer: "Ani", Qty: 1, Price: 185_000, Payment: domain.PaymentTransfer}
	a := e.add(one)
	_, err := e.Reserve(t.Context(), a)
	e.ok(err)
	id := e.add(pack(e.sku, bag, 1, 2, 870_000))
	dec, err := e.AllocatePackage(t.Context(), id)
	e.ok(err)
	if dec.Outcome != "waitlisted" {
		t.Fatalf("hasil %+v", dec)
	}
	r, err := e.Restock(t.Context(), bag)
	e.ok(err)
	if r.Qty != 2 {
		t.Errorf("kebutuhan stok %+v", r)
	}
	// Janji Ani hangus setelah 10 menit, jadi paketnya kebagian. Batas waktunya
	// mengikuti produk yang paling singkat.
	e.now = e.now.Add(11 * time.Minute)
	ps, err := e.ExpireDue(t.Context())
	e.ok(err)
	if len(ps) != 1 || ps[0].DemandID != id {
		t.Fatalf("yang naik %+v", ps)
	}
	e.free(bag, 0)
	e.now = e.now.Add(11 * time.Minute)
	_, err = e.ExpireDue(t.Context())
	e.ok(err)
	e.free(bag, 2)
}

func TestBatasPaketAdalahJumlahIsinya(t *testing.T) {
	e := setup(t)
	bag := e.second(5)
	id := e.add(pack(e.sku, bag, 1, 2, 779_000)) // batas 450 + 2 x 165 = 780 ribu
	_, err := e.Reserve(t.Context(), id)
	e.is(err, domain.ErrOutsideMandate)
	o, err := e.MakeOffer(t.Context(), id, 0)
	e.ok(err)
	if o.Price < 780_000 || o.Price > 870_000 {
		t.Errorf("tawaran %s", o.Price)
	}
}
