-- Batas agen bawaan toko: nilai awal saat owner menambah produk. Tanpa baris,
-- berlaku catalog.StandardDefaults.
CREATE TABLE mandate_defaults (
    store_id           INTEGER PRIMARY KEY REFERENCES stores(id),
    max_discount       INTEGER NOT NULL CHECK (max_discount BETWEEN 0 AND 90), -- persen dari harga normal
    min_contribution   INTEGER NOT NULL CHECK (min_contribution >= 0),
    reservation_ttl_ms INTEGER NOT NULL CHECK (reservation_ttl_ms > 0),
    cod_needs_approval INTEGER NOT NULL CHECK (cod_needs_approval IN (0, 1))
) STRICT;
