-- Uang dalam rupiah utuh; waktu dalam unix milidetik.
CREATE TABLE skus (
    id             INTEGER PRIMARY KEY,
    code           TEXT    NOT NULL UNIQUE,
    name           TEXT    NOT NULL,
    physical_stock INTEGER NOT NULL CHECK (physical_stock >= 0),
    safety_stock   INTEGER NOT NULL DEFAULT 0 CHECK (safety_stock >= 0),
    cogs           INTEGER NOT NULL CHECK (cogs >= 0)
) STRICT;

CREATE TABLE mandates (
    sku_id             INTEGER PRIMARY KEY REFERENCES skus(id),
    min_price          INTEGER NOT NULL,
    min_contribution   INTEGER NOT NULL,
    reservation_ttl_ms INTEGER NOT NULL CHECK (reservation_ttl_ms > 0),
    cod_needs_approval INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE demands (
    id         INTEGER PRIMARY KEY,
    sku_id     INTEGER NOT NULL REFERENCES skus(id),
    channel    TEXT    NOT NULL,
    buyer      TEXT    NOT NULL,
    qty        INTEGER NOT NULL CHECK (qty > 0),
    price      INTEGER NOT NULL CHECK (price > 0),
    payment    TEXT    NOT NULL CHECK (payment IN ('transfer', 'cod', 'channel')),
    status     TEXT    NOT NULL DEFAULT 'new' CHECK (status IN
        ('new', 'waitlisted', 'needs_approval', 'reserved', 'fulfilled', 'expired', 'released', 'rejected')),
    created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX demands_sku_status ON demands(sku_id, status);

-- Biaya per unit.
CREATE TABLE cost_components (
    demand_id        INTEGER PRIMARY KEY REFERENCES demands(id),
    channel_fee      INTEGER NOT NULL CHECK (channel_fee >= 0),
    payment_fee      INTEGER NOT NULL CHECK (payment_fee >= 0),
    shipping_subsidy INTEGER NOT NULL CHECK (shipping_subsidy >= 0),
    promo            INTEGER NOT NULL CHECK (promo >= 0),
    packing          INTEGER NOT NULL CHECK (packing >= 0),
    expected_loss    INTEGER NOT NULL CHECK (expected_loss >= 0)
) STRICT;

CREATE TABLE allocations (
    id           INTEGER PRIMARY KEY,
    demand_id    INTEGER NOT NULL REFERENCES demands(id),
    rank         INTEGER NOT NULL,
    contribution INTEGER NOT NULL,
    outcome      TEXT    NOT NULL CHECK (outcome IN ('reserved', 'waitlisted', 'needs_approval')),
    reason       TEXT    NOT NULL,
    created_at   INTEGER NOT NULL
) STRICT;

CREATE TABLE promises (
    id         INTEGER PRIMARY KEY,
    demand_id  INTEGER NOT NULL REFERENCES demands(id),
    sku_id     INTEGER NOT NULL REFERENCES skus(id),
    qty        INTEGER NOT NULL CHECK (qty > 0),
    price      INTEGER NOT NULL,
    payment    TEXT    NOT NULL,
    status     TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'fulfilled', 'expired', 'released')),
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX promises_one_active_per_demand ON promises(demand_id) WHERE status = 'active';
CREATE INDEX promises_active ON promises(sku_id, expires_at) WHERE status = 'active';

-- qty/price/payment/contribution adalah syarat yang dilihat owner saat memutuskan.
CREATE TABLE approvals (
    id           INTEGER PRIMARY KEY,
    demand_id    INTEGER NOT NULL REFERENCES demands(id),
    qty          INTEGER NOT NULL,
    price        INTEGER NOT NULL,
    payment      TEXT    NOT NULL,
    contribution INTEGER NOT NULL,
    reason       TEXT    NOT NULL,
    status       TEXT    NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'superseded')),
    note         TEXT    NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL,
    decided_at   INTEGER
) STRICT;
CREATE UNIQUE INDEX approvals_one_pending_per_demand ON approvals(demand_id) WHERE status = 'pending';
