package conversations

import (
	"context"
	"fmt"
	"net/http"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/httpapi"
)

// HTTP adalah simulator chat buyer. Kanal sungguhan nanti masuk lewat webhook
// bertanda tangan, bukan lewat rute ini.
type HTTP struct {
	Start func(ctx context.Context, channel, buyer, text string) error
	Say   func(ctx context.Context, convID int64, text string) error
	State func(context.Context) (any, error)
}

func (h HTTP) Routes() []httpapi.Route {
	return []httpapi.Route{
		{Method: "POST", Path: "/api/conversations", Access: httpapi.Demo, Handler: httpapi.Handle(h.start)},
		{Method: "POST", Path: "/api/conversations/{id}/messages", Access: httpapi.Demo, Handler: httpapi.Handle(h.say)},
	}
}

func (h HTTP) start(r *http.Request) (any, error) {
	var in struct {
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
	if err := h.Start(ctx, in.Channel, in.Buyer, in.Text); err != nil {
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
