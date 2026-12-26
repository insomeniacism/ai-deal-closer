package conversations

import (
	"context"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

// Balasan untuk buyer di kanal sungguhan dikirim dari tabel messages: baris
// yang bukan dari buyer dan belum bertanda delivered_at masih harus dikirim.

// maxDeliveries adalah jumlah percobaan sebelum pesan dinyatakan gagal.
const maxDeliveries = 6

// Outgoing adalah pesan yang menunggu dikirim.
type Outgoing struct {
	ID, ConversationID     int64
	Channel, Contact, Text string
	Attempts               int
}

const waitingSQL = `m.delivered_at = 0 AND m.delivery_attempts < 6 AND m.sender <> 'buyer' AND c.contact <> ''`

// StoresWithOutgoing adalah toko dengan pesan yang waktunya dikirim.
func StoresWithOutgoing(ctx context.Context, q database.Querier, now time.Time) ([]domain.StoreID, error) {
	return database.List(ctx, q, database.Scalar[domain.StoreID], `SELECT DISTINCT m.store_id FROM conversations c
		JOIN messages m ON m.conversation_id = c.id WHERE `+waitingSQL+` AND m.retry_at <= ?`, now.UnixMilli())
}

// Outgoing mengembalikan pesan yang belum terkirim menurut urutannya. Chat yang
// pesan terlamanya masih menunggu jeda dilewati, supaya urutannya tidak berubah.
func (s *Store) Outgoing(ctx context.Context) ([]Outgoing, error) {
	type row struct {
		Outgoing
		retry int64
	}
	rows, err := database.List(ctx, s.db, func(r *row) []any {
		return []any{&r.ID, &r.ConversationID, &r.Channel, &r.Contact, &r.Text, &r.Attempts, &r.retry}
	}, `SELECT m.id, c.id, c.channel, c.contact, m.text, m.delivery_attempts, m.retry_at FROM conversations c
		JOIN messages m ON m.conversation_id = c.id WHERE c.store_id = ? AND `+waitingSQL+` ORDER BY m.id LIMIT 200`, s.id)
	var out []Outgoing
	held := map[int64]bool{}
	for _, r := range rows {
		if held[r.ConversationID] = held[r.ConversationID] || r.retry > s.now(); !held[r.ConversationID] {
			out = append(out, r.Outgoing)
		}
	}
	return out, err
}

func (s *Store) SetDelivered(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE messages SET delivered_at = ?, delivery_error = '' WHERE id = ? AND store_id = ?`, s.now(), id, s.id)
	return err
}

// SetUndelivered mencatat kegagalan. Bila permanen, pesannya tidak dicoba lagi.
func (s *Store) SetUndelivered(ctx context.Context, m Outgoing, reason string, permanent bool, wait time.Duration) error {
	attempts := m.Attempts + 1
	if permanent {
		attempts = maxDeliveries
	}
	wait = max(wait, time.Second<<(2*min(attempts, 5))) // 4 detik, 16 detik, sampai sekitar 17 menit
	_, err := s.db.ExecContext(ctx, `UPDATE messages SET delivery_attempts = ?, delivery_error = ?, retry_at = ? WHERE id = ? AND store_id = ?`,
		attempts, reason, s.now()+wait.Milliseconds(), m.ID, s.id)
	return err
}

// OpenContact membuka chat untuk buyer di kanal sungguhan.
func (s *Store) OpenContact(ctx context.Context, skuID int64, channel, contact, buyer string) (int64, error) {
	id, err := s.Open(ctx, skuID, channel, buyer)
	if err != nil {
		return 0, err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE conversations SET contact = ? WHERE id = ? AND store_id = ?`, contact, id, s.id)
	return id, err
}

// quiet: buyer yang kembali setelah selama ini memulai chat baru.
const quiet = 7 * 24 * time.Hour

// FindContact menemukan chat yang masih berjalan dengan buyer ini, atau
// domain.ErrNotFound.
func (s *Store) FindContact(ctx context.Context, channel, contact string) (id int64, err error) {
	err = database.One(ctx, s.db, []any{&id}, `SELECT c.id FROM conversations c WHERE c.store_id = ? AND c.channel = ? AND c.contact = ?
		AND max(c.created_at, coalesce((SELECT max(m.created_at) FROM messages m WHERE m.conversation_id = c.id), 0)) > ? ORDER BY c.id DESC LIMIT 1`,
		s.id, channel, contact, s.now()-quiet.Milliseconds())
	return id, err
}
