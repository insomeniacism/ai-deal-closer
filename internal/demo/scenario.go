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

// Mandate: MinPrice tidak disebut di PRD; 450rb adalah asumsi demo.
var Mandate = domain.Mandate{MinPrice: 450_000, MinContribution: 70_000, ReservationTTL: 15 * time.Minute}

// Demands mengembalikan empat permintaan: WhatsApp, Shopify, Shopee, COD.
func Demands(skuID int64) []domain.Demand {
	return []domain.Demand{
		{SKUID: skuID, Channel: "whatsapp", Buyer: "Buyer lama", Qty: 1, Price: 470_000, Payment: domain.PaymentTransfer,
			Costs: domain.Costs{Packing: 8_000, ShippingSubsidy: 15_000, PaymentFee: 5_000}},
		{SKUID: skuID, Channel: "shopify", Buyer: "Buyer Shopify", Qty: 1, Price: 485_000, Payment: domain.PaymentChannel,
			Costs: domain.Costs{PaymentFee: 12_000, ShippingSubsidy: 20_000, Packing: 8_000, Promo: 7_000}},
		{SKUID: skuID, Channel: "shopee", Buyer: "Buyer Shopee", Qty: 1, Price: 500_000, Payment: domain.PaymentChannel,
			Costs: domain.Costs{ChannelFee: 40_000, Promo: 15_000, ShippingSubsidy: 13_000, Packing: 8_000}},
		{SKUID: skuID, Channel: "whatsapp", Buyer: "Buyer baru (COD)", Qty: 1, Price: 510_000, Payment: domain.PaymentCOD,
			Costs: domain.Costs{PaymentFee: 15_000, ShippingSubsidy: 25_000, Packing: 8_000,
				ExpectedLoss: domain.ExpectedLoss(17, 300_000)}},
	}
}

// SeedSKU membuat SKU demo beserta mandatnya.
func SeedSKU(ctx context.Context, db *sql.DB) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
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
		(sku_id, min_price, min_contribution, reservation_ttl_ms, cod_needs_approval) VALUES (?,?,?,?,?)`,
		id, Mandate.MinPrice, Mandate.MinContribution, Mandate.ReservationTTL.Milliseconds(), Mandate.CODNeedsApproval); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}
