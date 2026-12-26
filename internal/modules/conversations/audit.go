package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

// Trace adalah satu jejak audit: aksi manusia, tool agen, atau panggilan model.
type Trace struct {
	ID         int64           `json:"id"`
	RunID      int64           `json:"run_id,omitempty"`
	Actor      string          `json:"actor"`
	Tool       string          `json:"tool"`
	Args       json.RawMessage `json:"args"`
	Result     json.RawMessage `json:"result"`
	Error      string          `json:"error,omitempty"`
	DurationUS int64           `json:"duration_us"`
	CreatedAt  int64           `json:"created_at"`
}

func (s *Store) AddTrace(ctx context.Context, t Trace) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO audit_traces (store_id, run_id, actor, tool, args, result, error, duration_us, created_at)
		VALUES (?,nullif(?, 0),?,?,?,?,?,?,?)`, s.id, t.RunID, t.Actor, t.Tool, string(t.Args), string(t.Result), t.Error, t.DurationUS, t.CreatedAt)
	if err != nil {
		return 0, fmt.Errorf("mencatat audit: %w", err)
	}
	return res.LastInsertId()
}

// ToolSucceeded melaporkan apakah tool pernah berhasil di percakapan ini.
func (s *Store) ToolSucceeded(ctx context.Context, convID int64, tool string) (ok bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM audit_traces t JOIN agent_runs r ON r.id = t.run_id
		WHERE r.conversation_id = ? AND t.store_id = ? AND t.tool = ? AND t.error = '')`, convID, s.id, tool).Scan(&ok)
	return ok, err
}

// StartApprovalTask memulai atau mengulang tugas analis yang terputus. ok
// bernilai false bila tugasnya sudah selesai.
func (s *Store) StartApprovalTask(ctx context.Context, role string, approvalID int64) (id int64, ok bool, err error) {
	t := s.now()
	err = database.One(ctx, s.db, []any{&id}, `INSERT INTO agent_tasks (store_id, role, approval_id, created_at, updated_at) VALUES (?,?,?,?,?)
		ON CONFLICT (approval_id, role) WHERE approval_id IS NOT NULL DO UPDATE SET updated_at = excluded.updated_at
		WHERE status = 'running' RETURNING id`, s.id, role, approvalID, t, t)
	if errors.Is(err, domain.ErrNotFound) {
		return 0, false, nil
	}
	return id, err == nil, err
}

func (s *Store) StartRunTask(ctx context.Context, role string, runID int64) (int64, error) {
	t := s.now()
	res, err := s.db.ExecContext(ctx, `INSERT INTO agent_tasks (store_id, role, run_id, created_at, updated_at) VALUES (?,?,?,?,?)`, s.id, role, runID, t, t)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) FinishTask(ctx context.Context, id int64, status, model, result, msg string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE agent_tasks SET status = ?, model = ?, result = ?, error = ?, updated_at = ? WHERE id = ? AND store_id = ?`,
		status, model, result, msg, s.now(), id, s.id)
	return err
}

// FinishedTasks menghitung tugas analis yang sudah berakhir untuk satu approval.
func (s *Store) FinishedTasks(ctx context.Context, approvalID int64) (n int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM agent_tasks WHERE approval_id = ? AND store_id = ? AND status <> 'running'`, approvalID, s.id).Scan(&n)
	return n, err
}
