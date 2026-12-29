package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
	"ai-deal-closer/internal/platform/httpapi"
)

// Defaults adalah aturan agen bawaan toko. Diskon dan waktu bayar hanya mengisi
// formulir produk baru; produk yang sudah ada tetap memakai mandatnya sendiri.
// AcceptCOD berlaku langsung untuk semua produk.
type Defaults struct {
	MaxDiscount int  `json:"max_discount"` // persen dari harga normal
	HoldMinutes int  `json:"hold_minutes"`
	AcceptCOD   bool `json:"accept_cod"`
}

// StandardDefaults berlaku sampai owner menyimpan batasnya sendiri.
var StandardDefaults = Defaults{MaxDiscount: 10, HoldMinutes: 120}

func LoadDefaults(ctx context.Context, q database.Querier, store domain.StoreID) (d Defaults, err error) {
	var ttl int64
	err = database.One(ctx, q, []any{&d.MaxDiscount, &ttl, &d.AcceptCOD},
		`SELECT max_discount, reservation_ttl_ms, accept_cod FROM mandate_defaults WHERE store_id = ?`, store)
	if errors.Is(err, domain.ErrNotFound) {
		return StandardDefaults, nil
	}
	d.HoldMinutes = int(time.Duration(ttl) * time.Millisecond / time.Minute)
	return d, err
}

func (s *Store) SaveDefaults(ctx context.Context, d Defaults) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO mandate_defaults
		(store_id, max_discount, reservation_ttl_ms, accept_cod) VALUES (?,?,?,?)
		ON CONFLICT (store_id) DO UPDATE SET max_discount = excluded.max_discount,
		reservation_ttl_ms = excluded.reservation_ttl_ms, accept_cod = excluded.accept_cod`,
		s.id, d.MaxDiscount, (time.Duration(d.HoldMinutes) * time.Minute).Milliseconds(), d.AcceptCOD)
	return err
}

func (h HTTP) saveDefaults(r *http.Request) (any, error) {
	var in Defaults
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	switch {
	case in.MaxDiscount < 0 || in.MaxDiscount > 90:
		return nil, fmt.Errorf("%w: diskon maksimal harus 0 sampai 90 persen", domain.ErrInvalidInput)
	case in.HoldMinutes < 5 || in.HoldMinutes > maxHold:
		return nil, fmt.Errorf("%w: stok bisa ditahan 5 menit sampai 7 hari", domain.ErrInvalidInput)
	}
	return h.SaveDefaults(r, in)
}
