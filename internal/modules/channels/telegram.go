package channels

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Telegram memakai Bot API. Pesan masuk diambil dengan long polling, jadi tidak
// butuh alamat publik dan bisa dipakai dari laptop.
type Telegram struct {
	Base string // kosong berarti API resmi
}

const pollSeconds = 25

var telegramHTTP = &http.Client{Timeout: (pollSeconds + 15) * time.Second}

func (t Telegram) call(ctx context.Context, token, method string, in, out any) error {
	_, b, err := request(ctx, telegramHTTP, "POST", cmp.Or(t.Base, "https://api.telegram.org")+"/bot"+token+"/"+method, "", in)
	if err != nil {
		return err
	}
	var res struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Code        int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return fmt.Errorf("jawaban Telegram tidak terbaca")
	}
	if res.OK {
		return json.Unmarshal(res.Result, out)
	}
	e := &SendError{Reason: "Telegram: " + res.Description, Wait: time.Duration(res.Parameters.RetryAfter) * time.Second,
		Permanent: res.Code >= 400 && res.Code < 500 && res.Code != http.StatusTooManyRequests && res.Code != http.StatusConflict}
	switch res.Code {
	case http.StatusUnauthorized, http.StatusNotFound:
		e.Reason = "Token bot tidak berlaku. Salin lagi dari BotFather."
	case http.StatusForbidden:
		e.Reason = "Buyer memblokir bot ini."
	case http.StatusConflict:
		e.Reason = "Bot ini sedang dipakai aplikasi lain. Hentikan yang lain, atau buat bot baru."
	}
	return e
}

type Bot struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

// Me memeriksa token dan mengembalikan identitas botnya.
func (t Telegram) Me(ctx context.Context, token string) (b Bot, err error) {
	err = t.call(ctx, token, "getMe", struct{}{}, &b)
	return b, err
}

// UsePolling melepas webhook lama, karena getUpdates ditolak selama ada webhook.
func (t Telegram) UsePolling(ctx context.Context, token string) error {
	var ok bool
	return t.call(ctx, token, "deleteWebhook", struct{}{}, &ok)
}

// Updates menunggu pesan baru. next adalah offset untuk panggilan berikutnya.
func (t Telegram) Updates(ctx context.Context, token string, offset int64) (in []Inbound, next int64, err error) {
	var us []struct {
		ID      int64 `json:"update_id"`
		Message *struct {
			Text string `json:"text"`
			Chat struct {
				ID   int64  `json:"id"`
				Type string `json:"type"`
			} `json:"chat"`
			From struct {
				First string `json:"first_name"`
				Last  string `json:"last_name"`
				Bot   bool   `json:"is_bot"`
			} `json:"from"`
		} `json:"message"`
	}
	err = t.call(ctx, token, "getUpdates", map[string]any{"offset": offset, "timeout": pollSeconds, "allowed_updates": []string{"message"}}, &us)
	next = offset
	for _, u := range us {
		next = max(next, u.ID+1)
		m := u.Message
		if m == nil || m.Chat.Type != "private" || m.From.Bot {
			continue // agen hanya melayani chat pribadi
		}
		text := m.Text
		if strings.HasPrefix(text, "/start") {
			text = "Halo"
		}
		in = append(in, Inbound{ID: strconv.FormatInt(u.ID, 10), Contact: strconv.FormatInt(m.Chat.ID, 10),
			Name: strings.TrimSpace(m.From.First + " " + m.From.Last), Text: text})
	}
	return in, next, err
}

func (t Telegram) Send(ctx context.Context, token, chat, text string) error {
	var sent struct{}
	return t.call(ctx, token, "sendMessage", map[string]any{"chat_id": chat, "text": text,
		"link_preview_options": map[string]bool{"is_disabled": true}}, &sent)
}
