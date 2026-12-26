package channels

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
	"ai-deal-closer/internal/platform/secret"
)

// Accounts menyimpan sambungan ke kanal sungguhan, kotak masuknya, dan mengirim
// balasan. Berlaku untuk semua toko, tetapi setiap baris milik satu toko.
type Accounts struct {
	DB       *sql.DB
	Box      *secret.Box // nil: SECRET_KEY belum diisi, jadi kanal tidak bisa disambungkan
	Now      func() time.Time
	Telegram Telegram
	WhatsApp WhatsApp
}

type credentials struct {
	Token     string `json:"token"`
	AppSecret string `json:"app_secret,omitempty"`
}

// Account adalah kanal yang tersambung.
type Account struct {
	Store       domain.StoreID
	Channel     string
	ExternalID  string
	Name        string
	Cursor      int64
	ConnectedAt int64
	sealed      []byte
	credentials
}

// AccountView adalah kanal tersambung di dashboard, tanpa rahasianya.
type AccountView struct {
	Channel     string `json:"channel"`
	Name        string `json:"name"`
	Error       string `json:"error"`
	ConnectedAt int64  `json:"connected_at"`
	LastInAt    int64  `json:"last_in_at"` // 0: belum ada pesan masuk
	WebhookPath string `json:"webhook_path"`
	VerifyToken string `json:"verify_token"`
}

var errNoKey = fmt.Errorf("%w: SECRET_KEY belum diisi di server, jadi token kanal tidak bisa disimpan", domain.ErrInvalidState)

func scope(store domain.StoreID, channel string) string { return fmt.Sprintf("%d|%s", store, channel) }

// ConnectTelegram memeriksa token ke Telegram, lalu menyimpannya.
func (a Accounts) ConnectTelegram(ctx context.Context, store domain.StoreID, token string) (string, error) {
	if a.Box == nil {
		return "", errNoKey
	}
	token = strings.TrimSpace(token)
	if id, _, ok := strings.Cut(token, ":"); !ok || id == "" || strings.ContainsAny(token, "/ ?#") {
		return "", fmt.Errorf("%w: token bot berbentuk 123456:ABC..., salin utuh dari BotFather", domain.ErrInvalidInput)
	}
	bot, err := a.Telegram.Me(ctx, token)
	if err == nil {
		err = a.Telegram.UsePolling(ctx, token)
	}
	if err != nil {
		return "", rejected(err)
	}
	name := "@" + bot.Username
	return name, a.save(ctx, Account{Store: store, Channel: "telegram", ExternalID: fmt.Sprint(bot.ID), Name: name, credentials: credentials{Token: token}})
}

// ConnectWhatsApp memeriksa token dan nomornya ke Meta, lalu menyimpannya.
func (a Accounts) ConnectWhatsApp(ctx context.Context, store domain.StoreID, phoneID, token, appSecret string) (string, error) {
	if a.Box == nil {
		return "", errNoKey
	}
	phoneID, token, appSecret = strings.TrimSpace(phoneID), strings.TrimSpace(token), strings.TrimSpace(appSecret)
	if phoneID == "" || strings.Trim(phoneID, "0123456789") != "" {
		return "", fmt.Errorf("%w: phone number ID hanya berisi angka, dan bukan nomor teleponnya", domain.ErrInvalidInput)
	}
	if token == "" || appSecret == "" {
		return "", fmt.Errorf("%w: access token dan app secret wajib diisi", domain.ErrInvalidInput)
	}
	name, err := a.WhatsApp.Number(ctx, token, phoneID)
	if err != nil {
		return "", rejected(err)
	}
	return name, a.save(ctx, Account{Store: store, Channel: "whatsapp", ExternalID: phoneID, Name: name, credentials: credentials{token, appSecret}})
}

// rejected menampilkan alasan dari kanal ke owner.
func rejected(err error) error { return fmt.Errorf("%w: %v", domain.ErrInvalidInput, err) }

func (a Accounts) save(ctx context.Context, c Account) error {
	plain, err := json.Marshal(c.credentials)
	if err != nil {
		return err
	}
	return database.Tx(ctx, a.DB, func(tx *sql.Tx) error {
		var owner domain.StoreID
		err := database.One(ctx, tx, []any{&owner}, `SELECT store_id FROM channel_accounts WHERE channel = ? AND external_id = ?`, c.Channel, c.ExternalID)
		if err == nil && owner != c.Store {
			return fmt.Errorf("%w: %s sudah tersambung ke toko lain", domain.ErrInvalidState, c.Name)
		}
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		// Menyambungkan ulang nomor yang sama (mis. token baru) tidak mengubah
		// alamat webhook yang sudah dipasang owner di Meta.
		_, err = tx.ExecContext(ctx, `INSERT INTO channel_accounts (store_id, channel, external_id, name, secret, webhook_key, verify_token, connected_at)
			VALUES (?,?,?,?,?,?,?,?) ON CONFLICT (store_id, channel) DO UPDATE SET name = excluded.name, secret = excluded.secret, error = '',
			cursor = iif(external_id = excluded.external_id, cursor, 0), external_id = excluded.external_id, connected_at = excluded.connected_at`,
			c.Store, c.Channel, c.ExternalID, c.Name, a.Box.Seal(plain, scope(c.Store, c.Channel)), rand.Text(), rand.Text()[:16], a.Now().UnixMilli())
		return err
	})
}

func (a Accounts) Disconnect(ctx context.Context, store domain.StoreID, channel string) error {
	res, err := a.DB.ExecContext(ctx, `DELETE FROM channel_accounts WHERE store_id = ? AND channel = ?`, store, channel)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, domain.ErrNotFound)
	}
	return nil
}

func AccountViews(ctx context.Context, q database.Querier, store domain.StoreID) ([]AccountView, error) {
	vs, err := database.List(ctx, q, func(v *AccountView) []any {
		return []any{&v.Channel, &v.Name, &v.Error, &v.ConnectedAt, &v.LastInAt, &v.WebhookPath, &v.VerifyToken}
	}, `SELECT channel, name, error, connected_at, last_in_at, webhook_key, verify_token FROM channel_accounts WHERE store_id = ? ORDER BY channel`, store)
	for i := range vs {
		if v := &vs[i]; v.Channel == "whatsapp" {
			v.WebhookPath = webhookPath + v.WebhookPath
		} else {
			v.WebhookPath, v.VerifyToken = "", "" // Telegram diambil, bukan dikirim
		}
	}
	return vs, err
}

const accountSQL = `SELECT store_id, channel, external_id, name, cursor, connected_at, secret FROM channel_accounts WHERE `

func (a Accounts) list(ctx context.Context, where string, args ...any) ([]Account, error) {
	return database.List(ctx, a.DB, func(c *Account) []any {
		return []any{&c.Store, &c.Channel, &c.ExternalID, &c.Name, &c.Cursor, &c.ConnectedAt, &c.sealed}
	}, accountSQL+where, args...)
}

// Bots adalah semua bot Telegram yang tersambung, dari semua toko.
func (a Accounts) Bots(ctx context.Context) ([]Account, error) {
	return a.list(ctx, `channel = 'telegram'`)
}

func (a Accounts) open(c *Account) error {
	if a.Box == nil {
		return errNoKey
	}
	plain, err := a.Box.Open(c.sealed, scope(c.Store, c.Channel))
	if err != nil {
		return &SendError{Reason: "SECRET_KEY server berubah. Sambungkan ulang kanal ini.", Permanent: true}
	}
	return json.Unmarshal(plain, &c.credentials)
}

// SetError mencatat masalah terakhir kanal; "" berarti sudah normal.
func (a Accounts) SetError(ctx context.Context, store domain.StoreID, channel, reason string) error {
	_, err := a.DB.ExecContext(ctx, `UPDATE channel_accounts SET error = ? WHERE store_id = ? AND channel = ? AND error <> ?`, reason, store, channel, reason)
	return err
}

// Poll menunggu pesan Telegram sekali dan menyimpannya ke kotak masuk.
func (a Accounts) Poll(ctx context.Context, c *Account) error {
	if c.Token == "" {
		if err := a.open(c); err != nil {
			return err
		}
	}
	in, next, err := a.Telegram.Updates(ctx, c.Token, c.Cursor)
	if err != nil {
		return err
	}
	if next == c.Cursor {
		return nil
	}
	for i := range in {
		in[i].ID = c.ExternalID + ":" + in[i].ID // nomor update hanya unik per bot
	}
	if err := a.receive(ctx, *c, in, next); err != nil {
		return err
	}
	c.Cursor = next
	return nil
}

// receive menyimpan pesan dan posisi bacanya sekaligus.
func (a Accounts) receive(ctx context.Context, c Account, in []Inbound, cursor int64) error {
	now := a.Now().UnixMilli()
	return database.Tx(ctx, a.DB, func(tx *sql.Tx) error {
		for _, m := range in {
			if _, err := tx.ExecContext(ctx, `INSERT INTO channel_inbox (store_id, channel, external_id, contact, name, text, created_at)
				VALUES (?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, c.Store, c.Channel, m.ID, m.Contact, clip(m.Name, 60), clip(m.Text, 900), now); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE channel_accounts SET cursor = max(cursor, ?), last_in_at = iif(?, ?, last_in_at)
			WHERE store_id = ? AND channel = ?`, cursor, len(in) > 0, now, c.Store, c.Channel)
		return err
	})
}

// clip memotong teks di batas huruf, dihitung dalam byte.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// StoresWithInbox adalah toko dengan pesan masuk yang belum dijawab.
func StoresWithInbox(ctx context.Context, q database.Querier) ([]domain.StoreID, error) {
	return database.List(ctx, q, database.Scalar[domain.StoreID], `SELECT DISTINCT store_id FROM channel_inbox WHERE done_at = 0`)
}

// Sender adalah satu buyer di satu kanal.
type Sender struct{ Channel, Contact string }

// Waiting adalah buyer yang pesannya belum dijawab, paling lama lebih dulu.
func (a Accounts) Waiting(ctx context.Context, store domain.StoreID) ([]Sender, error) {
	return database.List(ctx, a.DB, func(s *Sender) []any { return []any{&s.Channel, &s.Contact} },
		`SELECT channel, contact FROM channel_inbox WHERE store_id = ? AND done_at = 0 GROUP BY channel, contact ORDER BY min(id)`, store)
}

// Take mengambil semua pesan satu buyer yang belum dijawab. Pesan beruntun
// digabung supaya dijawab sekali. Ditandai selesai saat diambil: bila server
// mati tepat setelah ini pesannya hilang, tetapi tidak pernah dijawab dua kali.
func (a Accounts) Take(ctx context.Context, store domain.StoreID, s Sender) (name, text string, err error) {
	type row struct {
		id         int64
		name, text string
	}
	rows, err := database.List(ctx, a.DB, func(r *row) []any { return []any{&r.id, &r.name, &r.text} },
		`UPDATE channel_inbox SET done_at = ? WHERE store_id = ? AND channel = ? AND contact = ? AND done_at = 0 RETURNING id, name, text`,
		a.Now().UnixMilli(), store, s.Channel, s.Contact)
	var texts []string
	slices.SortFunc(rows, func(a, b row) int { return cmp.Compare(a.id, b.id) })
	for _, r := range rows {
		name = r.name
		if r.text != "" {
			texts = append(texts, r.text)
		}
	}
	return name, clip(strings.Join(texts, "\n"), 1000), err
}

// Send mengirim teks ke buyer lewat akun toko ini.
func (a Accounts) Send(ctx context.Context, store domain.StoreID, s Sender, text string) error {
	cs, err := a.list(ctx, `store_id = ? AND channel = ?`, store, s.Channel)
	if err != nil {
		return err
	}
	if len(cs) == 0 {
		return &SendError{Reason: "Kanal ini sudah diputus.", Permanent: true}
	}
	c := cs[0]
	if err := a.open(&c); err != nil {
		return err
	}
	if s.Channel == "whatsapp" {
		return a.WhatsApp.Send(ctx, c.Token, c.ExternalID, s.Contact, text)
	}
	return a.Telegram.Send(ctx, c.Token, s.Contact, text)
}

// Clear mengosongkan data satu toko.
func Clear(ctx context.Context, q database.Querier, store domain.StoreID) error {
	return database.DeleteStore(ctx, q, store, "channel_inbox", "channel_accounts")
}
