package deals

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

type Order struct {
	ID        int64         `json:"id"`
	PromiseID int64         `json:"promise_id"`
	Number    string        `json:"invoice_number"`
	Amount    domain.Rupiah `json:"amount"` // yang ditagih sekarang
	Total     domain.Rupiah `json:"total"`  // nilai deal; lebih besar dari Amount bila memakai booking fee
	Token     string        `json:"-"`      // siapa pun yang memegangnya bisa membuka invoice
	Status    string        `json:"status"`
}

// codHold: pesanan COD baru dibayar saat barang tiba, jadi stoknya ditahan
// selama pengiriman, bukan selama batas bayar transfer.
const codHold = 14 * 24 * time.Hour

// CreateOrder membuat order untuk janji aktif. Pemanggilan ulang
// mengembalikan order yang sama.
func (l *Ledger) CreateOrder(ctx context.Context, promiseID int64) (o Order, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		var demand int64
		var total domain.Rupiah
		var pay domain.PaymentMethod
		err := database.One(ctx, tx, []any{&demand, &total, &pay},
			`SELECT demand_id, qty * price, payment FROM promises WHERE id = ? AND store_id = ? AND status = 'active'`, promiseID, l.store)
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrInvalidState
		}
		if err != nil {
			return err
		}
		o, err = scanOrder(tx.QueryRowContext(ctx, orderSQL+`promise_id = ?`, l.store, promiseID))
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		ds, err := loadDemands(ctx, tx, l.store, `d.id = ?`, demand)
		if err != nil {
			return err
		}
		s, err := product(ctx, tx, l.store, ds[0])
		if err != nil {
			return err
		}
		now := l.now()
		number := "INV" + now.In(domain.WIB).Format("060102") + rand.Text()[:8]
		if _, err := tx.ExecContext(ctx, `INSERT INTO orders (store_id, promise_id, invoice_number, amount, total, payment_token, created_at) VALUES (?,?,?,?,?,?,?)`,
			l.store, promiseID, number, s.DueNow(total), total, rand.Text(), now.UnixMilli()); err != nil {
			return err
		}
		if pay == domain.PaymentCOD {
			if _, err := tx.ExecContext(ctx, `UPDATE promises SET expires_at = ? WHERE id = ? AND store_id = ?`, now.Add(codHold).UnixMilli(), promiseID, l.store); err != nil {
				return err
			}
		}
		o, err = scanOrder(tx.QueryRowContext(ctx, orderSQL+`promise_id = ?`, l.store, promiseID))
		return err
	})
	return o, err
}

// ConfirmPayment memproses pembayaran masuk: order lunas, janji ditutup, dan
// stok fisik berkurang dalam satu transaksi. Aman untuk webhook ganda. Jika
// stok sudah dilepas, order ditandai refund_due dan stok tidak disentuh.
func (l *Ledger) ConfirmPayment(ctx context.Context, token, ref string, amount domain.Rupiah) (o Order, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		o, err = scanOrder(tx.QueryRowContext(ctx, orderSQL+`payment_token = ?`, l.store, token))
		if err != nil {
			return err
		}
		if amount != o.Amount {
			return fmt.Errorf("%w: nominal %d, tagihan %d", domain.ErrInvalidInput, amount, o.Amount)
		}
		if o.Status != "pending" {
			return nil
		}
		o.Status = "paid"
		if err := l.fulfill(ctx, tx, o.PromiseID); errors.Is(err, domain.ErrInvalidState) {
			o.Status = "refund_due"
		} else if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE orders SET status = ?, payment_ref = ?, paid_at = ? WHERE id = ? AND store_id = ?`,
			o.Status, ref, l.now().UnixMilli(), o.ID, l.store)
		return err
	})
	return o, err
}

// FindOrder mencari order dari token pembayaran.
func (l *Ledger) FindOrder(ctx context.Context, token string) (Order, error) {
	return scanOrder(l.db.QueryRowContext(ctx, orderSQL+`payment_token = ?`, l.store, token))
}

// PromisesWithoutOrder mengembalikan janji aktif yang belum punya tautan
// bayar, termasuk hasil promosi waitlist otomatis.
func (l *Ledger) PromisesWithoutOrder(ctx context.Context) (ids []int64, err error) {
	rows, err := l.db.QueryContext(ctx, `SELECT p.id FROM promises p LEFT JOIN orders o ON o.promise_id = p.id
		WHERE p.store_id = ? AND p.status = 'active' AND o.id IS NULL ORDER BY p.id`, l.store)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Demand memuat permintaan beserta HPP dan mandat SKU-nya.
func (l *Ledger) Demand(ctx context.Context, id int64) (d domain.Demand, cogs domain.Rupiah, m domain.Mandate, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		ds, err := loadDemands(ctx, tx, l.store, `d.id = ?`, id)
		if err != nil {
			return err
		}
		if len(ds) == 0 {
			return domain.ErrNotFound
		}
		s, err := product(ctx, tx, l.store, ds[0])
		d, cogs, m = ds[0], s.COGS, s.Mandate
		return err
	})
	return d, cogs, m, err
}

// NewDemands mengembalikan permintaan non-chat yang belum diputuskan.
// Permintaan dari chat ditangani agen percakapan.
func (l *Ledger) NewDemands(ctx context.Context) (ds []domain.Demand, err error) {
	err = l.tx(ctx, func(tx *sql.Tx) error {
		ds, err = loadDemands(ctx, tx, l.store, `d.status = 'new' AND d.conversation_id IS NULL ORDER BY d.id`)
		return err
	})
	return ds, err
}

const orderSQL = `SELECT id, promise_id, invoice_number, amount, total, payment_token, status FROM orders WHERE store_id = ? AND `

func scanOrder(row *sql.Row) (o Order, err error) {
	err = row.Scan(&o.ID, &o.PromiseID, &o.Number, &o.Amount, &o.Total, &o.Token, &o.Status)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return o, err
}

// HasDue melaporkan apakah ada janji aktif yang sudah lewat waktu.
func (l *Ledger) HasDue(ctx context.Context) (due bool, err error) {
	err = l.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM promises WHERE store_id = ? AND status = 'active' AND expires_at <= ?)`,
		l.store, l.now().UnixMilli()).Scan(&due)
	return due, err
}
