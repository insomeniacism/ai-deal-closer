-- Rencana kerja agen: JSON [{stage,title,status}]. Statusnya diisi server.
ALTER TABLE conversations ADD COLUMN plan TEXT NOT NULL DEFAULT '[]';

-- Pekerjaan sub-agent: analisis untuk satu approval, atau pemeriksaan jawaban
-- dalam satu run.
CREATE TABLE agent_tasks (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    role        TEXT    NOT NULL CHECK (role IN ('analis_harga', 'analis_stok', 'pemeriksa')),
    approval_id INTEGER REFERENCES approvals(id),
    run_id      INTEGER REFERENCES agent_runs(id),
    status      TEXT    NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'failed')),
    model       TEXT    NOT NULL DEFAULT '',
    result      TEXT    NOT NULL DEFAULT '{}', -- JSON
    error       TEXT    NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    CHECK ((approval_id IS NULL) <> (run_id IS NULL))
) STRICT;
CREATE UNIQUE INDEX agent_tasks_per_approval ON agent_tasks(approval_id, role) WHERE approval_id IS NOT NULL;
