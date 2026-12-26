package doku

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTandaTangan(t *testing.T) {
	// Dihitung terpisah dengan: printf '...' | openssl dgst -sha256 -hmac rahasia -binary | base64
	c := Client{ID: "BRN-1", Secret: "rahasia"}
	h := http.Header{}
	h.Set("Client-Id", "BRN-1")
	h.Set("Request-Id", "R1")
	h.Set("Request-Timestamp", "2026-12-26T01:02:03Z")
	if got, want := c.sign(h, "/orders/v1/status/INV1", nil), "HMACSHA256=ah7oUUOWwt3UoFfq+SLY6Y6K47HFmCpoufZ1ZNnPctk="; got != want {
		t.Errorf("GET %s, mau %s", got, want)
	}
	if got, want := c.sign(h, "/checkout/v1/payment", []byte(`{"a":1}`)), "HMACSHA256=2HmUbmyBPMgSTQ2coSc5nsSw0tYeExsSL66XlosBgUk="; got != want {
		t.Errorf("POST %s, mau %s", got, want)
	}
}

func TestBuatDanCekPembayaran(t *testing.T) {
	c := Client{ID: "BRN-1", Secret: "rahasia"}
	var sent map[string]map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method == "GET" {
			body = nil
		}
		if r.Header.Get("Signature") != c.sign(r.Header, r.URL.Path, body) {
			t.Error("tanda tangan tidak cocok")
		}
		switch {
		case r.URL.Path == checkoutPath:
			json.Unmarshal(body, &sent)
			io.WriteString(w, `{"message":["SUCCESS"],"response":{"payment":{"url":"https://sandbox.doku.com/checkout-link-v2/x"}}}`)
		case strings.HasSuffix(r.URL.Path, "/INV1"):
			io.WriteString(w, `{"order":{"invoice_number":"INV1","amount":"20000.00"},"transaction":{"status":"SUCCESS","original_request_id":"R9"}}`)
		case strings.HasSuffix(r.URL.Path, "/INV2"):
			w.WriteHeader(404)
		default:
			w.WriteHeader(400)
			io.WriteString(w, `{"error_messages":["order.amount must greater than 0"]}`)
		}
	}))
	defer ts.Close()
	c.Base = ts.URL
	url, err := c.Create(t.Context(), Request{Number: "INV1", Amount: 20000, Valid: 90 * time.Minute})
	if err != nil || url != "https://sandbox.doku.com/checkout-link-v2/x" {
		t.Fatalf("%s %v", url, err)
	}
	if sent["payment"]["payment_due_date"] != 90.0 || sent["order"]["amount"] != 20000.0 || sent["order"]["callback_url"] != nil {
		t.Errorf("isi permintaan %v", sent)
	}
	if p, err := c.Status(t.Context(), "INV1"); err != nil || !p.Paid() || p.Amount != 20000 || p.Ref != "R9" {
		t.Errorf("lunas: %+v %v", p, err)
	}
	if p, err := c.Status(t.Context(), "INV2"); err != nil || p.Paid() {
		t.Errorf("belum dikenal: %+v %v", p, err)
	}
	if _, err := c.Status(t.Context(), "INV3"); err == nil || !strings.Contains(err.Error(), "greater than 0") {
		t.Errorf("gagal: %v", err)
	}
}

func TestNotifikasi(t *testing.T) {
	c := Client{ID: "BRN-1", Secret: "rahasia"}
	body := []byte(`{"order":{"invoice_number":"INV1","amount":20000},"transaction":{"status":"SUCCESS"}}`)
	h := http.Header{}
	h.Set("Client-Id", "BRN-1")
	h.Set("Request-Id", "R1")
	h.Set("Request-Timestamp", "2026-12-26T01:02:03Z")
	h.Set("Signature", c.sign(h, "/api/webhooks/doku", body))
	if p, ok, err := c.Notification(h, "/api/webhooks/doku", body); !ok || err != nil || !p.Paid() || p.Number != "INV1" {
		t.Errorf("%+v %v %v", p, ok, err)
	}
	if _, ok, _ := c.Notification(h, "/api/webhooks/doku", []byte(strings.Replace(string(body), "20000", "1", 1))); ok {
		t.Error("isi yang diubah diterima")
	}
	if _, ok, _ := c.Notification(h, "/lain", body); ok {
		t.Error("alamat lain diterima")
	}
}
