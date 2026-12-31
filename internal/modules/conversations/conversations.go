// Package conversations memiliki percakapan, pesan, run agen, tugas sub-agent,
// dan jejak audit.
package conversations

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

// historyLimit adalah jumlah pesan terakhir yang dibaca agen. Pesanan yang lebih
// lama tetap diketahui lewat catatan chat dari server.
const historyLimit = 80

// Store terikat ke satu toko.
type Store struct {
	db    *sql.DB
	id    domain.StoreID
	clock func() time.Time
}

// New: clock boleh nil (memakai time.Now).
func New(db *sql.DB, store domain.StoreID, clock func() time.Time) *Store {
	if clock == nil {
		clock = time.Now
	}
	return &Store{db, store, clock}
}

type Conversation struct {
	ID             int64
	SKUID          int64 // 0: buyer belum menyebut produknya
	Channel, Buyer string
	Contact        string // alamat buyer di kanal sungguhan; kosong untuk simulasi
	OwnerHandles   bool   // owner membalas sendiri, agen diam
}

// ErrRunClosed: run sudah digantikan atau chatnya diambil alih owner, jadi
// jawaban agen tidak boleh lagi disimpan atau dikirim.
var ErrRunClosed = errors.New("run agen sudah ditutup")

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

func (s *Store) now() int64 { return s.clock().UnixMilli() }

func (s *Store) Open(ctx context.Context, skuID int64, channel, buyer string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO conversations (store_id, sku_id, channel, buyer, created_at) VALUES (?,nullif(?, 0),?,?,?)`,
		s.id, skuID, channel, buyer, s.now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) Load(ctx context.Context, id int64) (Conversation, error) {
	c := Conversation{ID: id}
	err := database.One(ctx, s.db, []any{&c.SKUID, &c.Channel, &c.Buyer, &c.Contact, &c.OwnerHandles}, `SELECT coalesce(sku_id, 0), channel, buyer, contact, owner_handles FROM conversations WHERE id = ? AND store_id = ?`, id, s.id)
	return c, err
}

// SetProduct mencatat produk yang dibicarakan. Saat buyer pindah produk, harga
// yang ia sebut sebelum pesan terakhirnya tidak berlaku lagi.
func (s *Store) SetProduct(ctx context.Context, convID, skuID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE conversations SET sku_id = ?1, terms_from = CASE WHEN sku_id IS NULL THEN 0 ELSE
		(SELECT coalesce(max(m.id), 0) FROM messages m WHERE m.conversation_id = ?2 AND m.sender = 'buyer') END
		WHERE id = ?2 AND store_id = ?3 AND sku_id IS NOT ?1`, skuID, convID, s.id)
	return err
}

// StartRun menyimpan pesan baru buyer bila ada, menggantikan run lama yang belum selesai, dan
// membuat run baru. transcript menyusun isi awal run dari riwayat chat.
func (s *Store) StartRun(ctx context.Context, convID int64, said, model string, transcript func([]Message) (string, error)) (id int64, err error) {
	err = database.Tx(ctx, s.db, func(tx *sql.Tx) error {
		t := s.now()
		if _, err := tx.ExecContext(ctx, `UPDATE agent_runs SET status = 'superseded', updated_at = ?
			WHERE conversation_id = ? AND store_id = ? AND status IN ('running', 'waiting_approval')`, t, convID, s.id); err != nil {
			return err
		}
		if said != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO messages (store_id, conversation_id, sender, text, created_at) VALUES (?,?,'buyer',?,?)`,
				s.id, convID, said, t); err != nil {
				return err
			}
		}
		history, err := database.List(ctx, tx, func(m *Message) []any { return []any{&m.Sender, &m.Text} },
			`SELECT sender, text FROM (SELECT id, sender, text FROM messages
			WHERE conversation_id = ? AND store_id = ? ORDER BY id DESC LIMIT ?) ORDER BY id`, convID, s.id, historyLimit)
		if err != nil {
			return err
		}
		b, err := transcript(history)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO agent_runs (store_id, conversation_id, model, transcript, created_at, updated_at)
			VALUES (?,?,?,?,?,?)`, s.id, convID, model, b, t, t)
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
		`SELECT conversation_id, status, steps, transcript, coalesce(approval_id, 0), pending_call FROM agent_runs WHERE id = ? AND store_id = ?`, id, s.id)
	return r, err
}

// UnfinishedRuns mengembalikan run yang berjalan atau menunggu approval, tanpa
// transkripnya.
func (s *Store) UnfinishedRuns(ctx context.Context) ([]Run, error) {
	return database.List(ctx, s.db, func(r *Run) []any { return []any{&r.ID, &r.ConvID, &r.Status, &r.ApprovalID} },
		`SELECT id, conversation_id, status, coalesce(approval_id, 0) FROM agent_runs
		WHERE store_id = ? AND status IN ('running', 'waiting_approval') ORDER BY id`, s.id)
}

// WaitingRun mengembalikan run yang menunggu approval ini, atau domain.ErrNotFound.
func (s *Store) WaitingRun(ctx context.Context, approvalID int64) (id int64, err error) {
	err = database.One(ctx, s.db, []any{&id}, `SELECT id FROM agent_runs WHERE store_id = ? AND status = 'waiting_approval' AND approval_id = ?`, s.id, approvalID)
	return id, err
}

func (s *Store) SaveRun(ctx context.Context, r Run) error { return s.saveRun(ctx, s.db, r) }

// FinishRun menyimpan status akhir (atau jeda) bersama pesan untuk buyer.
func (s *Store) FinishRun(ctx context.Context, r Run, text string) error {
	return database.Tx(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.saveRun(ctx, tx, r); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO messages (store_id, conversation_id, sender, text, created_at) VALUES (?, ?, 'agent', ?, ?)`,
			s.id, r.ConvID, text, s.now())
		return err
	})
}

func (s *Store) saveRun(ctx context.Context, q database.Querier, r Run) error {
	res, err := q.ExecContext(ctx, `UPDATE agent_runs SET status = ?, model = coalesce(nullif(?, ''), model), steps = ?, transcript = ?, approval_id = nullif(?, 0),
		pending_call = ?, error = ?, updated_at = ? WHERE id = ? AND store_id = ? AND status <> 'superseded'
		AND NOT EXISTS (SELECT 1 FROM conversations c WHERE c.id = conversation_id AND c.owner_handles)`,
		r.Status, r.Model, r.Steps, r.Transcript, r.ApprovalID, r.PendingCall, r.Error, s.now(), r.ID, s.id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrRunClosed)
	}
	return nil
}

// SetOwnerHandles memindahkan chat antara agen dan owner. Saat owner mengambil
// alih, run yang sedang berjalan atau menunggu langsung ditutup.
func (s *Store) SetOwnerHandles(ctx context.Context, convID int64, on bool) error {
	return database.Tx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE conversations SET owner_handles = ? WHERE id = ? AND store_id = ?`, on, convID, s.id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, domain.ErrNotFound)
		}
		if !on {
			_, err := tx.ExecContext(ctx, `UPDATE conversations SET question = '' WHERE id = ? AND store_id = ?`, convID, s.id)
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE agent_runs SET status = 'superseded', updated_at = ?
			WHERE conversation_id = ? AND store_id = ? AND status IN ('running', 'waiting_approval')`, s.now(), convID, s.id)
		return err
	})
}

// AddMessage menyimpan pesan tanpa menjalankan agen, untuk chat yang dipegang owner.
func (s *Store) AddMessage(ctx context.Context, convID int64, sender, text string) error {
	return database.Tx(ctx, s.db, func(tx *sql.Tx) error { return Append(ctx, tx, s.id, convID, sender, text, s.clock()) })
}

// Append menyimpan pesan di dalam transaksi pemanggilnya.
func Append(ctx context.Context, q database.Querier, store domain.StoreID, convID int64, sender, text string, at time.Time) error {
	_, err := q.ExecContext(ctx, `INSERT INTO messages (store_id, conversation_id, sender, text, created_at) VALUES (?,?,?,?,?)`,
		store, convID, sender, text, at.UnixMilli())
	if err != nil || sender != "owner" {
		return err
	}
	_, err = q.ExecContext(ctx, `UPDATE conversations SET question = '' WHERE id = ? AND store_id = ?`, convID, store)
	return err
}

// AskOwner mencatat pertanyaan buyer yang harus dijawab owner. Pertanyaan lama
// yang belum dijawab tidak tertimpa.
func (s *Store) AskOwner(ctx context.Context, convID int64, question string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE conversations SET question = CASE WHEN question = '' THEN ?1
		WHEN instr(question, ?1) > 0 THEN question ELSE substr(question || ' / ' || ?1, 1, 1000) END WHERE id = ?2 AND store_id = ?3`, question, convID, s.id)
	return err
}

// Said mengembalikan pesan satu pihak tentang produk yang sekarang, terbaru lebih
// dulu. Pesan sebelum tautan bayar pesanan afterOrder tidak ikut; 0 berarti semua.
func (s *Store) Said(ctx context.Context, convID int64, sender string, afterOrder int64) ([]string, error) {
	return database.List(ctx, s.db, database.Scalar[string],
		`SELECT text FROM messages WHERE conversation_id = ?1 AND store_id = ?2 AND sender = ?3
		AND id >= (SELECT c.terms_from FROM conversations c WHERE c.id = ?1)
		AND id > coalesce((SELECT max(l.id) FROM messages l WHERE l.conversation_id = ?1 AND l.store_id = ?2 AND l.order_id = ?4), 0)
		ORDER BY id DESC`, convID, s.id, sender, afterOrder)
}

// LastSaid mengembalikan pesan terbaru satu pihak, atau domain.ErrNotFound.
func (s *Store) LastSaid(ctx context.Context, convID int64, sender string) (text string, err error) {
	err = database.One(ctx, s.db, []any{&text}, `SELECT text FROM messages WHERE conversation_id = ? AND store_id = ? AND sender = ?
		ORDER BY id DESC LIMIT 1`, convID, s.id, sender)
	return text, err
}

// Unanswered menggabungkan pesan buyer sejak balasan terakhir toko, terlama
// lebih dulu. Buyer sering memecah satu jawaban menjadi beberapa pesan.
func (s *Store) Unanswered(ctx context.Context, convID int64) (string, error) {
	texts, err := database.List(ctx, s.db, database.Scalar[string], `SELECT text FROM messages WHERE conversation_id = ?1 AND store_id = ?2 AND sender = 'buyer'
		AND id > coalesce((SELECT max(id) FROM messages WHERE conversation_id = ?1 AND store_id = ?2 AND sender IN ('agent', 'owner')), 0) ORDER BY id`, convID, s.id)
	return strings.Join(texts, "\n"), err
}

// LastFromStore mengembalikan balasan terbaru toko, dari agen maupun owner, atau
// domain.ErrNotFound.
func (s *Store) LastFromStore(ctx context.Context, convID int64) (text string, err error) {
	err = database.One(ctx, s.db, []any{&text}, `SELECT text FROM messages WHERE conversation_id = ? AND store_id = ? AND sender IN ('agent', 'owner')
		ORDER BY id DESC LIMIT 1`, convID, s.id)
	return text, err
}

// SendLink menulis pesan tautan bayar, paling banyak sekali per order.
func (s *Store) SendLink(ctx context.Context, convID, orderID int64, text string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO messages (store_id, conversation_id, sender, text, order_id, created_at)
		VALUES (?, ?, 'system', ?, ?, ?) ON CONFLICT (order_id) DO NOTHING`, s.id, convID, text, orderID, s.now())
	return err
}

// LinkSent melaporkan apakah tautan untuk salah satu order sudah terkirim.
func (s *Store) LinkSent(ctx context.Context, orderIDs []int64) (sent bool, err error) {
	for _, id := range orderIDs {
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM messages WHERE order_id = ? AND store_id = ?)`, id, s.id).Scan(&sent); err != nil || sent {
			return sent, err
		}
	}
	return false, nil
}

// Plan mengembalikan rencana kerja agen sebagai JSON.
func (s *Store) Plan(ctx context.Context, convID int64) (plan string, err error) {
	err = database.One(ctx, s.db, []any{&plan}, `SELECT plan FROM conversations WHERE id = ? AND store_id = ?`, convID, s.id)
	return plan, err
}

func (s *Store) SavePlan(ctx context.Context, convID int64, plan string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE conversations SET plan = ? WHERE id = ? AND store_id = ?`, plan, convID, s.id)
	return err
}

// StoresWithUnfinishedRun adalah toko dengan percakapan yang belum selesai.
func StoresWithUnfinishedRun(ctx context.Context, q database.Querier) ([]domain.StoreID, error) {
	return database.List(ctx, q, database.Scalar[domain.StoreID],
		`SELECT DISTINCT store_id FROM agent_runs WHERE status IN ('running', 'waiting_approval')`)
}

// Clear mengosongkan data satu toko.
func Clear(ctx context.Context, q database.Querier, store domain.StoreID) error {
	return database.DeleteStore(ctx, q, store, "audit_traces", "messages", "agent_tasks", "agent_runs", "conversations")
}

// Question mengembalikan pertanyaan buyer yang masih menunggu jawaban owner.
func (s *Store) Question(ctx context.Context, convID int64) (q string, err error) {
	err = database.One(ctx, s.db, []any{&q}, `SELECT question FROM conversations WHERE id = ? AND store_id = ?`, convID, s.id)
	return q, err
}
