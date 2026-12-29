package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/doku"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/platform/httpapi"
	"ai-deal-closer/web"
)

// Halaman invoice dibuka buyer tanpa login. Yang membuktikan haknya adalah token
// acak di alamatnya, yang hanya dikirim ke chat buyer itu.

const dokuPath = "/api/webhooks/doku"

func (a *App) invoiceRoutes() []httpapi.Route {
	return []httpapi.Route{
		{Method: "GET", Path: "/i/{token}", Access: httpapi.Public, Handler: web.Page},
		{Method: "GET", Path: "/api/invoices/{token}", Access: httpapi.Token, Handler: httpapi.Handle(a.showInvoice)},
		{Method: "POST", Path: "/api/invoices/{token}/pay", Access: httpapi.Token, Handler: httpapi.Handle(a.payInvoice)},
		{Method: "POST", Path: dokuPath, Access: httpapi.Signed, Handler: httpapi.Handle(a.dokuNotice)},
	}
}

type invoiceLine struct {
	Name  string        `json:"name"`
	Qty   int           `json:"qty"`
	Price domain.Rupiah `json:"price"` // harga normal per unit
}

type invoiceView struct {
	Number     string               `json:"invoice_number"`
	Store      string               `json:"store"`
	Buyer      string               `json:"buyer"`
	Product    string               `json:"product"`
	Qty        int                  `json:"qty"`
	Price      domain.Rupiah        `json:"price"`
	Total      domain.Rupiah        `json:"total"`
	Amount     domain.Rupiah        `json:"amount"`
	Payment    domain.PaymentMethod `json:"payment"`
	Status     string               `json:"status"`
	CreatedAt  int64                `json:"created_at"`
	ExpiresAt  int64                `json:"expires_at"`
	PaidAt     *int64               `json:"paid_at"`
	PayWith    string               `json:"pay_with"` // doku, simulation, atau kosong bila tidak bisa dibayar di sini
	SandboxPay bool                 `json:"sandbox"`  // tidak ada uang sungguhan
	Shipping   bool                 `json:"shipping"` // ada barang yang dikirim; ongkirnya belum termasuk
	Items      []invoiceLine        `json:"items"`    // isi pesanan beberapa produk; kosong untuk satu produk
}

func (a *App) invoice(ctx context.Context, token string) (*tenant, deals.Invoice, error) {
	store, err := deals.OrderStore(ctx, a.db, token)
	if err != nil {
		return nil, deals.Invoice{}, err
	}
	t, err := a.tenant(ctx, store)
	if err != nil {
		return nil, deals.Invoice{}, err
	}
	v, err := t.ledger.Invoice(ctx, token)
	return t, v, err
}

// payWith adalah cara membayar invoice ini sekarang.
func (a *App) payWith(v deals.Invoice) string {
	switch {
	case v.State() != "pending" || v.Payment != domain.PaymentTransfer || !a.now().Before(v.ExpiresAt):
		return ""
	case a.gateway != nil:
		return "doku"
	case a.env.Simulated():
		return "simulation"
	}
	return ""
}

func (a *App) showInvoice(r *http.Request) (any, error) {
	return a.invoiceView(r.Context(), r.PathValue("token"))
}

func (a *App) invoiceView(ctx context.Context, token string) (any, error) {
	t, v, err := a.invoice(ctx, token)
	if err != nil {
		return nil, err
	}
	p, err := t.catalog.Load(ctx, v.SKUID)
	if err != nil {
		return nil, err
	}
	items, names, ships := []invoiceLine{}, []string{}, p.Kind == catalog.Goods
	for _, it := range v.Items {
		s, err := t.catalog.Load(ctx, it.SKUID)
		if err != nil {
			return nil, err
		}
		ships = ships || s.Kind == catalog.Goods
		items, names = append(items, invoiceLine{s.Name, it.Qty, it.ListPrice}), append(names, s.Name)
	}
	if len(names) > 0 {
		p.Name = strings.Join(names, " + ")
	}
	store, err := a.identity.StoreName(ctx, t.store)
	return invoiceView{Items: items, Number: v.Number, Store: store, Buyer: v.Buyer, Product: p.Name, Qty: v.Qty, Price: v.Price, Total: v.Total, Amount: v.Amount,
		Payment: v.Payment, Status: v.State(), CreatedAt: v.CreatedAt.UnixMilli(), ExpiresAt: v.ExpiresAt.UnixMilli(), PaidAt: v.PaidAt,
		PayWith: a.payWith(v), SandboxPay: true, Shipping: ships}, err
}

// payInvoice membuka halaman bayar DOKU, atau langsung melunasi bila gateway
// belum dipasang dan aplikasinya berjalan sebagai simulasi.
func (a *App) payInvoice(r *http.Request) (any, error) {
	ctx, token := context.WithoutCancel(r.Context()), r.PathValue("token")
	t, v, err := a.invoice(ctx, token)
	if err != nil {
		return nil, err
	}
	// Klik dua kali tidak membuat dua halaman bayar.
	t.paying.Lock()
	defer t.paying.Unlock()
	if v, err = t.ledger.Invoice(ctx, token); err != nil {
		return nil, err
	}
	switch a.payWith(v) {
	case "simulation":
		_, err := t.deals().Pay(r, deals.Payment{Token: token, Ref: demo.PaymentRef(v.ID), Amount: v.Amount})
		return map[string]string{"url": ""}, err
	case "doku":
	default:
		return nil, fmt.Errorf("%w: invoice ini tidak bisa dibayar lagi di sini", domain.ErrInvalidState)
	}
	if v.CheckoutURL != "" {
		return map[string]string{"url": v.CheckoutURL}, nil
	}
	req := doku.Request{Number: v.Number, Amount: v.Amount, Valid: v.ExpiresAt.Sub(a.now())}
	if strings.HasPrefix(a.publicURL, "https://") {
		req.ReturnURL, req.NotifyURL = a.publicURL+"/i/"+token, a.publicURL+dokuPath
	}
	url, err := a.gateway.Create(ctx, req)
	if err != nil {
		log.Printf("membuat pembayaran %s: %v", v.Number, err)
		return nil, fmt.Errorf("%w: halaman bayar DOKU belum bisa dibuka, coba lagi sebentar", domain.ErrInvalidState)
	}
	return map[string]string{"url": url}, t.ledger.SaveCheckout(ctx, v.ID, url)
}

// dokuNotice menerima notifikasi pembayaran dari DOKU.
func (a *App) dokuNotice(r *http.Request) (any, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if err != nil {
		return nil, err
	}
	if a.gateway == nil {
		return nil, httpapi.ErrSignature
	}
	p, ok, err := a.gateway.Notification(r.Header, dokuPath, body)
	if !ok {
		return nil, httpapi.ErrSignature
	}
	if err != nil {
		return nil, err
	}
	return httpapi.OK, a.settlePayment(r, p)
}

// settlePayment melunasi invoice bila DOKU menyatakan uangnya masuk. Aman
// diulang; nominalnya diperiksa ledger.
func (a *App) settlePayment(r *http.Request, p doku.Payment) error {
	if !p.Paid() {
		return nil
	}
	token, err := deals.InvoiceToken(r.Context(), a.db, p.Number)
	if err != nil {
		return err
	}
	t, v, err := a.invoice(r.Context(), token)
	if err != nil || v.Status != "pending" {
		return err
	}
	_, err = t.deals().Pay(r, deals.Payment{Token: token, Ref: "DOKU " + p.Ref, Amount: p.Amount})
	return err
}

// CheckPayments menanyakan pembayaran yang belum lunas ke DOKU. Ini cadangan
// untuk notifikasi, dan satu-satunya jalan saat server tidak punya alamat publik.
func (a *App) CheckPayments(ctx context.Context) error {
	if a.gateway == nil {
		return nil
	}
	due, err := deals.DueCheckouts(ctx, a.db, a.now())
	if err != nil {
		return err
	}
	r := (&http.Request{}).WithContext(ctx)
	var errs []error
	for _, c := range due {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		p, err := a.gateway.Status(cctx, c.Number)
		cancel()
		if err == nil {
			p.Number = c.Number
			err = a.settlePayment(r, p)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("cek %s: %w", c.Number, err))
		}
	}
	return errors.Join(errs...)
}
