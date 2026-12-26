// Package doku adalah klien DOKU Checkout: halaman bayar, cek status, dan
// notifikasi. Hanya sandbox yang dipakai, jadi tidak ada uang sungguhan.
package doku

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ai-deal-closer/internal/domain"
)

const Sandbox = "https://api-sandbox.doku.com"

type Client struct {
	ID, Secret string
	Base       string // kosong berarti Sandbox
	HTTP       *http.Client
}

// Request adalah tagihan yang dibuatkan halaman bayarnya.
type Request struct {
	Number    string
	Amount    domain.Rupiah
	Valid     time.Duration
	ReturnURL string // boleh kosong; halaman yang dibuka setelah membayar
	NotifyURL string // boleh kosong; harus bisa dijangkau dari internet
}

// Payment adalah keadaan pembayaran menurut DOKU.
type Payment struct {
	Number string
	Amount domain.Rupiah
	Status string // SUCCESS, PENDING, FAILED, EXPIRED, ...
	Ref    string
}

func (p Payment) Paid() bool { return p.Status == "SUCCESS" }

const checkoutPath = "/checkout/v1/payment"

// Create membuat halaman bayar dan mengembalikan alamatnya.
func (c Client) Create(ctx context.Context, r Request) (string, error) {
	type m = map[string]any
	order := m{"amount": r.Amount, "invoice_number": r.Number, "currency": "IDR"}
	if r.ReturnURL != "" {
		order["callback_url"], order["auto_redirect"] = r.ReturnURL, true
	}
	in := m{"order": order, "payment": m{"payment_due_date": max(1, int(r.Valid/time.Minute))}}
	if r.NotifyURL != "" {
		in["additional_info"] = m{"override_notification_url": r.NotifyURL}
	}
	body, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	var out struct {
		Response struct {
			Payment struct {
				URL string `json:"url"`
			} `json:"payment"`
		} `json:"response"`
	}
	if err := c.do(ctx, "POST", checkoutPath, body, &out); err != nil {
		return "", err
	}
	// Alamat ini dibuka di browser buyer, jadi hanya https yang diterima.
	if u, err := url.Parse(out.Response.Payment.URL); err != nil || u.Scheme != "https" && c.Base == "" || u.Host == "" {
		return "", errors.New("DOKU tidak mengembalikan halaman bayar")
	}
	return out.Response.Payment.URL, nil
}

// Status menanyakan pembayaran satu invoice. Invoice yang belum dikenal DOKU
// (buyer belum memilih cara bayar) dianggap masih menunggu.
func (c Client) Status(ctx context.Context, number string) (Payment, error) {
	var b json.RawMessage
	err := c.do(ctx, "GET", "/orders/v1/status/"+url.PathEscape(number), nil, &b)
	var e *Error
	if errors.As(err, &e) && e.Code == http.StatusNotFound {
		return Payment{Number: number, Status: "PENDING"}, nil
	}
	if err != nil {
		return Payment{}, err
	}
	return parse(b)
}

// Error adalah penolakan dari DOKU.
type Error struct {
	Code    int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("DOKU menjawab %d: %s", e.Code, e.Message) }

func (c Client) do(ctx context.Context, method, path string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, cmp.Or(c.Base, Sandbox)+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	h := req.Header
	h.Set("Client-Id", c.ID)
	h.Set("Request-Id", rand.Text())
	h.Set("Request-Timestamp", time.Now().UTC().Format("2006-01-02T15:04:05Z"))
	if body != nil {
		h.Set("Content-Type", "application/json")
		h.Set("Digest", digest(body))
	}
	h.Set("Signature", c.sign(h, path, body))
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return &Error{res.StatusCode, message(b)}
	}
	return json.Unmarshal(b, out)
}

// message mengambil penjelasan dari jawaban gagal; bentuknya berbeda-beda.
func message(b []byte) string {
	var e struct {
		Messages []string `json:"error_messages"`
		Message  []string `json:"message"`
		Error    struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(b, &e)
	return cmp.Or(strings.Join(append(e.Messages, e.Message...), ", "), e.Error.Message, "tanpa penjelasan")
}

func digest(body []byte) string {
	sum := sha256.Sum256(body)
	return base64.StdEncoding.EncodeToString(sum[:])
}

// sign menyusun tanda tangan non-SNAP. body nil berarti permintaan tanpa isi.
func (c Client) sign(h http.Header, target string, body []byte) string {
	s := "Client-Id:" + h.Get("Client-Id") + "\nRequest-Id:" + h.Get("Request-Id") +
		"\nRequest-Timestamp:" + h.Get("Request-Timestamp") + "\nRequest-Target:" + target
	if body != nil {
		s += "\nDigest:" + digest(body)
	}
	mac := hmac.New(sha256.New, []byte(c.Secret))
	mac.Write([]byte(s))
	return "HMACSHA256=" + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// Notification memeriksa tanda tangan kabar dari DOKU lalu membacanya. ok false
// berarti pengirimnya tidak terbukti DOKU.
func (c Client) Notification(h http.Header, path string, body []byte) (p Payment, ok bool, err error) {
	if h.Get("Client-Id") != c.ID || !hmac.Equal([]byte(h.Get("Signature")), []byte(c.sign(h, path, body))) {
		return p, false, nil
	}
	p, err = parse(body)
	return p, true, err
}

func parse(b []byte) (p Payment, err error) {
	var in struct {
		Order struct {
			Number string      `json:"invoice_number"`
			Amount json.Number `json:"amount"`
		} `json:"order"`
		Transaction struct {
			Status string `json:"status"`
			Ref    string `json:"original_request_id"`
		} `json:"transaction"`
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return p, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}
	p = Payment{Number: in.Order.Number, Status: strings.ToUpper(in.Transaction.Status), Ref: in.Transaction.Ref}
	if in.Order.Amount != "" {
		f, err := in.Order.Amount.Float64()
		if err != nil || f != float64(int64(f)) {
			return p, fmt.Errorf("%w: nominal %q", domain.ErrInvalidInput, in.Order.Amount)
		}
		p.Amount = domain.Rupiah(f)
	}
	return p, nil
}
