-- Batas agen tinggal harga terendah dan modal. Untung = harga - modal: kemasan
-- dan biaya lain sudah dimasukkan owner ke modal atau harganya, dan ongkir
-- dibayar buyer. Angka lama yang tersimpan dihitung ulang dengan cara yang sama.
UPDATE approvals SET contribution = contribution + coalesce((SELECT
    c.channel_fee + c.payment_fee + c.shipping_subsidy + c.promo + c.packing + c.expected_loss
    FROM cost_components c WHERE c.demand_id = approvals.demand_id), 0);
UPDATE allocations SET contribution = contribution + coalesce((SELECT
    c.channel_fee + c.payment_fee + c.shipping_subsidy + c.promo + c.packing + c.expected_loss
    FROM cost_components c WHERE c.demand_id = allocations.demand_id), 0);
DROP TABLE cost_components;
DROP TABLE channel_costs;
ALTER TABLE mandates DROP COLUMN min_contribution;
ALTER TABLE mandates DROP COLUMN cod_needs_approval;
ALTER TABLE mandate_defaults DROP COLUMN min_contribution;
ALTER TABLE mandate_defaults DROP COLUMN cod_needs_approval;
-- COD diterima atau tidak, untuk semua produk toko. Bila diterima, setiap
-- pesanan COD tetap menunggu persetujuan owner.
ALTER TABLE mandate_defaults ADD COLUMN accept_cod INTEGER NOT NULL DEFAULT 0 CHECK (accept_cod IN (0, 1));
