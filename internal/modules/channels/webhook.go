package channels

import (
	"errors"
	"io"
	"net/http"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/httpapi"
)

const (
	webhookPath = "/api/webhooks/whatsapp/"
	maxWebhook  = 3 << 20 // batas kiriman Meta
)

// WebhookHTTP menerima pesan WhatsApp. Kunci di alamat menunjuk akunnya, lalu
// kirimannya dibuktikan dengan App Secret akun itu.
type WebhookHTTP struct{ Accounts Accounts }

func (h WebhookHTTP) Routes() []httpapi.Route {
	return []httpapi.Route{
		{Method: "GET", Path: webhookPath + "{key}", Access: httpapi.Signed, Handler: h.verify},
		{Method: "POST", Path: webhookPath + "{key}", Access: httpapi.Signed, Handler: httpapi.Handle(h.receive)},
	}
}

// verify menjawab pemeriksaan alamat saat owner memasang webhook di Meta.
func (h WebhookHTTP) verify(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	n := 0
	err := h.Accounts.DB.QueryRowContext(r.Context(), `SELECT count(*) FROM channel_accounts WHERE webhook_key = ? AND channel = 'whatsapp' AND verify_token = ?`,
		r.PathValue("key"), q.Get("hub.verify_token")).Scan(&n)
	if err == nil && (n != 1 || q.Get("hub.mode") != "subscribe") {
		err = httpapi.ErrSignature
	}
	if err != nil {
		httpapi.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.WriteString(w, q.Get("hub.challenge"))
}

func (h WebhookHTTP) receive(r *http.Request) (any, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhook))
	if err != nil {
		return nil, err
	}
	ctx, a := r.Context(), h.Accounts
	cs, err := a.list(ctx, `webhook_key = ? AND channel = 'whatsapp'`, r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	if len(cs) == 0 {
		return nil, httpapi.ErrSignature
	}
	c := cs[0]
	if err := a.open(&c); err != nil {
		return nil, errors.Join(err, a.SetError(ctx, c.Store, c.Channel, err.Error()))
	}
	if !signedByMeta(r.Header.Get("X-Hub-Signature-256"), c.AppSecret, body) {
		return nil, httpapi.ErrSignature
	}
	in, failure, err := readWhatsApp(body, c.ExternalID)
	if err != nil {
		return nil, err
	}
	if len(in) > 0 {
		err = a.receive(ctx, c, in, 0)
	}
	if failure != "" {
		err = errors.Join(err, a.SetError(ctx, c.Store, c.Channel, failure))
	}
	return httpapi.OK, err // agen menjawab belakangan, supaya Meta tidak menunggu
}

// SettingsHTTP menyambungkan dan memutus kanal dari dashboard.
type SettingsHTTP struct {
	Connect    func(r *http.Request, channel string, in ConnectInput) (any, error)
	Disconnect func(r *http.Request, channel string) (any, error)
}

type ConnectInput struct {
	Token     string `json:"token"`
	PhoneID   string `json:"phone_number_id"` // hanya WhatsApp
	AppSecret string `json:"app_secret"`      // hanya WhatsApp
}

func (h SettingsHTTP) Routes() []httpapi.Route {
	return []httpapi.Route{
		{Method: "POST", Path: "/api/channels/{channel}/connect", Access: httpapi.Owner, Handler: httpapi.Handle(func(r *http.Request) (any, error) {
			var in ConnectInput
			if err := httpapi.ReadJSON(r, &in); err != nil {
				return nil, err
			}
			ch, err := pathChannel(r)
			if err != nil {
				return nil, err
			}
			return h.Connect(r, ch, in)
		})},
		{Method: "POST", Path: "/api/channels/{channel}/disconnect", Access: httpapi.Owner, Handler: httpapi.Handle(func(r *http.Request) (any, error) {
			ch, err := pathChannel(r)
			if err != nil {
				return nil, err
			}
			return h.Disconnect(r, ch)
		})},
	}
}

func pathChannel(r *http.Request) (string, error) {
	ch := r.PathValue("channel")
	if ch != "telegram" && ch != "whatsapp" {
		return "", domain.ErrNotFound
	}
	return ch, nil
}
