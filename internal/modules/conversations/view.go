package conversations

import (
	"context"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

type ConversationView struct {
	ID        int64  `json:"id"`
	SKUID     *int64 `json:"sku_id"` // null: produknya belum jelas
	Channel   string `json:"channel"`
	Buyer     string `json:"buyer"`
	Contact   string `json:"contact"` // alamat di kanal sungguhan; kosong untuk simulasi
	Plan      string `json:"plan"`    // JSON [{stage,title,status}]
	CreatedAt int64  `json:"created_at"`
	// OwnerHandles: owner membalas sendiri, agen diam.
	OwnerHandles bool `json:"owner_handles"`
	// Question: pertanyaan buyer yang menunggu jawaban owner; kosong bila tidak ada.
	Question string `json:"question"`
}

type MessageView struct {
	ID             int64  `json:"id"`
	ConversationID int64  `json:"conversation_id"`
	Sender         string `json:"sender"`
	Text           string `json:"text"`
	OrderID        *int64 `json:"order_id"`
	CreatedAt      int64  `json:"created_at"`
	// Delivery hanya terisi untuk kanal sungguhan: pending, sent, atau failed.
	Delivery      string `json:"delivery"`
	DeliveryError string `json:"delivery_error"`
}

type TaskView struct {
	ID         int64  `json:"id"`
	Role       string `json:"role"`
	ApprovalID *int64 `json:"approval_id"`
	RunID      *int64 `json:"run_id"`
	Status     string `json:"status"`
	Model      string `json:"model"`
	Result     string `json:"result"` // JSON
	Error      string `json:"error"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
}

// RunView tidak memuat transkrip: isinya percakapan internal dengan model.
type RunView struct {
	ID             int64  `json:"id"`
	ConversationID int64  `json:"conversation_id"`
	Model          string `json:"model"`
	Status         string `json:"status"`
	Steps          int    `json:"steps"`
	ApprovalID     *int64 `json:"approval_id"`
	Error          string `json:"error"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

type TraceView struct {
	ID         int64  `json:"id"`
	RunID      *int64 `json:"run_id"`
	Actor      string `json:"actor"`
	Tool       string `json:"tool"`
	Args       string `json:"args"`   // JSON
	Result     string `json:"result"` // JSON
	Error      string `json:"error"`
	DurationUS int64  `json:"duration_us"`
	CreatedAt  int64  `json:"created_at"`
}

// Activity adalah data modul ini untuk dashboard, terbaru lebih dulu.
type Activity struct {
	Conversations []ConversationView `json:"conversations"`
	Messages      []MessageView      `json:"messages"`
	Tasks         []TaskView         `json:"tasks"`
	Runs          []RunView          `json:"runs"`
	Traces        []TraceView        `json:"traces"`
}

func LoadActivity(ctx context.Context, q database.Querier, store domain.StoreID) (v Activity, err error) {
	if v.Conversations, err = database.List(ctx, q, func(c *ConversationView) []any {
		return []any{&c.ID, &c.SKUID, &c.Channel, &c.Buyer, &c.Contact, &c.Plan, &c.CreatedAt, &c.OwnerHandles, &c.Question}
	}, `SELECT id, sku_id, channel, buyer, contact, plan, created_at, owner_handles, question FROM conversations WHERE store_id = ? ORDER BY id DESC LIMIT 200`, store); err != nil {
		return v, err
	}
	if v.Messages, err = database.List(ctx, q, func(m *MessageView) []any {
		return []any{&m.ID, &m.ConversationID, &m.Sender, &m.Text, &m.OrderID, &m.CreatedAt, &m.Delivery, &m.DeliveryError}
	}, `SELECT m.id, m.conversation_id, m.sender, m.text, m.order_id, m.created_at, CASE WHEN c.contact = '' OR m.sender = 'buyer' THEN ''
		WHEN m.delivered_at > 0 THEN 'sent' WHEN m.delivery_attempts >= 6 THEN 'failed' ELSE 'pending' END, m.delivery_error
		FROM messages m JOIN conversations c ON c.id = m.conversation_id WHERE m.store_id = ? ORDER BY m.id DESC LIMIT 500`, store); err != nil {
		return v, err
	}
	if v.Tasks, err = database.List(ctx, q, func(t *TaskView) []any {
		return []any{&t.ID, &t.Role, &t.ApprovalID, &t.RunID, &t.Status, &t.Model, &t.Result, &t.Error, &t.CreatedAt, &t.UpdatedAt}
	}, `SELECT id, role, approval_id, run_id, status, model, result, error, created_at, updated_at FROM agent_tasks WHERE store_id = ? ORDER BY id DESC LIMIT 200`, store); err != nil {
		return v, err
	}
	if v.Runs, err = database.List(ctx, q, func(r *RunView) []any {
		return []any{&r.ID, &r.ConversationID, &r.Model, &r.Status, &r.Steps, &r.ApprovalID, &r.Error, &r.CreatedAt, &r.UpdatedAt}
	}, `SELECT id, conversation_id, model, status, steps, approval_id, error, created_at, updated_at FROM agent_runs WHERE store_id = ? ORDER BY id DESC LIMIT 200`, store); err != nil {
		return v, err
	}
	v.Traces, err = database.List(ctx, q, func(t *TraceView) []any {
		return []any{&t.ID, &t.RunID, &t.Actor, &t.Tool, &t.Args, &t.Result, &t.Error, &t.DurationUS, &t.CreatedAt}
	}, `SELECT id, run_id, actor, tool, args, result, error, duration_us, created_at FROM audit_traces WHERE store_id = ? ORDER BY id DESC LIMIT 400`, store)
	return v, err
}
