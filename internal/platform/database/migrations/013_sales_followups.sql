-- Modal per unit (atau per paket) saat terjual, supaya untung di laporan tidak
-- ikut berubah ketika owner mengubah modal produknya. Kosong selama belum
-- terjual. Penjualan lama memakai modal yang tercatat sekarang.
ALTER TABLE demands ADD COLUMN sold_cogs INTEGER CHECK (sold_cogs >= 0);
UPDATE demands SET sold_cogs = coalesce(
    (SELECT sum(i.qty * s.cogs) FROM demand_items i JOIN skus s ON s.id = i.sku_id WHERE i.demand_id = demands.id),
    (SELECT s.cogs FROM skus s WHERE s.id = demands.sku_id)) WHERE status = 'fulfilled';

-- Follow-up yang sudah diputuskan owner. Usulannya sendiri tidak disimpan,
-- karena dihitung dari keadaan chat dan pesanan. demand_id kosong bila buyer
-- belum menawar.
CREATE TABLE follow_ups (
    id              INTEGER PRIMARY KEY,
    store_id        INTEGER NOT NULL REFERENCES stores(id),
    conversation_id INTEGER NOT NULL REFERENCES conversations(id),
    demand_id       INTEGER REFERENCES demands(id),
    kind            TEXT    NOT NULL CHECK (kind IN ('quiet', 'unpaid')),
    status          TEXT    NOT NULL CHECK (status IN ('sent', 'skipped')),
    created_at      INTEGER NOT NULL
) STRICT;
CREATE INDEX follow_ups_chat ON follow_ups(conversation_id);
