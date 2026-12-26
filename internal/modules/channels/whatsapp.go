package channels

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ai-deal-closer/internal/domain"
)

// WhatsApp memakai Cloud API resmi dari Meta.
type WhatsApp struct {
	Base string // kosong berarti API resmi
}

const graph = "https://graph.facebook.com/v27.0"

var whatsappHTTP = &http.Client{Timeout: 20 * time.Second}

func (w WhatsApp) call(ctx context.Context, token, method, path string, in, out any) error {
	code, b, err := request(ctx, whatsappHTTP, method, cmp.Or(w.Base, graph)+path, token, in)
	if err != nil {
		return err
	}
	if code == http.StatusOK {
		return json.Unmarshal(b, out)
	}
	var res struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(b, &res)
	return whatsappError(res.Error.Code, cmp.Or(res.Error.Message, fmt.Sprintf("HTTP %d", code)), code >= 400 && code < 500)
}

func whatsappError(code int, message string, permanent bool) *SendError {
	e := &SendError{Reason: "WhatsApp: " + message, Permanent: permanent}
	switch code {
	case 0, 190:
		e.Reason = "Access token WhatsApp sudah tidak berlaku. Buat token baru di Meta, lalu sambungkan ulang."
	case 131030:
		e.Reason = "Nomor ini belum terdaftar sebagai penerima uji di Meta."
	case 131047:
		e.Reason = "Sudah lebih dari 24 jam sejak pesan terakhir buyer, jadi WhatsApp menolak balasan biasa."
	case 130403:
		e.Reason = "Buyer memblokir nomor ini."
	case 4, 80007, 130429, 131056:
		e.Reason, e.Permanent, e.Wait = "WhatsApp membatasi jumlah pesan untuk sementara.", false, time.Minute
	}
	return e
}

// Number memeriksa token dan mengembalikan nomor yang dilihat buyer.
func (w WhatsApp) Number(ctx context.Context, token, phoneID string) (string, error) {
	var out struct {
		Display string `json:"display_phone_number"`
	}
	err := w.call(ctx, token, "GET", "/"+url.PathEscape(phoneID)+"?fields=display_phone_number,verified_name", nil, &out)
	return cmp.Or(out.Display, phoneID), err
}

func (w WhatsApp) Send(ctx context.Context, token, phoneID, to, text string) error {
	var out struct{}
	return w.call(ctx, token, "POST", "/"+url.PathEscape(phoneID)+"/messages", map[string]any{
		"messaging_product": "whatsapp", "recipient_type": "individual", "to": to, "type": "text",
		"text": map[string]any{"preview_url": false, "body": text}}, &out)
}

// signedByMeta memeriksa X-Hub-Signature-256 dengan App Secret.
func signedByMeta(header, secret string, body []byte) bool {
	sig, err := hex.DecodeString(strings.TrimPrefix(header, "sha256="))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return err == nil && secret != "" && hmac.Equal(sig, mac.Sum(nil))
}

// readWhatsApp mengambil pesan masuk untuk satu nomor, dan alasan bila ada
// kiriman kita yang gagal sampai.
func readWhatsApp(body []byte, phoneID string) (in []Inbound, failure string, err error) {
	var p struct {
		Entry []struct {
			Changes []struct {
				Value struct {
					Metadata struct {
						PhoneID string `json:"phone_number_id"`
					} `json:"metadata"`
					Contacts []struct {
						ID      string `json:"wa_id"`
						Profile struct {
							Name string `json:"name"`
						} `json:"profile"`
					} `json:"contacts"`
					Messages []struct {
						ID   string `json:"id"`
						From string `json:"from"`
						Type string `json:"type"`
						Text struct {
							Body string `json:"body"`
						} `json:"text"`
					} `json:"messages"`
					Statuses []struct {
						Status string `json:"status"`
						Errors []struct {
							Code  int    `json:"code"`
							Title string `json:"title"`
						} `json:"errors"`
					} `json:"statuses"`
				} `json:"value"`
			} `json:"changes"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, "", fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}
	for _, e := range p.Entry {
		for _, c := range e.Changes {
			v := c.Value
			if v.Metadata.PhoneID != phoneID {
				continue
			}
			names := map[string]string{}
			for _, c := range v.Contacts {
				names[c.ID] = c.Profile.Name
			}
			for _, m := range v.Messages {
				if m.From == "" || m.Type == "reaction" {
					continue
				}
				text := ""
				if m.Type == "text" {
					text = m.Text.Body
				}
				in = append(in, Inbound{ID: m.ID, Contact: m.From, Name: names[m.From], Text: text})
			}
			for _, s := range v.Statuses {
				if s.Status == "failed" && len(s.Errors) > 0 {
					failure = whatsappError(cmp.Or(s.Errors[0].Code, -1), s.Errors[0].Title, true).Reason
				}
			}
		}
	}
	return in, failure, nil
}
