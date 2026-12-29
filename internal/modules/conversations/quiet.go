package conversations

import (
	"context"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

// StartedSince mengembalikan ID chat yang dimulai sejak from.
func StartedSince(ctx context.Context, q database.Querier, store domain.StoreID, from time.Time) ([]int64, error) {
	return database.List(ctx, q, database.Scalar[int64], `SELECT id FROM conversations WHERE store_id = ? AND created_at >= ?`, store, from.UnixMilli())
}

// QuietChat adalah chat yang pesan terakhirnya dari toko dan belum dibalas buyer.
type QuietChat struct {
	ID, SKUID       int64
	Channel, Buyer  string
	Live            bool   // kanal sungguhan, bukan simulasi
	Said            string // pesan terakhir buyer
	LastAt, BuyerAt time.Time
}

// QuietChats mengembalikan chat yang dipegang agen dan sedang menunggu buyer,
// dengan pesan buyer terakhir setelah since. Chat yang menunggu owner atau
// agennya gagal menjawab tidak termasuk.
func QuietChats(ctx context.Context, q database.Querier, store domain.StoreID, since time.Time) ([]QuietChat, error) {
	type row struct {
		QuietChat
		last, buyer int64
	}
	rows, err := database.List(ctx, q, func(r *row) []any {
		return []any{&r.ID, &r.SKUID, &r.Channel, &r.Buyer, &r.Live, &r.Said, &r.last, &r.buyer}
	}, `SELECT c.id, coalesce(c.sku_id, 0), c.channel, c.buyer, c.contact <> '', b.text, l.created_at, b.created_at FROM conversations c
		JOIN messages l ON l.id = (SELECT max(m.id) FROM messages m WHERE m.conversation_id = c.id)
		JOIN messages b ON b.id = (SELECT max(m.id) FROM messages m WHERE m.conversation_id = c.id AND m.sender = 'buyer')
		WHERE c.store_id = ? AND NOT c.owner_handles AND c.question = '' AND l.sender <> 'buyer' AND b.created_at > ?
		AND coalesce((SELECT r.status FROM agent_runs r WHERE r.conversation_id = c.id ORDER BY r.id DESC LIMIT 1), '') NOT IN ('running', 'waiting_approval', 'failed')
		ORDER BY l.created_at`, store, since.UnixMilli())
	out := make([]QuietChat, len(rows))
	for i, r := range rows {
		r.LastAt, r.BuyerAt = time.UnixMilli(r.last), time.UnixMilli(r.buyer)
		out[i] = r.QuietChat
	}
	return out, err
}
