-- Katalog banyak produk. Jenis menentukan stoknya: barang dihitung per unit,
-- unit tunggal (rumah, mobil bekas) paling banyak satu, jasa tanpa stok.
ALTER TABLE skus ADD COLUMN kind TEXT NOT NULL DEFAULT 'goods' CHECK (kind IN ('goods', 'single', 'service'));
ALTER TABLE skus ADD COLUMN category TEXT NOT NULL DEFAULT '';
ALTER TABLE skus ADD COLUMN description TEXT NOT NULL DEFAULT '';
ALTER TABLE skus ADD COLUMN attributes TEXT NOT NULL DEFAULT '[]'; -- JSON [{name,value}], mis. luas tanah
-- Produk arsip tidak dijual lagi, tetapi deal lamanya tetap menunjuk ke sini.
ALTER TABLE skus ADD COLUMN archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1));

CREATE TABLE product_photos (
    sku_id     INTEGER PRIMARY KEY,
    store_id   INTEGER NOT NULL,
    mime       TEXT    NOT NULL,
    data       BLOB    NOT NULL,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (store_id, sku_id) REFERENCES skus(store_id, id)
) STRICT;
CREATE INDEX product_photos_store ON product_photos(store_id);
