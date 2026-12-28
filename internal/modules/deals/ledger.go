// Package deals memiliki permintaan, tawaran, approval, janji stok, dan order.
//
// Ledger adalah satu-satunya pintu untuk menjanjikan stok. Mandat owner
// dan batas stok ditegakkan di sini, di dalam transaksi, apa pun usulan LLM.
//
// Invarian: janji baru hanya dibuat bila jumlah janji aktif tetap <= stok fisik
// - safety stock. Pesanan marketplace yang sudah final boleh memakai safety
// stock, tetapi jumlah janji aktif tidak pernah melebihi stok fisik.
package deals

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/platform/database"
)

type Ledger struct {
	db    *sql.DB
	store domain.StoreID
	now   func() time.Time
}

// New membuat ledger yang hanya melihat data satu toko. now boleh nil (memakai
// time.Now).
func New(db *sql.DB, store domain.StoreID, now func() time.Time) *Ledger {
	if now == nil {
		now = time.Now
	}
	return &Ledger{db: db, store: store, now: now}
}

type Promise struct {
	ID        int64     `json:"id"`
	DemandID  int64     `json:"demand_id"`
	Qty       int       `json:"qty"`
	ExpiresAt time.Time `json:"expires_at"`
}

type Outcome string

const (
	Reserved      Outcome = "reserved"
	Waitlisted    Outcome = "waitlisted"
	NeedsApproval Outcome = "needs_approval"
)

type Decision struct {
	Demand     domain.Demand     `json:"demand"` // Status = status sebelum keputusan
	Rank       int               `json:"rank"`
	Evaluation domain.Evaluation `json:"evaluation"`
	Outcome    Outcome           `json:"outcome"`
	Reason     string            `json:"reason"`
	Promise    *Promise          `json:"promise,omitempty"` // hanya untuk Reserved
}

func (l *Ledger) tx(ctx context.Context, f func(*sql.Tx) error) error {
	return database.Tx(ctx, l.db, f)
}

// AddDemand mencatat permintaan baru dan mengembalikan ID-nya.
func (l *Ledger) AddDemand(ctx context.Context, d domain.Demand) (id int64, err error) {
	if err := validTerms(d.Qty, d.Price, d.Payment, d.Costs); err != nil {
		return 0, err
	}
	err = l.tx(ctx, func(tx *sql.Tx) error {
		id, err = l.addDemand(ctx, tx, d)
		return err
	})
	return id, err
}

func (l *Ledger) addDemand(ctx context.Context, tx *sql.Tx, d domain.Demand) (int64, error) {
	res, err := tx.ExecContext(ctx,
		`INSERT INTO demands (store_id, sku_id, channel, buyer, qty, price, payment, conversation_id, created_at)
		VALUES (?,?,?,?,?,?,?,nullif(?, 0),?)`,
		l.store, d.SKUID, d.Channel, d.Buyer, d.Qty, d.Price, d.Payment, d.ConversationID, l.now().UnixMilli())
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	return id, errors.Join(l.saveCosts(ctx, tx, id, d.Costs), l.saveItems(ctx, tx, id, d.Items))
}

// ChangeTerms mengubah syarat deal (mis. COD ke transfer). Janji yang masih
// aktif tidak boleh diubah. Tawaran balik dan approval yang belum diputus
// menjadi usang.
func (l *Ledger) ChangeTerms(ctx context.Context, demandID int64, qty int, price domain.Rupiah, pay domain.PaymentMethod, c domain.Costs) error {
	return l.tx(ctx, func(tx *sql.Tx) error { return l.changeTerms(ctx, tx, demandID, qty, price, pay, c) })
}

func (l *Ledger) changeTerms(ctx context.Context, tx *sql.Tx, demandID int64, qty int, price domain.Rupiah, pay domain.PaymentMethod, c domain.Costs) error {
	if err := validTerms(qty, price, pay, c); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE demands SET qty = ?, price = ?, payment = ?, status = 'new'
		WHERE id = ? AND store_id = ? AND status IN ('new', 'waitlisted', 'needs_approval')`, qty, price, pay, demandID, l.store)
	if err := mustAffect(res, err); err != nil {
		return err
	}
	for _, q := range []string{
		`UPDATE approvals SET status = 'superseded' WHERE demand_id = ? AND store_id = ? AND status = 'pending'`,
		`UPDATE offers SET status = 'superseded' WHERE demand_id = ? AND store_id = ? AND status = 'open'`,
	} {
		if _, err := tx.ExecContext(ctx, q, demandID, l.store); err != nil {
			return err
		}
	}
	return l.saveCosts(ctx, tx, demandID, c)
}

// Allocate memeringkat semua permintaan yang belum terkomitmen untuk satu SKU,
// lalu mereservasi stok sesuai peringkat. Janji aktif tidak pernah digeser.
func (l *Ledger) Allocate(ctx context.Context, skuID int64) (out []Decision, err error) {
	if _, err := l.ExpireDue(ctx); err != nil {
		return nil, err
	}
	err = l.tx(ctx, func(tx *sql.Tx) error {
		s, err := catalog.Load(ctx, tx, l.store, skuID)
		if err != nil {
			return err
		}
		ds, err := loadDemands(ctx, tx, l.store, `d.sku_id = ? AND d.status IN ('new', 'waitlisted', 'needs_approval')`+notPackage, skuID)
		if err != nil {
			return err
		}
		waiting, err := database.List(ctx, tx, database.Scalar[int64],
			`SELECT demand_id FROM offers WHERE store_id = ? AND status = 'open' AND terms ->> 'confirm'`, l.store)
		if err != nil {
			return err
		}
		// Buyer yang belum mengiyakan harganya belum ikut berebut stok.
		ds = slices.DeleteFunc(ds, func(d domain.Demand) bool { return slices.Contains(waiting, d.ID) })
		if ds, err = withoutHeld(ctx, tx, l.store, ds); err != nil {
			return err
		}
		for i, d := range domain.Rank(ds, s.COGS) {
			dec, err := l.decide(ctx, tx, s, d)
			if err != nil {
				return err
			}
			dec.Rank = i + 1
			if err := l.saveDecision(ctx, tx, dec); err != nil {
				return err
			}
			out = append(out, dec)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (l *Ledger) saveDecision(ctx context.Context, tx *sql.Tx, dec Decision) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO allocations
		(store_id, demand_id, rank, contribution, outcome, reason, created_at) VALUES (?,?,?,?,?,?,?)`,
		l.store, dec.Demand.ID, dec.Rank, dec.Evaluation.Contribution, dec.Outcome, dec.Reason, l.now().UnixMilli())
	return err
}

func (l *Ledger) decide(ctx context.Context, tx *sql.Tx, s catalog.SKU, d domain.Demand) (Decision, error) {
	dec := Decision{Demand: d, Evaluation: domain.Evaluate(d, s.COGS, s.Mandate)}
	p, err := l.reserve(ctx, tx, s, d)
	switch {
	case err == nil:
		dec.Outcome, dec.Promise, dec.Reason = Reserved, &p, "kontribusi sesuai mandat atau disetujui owner, dan stok tersedia"
		return dec, nil
	case errors.Is(err, domain.ErrOutsideMandate):
		dec.Outcome, dec.Reason = NeedsApproval, reason(dec.Evaluation.Violations)
	case errors.Is(err, domain.ErrInsufficientStock):
		dec.Outcome, dec.Reason = Waitlisted, "stok sudah dijanjikan ke permintaan lain"
	default:
		return dec, err
	}
	return dec, l.setStatus(ctx, tx, d.ID, string(dec.Outcome))
}

// Reserve menjanjikan stok untuk satu permintaan tanpa pemeringkatan.
func (l *Ledger) Reserve(ctx context.Context, demandID int64) (p Promise, err error) {
	if _, err := l.ExpireDue(ctx); err != nil {
		return p, err
	}
	err = l.tx(ctx, func(tx *sql.Tx) error {
		ds, err := loadDemands(ctx, tx, l.store, `d.id = ? AND d.status IN ('new', 'waitlisted', 'needs_approval')`, demandID)
		if err != nil {
			return err
		}
		if len(ds) == 0 {
			return domain.ErrInvalidState
		}
		s, err := product(ctx, tx, l.store, ds[0])
		if err != nil {
			return err
		}
		p, err = l.reserve(ctx, tx, s, ds[0])
		return err
	})
	return p, err
}

// approved melaporkan izin owner untuk syarat ini. Izin hanya berlaku untuk
// syarat yang disetujui atau yang lebih baik. Bila owner memberi syarat lain,
// syarat itulah yang berlaku.
func (l *Ledger) approved(ctx context.Context, q database.Querier, d domain.Demand, contribution domain.Rupiah) (ok bool, err error) {
	err = q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM approvals WHERE demand_id = ? AND store_id = ?
		AND status = 'approved' AND qty = ? AND coalesce(counter ->> 'payment', payment) = ?
		AND coalesce(counter ->> 'price', price) <= ? AND coalesce(counter ->> 'contribution', contribution) <= ?)`,
		d.ID, l.store, d.Qty, d.Payment, d.Price, contribution).Scan(&ok)
	return ok, err
}

// TermsApproved melaporkan apakah owner sudah mengizinkan syarat permintaan ini.
func (l *Ledger) TermsApproved(ctx context.Context, demandID int64) (bool, error) {
	d, cogs, _, err := l.Demand(ctx, demandID)
	if err != nil {
		return false, err
	}
	return l.approved(ctx, l.db, d, domain.Contribution(d.Price, cogs, d.Costs))
}

// reserve adalah satu-satunya tempat baris promises dibuat.
func (l *Ledger) reserve(ctx context.Context, tx *sql.Tx, s catalog.SKU, d domain.Demand) (Promise, error) {
	e := domain.Evaluate(d, s.COGS, s.Mandate)
	if !e.WithinMandate() {
		ok, err := l.approved(ctx, tx, d, e.Contribution)
		if err != nil {
			return Promise{}, err
		}
		if !ok {
			return Promise{}, domain.ErrOutsideMandate
		}
	}
	if ok, err := fits(ctx, tx, l.store, d); err != nil {
		return Promise{}, err
	} else if !ok {
		return Promise{}, domain.ErrInsufficientStock
	}
	now := l.now()
	exp := now.Add(s.Mandate.ReservationTTL)
	res, err := tx.ExecContext(ctx, `INSERT INTO promises
		(store_id, demand_id, sku_id, qty, price, payment, created_at, expires_at) VALUES (?,?,?,?,?,?,?,?)`,
		l.store, d.ID, s.ID, d.Qty, d.Price, d.Payment, now.UnixMilli(), exp.UnixMilli())
	if err != nil {
		return Promise{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Promise{}, err
	}
	return Promise{ID: id, DemandID: d.ID, Qty: d.Qty, ExpiresAt: exp}, l.setStatus(ctx, tx, d.ID, "reserved")
}

// Fulfill menutup janji setelah pembayaran masuk dan mengurangi stok fisik.
// Aman dipanggil ulang untuk webhook ganda. Janji yang lewat waktu tetapi belum
// dilepas masih memegang stok, jadi pembayarannya tetap diterima.
func (l *Ledger) Fulfill(ctx context.Context, promiseID int64) error {
	return l.tx(ctx, func(tx *sql.Tx) error { return l.fulfill(ctx, tx, promiseID) })
}

func (l *Ledger) fulfill(ctx context.Context, tx *sql.Tx, promiseID int64) error {
	var demandID, skuID int64
	var qty int
	var status string
	err := tx.QueryRowContext(ctx, `SELECT demand_id, sku_id, qty, status FROM promises WHERE id = ? AND store_id = ?`, promiseID, l.store).
		Scan(&demandID, &skuID, &qty, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return err
	}
	if status == "fulfilled" {
		return nil
	}
	if status != "active" {
		return fmt.Errorf("%w: janji %s", domain.ErrInvalidState, status)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE promises SET status = 'fulfilled' WHERE id = ? AND store_id = ?`, promiseID, l.store); err != nil {
		return err
	}
	items, err := itemsOf(ctx, tx, l.store, []int64{demandID})
	if err != nil {
		return err
	}
	for _, it := range (domain.Demand{SKUID: skuID, Qty: qty, Items: items[demandID]}).Lines() {
		if ok, err := catalog.TakeStock(ctx, tx, l.store, it.SKUID, it.Qty, 0); err != nil {
			return err
		} else if !ok {
			return fmt.Errorf("stok fisik kurang dari janji %d", promiseID) // melanggar invarian ledger
		}
	}
	if err := l.leaveReplacements(ctx, tx, demandID); err != nil {
		return err
	}
	return l.setStatus(ctx, tx, demandID, "fulfilled")
}

// Release melepas janji aktif (mis. buyer batal) dan mempromosikan waitlist.
func (l *Ledger) Release(ctx context.Context, promiseID int64) (promoted []Promise, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		promoted, err = l.closeAndPromote(ctx, tx, "released", `id = ?`, promiseID)
		if err == nil && promoted == nil {
			return domain.ErrInvalidState
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return promoted, nil
}

// ExpireDue melepas semua janji yang lewat waktu dan langsung memberikan
// stoknya ke waitlist teratas dalam transaksi yang sama.
func (l *Ledger) ExpireDue(ctx context.Context) (promoted []Promise, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		promoted, err = l.closeAndPromote(ctx, tx, "expired", `expires_at <= ?`, l.now().UnixMilli())
		return err
	})
	if err != nil {
		return nil, err
	}
	return promoted, nil
}

// closeAndPromote mengembalikan nil bila tidak ada janji yang ditutup, dan
// slice non-nil (mungkin kosong) bila ada.
func (l *Ledger) closeAndPromote(ctx context.Context, tx *sql.Tx, status, where string, arg any) ([]Promise, error) {
	skuIDs, err := l.closePromises(ctx, tx, status, where, arg)
	if err != nil || skuIDs == nil {
		return nil, err
	}
	return l.promoteAll(ctx, tx, skuIDs)
}

// closePromises menutup janji aktif dan mengembalikan produk yang stoknya lepas.
func (l *Ledger) closePromises(ctx context.Context, tx *sql.Tx, status, where string, arg any) ([]int64, error) {
	rows, err := tx.QueryContext(ctx,
		`UPDATE promises SET status = ? WHERE store_id = ? AND status = 'active' AND `+where+` RETURNING demand_id, sku_id`, status, l.store, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var demandIDs, skuIDs []int64
	seen := map[int64]bool{}
	for rows.Next() {
		var d, s int64
		if err := rows.Scan(&d, &s); err != nil {
			return nil, err
		}
		demandIDs = append(demandIDs, d)
		if !seen[s] {
			seen[s] = true
			skuIDs = append(skuIDs, s)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(demandIDs) == 0 {
		return nil, nil
	}
	for _, id := range demandIDs {
		if err := l.setStatus(ctx, tx, id, status); err != nil {
			return nil, err
		}
	}
	items, err := itemsOf(ctx, tx, l.store, demandIDs)
	if err != nil {
		return nil, err
	}
	for _, id := range demandIDs {
		for _, it := range items[id] {
			if !seen[it.SKUID] {
				seen[it.SKUID] = true
				skuIDs = append(skuIDs, it.SKUID)
			}
		}
	}
	return skuIDs, nil
}

// promoteAll memberikan stok beberapa produk ke daftar tunggunya. Hasilnya
// tidak pernah nil.
func (l *Ledger) promoteAll(ctx context.Context, tx *sql.Tx, skuIDs []int64) ([]Promise, error) {
	promoted := []Promise{}
	for _, id := range skuIDs {
		ps, err := l.promote(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		promoted = append(promoted, ps...)
	}
	return promoted, nil
}

// Promote memberikan stok bebas ke daftar tunggu, mis. setelah owner menambah stok.
func (l *Ledger) Promote(ctx context.Context, skuID int64) (promoted []Promise, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		promoted, err = l.promote(ctx, tx, skuID)
		return err
	})
	return promoted, err
}

func (l *Ledger) promote(ctx context.Context, tx *sql.Tx, skuID int64) (promoted []Promise, err error) {
	s, err := catalog.Load(ctx, tx, l.store, skuID)
	if err != nil {
		return nil, err
	}
	ds, err := loadDemands(ctx, tx, l.store, containing+` AND d.status = 'waitlisted' ORDER BY d.id`, skuID, skuID)
	if err != nil {
		return nil, err
	}
	var packages []domain.Demand
	ds = slices.DeleteFunc(ds, func(d domain.Demand) bool {
		if len(d.Items) > 0 {
			packages = append(packages, d)
		}
		return len(d.Items) > 0
	})
	for _, d := range append(domain.Rank(ds, s.COGS), packages...) {
		s, err := product(ctx, tx, l.store, d)
		if err != nil {
			return nil, err
		}
		p, err := l.reserve(ctx, tx, s, d)
		if errors.Is(err, domain.ErrInsufficientStock) || errors.Is(err, domain.ErrOutsideMandate) {
			continue
		}
		if err != nil {
			return nil, err
		}
		promoted = append(promoted, p)
	}
	return promoted, nil
}

// RequestApproval membuat kartu approval untuk syarat deal saat ini.
func (l *Ledger) RequestApproval(ctx context.Context, demandID int64, reason string) (id int64, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		ds, err := loadDemands(ctx, tx, l.store, `d.id = ? AND d.status IN ('new', 'waitlisted', 'needs_approval')`, demandID)
		if err != nil {
			return err
		}
		if len(ds) == 0 {
			return domain.ErrInvalidState
		}
		d := ds[0]
		s, err := product(ctx, tx, l.store, d)
		if err != nil {
			return err
		}
		if domain.Evaluate(d, s.COGS, s.Mandate).WithinMandate() {
			return fmt.Errorf("%w: syarat sudah sesuai mandat", domain.ErrInvalidState)
		}
		if ok, err := l.approved(ctx, tx, d, domain.Contribution(d.Price, s.COGS, d.Costs)); err != nil {
			return err
		} else if ok {
			return fmt.Errorf("%w: owner sudah menyetujui syarat ini, panggil reserve_stock", domain.ErrInvalidState)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE approvals SET status = 'superseded' WHERE demand_id = ? AND store_id = ? AND status = 'pending'`, d.ID, l.store); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO approvals
			(store_id, demand_id, qty, price, payment, contribution, reason, created_at) VALUES (?,?,?,?,?,?,?,?)`,
			l.store, d.ID, d.Qty, d.Price, d.Payment, domain.Contribution(d.Price, s.COGS, d.Costs), reason, l.now().UnixMilli())
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		return l.setStatus(ctx, tx, d.ID, "needs_approval")
	})
	return id, err
}

// DecideApproval mencatat keputusan owner. Persetujuan tidak otomatis
// mereservasi stok; panggil Allocate atau Reserve setelahnya.
func (l *Ledger) DecideApproval(ctx context.Context, approvalID int64, approve bool, note string) error {
	status, demandStatus := "rejected", "rejected"
	if approve {
		status, demandStatus = "approved", "new"
	}
	return l.tx(ctx, func(tx *sql.Tx) error {
		var demandID int64
		err := tx.QueryRowContext(ctx, `UPDATE approvals SET status = ?, note = ?, decided_at = ?
			WHERE id = ? AND store_id = ? AND status = 'pending' RETURNING demand_id`,
			status, note, l.now().UnixMilli(), approvalID, l.store).Scan(&demandID)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrInvalidState
		}
		if err != nil {
			return err
		}
		return l.setStatus(ctx, tx, demandID, demandStatus)
	})
}

// Available adalah stok yang masih boleh dijanjikan (tidak pernah negatif).
func (l *Ledger) Available(ctx context.Context, skuID int64) (n int, err error) {
	// Satu transaksi, supaya stok fisik dan janji dibaca di saat yang sama.
	err = l.tx(ctx, func(tx *sql.Tx) error {
		n, err = AvailableIn(ctx, tx, l.store, skuID)
		return err
	})
	return n, err
}

// AvailableIn adalah Available di dalam transaksi pemanggil.
func AvailableIn(ctx context.Context, q database.Querier, store domain.StoreID, skuID int64) (int, error) {
	s, err := catalog.Load(ctx, q, store, skuID)
	if err != nil {
		return 0, err
	}
	held, err := Held(ctx, q, store, skuID)
	return s.Free(held), err
}

// Levels adalah stok bebas semua produk toko, dibaca sekaligus.
func (l *Ledger) Levels(ctx context.Context) (free map[int64]int, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		free, err = LevelsIn(ctx, tx, l.store)
		return err
	})
	return free, err
}

// LevelsIn adalah Levels di dalam transaksi pemanggil.
func LevelsIn(ctx context.Context, q database.Querier, store domain.StoreID) (map[int64]int, error) {
	type hold struct {
		sku int64
		qty int
	}
	hs, err := database.List(ctx, q, func(h *hold) []any { return []any{&h.sku, &h.qty} },
		`SELECT sku_id, sum(qty) FROM holds WHERE store_id = ? AND status = 'active' GROUP BY sku_id`, store)
	if err != nil {
		return nil, err
	}
	held := map[int64]int{}
	for _, h := range hs {
		held[h.sku] = h.qty
	}
	ss, err := catalog.Stocks(ctx, q, store)
	free := map[int64]int{}
	for _, s := range ss {
		free[s.ID] = s.Free(held[s.ID])
	}
	return free, err
}

// Held adalah jumlah unit yang sedang dijanjikan.
func Held(ctx context.Context, q database.Querier, store domain.StoreID, skuID int64) (n int, err error) {
	err = q.QueryRowContext(ctx, `SELECT coalesce(sum(qty), 0) FROM holds WHERE sku_id = ? AND store_id = ? AND status = 'active'`, skuID, store).Scan(&n)
	return n, err
}

func loadDemands(ctx context.Context, q database.Querier, store domain.StoreID, where string, args ...any) ([]domain.Demand, error) {
	rows, err := q.QueryContext(ctx, `SELECT d.id, d.sku_id, d.channel, d.buyer, d.qty, d.price, d.payment, d.status, d.created_at, coalesce(d.conversation_id, 0),
		c.channel_fee, c.payment_fee, c.shipping_subsidy, c.promo, c.packing, c.expected_loss
		FROM demands d JOIN cost_components c ON c.demand_id = d.id WHERE d.store_id = ? AND `+where, append([]any{store}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Demand
	for rows.Next() {
		var d domain.Demand
		var created int64
		c := &d.Costs
		if err := rows.Scan(&d.ID, &d.SKUID, &d.Channel, &d.Buyer, &d.Qty, &d.Price, &d.Payment, &d.Status, &created, &d.ConversationID,
			&c.ChannelFee, &c.PaymentFee, &c.ShippingSubsidy, &c.Promo, &c.Packing, &c.ExpectedLoss); err != nil {
			return nil, err
		}
		d.CreatedAt = time.UnixMilli(created)
		out = append(out, d)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return out, attachItems(ctx, q, store, out)
}

func (l *Ledger) saveCosts(ctx context.Context, tx *sql.Tx, demandID int64, c domain.Costs) error {
	_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO cost_components
		(store_id, demand_id, channel_fee, payment_fee, shipping_subsidy, promo, packing, expected_loss) VALUES (?,?,?,?,?,?,?,?)`,
		l.store, demandID, c.ChannelFee, c.PaymentFee, c.ShippingSubsidy, c.Promo, c.Packing, c.ExpectedLoss)
	return err
}

func (l *Ledger) setStatus(ctx context.Context, tx *sql.Tx, demandID int64, status string) error {
	_, err := tx.ExecContext(ctx, `UPDATE demands SET status = ? WHERE id = ? AND store_id = ?`, status, demandID, l.store)
	return err
}

func mustAffect(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return domain.ErrInvalidState
	}
	return err
}

func validTerms(qty int, price domain.Rupiah, pay domain.PaymentMethod, c domain.Costs) error {
	switch pay {
	case domain.PaymentTransfer, domain.PaymentCOD, domain.PaymentChannel:
	default:
		return fmt.Errorf("%w: metode pembayaran %q", domain.ErrInvalidInput, pay)
	}
	if qty <= 0 || price <= 0 || !c.Valid() {
		return fmt.Errorf("%w: qty dan harga harus positif, biaya tidak boleh negatif", domain.ErrInvalidInput)
	}
	return nil
}

func reason(vs []domain.Violation) string {
	var out []string
	for _, v := range vs {
		out = append(out, v.String())
	}
	return "Di luar mandat: " + strings.Join(out, ", ")
}
