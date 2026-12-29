package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
)

// Tindakan owner yang melibatkan lebih dari satu modul.

func (t *tenant) saveDefaults(r *http.Request, d catalog.Defaults) (any, error) {
	if err := t.catalog.SaveDefaults(r.Context(), d); err != nil {
		return nil, err
	}
	return t.state(r.Context())
}

// handover memindahkan chat ke owner atau kembali ke agen. Approval yang masih
// menunggu ditutup selama owner bicara langsung dengan buyer, lalu dibuka lagi
// bila chatnya dikembalikan tanpa kesepakatan baru.
func (t *tenant) handover(r *http.Request, convID int64, owner bool) (any, error) {
	action := "chat_released"
	if owner {
		action = "chat_taken_over"
	}
	state, err := t.act(r, "owner", action, map[string]any{"conversation_id": convID}, func(ctx context.Context) (any, error) {
		if err := t.chats.SetOwnerHandles(ctx, convID, owner); err != nil {
			return nil, err
		}
		if owner {
			return nil, t.ledger.PauseApprovals(ctx, convID)
		}
		return nil, t.ledger.ReopenApprovals(ctx, convID)
	})
	if err != nil || owner {
		return state, err
	}
	ctx := context.WithoutCancel(r.Context())
	if err := t.engine.AnswerPending(ctx, convID); err != nil {
		// Chatnya sudah kembali ke agen; pesan buyer berikutnya tetap dijawab.
		log.Printf("menjawab pesan tertinggal di chat %d: %v", convID, err)
	}
	return t.state(ctx)
}

func (t *tenant) reply(r *http.Request, convID int64, text string) (any, error) {
	return t.act(r, "owner", "owner_replied", map[string]any{"conversation_id": convID, "text": text}, func(ctx context.Context) (any, error) {
		if _, err := t.ownedChat(ctx, convID, 0); err != nil {
			return nil, err
		}
		return nil, t.chats.AddMessage(ctx, convID, "owner", text)
	})
}

// followUp mengirim usulan follow-up ke buyer, atau melewatinya bila teksnya
// kosong. Balasan buyer sesudahnya dijawab agen seperti biasa.
func (t *tenant) followUp(r *http.Request, convID int64, text string) (any, error) {
	action, args := "follow_up_skipped", map[string]any{"conversation_id": convID}
	if text != "" {
		action, args["text"] = "follow_up_sent", text
	}
	return t.act(r, "owner", action, args, func(ctx context.Context) (any, error) {
		return nil, t.followUps().Decide(ctx, convID, text)
	})
}

// ownedChat mengembalikan pihak-pihak di chat yang sedang dipegang owner. skuID
// tidak nol mengganti produk yang dibicarakan.
func (t *tenant) ownedChat(ctx context.Context, convID, skuID int64) (domain.Demand, error) {
	c, err := t.chats.Load(ctx, convID)
	if err != nil {
		return domain.Demand{}, err
	}
	if !c.OwnerHandles {
		return domain.Demand{}, fmt.Errorf("%w: ambil alih chat ini dulu", domain.ErrInvalidState)
	}
	if skuID != 0 && skuID != c.SKUID {
		if c.SKUID, err = t.catalog.Pick(ctx, skuID); err != nil {
			return domain.Demand{}, err
		}
		if err := errors.Join(t.chats.SetProduct(ctx, convID, skuID), t.ledger.LeaveProducts(ctx, convID, skuID)); err != nil {
			return domain.Demand{}, err
		}
	}
	return domain.Demand{SKUID: c.SKUID, Channel: c.Channel, Buyer: c.Buyer, ConversationID: c.ID}, nil
}
