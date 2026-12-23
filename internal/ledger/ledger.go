// Package ledger adalah satu-satunya pintu untuk menjanjikan stok. Mandat owner
// dan batas stok ditegakkan di sini, di dalam transaksi, apa pun usulan LLM.
//
// Invarian: janji baru hanya dibuat bila jumlah janji aktif tetap <= stok fisik
// - safety stock. Pesanan marketplace yang sudah final boleh memakai safety
// stock, tetapi jumlah janji aktif tidak pernah melebihi stok fisik.
package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"ai-deal-closer/internal/domain"
)

var (
	ErrNotFound          = errors.New("data tidak ditemukan")
	ErrInsufficientStock = errors.New("stok tersedia tidak cukup")
	ErrOutsideMandate    = errors.New("di luar mandat owner, butuh approval")
	ErrInvalidState      = errors.New("status tidak mengizinkan aksi ini")
	ErrInvalidInput      = errors.New("input tidak valid")
)

type Ledger struct {
	db  *sql.DB
	now func() time.Time
}

// New membuat ledger. now boleh nil (memakai time.Now).
func New(db *sql.DB, now func() time.Time) *Ledger {
	if now == nil {
		now = time.Now
	}
	return &Ledger{db: db, now: now}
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
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// AddDemand mencatat permintaan baru dan mengembalikan ID-nya.
func (l *Ledger) AddDemand(ctx context.Context, d domain.Demand) (id int64, err error) {
	if err := validTerms(d.Qty, d.Price, d.Payment, d.Costs); err != nil {
		return 0, err
	}
	err = l.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO demands (sku_id, channel, buyer, qty, price, payment, conversation_id, created_at)
			VALUES (?,?,?,?,?,?,nullif(?, 0),?)`,
			d.SKUID, d.Channel, d.Buyer, d.Qty, d.Price, d.Payment, d.ConversationID, l.now().UnixMilli())
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		return saveCosts(ctx, tx, id, d.Costs)
	})
	return id, err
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
		WHERE id = ? AND status IN ('new', 'waitlisted', 'needs_approval')`, qty, price, pay, demandID)
	if err := mustAffect(res, err); err != nil {
		return err
	}
	for _, q := range []string{
		`UPDATE approvals SET status = 'superseded' WHERE demand_id = ? AND status = 'pending'`,
		`UPDATE offers SET status = 'superseded' WHERE demand_id = ? AND status = 'open'`,
	} {
		if _, err := tx.ExecContext(ctx, q, demandID); err != nil {
			return err
		}
	}
	return saveCosts(ctx, tx, demandID, c)
}

// Allocate memeringkat semua permintaan yang belum terkomitmen untuk satu SKU,
// lalu mereservasi stok sesuai peringkat. Janji aktif tidak pernah digeser.
func (l *Ledger) Allocate(ctx context.Context, skuID int64) (out []Decision, err error) {
	if _, err := l.ExpireDue(ctx); err != nil {
		return nil, err
	}
	err = l.tx(ctx, func(tx *sql.Tx) error {
		s, err := loadSKU(ctx, tx, skuID)
		if err != nil {
			return err
		}
		ds, err := loadDemands(ctx, tx, `d.sku_id = ? AND d.status IN ('new', 'waitlisted', 'needs_approval')`, skuID)
		if err != nil {
			return err
		}
		for i, d := range domain.Rank(ds, s.cogs) {
			dec, err := l.decide(ctx, tx, s, d)
			if err != nil {
				return err
			}
			dec.Rank = i + 1
			if _, err := tx.ExecContext(ctx, `INSERT INTO allocations
				(demand_id, rank, contribution, outcome, reason, created_at) VALUES (?,?,?,?,?,?)`,
				d.ID, dec.Rank, dec.Evaluation.Contribution, dec.Outcome, dec.Reason, l.now().UnixMilli()); err != nil {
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

func (l *Ledger) decide(ctx context.Context, tx *sql.Tx, s sku, d domain.Demand) (Decision, error) {
	dec := Decision{Demand: d, Evaluation: domain.Evaluate(d, s.cogs, s.mandate)}
	p, err := l.reserve(ctx, tx, s, d)
	switch {
	case err == nil:
		dec.Outcome, dec.Promise, dec.Reason = Reserved, &p, "kontribusi sesuai mandat atau disetujui owner, dan stok tersedia"
		return dec, nil
	case errors.Is(err, ErrOutsideMandate):
		dec.Outcome, dec.Reason = NeedsApproval, reason(dec.Evaluation.Violations)
	case errors.Is(err, ErrInsufficientStock):
		dec.Outcome, dec.Reason = Waitlisted, "stok sudah dijanjikan ke permintaan lain"
	default:
		return dec, err
	}
	return dec, setStatus(ctx, tx, d.ID, string(dec.Outcome))
}

// Reserve menjanjikan stok untuk satu permintaan tanpa pemeringkatan.
func (l *Ledger) Reserve(ctx context.Context, demandID int64) (p Promise, err error) {
	if _, err := l.ExpireDue(ctx); err != nil {
		return p, err
	}
	err = l.tx(ctx, func(tx *sql.Tx) error {
		ds, err := loadDemands(ctx, tx, `d.id = ? AND d.status IN ('new', 'waitlisted', 'needs_approval')`, demandID)
		if err != nil {
			return err
		}
		if len(ds) == 0 {
			return ErrInvalidState
		}
		s, err := loadSKU(ctx, tx, ds[0].SKUID)
		if err != nil {
			return err
		}
		p, err = l.reserve(ctx, tx, s, ds[0])
		return err
	})
	return p, err
}

// reserve adalah satu-satunya tempat baris promises dibuat.
func (l *Ledger) reserve(ctx context.Context, tx *sql.Tx, s sku, d domain.Demand) (Promise, error) {
	e := domain.Evaluate(d, s.cogs, s.mandate)
	if !e.WithinMandate() {
		// Approval hanya berlaku untuk syarat yang disetujui atau yang lebih baik.
		var ok bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM approvals WHERE demand_id = ?
			AND status = 'approved' AND qty = ? AND payment = ? AND price <= ? AND contribution <= ?)`,
			d.ID, d.Qty, d.Payment, d.Price, e.Contribution).Scan(&ok); err != nil {
			return Promise{}, err
		}
		if !ok {
			return Promise{}, ErrOutsideMandate
		}
	}
	free, err := available(ctx, tx, s.id)
	if err != nil {
		return Promise{}, err
	}
	if d.Qty > free {
		return Promise{}, ErrInsufficientStock
	}
	now := l.now()
	exp := now.Add(s.mandate.ReservationTTL)
	res, err := tx.ExecContext(ctx, `INSERT INTO promises
		(demand_id, sku_id, qty, price, payment, created_at, expires_at) VALUES (?,?,?,?,?,?,?)`,
		d.ID, s.id, d.Qty, d.Price, d.Payment, now.UnixMilli(), exp.UnixMilli())
	if err != nil {
		return Promise{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Promise{}, err
	}
	return Promise{ID: id, DemandID: d.ID, Qty: d.Qty, ExpiresAt: exp}, setStatus(ctx, tx, d.ID, "reserved")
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
	err := tx.QueryRowContext(ctx, `SELECT demand_id, sku_id, qty, status FROM promises WHERE id = ?`, promiseID).
		Scan(&demandID, &skuID, &qty, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if status == "fulfilled" {
		return nil
	}
	if status != "active" {
		return fmt.Errorf("%w: janji %s", ErrInvalidState, status)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE promises SET status = 'fulfilled' WHERE id = ?`, promiseID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE skus SET physical_stock = physical_stock - ? WHERE id = ?`, qty, skuID); err != nil {
		return err
	}
	return setStatus(ctx, tx, demandID, "fulfilled")
}

// Release melepas janji aktif (mis. buyer batal) dan mempromosikan waitlist.
func (l *Ledger) Release(ctx context.Context, promiseID int64) (promoted []Promise, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		promoted, err = l.closeAndPromote(ctx, tx, "released", `id = ?`, promiseID)
		if err == nil && promoted == nil {
			return ErrInvalidState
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
	rows, err := tx.QueryContext(ctx,
		`UPDATE promises SET status = ? WHERE status = 'active' AND `+where+` RETURNING demand_id, sku_id`, status, arg)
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
		if err := setStatus(ctx, tx, id, status); err != nil {
			return nil, err
		}
	}
	promoted := []Promise{}
	for _, id := range skuIDs {
		s, err := loadSKU(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		ds, err := loadDemands(ctx, tx, `d.sku_id = ? AND d.status = 'waitlisted'`, id)
		if err != nil {
			return nil, err
		}
		for _, d := range domain.Rank(ds, s.cogs) {
			p, err := l.reserve(ctx, tx, s, d)
			if errors.Is(err, ErrInsufficientStock) || errors.Is(err, ErrOutsideMandate) {
				continue
			}
			if err != nil {
				return nil, err
			}
			promoted = append(promoted, p)
		}
	}
	return promoted, nil
}

// RequestApproval membuat kartu approval untuk syarat deal saat ini.
func (l *Ledger) RequestApproval(ctx context.Context, demandID int64, reason string) (id int64, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		ds, err := loadDemands(ctx, tx, `d.id = ? AND d.status IN ('new', 'waitlisted', 'needs_approval')`, demandID)
		if err != nil {
			return err
		}
		if len(ds) == 0 {
			return ErrInvalidState
		}
		d := ds[0]
		s, err := loadSKU(ctx, tx, d.SKUID)
		if err != nil {
			return err
		}
		if domain.Evaluate(d, s.cogs, s.mandate).WithinMandate() {
			return fmt.Errorf("%w: syarat sudah sesuai mandat", ErrInvalidState)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE approvals SET status = 'superseded' WHERE demand_id = ? AND status = 'pending'`, d.ID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO approvals
			(demand_id, qty, price, payment, contribution, reason, created_at) VALUES (?,?,?,?,?,?,?)`,
			d.ID, d.Qty, d.Price, d.Payment, domain.Contribution(d.Price, s.cogs, d.Costs), reason, l.now().UnixMilli())
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		return setStatus(ctx, tx, d.ID, "needs_approval")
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
			WHERE id = ? AND status = 'pending' RETURNING demand_id`,
			status, note, l.now().UnixMilli(), approvalID).Scan(&demandID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalidState
		}
		if err != nil {
			return err
		}
		return setStatus(ctx, tx, demandID, demandStatus)
	})
}

// Available adalah stok yang masih boleh dijanjikan (tidak pernah negatif).
func (l *Ledger) Available(ctx context.Context, skuID int64) (int, error) {
	return available(ctx, l.db, skuID)
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func available(ctx context.Context, q queryer, skuID int64) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT max(0, s.physical_stock - s.safety_stock -
		(SELECT coalesce(sum(qty), 0) FROM promises WHERE sku_id = s.id AND status = 'active'))
		FROM skus s WHERE s.id = ?`, skuID).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return n, err
}

type sku struct {
	id      int64
	cogs    domain.Rupiah
	mandate domain.Mandate
}

func loadSKU(ctx context.Context, tx *sql.Tx, id int64) (sku, error) {
	s := sku{id: id}
	var ttl int64
	err := tx.QueryRowContext(ctx, `SELECT s.cogs, m.list_price, m.min_price, m.min_contribution, m.reservation_ttl_ms, m.cod_needs_approval
		FROM skus s JOIN mandates m ON m.sku_id = s.id WHERE s.id = ?`, id).
		Scan(&s.cogs, &s.mandate.ListPrice, &s.mandate.MinPrice, &s.mandate.MinContribution, &ttl, &s.mandate.CODNeedsApproval)
	if errors.Is(err, sql.ErrNoRows) {
		return s, fmt.Errorf("%w: SKU %d atau mandatnya", ErrNotFound, id)
	}
	s.mandate.ReservationTTL = time.Duration(ttl) * time.Millisecond
	return s, err
}

func loadDemands(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]domain.Demand, error) {
	rows, err := tx.QueryContext(ctx, `SELECT d.id, d.sku_id, d.channel, d.buyer, d.qty, d.price, d.payment, d.status, d.created_at, coalesce(d.conversation_id, 0),
		c.channel_fee, c.payment_fee, c.shipping_subsidy, c.promo, c.packing, c.expected_loss
		FROM demands d JOIN cost_components c ON c.demand_id = d.id WHERE `+where, args...)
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
	return out, rows.Err()
}

func saveCosts(ctx context.Context, tx *sql.Tx, demandID int64, c domain.Costs) error {
	_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO cost_components
		(demand_id, channel_fee, payment_fee, shipping_subsidy, promo, packing, expected_loss) VALUES (?,?,?,?,?,?,?)`,
		demandID, c.ChannelFee, c.PaymentFee, c.ShippingSubsidy, c.Promo, c.Packing, c.ExpectedLoss)
	return err
}

func setStatus(ctx context.Context, tx *sql.Tx, demandID int64, status string) error {
	_, err := tx.ExecContext(ctx, `UPDATE demands SET status = ? WHERE id = ?`, status, demandID)
	return err
}

func mustAffect(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrInvalidState
	}
	return err
}

func validTerms(qty int, price domain.Rupiah, pay domain.PaymentMethod, c domain.Costs) error {
	switch pay {
	case domain.PaymentTransfer, domain.PaymentCOD, domain.PaymentChannel:
	default:
		return fmt.Errorf("%w: metode pembayaran %q", ErrInvalidInput, pay)
	}
	if qty <= 0 || price <= 0 || !c.Valid() {
		return fmt.Errorf("%w: qty dan harga harus positif, biaya tidak boleh negatif", ErrInvalidInput)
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
