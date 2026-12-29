package deals

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

// Invoice adalah order seperti yang boleh dilihat buyer.
type Invoice struct {
	Order
	SKUID       int64
	Buyer       string
	Qty         int
	Price       domain.Rupiah
	Payment     domain.PaymentMethod
	Hold        string // status janji stoknya
	CreatedAt   time.Time
	ExpiresAt   time.Time
	PaidAt      *int64
	CheckoutURL string
	Items       []domain.Item // isi paket; kosong untuk satu produk
}

// Lines adalah isi invoice, untuk satu produk maupun paket.
func (i Invoice) Lines() []domain.Item {
	return domain.Demand{SKUID: i.SKUID, Qty: i.Qty, Items: i.Items}.Lines()
}

// State menggabungkan status order dan janji stoknya.
func (i Invoice) State() string { return invoiceState(i.Status, i.Hold) }

func invoiceState(order, hold string) string {
	if order == "pending" {
		switch hold {
		case "expired":
			return "expired"
		case "released":
			return "canceled"
		}
	}
	return order
}

// Invoice memuat invoice dari tokennya.
func (l *Ledger) Invoice(ctx context.Context, token string) (v Invoice, err error) {
	var created, expires, demand int64
	err = database.One(ctx, l.db, []any{&v.ID, &v.PromiseID, &v.Number, &v.Amount, &v.Total, &v.Token, &v.Status, &v.SKUID, &v.Buyer, &v.Qty,
		&v.Price, &v.Payment, &v.Hold, &created, &expires, &v.PaidAt, &v.CheckoutURL, &demand},
		`SELECT o.id, o.promise_id, o.invoice_number, o.amount, o.total, o.payment_token, o.status, p.sku_id, d.buyer, p.qty,
		p.price, p.payment, p.status, o.created_at, p.expires_at, o.paid_at, o.checkout_url, p.demand_id
		FROM orders o JOIN promises p ON p.id = o.promise_id JOIN demands d ON d.id = p.demand_id
		WHERE o.payment_token = ? AND o.store_id = ?`, token, l.store)
	if err != nil {
		return v, err
	}
	v.CreatedAt, v.ExpiresAt = time.UnixMilli(created), time.UnixMilli(expires)
	items, err := itemsOf(ctx, l.db, l.store, []int64{demand})
	v.Items = items[demand]
	return v, err
}

// SaveCheckout menyimpan halaman bayar gateway supaya tidak dibuat dua kali.
func (l *Ledger) SaveCheckout(ctx context.Context, orderID int64, url string) error {
	_, err := l.db.ExecContext(ctx, `UPDATE orders SET checkout_url = ?, checkout_at = ? WHERE id = ? AND store_id = ?`, url, l.now().UnixMilli(), orderID, l.store)
	return err
}

// ConfirmCOD mencatat uang COD yang diterima owner dari kurir.
func (l *Ledger) ConfirmCOD(ctx context.Context, orderID int64) (Order, error) {
	v, err := l.orderInvoice(ctx, orderID)
	if err != nil {
		return Order{}, err
	}
	if v.Payment != domain.PaymentCOD || v.State() != "pending" {
		return Order{}, fmt.Errorf("%w: hanya pesanan COD yang belum dibayar yang bisa ditandai", domain.ErrInvalidState)
	}
	return l.ConfirmPayment(ctx, v.Token, "COD", v.Amount)
}

// CancelOrder membatalkan pesanan yang belum dibayar dan melepas stoknya.
// Pesanan marketplace dibatalkan di marketplace-nya.
func (l *Ledger) CancelOrder(ctx context.Context, orderID int64) error {
	v, err := l.orderInvoice(ctx, orderID)
	if err != nil {
		return err
	}
	if v.Payment == domain.PaymentChannel || v.State() != "pending" {
		return fmt.Errorf("%w: pesanan ini tidak bisa dibatalkan dari sini", domain.ErrInvalidState)
	}
	_, err = l.Release(ctx, v.PromiseID)
	return err
}

func (l *Ledger) orderInvoice(ctx context.Context, orderID int64) (Invoice, error) {
	token, err := l.OrderToken(ctx, orderID)
	if err != nil {
		return Invoice{}, err
	}
	return l.Invoice(ctx, token)
}

// Notice adalah perubahan invoice yang belum dikabarkan ke chat buyer.
type Notice struct {
	Order
	ConversationID int64
	State          string
}

// Notices mengembalikan kabar pembayaran yang belum ditulis ke chat.
func (l *Ledger) Notices(ctx context.Context) ([]Notice, error) {
	type row struct {
		Notice
		hold, last string
	}
	rows, err := database.List(ctx, l.db, func(r *row) []any {
		return []any{&r.ID, &r.Number, &r.Amount, &r.Total, &r.Status, &r.hold, &r.last, &r.ConversationID}
	}, `SELECT o.id, o.invoice_number, o.amount, o.total, o.status, p.status, o.notice, d.conversation_id
		FROM orders o JOIN promises p ON p.id = o.promise_id JOIN demands d ON d.id = p.demand_id
		WHERE o.store_id = ? AND d.conversation_id IS NOT NULL AND (o.status <> 'pending' AND o.notice <> o.status
		OR o.status = 'pending' AND p.status IN ('expired', 'released') AND o.notice = '') ORDER BY o.id`, l.store)
	var out []Notice
	for _, r := range rows {
		if r.State = invoiceState(r.Status, r.hold); r.State != r.last {
			out = append(out, r.Notice)
		}
	}
	return out, err
}

func (l *Ledger) SetNoticed(ctx context.Context, orderID int64, state string) error {
	_, err := l.db.ExecContext(ctx, `UPDATE orders SET notice = ? WHERE id = ? AND store_id = ?`, state, orderID, l.store)
	return err
}

// Checkout adalah pembayaran yang sudah dibuka di gateway dan belum lunas.
type Checkout struct {
	Store         domain.StoreID
	Token, Number string
}

// DueCheckouts mengambil pembayaran yang waktunya ditanyakan ke gateway dan
// menandainya, dari semua toko. Setelah batas bayar lewat pun masih ditanyakan,
// supaya uang yang terlambat masuk tetap tercatat.
func DueCheckouts(ctx context.Context, db *sql.DB, now time.Time) (out []Checkout, err error) {
	at := now.UnixMilli()
	err = database.Tx(ctx, db, func(tx *sql.Tx) error {
		out, err = database.List(ctx, tx, func(c *Checkout) []any { return []any{&c.Store, &c.Token, &c.Number} },
			`UPDATE orders SET checked_at = ?1 WHERE status = 'pending' AND checkout_url <> '' AND checkout_at > ?1 - 172800000
			AND checked_at <= ?1 - iif(checkout_at > ?1 - 1200000, 8000, 120000) RETURNING store_id, payment_token, invoice_number`, at)
		return err
	})
	return out, err
}

// InvoiceToken menemukan token dari nomor invoice yang dikirim gateway.
func InvoiceToken(ctx context.Context, q database.Querier, number string) (token string, err error) {
	err = database.One(ctx, q, []any{&token}, `SELECT payment_token FROM orders WHERE invoice_number = ?`, number)
	if number == "" && err == nil {
		err = errors.New("nomor invoice kosong")
	}
	return token, err
}
