// Package demo berisi skenario emas PRD bagian 4. Semua biaya adalah asumsi
// ilustratif, bukan tarif resmi kanal mana pun.
package demo

import (
	"context"
	"database/sql"
	"time"

	"ai-deal-closer/internal/domain"
)

const (
	Stock = 2
	COGS  = domain.Rupiah(350_000)
	// TransferFee adalah biaya pembayaran saat buyer COD pindah ke transfer.
	TransferFee = domain.Rupiah(5_000)
)

// Mandate memakai contoh di catatan vault tim: harga normal Rp500.000 dan
// harga minimum owner Rp450.000.
var Mandate = domain.Mandate{ListPrice: 500_000, MinPrice: 450_000, MinContribution: 70_000, ReservationTTL: 15 * time.Minute}

// Channels adalah kanal simulator pada demo.
var Channels = []string{"whatsapp", "shopify", "shopee", "tokopedia"}

// DirectChannel melaporkan apakah seller boleh bernegosiasi dan menagih
// langsung di kanal ini. Marketplace dan Shopify memakai checkout kanalnya.
func DirectChannel(name string) bool { return name == "whatsapp" }

// QuoteCosts mengembalikan biaya per unit untuk kanal dan metode pembayaran.
// ok bernilai false bila kombinasinya tidak didukung.
func QuoteCosts(channel string, pay domain.PaymentMethod) (c domain.Costs, ok bool) {
	switch {
	case channel == "whatsapp" && pay == domain.PaymentTransfer:
		return domain.Costs{Packing: 8_000, ShippingSubsidy: 15_000, PaymentFee: TransferFee}, true
	case channel == "whatsapp" && pay == domain.PaymentCOD:
		return domain.Costs{PaymentFee: 15_000, ShippingSubsidy: 25_000, Packing: 8_000,
			ExpectedLoss: domain.ExpectedLoss(17, 300_000)}, true
	case channel == "shopify" && pay == domain.PaymentChannel:
		return domain.Costs{PaymentFee: 12_000, ShippingSubsidy: 20_000, Packing: 8_000, Promo: 7_000}, true
	case (channel == "shopee" || channel == "tokopedia") && pay == domain.PaymentChannel:
		return domain.Costs{ChannelFee: 40_000, Promo: 15_000, ShippingSubsidy: 13_000, Packing: 8_000}, true
	}
	return c, false
}

// Demands mengembalikan empat permintaan: WhatsApp, Shopify, Shopee, COD.
func Demands(skuID int64) []domain.Demand {
	ds := []domain.Demand{
		{Channel: "whatsapp", Buyer: "Buyer lama", Price: 470_000, Payment: domain.PaymentTransfer},
		{Channel: "shopify", Buyer: "Buyer Shopify", Price: 485_000, Payment: domain.PaymentChannel},
		{Channel: "shopee", Buyer: "Buyer Shopee", Price: 500_000, Payment: domain.PaymentChannel},
		{Channel: "whatsapp", Buyer: "Buyer baru (COD)", Price: 510_000, Payment: domain.PaymentCOD},
	}
	for i := range ds {
		ds[i].SKUID, ds[i].Qty = skuID, 1
		ds[i].Costs, _ = QuoteCosts(ds[i].Channel, ds[i].Payment)
	}
	return ds
}

type Result struct {
	Revenue      domain.Rupiah `json:"revenue"`
	Contribution domain.Rupiah `json:"contribution"`
}

// Compare membandingkan strategi harga tertinggi dengan mesin alokasi pada
// skenario awal.
func Compare() (naive, engine Result) {
	ds := Demands(0)
	naive.Revenue, naive.Contribution = domain.Totals(domain.RankByPrice(ds), COGS, Stock)
	engine.Revenue, engine.Contribution = domain.Totals(domain.Rank(ds, COGS), COGS, Stock)
	return naive, engine
}

// Reset mengosongkan seluruh data, lalu mengisi SKU dan pemetaan kanal demo.
func Reset(ctx context.Context, db *sql.DB) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, t := range []string{"audit_traces", "messages", "agent_tasks", "agent_runs", "orders", "offers", "approvals", "promises", "allocations",
		"cost_components", "demands", "conversations", "channel_mappings", "mandates", "skus"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+t); err != nil {
			return 0, err
		}
	}
	id, err := seedSKU(ctx, tx)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// SeedSKU membuat SKU demo beserta mandat dan pemetaan kanalnya.
func SeedSKU(ctx context.Context, db *sql.DB) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := seedSKU(ctx, tx)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func seedSKU(ctx context.Context, tx *sql.Tx) (int64, error) {
	res, err := tx.ExecContext(ctx, `INSERT INTO skus (code, name, physical_stock, cogs) VALUES (?,?,?,?)`,
		"SPT-HTM-42", "Sepatu Hitam Ukuran 42", Stock, COGS)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO mandates
		(sku_id, list_price, min_price, min_contribution, reservation_ttl_ms, cod_needs_approval) VALUES (?,?,?,?,?,?)`,
		id, Mandate.ListPrice, Mandate.MinPrice, Mandate.MinContribution, Mandate.ReservationTTL.Milliseconds(), Mandate.CODNeedsApproval); err != nil {
		return 0, err
	}
	for _, ch := range Channels {
		if _, err := tx.ExecContext(ctx, `INSERT INTO channel_mappings (channel, sku_id, external_sku) VALUES (?,?,?)`,
			ch, id, ch+"-SPT-HTM-42"); err != nil {
			return 0, err
		}
	}
	return id, nil
}
