package database

import (
	"context"
	"database/sql"
	"errors"

	"ai-deal-closer/internal/domain"
)

// Querier dipenuhi *sql.DB dan *sql.Tx, sehingga facade modul bisa ikut dalam
// transaksi pemanggilnya.
type Querier interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Tx menjalankan f dalam satu transaksi BEGIN IMMEDIATE.
func Tx(ctx context.Context, db *sql.DB, f func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// List membaca semua baris. dest mengembalikan alamat field sesuai urutan kolom.
func List[T any](ctx context.Context, q Querier, dest func(*T) []any, query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var v T
		if err := rows.Scan(dest(&v)...); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// One membaca satu baris; tanpa baris menjadi domain.ErrNotFound.
func One(ctx context.Context, q Querier, dest []any, query string, args ...any) error {
	err := q.QueryRowContext(ctx, query, args...).Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

// DeleteStore menghapus baris satu toko dari tabel milik pemanggil. Nama tabel
// selalu konstanta dari kode.
func DeleteStore(ctx context.Context, q Querier, store domain.StoreID, tables ...string) error {
	for _, t := range tables {
		if _, err := q.ExecContext(ctx, `DELETE FROM `+t+` WHERE store_id = ?`, store); err != nil {
			return err
		}
	}
	return nil
}

// Scalar adalah dest untuk List dengan satu kolom.
func Scalar[T any](v *T) []any { return []any{v} }
