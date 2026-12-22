CREATE TABLE channel_mappings (
    channel      TEXT    NOT NULL,
    sku_id       INTEGER NOT NULL REFERENCES skus(id),
    external_sku TEXT    NOT NULL,
    synced_stock INTEGER, -- NULL: belum pernah tersinkron
    PRIMARY KEY (channel, sku_id)
) STRICT;

CREATE TABLE orders (
    id            INTEGER PRIMARY KEY,
    promise_id    INTEGER NOT NULL UNIQUE REFERENCES promises(id),
    amount        INTEGER NOT NULL,
    payment_token TEXT    NOT NULL UNIQUE,
    -- refund_due: uang masuk setelah stoknya dilepas.
    status        TEXT    NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'paid', 'refund_due')),
    payment_ref   TEXT,
    created_at    INTEGER NOT NULL,
    paid_at       INTEGER
) STRICT;

CREATE TABLE audit_traces (
    id          INTEGER PRIMARY KEY,
    actor       TEXT    NOT NULL,
    tool        TEXT    NOT NULL,
    args        TEXT    NOT NULL,
    result      TEXT    NOT NULL,
    error       TEXT    NOT NULL DEFAULT '',
    duration_us INTEGER NOT NULL,
    created_at  INTEGER NOT NULL
) STRICT;

-- View, bukan tabel, supaya tidak bisa berbeda dari status permintaan.
CREATE VIEW unmet_demands AS
    SELECT id AS demand_id, sku_id, channel, buyer, qty, price FROM demands WHERE status = 'waitlisted';
