// Package followups mengusulkan pesan untuk buyer yang berhenti di tengah
// jalan. Usulannya dihitung dari keadaan chat dan pesanan, teksnya disusun dari
// harga dan stok di server, dan tidak ada yang terkirim tanpa keputusan owner.
package followups

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/conversations"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/platform/database"
)

type Kind string

const (
	Quiet  Kind = "quiet"  // buyer diam setelah dijawab
	Unpaid Kind = "unpaid" // invoice hampir lewat batas bayarnya
)

const (
	// silence adalah lamanya buyer diam sebelum follow-up diusulkan.
	silence = 3 * time.Hour
	// stale: setelah selama ini, balasan buyer memulai chat baru (lihat
	// conversations.FindContact), jadi follow-up tidak ada gunanya lagi.
	stale = 7 * 24 * time.Hour
	// window: WhatsApp menolak pesan biasa setelah 24 jam sejak pesan terakhir
	// buyer. Sepuluh menitnya untuk memberi waktu owner menekan Kirim.
	window = 24*time.Hour - 10*time.Minute
)

type View struct {
	ConversationID int64  `json:"conversation_id"`
	DemandID       *int64 `json:"demand_id"` // null: buyer belum menawar
	Kind           Kind   `json:"kind"`
	Text           string `json:"text"`
	Since          int64  `json:"since"`  // pesan terakhir di chat
	DueAt          *int64 `json:"due_at"` // batas bayar, hanya untuk unpaid
}

type Store struct {
	DB        *sql.DB
	ID        domain.StoreID
	Now       func() time.Time
	PublicURL string
}

// refusedRe: buyer sudah menolak atau membatalkan, jadi jangan ditagih lagi.
var refusedRe = regexp.MustCompile(`(?i)\b(tidak|tdk|nggak|enggak|ngga|gak|gk|ga|ndak) (jadi|jd|dulu|usah|minat|berminat|tertarik)\b|\bga?k?jadi\b|batal|\bcancel\w*|\bskip\b|\b(lain kali|kapan-kapan)\b`)

// List mengembalikan usulan yang belum diputuskan, yang paling lama menunggu lebih dulu.
func (s Store) List(ctx context.Context, q database.Querier) ([]View, error) {
	now := s.Now()
	chats, err := conversations.QuietChats(ctx, q, s.ID, now.Add(-stale))
	out := []View{}
	if err != nil || len(chats) == 0 {
		return out, err
	}
	var ids []int64
	for _, c := range chats {
		ids = append(ids, c.ID)
	}
	standing, err := deals.Standings(ctx, q, s.ID, ids)
	if err != nil {
		return nil, err
	}
	free, err := deals.LevelsIn(ctx, q, s.ID)
	if err != nil {
		return nil, err
	}
	for _, c := range chats {
		if refusedRe.MatchString(c.Said) || c.Live && c.Channel == "whatsapp" && now.Sub(c.BuyerAt) > window {
			continue
		}
		d, bid := standing[c.ID]
		if bid && !open(d) {
			if d.SKUID == c.SKUID || d.Has(c.SKUID) {
				continue // sudah selesai, atau menunggu stok atau owner
			}
			bid = false // buyer pindah ke produk lain dan belum menawarnya
		}
		v := View{ConversationID: c.ID, Kind: Quiet, Since: c.LastAt.UnixMilli()}
		if bid {
			v.DemandID = &d.ID
		}
		if bid && d.Status == "reserved" {
			v.Kind = Unpaid
		}
		if done, err := s.decided(ctx, q, v); err != nil {
			return nil, err
		} else if done {
			continue
		}
		var ok bool
		if v.Kind == Unpaid {
			ok, err = s.unpaid(ctx, q, &v, c, d, now)
		} else {
			ok, err = s.quiet(ctx, q, &v, c, d, bid, free, now)
		}
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, v)
		}
	}
	return out, nil
}

// open: tinggal menunggu buyer. needs_approval tanpa permintaan izin berarti
// tawaran buyer di luar batas dan sudah ditawar balik.
func open(d deals.Standing) bool {
	return !d.Asked && (d.Status == "new" || d.Status == "needs_approval" || d.Status == "reserved")
}

// decided: satu deal paling banyak mendapat satu follow-up. Usulan yang dilewati
// tidak muncul lagi, tetapi pengingat bayarnya nanti tetap boleh.
func (s Store) decided(ctx context.Context, q database.Querier, v View) (done bool, err error) {
	err = q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM follow_ups WHERE store_id = ? AND conversation_id = ? AND demand_id IS ? AND (status = 'sent' OR kind = ?))`,
		s.ID, v.ConversationID, v.DemandID, v.Kind).Scan(&done)
	return done, err
}

// quiet menanyakan kelanjutannya selama barangnya masih bisa dibeli.
func (s Store) quiet(ctx context.Context, q database.Querier, v *View, c conversations.QuietChat, d deals.Standing, bid bool, free map[int64]int, now time.Time) (bool, error) {
	if c.SKUID == 0 && !bid || now.Sub(c.LastAt) < silence {
		return false, nil
	}
	lines := []domain.Item{{SKUID: c.SKUID, Qty: 1}}
	if bid {
		lines = d.Lines()
	}
	for _, l := range lines {
		if free[l.SKUID] < l.Qty {
			return false, nil
		}
	}
	what, err := s.contents(ctx, q, lines)
	if err != nil {
		return false, err
	}
	if !bid || d.Offer == nil {
		v.Text = fmt.Sprintf("Halo%s, masih berminat dengan %s? Kalau mau dilanjutkan, balas di sini ya.", greet(c.Buyer), what)
		return true, nil
	}
	price := "di harga " + d.Offer.Price.String()
	if d.Qty > 1 || len(d.Items) > 0 {
		price = "dengan total " + (d.Offer.Price * domain.Rupiah(d.Qty)).String()
	}
	v.Text = fmt.Sprintf("Halo%s, %s masih tersedia %s. Mau dilanjutkan?", greet(c.Buyer), what, price)
	return true, nil
}

// unpaid mengingatkan saat sisa waktunya tinggal seperempat.
func (s Store) unpaid(ctx context.Context, q database.Querier, v *View, c conversations.QuietChat, d deals.Standing, now time.Time) (bool, error) {
	b := d.Bill
	if b == nil || d.Payment != domain.PaymentTransfer || !now.Before(b.DueAt) || b.DueAt.Sub(now) > b.DueAt.Sub(b.HeldAt)/4 {
		return false, nil
	}
	what, err := s.contents(ctx, q, d.Lines())
	if err != nil {
		return false, err
	}
	bill := fmt.Sprintf("pembayaran %s untuk %s", b.Amount, what)
	if b.Amount < b.Total {
		bill = fmt.Sprintf("booking fee %s untuk %s", b.Amount, what)
	}
	due := b.DueAt.UnixMilli()
	v.DueAt = &due
	v.Text = fmt.Sprintf("Halo%s, %s belum kami terima. Batasnya %s WIB, setelah itu pesanannya dilepas otomatis. Bayarnya lewat tautan ini ya: %s/i/%s",
		greet(c.Buyer), bill, b.DueAt.In(domain.WIB).Format("2/1/2006 15.04"), s.PublicURL, b.Token)
	return true, nil
}

func (s Store) contents(ctx context.Context, q database.Querier, lines []domain.Item) (string, error) {
	var out []string
	for _, l := range lines {
		p, err := catalog.Load(ctx, q, s.ID, l.SKUID)
		if err != nil {
			return "", err
		}
		if l.Qty > 1 || len(lines) > 1 {
			p.Name = fmt.Sprintf("%d x %s", l.Qty, p.Name)
		}
		out = append(out, p.Name)
	}
	if n := len(out) - 1; n > 0 {
		return strings.Join(out[:n], ", ") + " dan " + out[n], nil
	}
	return out[0], nil
}

var nameRe = regexp.MustCompile(`^\pL[\pL'.-]{0,19}$`)

// greet menyapa dengan nama depan. Nama dari kanal bisa berisi apa saja, jadi
// yang bukan nama orang cukup disapa "Kak".
func greet(buyer string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(buyer), " ")
	switch strings.ToLower(first) {
	case "buyer", "pembeli", "pelanggan", "kak", "kakak":
		return " Kak"
	}
	if !nameRe.MatchString(first) {
		return " Kak"
	}
	return " Kak " + first
}

// Decide mengirim atau melewati (text kosong) usulan untuk satu chat. Keadaannya
// diperiksa lagi di dalam transaksi, supaya buyer yang baru saja membalas atau
// membayar tidak ikut ditagih.
func (s Store) Decide(ctx context.Context, convID int64, text string) error {
	return database.Tx(ctx, s.DB, func(tx *sql.Tx) error {
		all, err := s.List(ctx, tx)
		if err != nil {
			return err
		}
		for _, v := range all {
			if v.ConversationID != convID {
				continue
			}
			status, now := "skipped", s.Now()
			if text != "" {
				status = "sent"
				sender := "agent"
				if text != v.Text {
					sender = "owner" // kalimatnya dari owner, jadi agen memperlakukannya sebagai ucapan owner
				}
				if err := conversations.Append(ctx, tx, s.ID, convID, sender, text, now); err != nil {
					return err
				}
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO follow_ups (store_id, conversation_id, demand_id, kind, status, created_at) VALUES (?,?,?,?,?,?)`,
				s.ID, convID, v.DemandID, v.Kind, status, now.UnixMilli())
			return err
		}
		return fmt.Errorf("%w: follow-up ini tidak diperlukan lagi, karena keadaan chatnya sudah berubah", domain.ErrInvalidState)
	})
}

// Clear mengosongkan data satu toko.
func Clear(ctx context.Context, q database.Querier, store domain.StoreID) error {
	return database.DeleteStore(ctx, q, store, "follow_ups")
}
