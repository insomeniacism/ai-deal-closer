// Package catalog memiliki tabel skus, mandates, dan channel_mappings.
//
// Fungsi yang menerima Querier dipakai modul lain di dalam transaksinya
// sendiri; stok fisik dan mandat tidak dibaca lewat SQL modul lain.
package catalog

import (
	"context"
	"database/sql"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

type SKU struct {
	ID       int64
	Name     string
	Physical int
	Safety   int
	COGS     domain.Rupiah
	Mandate  domain.Mandate
}

// Load memuat SKU beserta mandatnya.
func Load(ctx context.Context, q database.Querier, id int64) (SKU, error) {
	s := SKU{ID: id}
	var ttl int64
	m := &s.Mandate
	err := database.One(ctx, q, []any{&s.Name, &s.Physical, &s.Safety, &s.COGS, &m.ListPrice, &m.MinPrice, &m.MinContribution, &ttl, &m.CODNeedsApproval},
		`SELECT s.name, s.physical_stock, s.safety_stock, s.cogs, m.list_price, m.min_price, m.min_contribution, m.reservation_ttl_ms, m.cod_needs_approval
		FROM skus s JOIN mandates m ON m.sku_id = s.id WHERE s.id = ?`, id)
	m.ReservationTTL = time.Duration(ttl) * time.Millisecond
	return s, err
}

// TakeStock mengurangi stok fisik bila sisanya tetap minimal keep unit. ok
// bernilai false bila stoknya tidak cukup, dan tidak ada yang berubah.
func TakeStock(ctx context.Context, q database.Querier, id int64, qty, keep int) (ok bool, err error) {
	res, err := q.ExecContext(ctx, `UPDATE skus SET physical_stock = physical_stock - ?1
		WHERE id = ?2 AND physical_stock - ?1 >= ?3`, qty, id, keep)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// Store adalah facade untuk pemakai di luar transaksi.
type Store struct{ db *sql.DB }

func New(db *sql.DB) *Store { return &Store{db} }

func (s *Store) Load(ctx context.Context, id int64) (SKU, error) { return Load(ctx, s.db, id) }

// Default adalah SKU pertama: MVP hanya menangani satu SKU. Tanpa SKU,
// hasilnya domain.ErrNotFound.
func (s *Store) Default(ctx context.Context) (id int64, err error) {
	err = database.One(ctx, s.db, []any{&id}, `SELECT id FROM skus ORDER BY id LIMIT 1`)
	return id, err
}

type Mapping struct{ Channel, ExternalSKU string }

func (s *Store) Mappings(ctx context.Context, skuID int64) ([]Mapping, error) {
	return database.List(ctx, s.db, func(m *Mapping) []any { return []any{&m.Channel, &m.ExternalSKU} },
		`SELECT channel, external_sku FROM channel_mappings WHERE sku_id = ? ORDER BY channel`, skuID)
}

// FindExternal menerjemahkan SKU kanal menjadi SKU kita.
func (s *Store) FindExternal(ctx context.Context, channel, externalSKU string) (id int64, err error) {
	err = database.One(ctx, s.db, []any{&id}, `SELECT sku_id FROM channel_mappings WHERE channel = ? AND external_sku = ?`, channel, externalSKU)
	return id, err
}

// SetSynced mencatat stok yang terakhir diterima kanal.
func (s *Store) SetSynced(ctx context.Context, channel string, skuID int64, stock int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE channel_mappings SET synced_stock = ? WHERE channel = ? AND sku_id = ?`, stock, channel, skuID)
	return err
}

// OutOfSync melaporkan apakah ada kanal yang stoknya belum sama dengan stock.
func (s *Store) OutOfSync(ctx context.Context, skuID int64, stock int) (stale bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM channel_mappings
		WHERE sku_id = ? AND synced_stock IS NOT ?)`, skuID, stock).Scan(&stale)
	return stale, err
}

// ForgetSync memaksa sinkron ulang semua kanal.
func (s *Store) ForgetSync(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE channel_mappings SET synced_stock = NULL`)
	return err
}

// Add membuat SKU, mandat, dan pemetaan kanalnya.
func Add(ctx context.Context, q database.Querier, code string, s SKU, ms []Mapping) (int64, error) {
	res, err := q.ExecContext(ctx, `INSERT INTO skus (code, name, physical_stock, safety_stock, cogs) VALUES (?,?,?,?,?)`,
		code, s.Name, s.Physical, s.Safety, s.COGS)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	m := s.Mandate
	if _, err := q.ExecContext(ctx, `INSERT INTO mandates
		(sku_id, list_price, min_price, min_contribution, reservation_ttl_ms, cod_needs_approval) VALUES (?,?,?,?,?,?)`,
		id, m.ListPrice, m.MinPrice, m.MinContribution, m.ReservationTTL.Milliseconds(), m.CODNeedsApproval); err != nil {
		return 0, err
	}
	for _, x := range ms {
		if _, err := q.ExecContext(ctx, `INSERT INTO channel_mappings (channel, sku_id, external_sku) VALUES (?,?,?)`,
			x.Channel, id, x.ExternalSKU); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// Clear mengosongkan tabel modul ini untuk mengulang demo.
func Clear(ctx context.Context, q database.Querier) error {
	_, err := q.ExecContext(ctx, `DELETE FROM channel_mappings; DELETE FROM mandates; DELETE FROM skus`)
	return err
}
