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
func Load(ctx context.Context, q database.Querier, store domain.StoreID, id int64) (SKU, error) {
	s := SKU{ID: id}
	var ttl int64
	m := &s.Mandate
	err := database.One(ctx, q, []any{&s.Name, &s.Physical, &s.Safety, &s.COGS, &m.ListPrice, &m.MinPrice, &m.MinContribution, &ttl, &m.CODNeedsApproval},
		`SELECT s.name, s.physical_stock, s.safety_stock, s.cogs, m.list_price, m.min_price, m.min_contribution, m.reservation_ttl_ms, m.cod_needs_approval
		FROM skus s JOIN mandates m ON m.sku_id = s.id WHERE s.id = ? AND s.store_id = ?`, id, store)
	m.ReservationTTL = time.Duration(ttl) * time.Millisecond
	return s, err
}

// TakeStock mengurangi stok fisik bila sisanya tetap minimal keep unit. ok
// bernilai false bila stoknya tidak cukup, dan tidak ada yang berubah.
func TakeStock(ctx context.Context, q database.Querier, store domain.StoreID, id int64, qty, keep int) (ok bool, err error) {
	res, err := q.ExecContext(ctx, `UPDATE skus SET physical_stock = physical_stock - ?1
		WHERE id = ?2 AND physical_stock - ?1 >= ?3 AND store_id = ?4`, qty, id, keep, store)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// Store adalah facade di luar transaksi, terikat ke satu toko.
type Store struct {
	db *sql.DB
	id domain.StoreID
}

func New(db *sql.DB, store domain.StoreID) *Store { return &Store{db, store} }

func (s *Store) Load(ctx context.Context, id int64) (SKU, error) { return Load(ctx, s.db, s.id, id) }

// Default adalah SKU pertama toko: MVP hanya menangani satu SKU. Tanpa SKU,
// hasilnya domain.ErrNotFound.
func (s *Store) Default(ctx context.Context) (id int64, err error) {
	err = database.One(ctx, s.db, []any{&id}, `SELECT id FROM skus WHERE store_id = ? ORDER BY id LIMIT 1`, s.id)
	return id, err
}

type Mapping struct{ Channel, ExternalSKU string }

func (s *Store) Mappings(ctx context.Context, skuID int64) ([]Mapping, error) {
	return database.List(ctx, s.db, func(m *Mapping) []any { return []any{&m.Channel, &m.ExternalSKU} },
		`SELECT channel, external_sku FROM channel_mappings WHERE sku_id = ? AND store_id = ? ORDER BY channel`, skuID, s.id)
}

// FindExternal menerjemahkan SKU kanal menjadi SKU kita.
func (s *Store) FindExternal(ctx context.Context, channel, externalSKU string) (id int64, err error) {
	err = database.One(ctx, s.db, []any{&id}, `SELECT sku_id FROM channel_mappings WHERE channel = ? AND external_sku = ? AND store_id = ?`, channel, externalSKU, s.id)
	return id, err
}

// SetSynced mencatat stok yang terakhir diterima kanal.
func (s *Store) SetSynced(ctx context.Context, channel string, skuID int64, stock int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE channel_mappings SET synced_stock = ? WHERE channel = ? AND sku_id = ? AND store_id = ?`, stock, channel, skuID, s.id)
	return err
}

// OutOfSync melaporkan apakah ada kanal yang stoknya belum sama dengan stock.
func (s *Store) OutOfSync(ctx context.Context, skuID int64, stock int) (stale bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM channel_mappings
		WHERE sku_id = ? AND store_id = ? AND synced_stock IS NOT ?)`, skuID, s.id, stock).Scan(&stale)
	return stale, err
}

// ForgetSync memaksa sinkron ulang semua kanal.
func (s *Store) ForgetSync(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE channel_mappings SET synced_stock = NULL WHERE store_id = ?`, s.id)
	return err
}

// Add membuat SKU, mandat, dan pemetaan kanalnya.
func Add(ctx context.Context, q database.Querier, store domain.StoreID, code string, s SKU, ms []Mapping) (int64, error) {
	res, err := q.ExecContext(ctx, `INSERT INTO skus (store_id, code, name, physical_stock, safety_stock, cogs) VALUES (?,?,?,?,?,?)`,
		store, code, s.Name, s.Physical, s.Safety, s.COGS)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	m := s.Mandate
	if _, err := q.ExecContext(ctx, `INSERT INTO mandates
		(store_id, sku_id, list_price, min_price, min_contribution, reservation_ttl_ms, cod_needs_approval) VALUES (?,?,?,?,?,?,?)`,
		store, id, m.ListPrice, m.MinPrice, m.MinContribution, m.ReservationTTL.Milliseconds(), m.CODNeedsApproval); err != nil {
		return 0, err
	}
	for _, x := range ms {
		if _, err := q.ExecContext(ctx, `INSERT INTO channel_mappings (store_id, channel, sku_id, external_sku) VALUES (?,?,?,?)`,
			store, x.Channel, id, x.ExternalSKU); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// Update mengganti data SKU dan mandatnya. Pemanggil memastikan stok fisik
// tidak kurang dari janji aktif, di transaksi yang sama.
func Update(ctx context.Context, q database.Querier, store domain.StoreID, code string, s SKU) error {
	if _, err := q.ExecContext(ctx, `UPDATE skus SET code = ?, name = ?, physical_stock = ?, safety_stock = ?, cogs = ? WHERE id = ? AND store_id = ?`,
		code, s.Name, s.Physical, s.Safety, s.COGS, s.ID, store); err != nil {
		return err
	}
	m := s.Mandate
	_, err := q.ExecContext(ctx, `UPDATE mandates SET list_price = ?, min_price = ?, min_contribution = ?, reservation_ttl_ms = ?, cod_needs_approval = ?
		WHERE sku_id = ? AND store_id = ?`, m.ListPrice, m.MinPrice, m.MinContribution, m.ReservationTTL.Milliseconds(), m.CODNeedsApproval, s.ID, store)
	return err
}

// Clear mengosongkan data satu toko.
func Clear(ctx context.Context, q database.Querier, store domain.StoreID) error {
	return database.DeleteStore(ctx, q, store, "channel_mappings", "mandates", "skus", "mandate_defaults")
}
