-- Invoice: tiap order punya nomor yang dilihat buyer dan dikirim ke gateway
-- pembayaran. Nomornya acak, karena id order bisa terpakai ulang setelah reset
-- demo dan status pembayaran lama tidak boleh terbaca sebagai milik order baru.
ALTER TABLE orders ADD COLUMN invoice_number TEXT NOT NULL DEFAULT '';
UPDATE orders SET invoice_number = 'INV' || coalesce(substr(strftime('%Y%m%d', created_at / 1000, 'unixepoch'), 3), '') || upper(hex(randomblob(4)));
CREATE UNIQUE INDEX orders_invoice_number ON orders(invoice_number);
-- total adalah nilai deal; amount yang ditagih bisa lebih kecil (booking fee).
ALTER TABLE orders ADD COLUMN total INTEGER NOT NULL DEFAULT 0;
UPDATE orders SET total = amount;
ALTER TABLE orders ADD COLUMN checkout_url TEXT NOT NULL DEFAULT ''; -- halaman bayar gateway
ALTER TABLE orders ADD COLUMN checkout_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE orders ADD COLUMN checked_at INTEGER NOT NULL DEFAULT 0; -- terakhir menanyakan status ke gateway
-- Kabar terakhir yang sudah ditulis ke chat buyer: paid, refund_due, expired, canceled.
ALTER TABLE orders ADD COLUMN notice TEXT NOT NULL DEFAULT '';
UPDATE orders SET notice = CASE WHEN status <> 'pending' THEN status ELSE
    coalesce((SELECT CASE p.status WHEN 'expired' THEN 'expired' WHEN 'released' THEN 'canceled' END FROM promises p WHERE p.id = promise_id), '') END;

ALTER TABLE skus ADD COLUMN booking_fee INTEGER NOT NULL DEFAULT 0 CHECK (booking_fee >= 0);

-- Kanal sungguhan. secret berisi token kanal yang terenkripsi dengan SECRET_KEY.
CREATE TABLE channel_accounts (
    store_id     INTEGER NOT NULL REFERENCES stores(id),
    channel      TEXT    NOT NULL CHECK (channel IN ('telegram', 'whatsapp')),
    external_id  TEXT    NOT NULL, -- id bot Telegram atau phone number ID WhatsApp
    name         TEXT    NOT NULL, -- @bot atau nomor yang dilihat buyer
    secret       BLOB    NOT NULL,
    webhook_key  TEXT    NOT NULL UNIQUE,
    verify_token TEXT    NOT NULL,
    cursor       INTEGER NOT NULL DEFAULT 0, -- update Telegram berikutnya
    error        TEXT    NOT NULL DEFAULT '',
    connected_at INTEGER NOT NULL,
    last_in_at   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (store_id, channel),
    UNIQUE (channel, external_id)
) STRICT;

-- Pesan masuk disimpan dulu, baru dijawab agen. Kiriman ulang dari kanal
-- tertahan oleh external_id.
CREATE TABLE channel_inbox (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    store_id    INTEGER NOT NULL REFERENCES stores(id),
    channel     TEXT    NOT NULL,
    external_id TEXT    NOT NULL,
    contact     TEXT    NOT NULL,
    name        TEXT    NOT NULL,
    text        TEXT    NOT NULL, -- kosong: bukan pesan teks
    created_at  INTEGER NOT NULL,
    done_at     INTEGER NOT NULL DEFAULT 0,
    UNIQUE (store_id, channel, external_id)
) STRICT;
CREATE INDEX channel_inbox_new ON channel_inbox(store_id, id) WHERE done_at = 0;

-- contact: alamat buyer di kanal sungguhan. Kosong untuk chat simulasi.
ALTER TABLE conversations ADD COLUMN contact TEXT NOT NULL DEFAULT '';
CREATE INDEX conversations_contact ON conversations(store_id, channel, contact) WHERE contact <> '';
ALTER TABLE messages ADD COLUMN delivered_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE messages ADD COLUMN delivery_attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE messages ADD COLUMN delivery_error TEXT NOT NULL DEFAULT '';
ALTER TABLE messages ADD COLUMN retry_at INTEGER NOT NULL DEFAULT 0;
