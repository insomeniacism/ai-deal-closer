// Package conversations memiliki percakapan, pesan, run agen, tugas sub-agent,
// dan jejak audit.
package conversations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

const historyLimit = 30

type Store struct{ db *sql.DB }

func New(db *sql.DB) *Store { return &Store{db} }

type Conversation struct {
	ID, SKUID      int64
	Channel, Buyer string
}

type Message struct{ Sender, Text string }

// Run adalah keadaan tersimpan satu giliran agen. Transcript berformat JSON
// milik paket agent dan tidak dibaca di sini.
type Run struct {
	ID, ConvID  int64
	Status      string
	Model       string // kosong berarti tidak berubah
	Steps       int
	Transcript  string
	ApprovalID  int64
	PendingCall string
	Error       string
}

func now() int64 { return time.Now().UnixMilli() }

func (s *Store) Open(ctx context.Context, skuID int64, channel, buyer string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO conversations (sku_id, channel, buyer, created_at) VALUES (?,?,?,?)`,
		skuID, channel, buyer, now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) Load(ctx context.Context, id int64) (Conversation, error) {
	c := Conversation{ID: id}
	err := database.One(ctx, s.db, []any{&c.SKUID, &c.Channel, &c.Buyer}, `SELECT sku_id, channel, buyer FROM conversations WHERE id = ?`, id)
	return c, err
}

// StartRun menyimpan pesan masuk, menggantikan run lama yang belum selesai, dan
// membuat run baru. transcript menyusun isi awal run dari riwayat chat.
func (s *Store) StartRun(ctx context.Context, convID int64, sender, text, model string, transcript func([]Message) (string, error)) (id int64, err error) {
	err = database.Tx(ctx, s.db, func(tx *sql.Tx) error {
		t := now()
		if _, err := tx.ExecContext(ctx, `UPDATE agent_runs SET status = 'superseded', updated_at = ?
			WHERE conversation_id = ? AND status IN ('running', 'waiting_approval')`, t, convID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO messages (conversation_id, sender, text, created_at) VALUES (?,?,?,?)`,
			convID, sender, text, t); err != nil {
			return err
		}
		history, err := database.List(ctx, tx, func(m *Message) []any { return []any{&m.Sender, &m.Text} },
			`SELECT sender, text FROM (SELECT id, sender, text FROM messages
			WHERE conversation_id = ? ORDER BY id DESC LIMIT ?) ORDER BY id`, convID, historyLimit)
		if err != nil {
			return err
		}
		b, err := transcript(history)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO agent_runs (conversation_id, model, transcript, created_at, updated_at)
			VALUES (?,?,?,?,?)`, convID, model, b, t, t)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) LoadRun(ctx context.Context, id int64) (Run, error) {
	r := Run{ID: id}
	err := database.One(ctx, s.db, []any{&r.ConvID, &r.Status, &r.Steps, &r.Transcript, &r.ApprovalID, &r.PendingCall},
		`SELECT conversation_id, status, steps, transcript, coalesce(approval_id, 0), pending_call FROM agent_runs WHERE id = ?`, id)
	return r, err
}

// UnfinishedRuns mengembalikan run yang berjalan atau menunggu approval, tanpa
// transkripnya.
func (s *Store) UnfinishedRuns(ctx context.Context) ([]Run, error) {
	return database.List(ctx, s.db, func(r *Run) []any { return []any{&r.ID, &r.ConvID, &r.Status, &r.ApprovalID} },
		`SELECT id, conversation_id, status, coalesce(approval_id, 0) FROM agent_runs
		WHERE status IN ('running', 'waiting_approval') ORDER BY id`)
}

// WaitingRun mengembalikan run yang menunggu approval ini, atau domain.ErrNotFound.
func (s *Store) WaitingRun(ctx context.Context, approvalID int64) (id int64, err error) {
	err = database.One(ctx, s.db, []any{&id}, `SELECT id FROM agent_runs WHERE status = 'waiting_approval' AND approval_id = ?`, approvalID)
	return id, err
}

func (s *Store) SaveRun(ctx context.Context, r Run) error { return saveRun(ctx, s.db, r) }

// FinishRun menyimpan status akhir (atau jeda) bersama pesan untuk buyer.
func (s *Store) FinishRun(ctx context.Context, r Run, text string) error {
	return database.Tx(ctx, s.db, func(tx *sql.Tx) error {
		if err := saveRun(ctx, tx, r); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO messages (conversation_id, sender, text, created_at) VALUES (?, 'agent', ?, ?)`,
			r.ConvID, text, now())
		return err
	})
}

func saveRun(ctx context.Context, q database.Querier, r Run) error {
	res, err := q.ExecContext(ctx, `UPDATE agent_runs SET status = ?, model = coalesce(nullif(?, ''), model), steps = ?, transcript = ?, approval_id = nullif(?, 0),
		pending_call = ?, error = ?, updated_at = ? WHERE id = ?`,
		r.Status, r.Model, r.Steps, r.Transcript, r.ApprovalID, r.PendingCall, r.Error, now(), r.ID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, fmt.Errorf("%w: run sudah dihapus", domain.ErrInvalidState))
	}
	return nil
}

// Said mengembalikan semua pesan satu pihak, terbaru lebih dulu.
func (s *Store) Said(ctx context.Context, convID int64, sender string) ([]string, error) {
	return database.List(ctx, s.db, database.Scalar[string],
		`SELECT text FROM messages WHERE conversation_id = ? AND sender = ? ORDER BY id DESC`, convID, sender)
}

// LastSaid mengembalikan pesan terbaru satu pihak, atau domain.ErrNotFound.
func (s *Store) LastSaid(ctx context.Context, convID int64, sender string) (text string, err error) {
	err = database.One(ctx, s.db, []any{&text}, `SELECT text FROM messages WHERE conversation_id = ? AND sender = ?
		ORDER BY id DESC LIMIT 1`, convID, sender)
	return text, err
}

// SendLink menulis pesan tautan bayar, paling banyak sekali per order.
func (s *Store) SendLink(ctx context.Context, convID, orderID int64, text string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO messages (conversation_id, sender, text, order_id, created_at)
		VALUES (?, 'system', ?, ?, ?) ON CONFLICT (order_id) DO NOTHING`, convID, text, orderID, now())
	return err
}

// LinkSent melaporkan apakah tautan untuk salah satu order sudah terkirim.
func (s *Store) LinkSent(ctx context.Context, orderIDs []int64) (sent bool, err error) {
	for _, id := range orderIDs {
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM messages WHERE order_id = ?)`, id).Scan(&sent); err != nil || sent {
			return sent, err
		}
	}
	return false, nil
}

// Plan mengembalikan rencana kerja agen sebagai JSON.
func (s *Store) Plan(ctx context.Context, convID int64) (plan string, err error) {
	err = database.One(ctx, s.db, []any{&plan}, `SELECT plan FROM conversations WHERE id = ?`, convID)
	return plan, err
}

func (s *Store) SavePlan(ctx context.Context, convID int64, plan string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE conversations SET plan = ? WHERE id = ?`, plan, convID)
	return err
}

// Clear mengosongkan tabel modul ini untuk mengulang demo.
func Clear(ctx context.Context, q database.Querier) error {
	_, err := q.ExecContext(ctx, `DELETE FROM audit_traces; DELETE FROM messages; DELETE FROM agent_tasks;
		DELETE FROM agent_runs; DELETE FROM conversations`)
	return err
}
