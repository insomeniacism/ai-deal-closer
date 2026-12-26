-- Chat boleh dimulai sebelum buyer menyebut produknya, jadi sku_id boleh kosong.
-- terms_from adalah pesan buyer saat ia pindah produk: harga yang disebut
-- sebelumnya milik produk lama.
--
-- Tabel ini dirujuk tabel lain. Barisnya dipindah dulu dan diisi ulang dengan ID
-- yang sama, jadi semua rujukan kembali cocok saat commit.
PRAGMA defer_foreign_keys = ON;
CREATE TEMP TABLE kept AS SELECT id, store_id, sku_id, channel, buyer, created_at, plan, owner_handles FROM conversations;
CREATE TEMP TABLE kept_seq AS SELECT seq FROM sqlite_sequence WHERE name = 'conversations';
DROP TABLE conversations;
CREATE TABLE conversations (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    store_id      INTEGER NOT NULL REFERENCES stores(id),
    sku_id        INTEGER, -- NULL: produknya belum jelas
    channel       TEXT    NOT NULL,
    buyer         TEXT    NOT NULL,
    created_at    INTEGER NOT NULL,
    plan          TEXT    NOT NULL DEFAULT '[]',
    owner_handles INTEGER NOT NULL DEFAULT 0 CHECK (owner_handles IN (0, 1)),
    terms_from    INTEGER NOT NULL DEFAULT 0,
    UNIQUE (store_id, id),
    FOREIGN KEY (store_id, sku_id) REFERENCES skus(store_id, id)
) STRICT;
INSERT INTO conversations (id, store_id, sku_id, channel, buyer, created_at, plan, owner_handles)
    SELECT id, store_id, sku_id, channel, buyer, created_at, plan, owner_handles FROM kept;
-- ID chat yang sudah dihapus tetap tidak dipakai ulang.
DELETE FROM sqlite_sequence WHERE name = 'conversations';
INSERT INTO sqlite_sequence (name, seq) SELECT 'conversations', seq FROM kept_seq;
DROP TABLE kept;
DROP TABLE kept_seq;

-- Biaya per cara jual menurut owner. Tanpa baris, berlaku angka awal aplikasi.
CREATE TABLE channel_costs (
    store_id         INTEGER NOT NULL REFERENCES stores(id),
    channel          TEXT    NOT NULL,
    payment          TEXT    NOT NULL CHECK (payment IN ('transfer', 'cod', 'channel')),
    active           INTEGER NOT NULL CHECK (active IN (0, 1)),
    channel_fee_bps  INTEGER NOT NULL CHECK (channel_fee_bps BETWEEN 0 AND 5000), -- 100 = 1% dari harga
    payment_fee      INTEGER NOT NULL CHECK (payment_fee >= 0),
    shipping_subsidy INTEGER NOT NULL CHECK (shipping_subsidy >= 0),
    promo            INTEGER NOT NULL CHECK (promo >= 0),
    packing          INTEGER NOT NULL CHECK (packing >= 0),
    expected_loss    INTEGER NOT NULL CHECK (expected_loss >= 0),
    PRIMARY KEY (store_id, channel, payment)
) STRICT;
