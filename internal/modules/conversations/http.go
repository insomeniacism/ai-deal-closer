package conversations

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/httpapi"
)

// HTTP melayani dua sisi chat. Start dan Say adalah simulator buyer: kanal
// sungguhan nanti masuk lewat webhook bertanda tangan, bukan lewat rute ini.
// Handover dan Reply adalah tindakan owner.
type HTTP struct {
	Handover func(r *http.Request, convID int64, owner bool) (any, error)
	Reply    func(r *http.Request, convID int64, text string) (any, error)
	Start    func(ctx context.Context, skuID int64, channel, buyer, text string) error
	Say      func(ctx context.Context, convID int64, text string) error
	State    func(context.Context) (any, error)
	// FollowUp mengirim usulan follow-up; teks kosong berarti dilewati.
	FollowUp func(r *http.Request, convID int64, text string) (any, error)
}

func (h HTTP) Routes() []httpapi.Route {
	return []httpapi.Route{
		{Method: "POST", Path: "/api/conversations", Access: httpapi.Demo, Handler: httpapi.Handle(h.start)},
		{Method: "POST", Path: "/api/conversations/{id}/messages", Access: httpapi.Demo, Handler: httpapi.Handle(h.say)},
		{Method: "POST", Path: "/api/conversations/{id}/takeover", Access: httpapi.Owner, Handler: httpapi.Handle(h.handover(true))},
		{Method: "POST", Path: "/api/conversations/{id}/release", Access: httpapi.Owner, Handler: httpapi.Handle(h.handover(false))},
		{Method: "POST", Path: "/api/conversations/{id}/replies", Access: httpapi.Owner, Handler: httpapi.Handle(h.reply)},
		{Method: "POST", Path: "/api/conversations/{id}/follow-up", Access: httpapi.Owner, Handler: httpapi.Handle(h.followUp)},
		{Method: "POST", Path: "/api/conversations/{id}/follow-up/skip", Access: httpapi.Owner, Handler: httpapi.Handle(h.skipFollowUp)},
	}
}

func (h HTTP) start(r *http.Request) (any, error) {
	var in struct {
		SKUID   int64  `json:"sku_id"` // boleh kosong: agen mencari produknya dari pesan buyer
		Channel string `json:"channel"`
		Buyer   string `json:"buyer"`
		Text    string `json:"text"`
	}
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	if in.Buyer == "" || len(in.Buyer) > 80 {
		return nil, fmt.Errorf("%w: nama buyer wajib diisi, maksimal 80 karakter", domain.ErrInvalidInput)
	}
	// Jawaban agen diselesaikan walau browser menutup koneksi.
	ctx := context.WithoutCancel(r.Context())
	if err := h.Start(ctx, in.SKUID, in.Channel, in.Buyer, in.Text); err != nil {
		return nil, err
	}
	return h.State(ctx)
}

func (h HTTP) say(r *http.Request) (any, error) {
	id, err := httpapi.PathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	ctx := context.WithoutCancel(r.Context())
	if err := h.Say(ctx, id, in.Text); err != nil {
		return nil, err
	}
	return h.State(ctx)
}

func (h HTTP) handover(owner bool) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		id, err := httpapi.PathID(r)
		if err != nil {
			return nil, err
		}
		return h.Handover(r, id, owner)
	}
}

func (h HTTP) reply(r *http.Request) (any, error) { return write(r, h.Reply) }

func (h HTTP) followUp(r *http.Request) (any, error) { return write(r, h.FollowUp) }

func (h HTTP) skipFollowUp(r *http.Request) (any, error) {
	id, err := httpapi.PathID(r)
	if err != nil {
		return nil, err
	}
	return h.FollowUp(r, id, "")
}

// write membaca pesan yang ditulis owner untuk satu chat.
func write(r *http.Request, send func(*http.Request, int64, string) (any, error)) (any, error) {
	id, err := httpapi.PathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	if in.Text = strings.TrimSpace(in.Text); in.Text == "" || len(in.Text) > 1000 {
		return nil, fmt.Errorf("%w: pesan harus 1-1000 karakter", domain.ErrInvalidInput)
	}
	return send(r, id, in.Text)
}
