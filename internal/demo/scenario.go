// Package demo berisi semua yang tiruan: kanal, pembayaran, data contoh untuk
// toko pengunjung (sample.go), dan skenario stok rebutan yang dipakai tes dan eval.
package demo

import (
	"context"
	"database/sql"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/channels"
	"ai-deal-closer/internal/modules/conversations"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/modules/followups"
	"ai-deal-closer/internal/platform/database"
)

const (
	Stock = 2
	COGS  = domain.Rupiah(350_000)
)

// Mandate memakai contoh di catatan vault tim: harga normal Rp500.000 dan
// harga minimum owner Rp450.000.
var Mandate = domain.Mandate{ListPrice: 500_000, MinPrice: 450_000, ReservationTTL: 15 * time.Minute}

// Channels adalah kanal simulator pada demo.
var Channels = []string{"whatsapp", "shopify", "shopee", "tokopedia"}

// Demands mengembalikan empat permintaan: WhatsApp, Shopify, Shopee, COD.
func Demands(skuID int64) []domain.Demand {
	ds := []domain.Demand{
		{Channel: "whatsapp", Buyer: "Buyer lama", Price: 500_000, Payment: domain.PaymentTransfer},
		{Channel: "shopify", Buyer: "Buyer Shopify", Price: 485_000, Payment: domain.PaymentChannel},
		{Channel: "shopee", Buyer: "Buyer Shopee", Price: 470_000, Payment: domain.PaymentChannel},
		{Channel: "whatsapp", Buyer: "Buyer baru (COD)", Price: 510_000, Payment: domain.PaymentCOD},
	}
	for i := range ds {
		ds[i].SKUID, ds[i].Qty = skuID, 1
	}
	return ds
}

// Reset mengosongkan data satu toko, lalu mengisi SKU dan pemetaan kanal demo.
func Reset(ctx context.Context, db *sql.DB, store domain.StoreID) (id int64, err error) {
	err = database.Tx(ctx, db, func(tx *sql.Tx) error {
		if err := Wipe(ctx, tx, store); err != nil {
			return err
		}
		id, err = SeedSKU(ctx, tx, store)
		return err
	})
	return id, err
}

// Wipe menghapus semua data operasional satu toko. Relasi antar-modul diperiksa
// saat commit, jadi urutan modul bebas.
func Wipe(ctx context.Context, tx *sql.Tx, store domain.StoreID) error {
	if _, err := tx.ExecContext(ctx, `PRAGMA defer_foreign_keys = ON`); err != nil {
		return err
	}
	for _, clear := range []func(context.Context, database.Querier, domain.StoreID) error{followups.Clear, conversations.Clear, channels.Clear, deals.Clear, catalog.Clear} {
		if err := clear(ctx, tx, store); err != nil {
			return err
		}
	}
	return nil
}

// SeedSKU membuat SKU demo beserta mandat dan pemetaan kanalnya.
func SeedSKU(ctx context.Context, q database.Querier, store domain.StoreID) (int64, error) {
	return AddSKU(ctx, q, store, catalog.SKU{Code: code, Kind: catalog.Goods, Name: "Sepatu Hitam Ukuran 42", Physical: Stock, COGS: COGS, Mandate: Mandate})
}

const code = "SPT-HTM-42"

// AddSKU membuat produk dan memasangnya di semua kanal simulator.
func AddSKU(ctx context.Context, q database.Querier, store domain.StoreID, s catalog.SKU) (int64, error) {
	id, err := catalog.Add(ctx, q, store, s)
	if err != nil || s.Kind != catalog.Goods {
		return id, err
	}
	return id, catalog.Map(ctx, q, store, id, Mappings(s.Code))
}

// Mappings memasangkan satu kode produk ke semua kanal simulator.
func Mappings(code string) (ms []catalog.Mapping) {
	for _, ch := range Channels {
		ms = append(ms, catalog.Mapping{Channel: ch, ExternalSKU: ch + "-" + code})
	}
	return ms
}

// Simulators membuat kanal tiruan di memori. Hanya kanal langsung yang boleh
// bernegosiasi dan menagih lewat tautan sendiri.
func Simulators() (out []channels.Adapter) {
	for _, n := range append([]string{"telegram"}, Channels...) { // Telegram tidak punya katalog, jadi stoknya tidak disamakan
		d := deals.Chat(n)
		out = append(out, channels.NewSimulator(n, channels.Policy{DirectNegotiation: d, DirectPayment: d}))
	}
	return out
}
