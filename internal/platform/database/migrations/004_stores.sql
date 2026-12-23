-- Identitas dan batas toko. Semua tabel operasional dibangun ulang supaya
-- store_id wajib dan foreign key-nya menyertakan toko: baris satu toko tidak
-- bisa menunjuk baris toko lain.
CREATE TABLE stores (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT    NOT NULL,
    guest      INTEGER NOT NULL DEFAULT 0, -- toko pengunjung demo, dihapus setelah sesinya habis
    created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    email         TEXT    UNIQUE COLLATE NOCASE, -- NULL untuk pengunjung demo
    password_hash TEXT,
    created_at    INTEGER NOT NULL,
    CHECK ((email IS NULL) = (password_hash IS NULL))
) STRICT;

-- Peran lain ditambahkan bersama fitur anggota toko.
CREATE TABLE store_members (
    store_id INTEGER NOT NULL REFERENCES stores(id),
    user_id  INTEGER NOT NULL REFERENCES users(id),
    role     TEXT    NOT NULL DEFAULT 'owner' CHECK (role = 'owner'),
    PRIMARY KEY (store_id, user_id)
) STRICT;

CREATE TABLE sessions (
    token_hash TEXT    PRIMARY KEY, -- SHA-256; token aslinya hanya ada di cookie
    store_id   INTEGER NOT NULL,
    user_id    INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    FOREIGN KEY (store_id, user_id) REFERENCES store_members(store_id, user_id)
) STRICT;
CREATE INDEX sessions_store ON sessions(store_id);

-- Data dari sebelum ada toko dikumpulkan di toko 1.
INSERT INTO stores (id, name, created_at) SELECT 1, 'Toko lama', 0 WHERE EXISTS (SELECT 1 FROM skus);
DROP VIEW unmet_demands;

CREATE TABLE new_skus (
    id             INTEGER PRIMARY KEY,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    code           TEXT    NOT NULL,
    name           TEXT    NOT NULL,
    physical_stock INTEGER NOT NULL CHECK (physical_stock >= 0),
    safety_stock   INTEGER NOT NULL DEFAULT 0 CHECK (safety_stock >= 0),
    cogs           INTEGER NOT NULL CHECK (cogs >= 0),
    UNIQUE (store_id, id),
    UNIQUE (store_id, code)
) STRICT;
INSERT INTO new_skus (store_id, id, code, name, physical_stock, safety_stock, cogs)
    SELECT 1, id, code, name, physical_stock, safety_stock, cogs FROM skus;

CREATE TABLE new_mandates (
    sku_id             INTEGER PRIMARY KEY,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    list_price         INTEGER NOT NULL,
    min_price          INTEGER NOT NULL,
    min_contribution   INTEGER NOT NULL,
    reservation_ttl_ms INTEGER NOT NULL CHECK (reservation_ttl_ms > 0),
    cod_needs_approval INTEGER NOT NULL DEFAULT 0,
    FOREIGN KEY (store_id, sku_id) REFERENCES new_skus(store_id, id)
) STRICT;
INSERT INTO new_mandates (store_id, sku_id, list_price, min_price, min_contribution, reservation_ttl_ms, cod_needs_approval)
    SELECT 1, sku_id, list_price, min_price, min_contribution, reservation_ttl_ms, cod_needs_approval FROM mandates;

CREATE TABLE new_channel_mappings (
    channel      TEXT    NOT NULL,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    sku_id       INTEGER NOT NULL,
    external_sku TEXT    NOT NULL,
    synced_stock INTEGER, -- NULL: belum pernah tersinkron
    PRIMARY KEY (channel, sku_id),
    FOREIGN KEY (store_id, sku_id) REFERENCES new_skus(store_id, id)
) STRICT;
INSERT INTO new_channel_mappings (store_id, channel, sku_id, external_sku, synced_stock)
    SELECT 1, channel, sku_id, external_sku, synced_stock FROM channel_mappings;

CREATE TABLE new_conversations (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    sku_id     INTEGER NOT NULL,
    channel    TEXT    NOT NULL,
    buyer      TEXT    NOT NULL,
    created_at INTEGER NOT NULL,
    plan       TEXT    NOT NULL DEFAULT '[]',
    UNIQUE (store_id, id),
    FOREIGN KEY (store_id, sku_id) REFERENCES new_skus(store_id, id)
) STRICT;
INSERT INTO new_conversations (store_id, id, sku_id, channel, buyer, created_at, plan)
    SELECT 1, id, sku_id, channel, buyer, created_at, plan FROM conversations;

CREATE TABLE new_demands (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    sku_id     INTEGER NOT NULL,
    channel    TEXT    NOT NULL,
    buyer      TEXT    NOT NULL,
    qty        INTEGER NOT NULL CHECK (qty > 0),
    price      INTEGER NOT NULL CHECK (price > 0),
    payment    TEXT    NOT NULL CHECK (payment IN ('transfer', 'cod', 'channel')),
    status     TEXT    NOT NULL DEFAULT 'new' CHECK (status IN
        ('new', 'waitlisted', 'needs_approval', 'reserved', 'fulfilled', 'expired', 'released', 'rejected', 'conflict')),
    conversation_id   INTEGER,
    external_order_id TEXT, -- terisi bila sudah menjadi pesanan final di kanal
    created_at INTEGER NOT NULL,
    UNIQUE (store_id, id),
    FOREIGN KEY (store_id, sku_id) REFERENCES new_skus(store_id, id),
    FOREIGN KEY (store_id, conversation_id) REFERENCES new_conversations(store_id, id)
) STRICT;
INSERT INTO new_demands (store_id, id, sku_id, channel, buyer, qty, price, payment, status, conversation_id, external_order_id, created_at)
    SELECT 1, id, sku_id, channel, buyer, qty, price, payment, status, conversation_id, external_order_id, created_at FROM demands;

CREATE TABLE new_cost_components (
    demand_id        INTEGER PRIMARY KEY,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    channel_fee      INTEGER NOT NULL CHECK (channel_fee >= 0),
    payment_fee      INTEGER NOT NULL CHECK (payment_fee >= 0),
    shipping_subsidy INTEGER NOT NULL CHECK (shipping_subsidy >= 0),
    promo            INTEGER NOT NULL CHECK (promo >= 0),
    packing          INTEGER NOT NULL CHECK (packing >= 0),
    expected_loss    INTEGER NOT NULL CHECK (expected_loss >= 0),
    FOREIGN KEY (store_id, demand_id) REFERENCES new_demands(store_id, id)
) STRICT;
INSERT INTO new_cost_components (store_id, demand_id, channel_fee, payment_fee, shipping_subsidy, promo, packing, expected_loss)
    SELECT 1, demand_id, channel_fee, payment_fee, shipping_subsidy, promo, packing, expected_loss FROM cost_components;

CREATE TABLE new_allocations (
    id           INTEGER PRIMARY KEY,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    demand_id    INTEGER NOT NULL,
    rank         INTEGER NOT NULL,
    contribution INTEGER NOT NULL,
    outcome      TEXT    NOT NULL CHECK (outcome IN ('reserved', 'waitlisted', 'needs_approval')),
    reason       TEXT    NOT NULL,
    created_at   INTEGER NOT NULL,
    FOREIGN KEY (store_id, demand_id) REFERENCES new_demands(store_id, id)
) STRICT;
INSERT INTO new_allocations (store_id, id, demand_id, rank, contribution, outcome, reason, created_at)
    SELECT 1, id, demand_id, rank, contribution, outcome, reason, created_at FROM allocations;

CREATE TABLE new_promises (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    demand_id  INTEGER NOT NULL,
    sku_id     INTEGER NOT NULL,
    qty        INTEGER NOT NULL CHECK (qty > 0),
    price      INTEGER NOT NULL,
    payment    TEXT    NOT NULL,
    status     TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'fulfilled', 'expired', 'released')),
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    UNIQUE (store_id, id),
    FOREIGN KEY (store_id, demand_id) REFERENCES new_demands(store_id, id),
    FOREIGN KEY (store_id, sku_id) REFERENCES new_skus(store_id, id)
) STRICT;
INSERT INTO new_promises (store_id, id, demand_id, sku_id, qty, price, payment, status, created_at, expires_at)
    SELECT 1, id, demand_id, sku_id, qty, price, payment, status, created_at, expires_at FROM promises;

CREATE TABLE new_approvals (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    demand_id    INTEGER NOT NULL,
    qty          INTEGER NOT NULL,
    price        INTEGER NOT NULL,
    payment      TEXT    NOT NULL,
    contribution INTEGER NOT NULL,
    reason       TEXT    NOT NULL,
    status       TEXT    NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'superseded')),
    note         TEXT    NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL,
    decided_at   INTEGER,
    UNIQUE (store_id, id),
    FOREIGN KEY (store_id, demand_id) REFERENCES new_demands(store_id, id)
) STRICT;
INSERT INTO new_approvals (store_id, id, demand_id, qty, price, payment, contribution, reason, status, note, created_at, decided_at)
    SELECT 1, id, demand_id, qty, price, payment, contribution, reason, status, note, created_at, decided_at FROM approvals;

CREATE TABLE new_offers (
    id         INTEGER PRIMARY KEY,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    demand_id  INTEGER NOT NULL,
    terms      TEXT    NOT NULL, -- JSON domain.Offer
    status     TEXT    NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'accepted', 'superseded')),
    created_at INTEGER NOT NULL,
    FOREIGN KEY (store_id, demand_id) REFERENCES new_demands(store_id, id)
) STRICT;
INSERT INTO new_offers (store_id, id, demand_id, terms, status, created_at)
    SELECT 1, id, demand_id, terms, status, created_at FROM offers;

CREATE TABLE new_orders (
    id            INTEGER PRIMARY KEY,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    promise_id    INTEGER NOT NULL UNIQUE,
    amount        INTEGER NOT NULL,
    payment_token TEXT    NOT NULL UNIQUE,
    status        TEXT    NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'paid', 'refund_due')),
    payment_ref   TEXT,
    created_at    INTEGER NOT NULL,
    paid_at       INTEGER,
    UNIQUE (store_id, id),
    FOREIGN KEY (store_id, promise_id) REFERENCES new_promises(store_id, id)
) STRICT;
INSERT INTO new_orders (store_id, id, promise_id, amount, payment_token, status, payment_ref, created_at, paid_at)
    SELECT 1, id, promise_id, amount, payment_token, status, payment_ref, created_at, paid_at FROM orders;

CREATE TABLE new_agent_runs (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    conversation_id INTEGER NOT NULL,
    model           TEXT    NOT NULL,
    status          TEXT    NOT NULL DEFAULT 'running' CHECK (status IN
        ('running', 'waiting_approval', 'done', 'failed', 'superseded')),
    steps           INTEGER NOT NULL DEFAULT 0,
    transcript      TEXT    NOT NULL, -- JSON []llm.Message
    approval_id     INTEGER,
    pending_call    TEXT    NOT NULL DEFAULT '', -- ID panggilan yang menunggu approval
    error           TEXT    NOT NULL DEFAULT '',
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    UNIQUE (store_id, id),
    FOREIGN KEY (store_id, conversation_id) REFERENCES new_conversations(store_id, id),
    FOREIGN KEY (store_id, approval_id) REFERENCES new_approvals(store_id, id)
) STRICT;
INSERT INTO new_agent_runs (store_id, id, conversation_id, model, status, steps, transcript, approval_id, pending_call, error, created_at, updated_at)
    SELECT 1, id, conversation_id, model, status, steps, transcript, approval_id, pending_call, error, created_at, updated_at FROM agent_runs;

CREATE TABLE new_messages (
    id              INTEGER PRIMARY KEY,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    conversation_id INTEGER NOT NULL,
    sender          TEXT    NOT NULL CHECK (sender IN ('buyer', 'agent', 'system')),
    text            TEXT    NOT NULL,
    order_id        INTEGER UNIQUE, -- pesan tautan bayar, sekali per order
    created_at      INTEGER NOT NULL,
    FOREIGN KEY (store_id, conversation_id) REFERENCES new_conversations(store_id, id),
    FOREIGN KEY (store_id, order_id) REFERENCES new_orders(store_id, id)
) STRICT;
INSERT INTO new_messages (store_id, id, conversation_id, sender, text, order_id, created_at)
    SELECT 1, id, conversation_id, sender, text, order_id, created_at FROM messages;

CREATE TABLE new_audit_traces (
    id          INTEGER PRIMARY KEY,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    run_id      INTEGER,
    actor       TEXT    NOT NULL,
    tool        TEXT    NOT NULL,
    args        TEXT    NOT NULL,
    result      TEXT    NOT NULL,
    error       TEXT    NOT NULL DEFAULT '',
    duration_us INTEGER NOT NULL,
    created_at  INTEGER NOT NULL,
    FOREIGN KEY (store_id, run_id) REFERENCES new_agent_runs(store_id, id)
) STRICT;
INSERT INTO new_audit_traces (store_id, id, run_id, actor, tool, args, result, error, duration_us, created_at)
    SELECT 1, id, run_id, actor, tool, args, result, error, duration_us, created_at FROM audit_traces;

CREATE TABLE new_agent_tasks (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    store_id INTEGER NOT NULL REFERENCES stores(id),
    role        TEXT    NOT NULL CHECK (role IN ('analis_harga', 'analis_stok', 'pemeriksa')),
    approval_id INTEGER,
    run_id      INTEGER,
    status      TEXT    NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'failed')),
    model       TEXT    NOT NULL DEFAULT '',
    result      TEXT    NOT NULL DEFAULT '{}', -- JSON
    error       TEXT    NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    CHECK ((approval_id IS NULL) <> (run_id IS NULL)),
    FOREIGN KEY (store_id, approval_id) REFERENCES new_approvals(store_id, id),
    FOREIGN KEY (store_id, run_id) REFERENCES new_agent_runs(store_id, id)
) STRICT;
INSERT INTO new_agent_tasks (store_id, id, role, approval_id, run_id, status, model, result, error, created_at, updated_at)
    SELECT 1, id, role, approval_id, run_id, status, model, result, error, created_at, updated_at FROM agent_tasks;

-- Anak dulu, supaya tidak ada foreign key lama yang menggantung.
DROP TABLE agent_tasks;
DROP TABLE audit_traces;
DROP TABLE messages;
DROP TABLE agent_runs;
DROP TABLE orders;
DROP TABLE offers;
DROP TABLE approvals;
DROP TABLE promises;
DROP TABLE allocations;
DROP TABLE cost_components;
DROP TABLE demands;
DROP TABLE conversations;
DROP TABLE channel_mappings;
DROP TABLE mandates;
DROP TABLE skus;

ALTER TABLE new_skus RENAME TO skus;
ALTER TABLE new_mandates RENAME TO mandates;
ALTER TABLE new_channel_mappings RENAME TO channel_mappings;
ALTER TABLE new_conversations RENAME TO conversations;
ALTER TABLE new_demands RENAME TO demands;
ALTER TABLE new_cost_components RENAME TO cost_components;
ALTER TABLE new_allocations RENAME TO allocations;
ALTER TABLE new_promises RENAME TO promises;
ALTER TABLE new_approvals RENAME TO approvals;
ALTER TABLE new_offers RENAME TO offers;
ALTER TABLE new_orders RENAME TO orders;
ALTER TABLE new_agent_runs RENAME TO agent_runs;
ALTER TABLE new_messages RENAME TO messages;
ALTER TABLE new_audit_traces RENAME TO audit_traces;
ALTER TABLE new_agent_tasks RENAME TO agent_tasks;

CREATE UNIQUE INDEX demands_external_order ON demands(store_id, channel, external_order_id) WHERE external_order_id IS NOT NULL;
CREATE INDEX demands_conversation ON demands(conversation_id) WHERE conversation_id IS NOT NULL;
CREATE INDEX demands_sku_status ON demands(sku_id, status);
CREATE INDEX demands_store ON demands(store_id);
CREATE UNIQUE INDEX promises_one_active_per_demand ON promises(demand_id) WHERE status = 'active';
CREATE INDEX promises_active ON promises(sku_id, expires_at) WHERE status = 'active';
CREATE INDEX promises_store ON promises(store_id);
CREATE INDEX approvals_store ON approvals(store_id);
CREATE UNIQUE INDEX approvals_one_pending_per_demand ON approvals(demand_id) WHERE status = 'pending';
CREATE INDEX offers_store ON offers(store_id);
CREATE INDEX offers_demand ON offers(demand_id);
CREATE UNIQUE INDEX offers_one_open_per_demand ON offers(demand_id) WHERE status = 'open';
CREATE INDEX allocations_demand ON allocations(store_id, demand_id);
CREATE INDEX orders_store ON orders(store_id);
CREATE INDEX messages_conversation ON messages(conversation_id, id);
CREATE INDEX messages_store ON messages(store_id);
CREATE INDEX agent_runs_store ON agent_runs(store_id, status);
CREATE INDEX agent_runs_approval ON agent_runs(approval_id) WHERE approval_id IS NOT NULL;
CREATE INDEX agent_tasks_store ON agent_tasks(store_id);
CREATE UNIQUE INDEX agent_tasks_per_approval ON agent_tasks(approval_id, role) WHERE approval_id IS NOT NULL;
CREATE INDEX audit_traces_store ON audit_traces(store_id);
CREATE INDEX audit_traces_run ON audit_traces(run_id) WHERE run_id IS NOT NULL;
