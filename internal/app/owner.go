package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"

	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/platform/database"
)

// Tindakan owner yang melibatkan lebih dari satu modul.

// saveProduct membuat produk pertama toko atau memperbaruinya, lalu menyamakan
// stok kanal dan memberi stok baru ke daftar tunggu.
func (t *tenant) saveProduct(r *http.Request, code string, s catalog.SKU) (any, error) {
	ctx := context.WithoutCancel(r.Context())
	var err error
	if s.ID, err = t.catalog.Default(ctx); errors.Is(err, domain.ErrNotFound) {
		// Di production belum ada kanal, jadi produknya belum dipetakan ke mana pun.
		var ms []catalog.Mapping
		if t.app.env.Simulated() {
			ms = demo.Mappings(code)
		}
		err = t.engine.Exclusive(func() error {
			return database.Tx(ctx, t.app.db, func(tx *sql.Tx) error {
				s.ID, err = catalog.Add(ctx, tx, t.store, code, s, ms)
				return err
			})
		})
	}
	if err != nil {
		return nil, err
	}
	return t.act(r, "owner", "product_saved", s, func(ctx context.Context, _ int64) (any, error) {
		if err := database.Tx(ctx, t.app.db, func(tx *sql.Tx) error {
			held, err := deals.Held(ctx, tx, t.store, s.ID)
			if err != nil {
				return err
			}
			if s.Physical < held {
				return fmt.Errorf("%w: %d unit sudah dijanjikan ke buyer, stok tidak bisa kurang dari itu", domain.ErrInvalidState, held)
			}
			return catalog.Update(ctx, tx, t.store, code, s)
		}); err != nil {
			return nil, err
		}
		return t.ledger.Promote(ctx, s.ID)
	})
}

func (t *tenant) saveDefaults(r *http.Request, d catalog.Defaults) (any, error) {
	if err := t.catalog.SaveDefaults(r.Context(), d); err != nil {
		return nil, err
	}
	return t.state(r.Context())
}

// handover memindahkan chat ke owner atau kembali ke agen. Approval yang masih
// menunggu ditutup, karena owner memilih bicara langsung dengan buyer.
func (t *tenant) handover(r *http.Request, convID int64, owner bool) (any, error) {
	action := "chat_released"
	if owner {
		action = "chat_taken_over"
	}
	return t.act(r, "owner", action, map[string]any{"conversation_id": convID}, func(ctx context.Context, _ int64) (any, error) {
		if err := t.chats.SetOwnerHandles(ctx, convID, owner); err != nil || !owner {
			return nil, err
		}
		return nil, t.ledger.DropApprovals(ctx, convID, "Chat diambil alih owner")
	})
}

func (t *tenant) reply(r *http.Request, convID int64, text string) (any, error) {
	return t.act(r, "owner", "owner_replied", map[string]any{"conversation_id": convID, "text": text}, func(ctx context.Context, _ int64) (any, error) {
		if _, err := t.ownedChat(ctx, convID); err != nil {
			return nil, err
		}
		return nil, t.chats.AddMessage(ctx, convID, "owner", text)
	})
}

// ownedChat mengembalikan pihak-pihak di chat yang sedang dipegang owner.
func (t *tenant) ownedChat(ctx context.Context, convID int64) (domain.Demand, error) {
	c, err := t.chats.Load(ctx, convID)
	if err != nil {
		return domain.Demand{}, err
	}
	if !c.OwnerHandles {
		return domain.Demand{}, fmt.Errorf("%w: ambil alih chat ini dulu", domain.ErrInvalidState)
	}
	return domain.Demand{SKUID: c.SKUID, Channel: c.Channel, Buyer: c.Buyer, ConversationID: c.ID}, nil
}
