// Package catalog memiliki tabel skus, mandates, product_photos, dan channel_mappings.
//
// Fungsi yang menerima Querier dipakai modul lain di dalam transaksinya
// sendiri; stok fisik dan mandat tidak dibaca lewat SQL modul lain.
package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
)

// Kind adalah jenis produk. Jenis menentukan arti stoknya.
type Kind string

const (
	Goods   Kind = "goods"   // barang, dihitung per unit
	Single  Kind = "single"  // hanya ada satu, mis. rumah atau mobil bekas
	Service Kind = "service" // jasa, tanpa stok
)

// Unlimited adalah stok jasa: selalu lebih besar dari jumlah yang boleh dipesan.
const Unlimited = 1_000_000

// Attribute adalah keterangan bebas dari owner, mis. luas tanah.
type Attribute struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type SKU struct {
	ID          int64
	Code, Name  string
	Kind        Kind
	Category    string
	Description string
	Attributes  []Attribute
	Archived    bool
	Physical    int
	Safety      int
	COGS        domain.Rupiah
	BookingFee  domain.Rupiah // 0: buyer membayar penuh. Hanya untuk unit tunggal
	Mandate     domain.Mandate
}

// DueNow adalah bagian dari total yang ditagih sekarang.
func (s SKU) DueNow(total domain.Rupiah) domain.Rupiah {
	if s.Kind == Single && s.BookingFee > 0 {
		return min(s.BookingFee, total)
	}
	return total
}

// Free adalah unit yang masih boleh dijanjikan bila held unit sudah dijanjikan.
func (s SKU) Free(held int) int {
	switch {
	case s.Archived:
		return 0
	case s.Kind == Service:
		return Unlimited
	}
	return max(0, s.Physical-s.Safety-held)
}

// Load memuat SKU beserta mandatnya.
func Load(ctx context.Context, q database.Querier, store domain.StoreID, id int64) (SKU, error) {
	s := SKU{ID: id}
	var ttl int64
	var attrs string
	m := &s.Mandate
	err := database.One(ctx, q, []any{&s.Code, &s.Name, &s.Kind, &s.Category, &s.Description, &attrs, &s.Archived, &s.Physical, &s.Safety, &s.COGS, &s.BookingFee, &m.ListPrice, &m.MinPrice, &m.MinContribution, &ttl, &m.CODNeedsApproval},
		`SELECT s.code, s.name, s.kind, s.category, s.description, s.attributes, s.archived, s.physical_stock, s.safety_stock, s.cogs, s.booking_fee, m.list_price, m.min_price, m.min_contribution, m.reservation_ttl_ms, m.cod_needs_approval
		FROM skus s JOIN mandates m ON m.sku_id = s.id WHERE s.id = ? AND s.store_id = ?`, id, store)
	if err != nil {
		return s, err
	}
	m.ReservationTTL = time.Duration(ttl) * time.Millisecond
	return s, json.Unmarshal([]byte(attrs), &s.Attributes)
}

// TakeStock mengurangi stok fisik bila sisanya tetap minimal keep unit. ok
// bernilai false bila stoknya tidak cukup, dan tidak ada yang berubah. Jasa
// tidak punya stok untuk dikurangi.
func TakeStock(ctx context.Context, q database.Querier, store domain.StoreID, id int64, qty, keep int) (ok bool, err error) {
	res, err := q.ExecContext(ctx, `UPDATE skus SET physical_stock = iif(kind = 'service', 0, physical_stock - ?1)
		WHERE id = ?2 AND (kind = 'service' OR physical_stock - ?1 >= ?3) AND store_id = ?4`, qty, id, keep, store)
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

// Pick memeriksa produk yang dipilih buyer. Tanpa pilihan (id 0), hasilnya
// satu-satunya produk yang dijual toko ini.
func (s *Store) Pick(ctx context.Context, id int64) (int64, error) {
	ids, err := database.List(ctx, s.db, func(v *int64) []any { return []any{v} },
		`SELECT id FROM skus WHERE store_id = ? AND archived = 0 AND ? IN (0, id) ORDER BY id LIMIT 2`, s.id, id)
	switch {
	case err != nil:
		return 0, err
	case len(ids) == 0:
		return 0, fmt.Errorf("%w: produk ini tidak dijual", domain.ErrNotFound)
	case len(ids) > 1:
		return 0, fmt.Errorf("%w: pilih produknya dulu", domain.ErrInvalidInput)
	}
	return ids[0], nil
}

// Count adalah jumlah produk toko, termasuk yang diarsipkan.
func Count(ctx context.Context, q database.Querier, store domain.StoreID) (n int, err error) {
	err = q.QueryRowContext(ctx, `SELECT count(*) FROM skus WHERE store_id = ?`, store).Scan(&n)
	return n, err
}

// FindCode mencari produk dari kodenya, tanpa membedakan huruf besar dan kecil.
func FindCode(ctx context.Context, q database.Querier, store domain.StoreID, code string) (id int64, err error) {
	err = database.One(ctx, q, []any{&id}, `SELECT id FROM skus WHERE store_id = ? AND code = ? COLLATE NOCASE`, store, code)
	return id, err
}

// Stocks memuat bagian SKU yang menentukan stok bebas, untuk semua produk toko.
func Stocks(ctx context.Context, q database.Querier, store domain.StoreID) ([]SKU, error) {
	return database.List(ctx, q, func(s *SKU) []any { return []any{&s.ID, &s.Kind, &s.Archived, &s.Physical, &s.Safety} },
		`SELECT id, kind, archived, physical_stock, safety_stock FROM skus WHERE store_id = ?`, store)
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

// Unsynced mengembalikan produk yang stoknya di kanal belum sama dengan stock.
func (s *Store) Unsynced(ctx context.Context, stock map[int64]int) (ids []int64, err error) {
	type synced struct {
		sku int64
		n   *int
	}
	ms, err := database.List(ctx, s.db, func(m *synced) []any { return []any{&m.sku, &m.n} },
		`SELECT sku_id, synced_stock FROM channel_mappings WHERE store_id = ? ORDER BY sku_id`, s.id)
	for _, m := range ms {
		if (m.n == nil || *m.n != stock[m.sku]) && (len(ids) == 0 || ids[len(ids)-1] != m.sku) {
			ids = append(ids, m.sku)
		}
	}
	return ids, err
}

// ForgetSync memaksa sinkron ulang semua kanal.
func (s *Store) ForgetSync(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE channel_mappings SET synced_stock = NULL WHERE store_id = ?`, s.id)
	return err
}

// Add membuat SKU dan mandatnya.
func Add(ctx context.Context, q database.Querier, store domain.StoreID, s SKU) (int64, error) {
	attrs, err := encode(s.Attributes)
	if err != nil {
		return 0, err
	}
	res, err := q.ExecContext(ctx, `INSERT INTO skus (store_id, code, name, kind, category, description, attributes, archived, physical_stock, safety_stock, cogs, booking_fee)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		store, s.Code, s.Name, s.Kind, s.Category, s.Description, attrs, s.Archived, s.Physical, s.Safety, s.COGS, s.BookingFee)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	m := s.Mandate
	_, err = q.ExecContext(ctx, `INSERT INTO mandates
		(store_id, sku_id, list_price, min_price, min_contribution, reservation_ttl_ms, cod_needs_approval) VALUES (?,?,?,?,?,?,?)`,
		store, id, m.ListPrice, m.MinPrice, m.MinContribution, m.ReservationTTL.Milliseconds(), m.CODNeedsApproval)
	return id, err
}

// Update mengganti data SKU dan mandatnya. Pemanggil memastikan stok fisik
// tidak kurang dari janji aktif, di transaksi yang sama.
func Update(ctx context.Context, q database.Querier, store domain.StoreID, s SKU) error {
	attrs, err := encode(s.Attributes)
	if err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, `UPDATE skus SET code = ?, name = ?, kind = ?, category = ?, description = ?, attributes = ?, archived = ?,
		physical_stock = ?, safety_stock = ?, cogs = ?, booking_fee = ? WHERE id = ? AND store_id = ?`,
		s.Code, s.Name, s.Kind, s.Category, s.Description, attrs, s.Archived, s.Physical, s.Safety, s.COGS, s.BookingFee, s.ID, store); err != nil {
		return err
	}
	m := s.Mandate
	_, err = q.ExecContext(ctx, `UPDATE mandates SET list_price = ?, min_price = ?, min_contribution = ?, reservation_ttl_ms = ?, cod_needs_approval = ?
		WHERE sku_id = ? AND store_id = ?`, m.ListPrice, m.MinPrice, m.MinContribution, m.ReservationTTL.Milliseconds(), m.CODNeedsApproval, s.ID, store)
	return err
}

func encode(attrs []Attribute) (string, error) {
	b, err := json.Marshal(append([]Attribute{}, attrs...))
	return string(b), err
}

// Map memasang produk di kanal ms, atau melepasnya dari semua kanal bila ms
// kosong. Pemetaan yang sudah ada tidak diganti.
func Map(ctx context.Context, q database.Querier, store domain.StoreID, id int64, ms []Mapping) error {
	if len(ms) == 0 {
		_, err := q.ExecContext(ctx, `DELETE FROM channel_mappings WHERE sku_id = ? AND store_id = ?`, id, store)
		return err
	}
	for _, m := range ms {
		if _, err := q.ExecContext(ctx, `INSERT OR IGNORE INTO channel_mappings (store_id, channel, sku_id, external_sku) VALUES (?,?,?,?)`,
			store, m.Channel, id, m.ExternalSKU); err != nil {
			return err
		}
	}
	return nil
}

// Clear mengosongkan data satu toko.
func Clear(ctx context.Context, q database.Querier, store domain.StoreID) error {
	return database.DeleteStore(ctx, q, store, "channel_mappings", "mandates", "product_photos", "skus", "mandate_defaults")
}
