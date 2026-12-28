-- Paket: satu permintaan berisi beberapa produk, ditawar dan dibayar sekali.
-- Untuk paket, demands.qty = 1 dan demands.price adalah harga semuanya;
-- demands.sku_id adalah produk pertamanya. Permintaan satu produk tidak punya
-- baris di sini.
CREATE TABLE demand_items (
    store_id   INTEGER NOT NULL REFERENCES stores(id),
    demand_id  INTEGER NOT NULL REFERENCES demands(id),
    sku_id     INTEGER NOT NULL REFERENCES skus(id),
    qty        INTEGER NOT NULL CHECK (qty > 0),
    list_price INTEGER NOT NULL CHECK (list_price >= 0), -- harga normal per unit saat dipesan
    PRIMARY KEY (demand_id, sku_id)
) STRICT;
CREATE INDEX demand_items_sku ON demand_items(sku_id);

-- Stok yang dipegang tiap janji, sudah diurai per produk.
CREATE VIEW holds AS
    SELECT p.store_id, p.sku_id, p.qty, p.status FROM promises p
        WHERE NOT EXISTS (SELECT 1 FROM demand_items i WHERE i.demand_id = p.demand_id)
    UNION ALL
    SELECT p.store_id, i.sku_id, i.qty, p.status FROM promises p JOIN demand_items i ON i.demand_id = p.demand_id;
