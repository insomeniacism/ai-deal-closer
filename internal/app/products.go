package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/platform/database"
)

// Batas jumlah produk satu toko. State dashboard memuat semuanya sekaligus.
const (
	maxProducts      = 2000
	maxGuestProducts = 300
)

// saveProduct membuat atau memperbarui satu produk, lalu menyamakan stok kanal
// dan memberi stok baru ke daftar tunggu.
func (t *tenant) saveProduct(r *http.Request, id int64, d catalog.Draft) (any, error) {
	return t.changeProducts(r, "product_saved", d, func(ctx context.Context, tx *sql.Tx) (int64, error) {
		if id == 0 {
			if err := t.room(ctx, tx); err != nil {
				return 0, err
			}
			def, err := catalog.LoadDefaults(ctx, tx, t.store)
			if err != nil {
				return 0, err
			}
			s, err := d.New(def)
			if err != nil {
				return 0, err
			}
			return t.addProduct(ctx, tx, s)
		}
		s, err := catalog.Load(ctx, tx, t.store, id)
		if err != nil {
			return 0, err
		}
		if s, err = d.Apply(s); err != nil {
			return 0, err
		}
		return id, t.updateProduct(ctx, tx, s)
	})
}

func (t *tenant) archiveProduct(r *http.Request, id int64, archived bool) (any, error) {
	return t.changeProducts(r, "product_archived", map[string]any{"sku_id": id, "archived": archived}, func(ctx context.Context, tx *sql.Tx) (int64, error) {
		s, err := catalog.Load(ctx, tx, t.store, id)
		if err != nil {
			return 0, err
		}
		s.Archived = archived
		return id, t.updateProduct(ctx, tx, s)
	})
}

// changeProducts menjalankan f dalam satu transaksi, lalu memberi stok yang
// bertambah ke daftar tunggu produk itu.
func (t *tenant) changeProducts(r *http.Request, action string, args any, f func(context.Context, *sql.Tx) (int64, error)) (any, error) {
	return t.act(r, "owner", action, args, func(ctx context.Context) (any, error) {
		var id int64
		if err := database.Tx(ctx, t.app.db, func(tx *sql.Tx) (err error) {
			id, err = f(ctx, tx)
			return err
		}); err != nil {
			return nil, err
		}
		if _, err := t.ledger.Promote(ctx, id); err != nil {
			return nil, err
		}
		return map[string]int64{"sku_id": id}, nil
	})
}

// room menolak produk baru bila katalog sudah penuh.
func (t *tenant) room(ctx context.Context, tx *sql.Tx) error {
	limit := maxProducts
	if guest, err := t.app.identity.Guest(ctx, t.store); err != nil {
		return err
	} else if guest {
		limit = maxGuestProducts
	}
	n, err := catalog.Count(ctx, tx, t.store)
	if err == nil && n >= limit {
		err = fmt.Errorf("%w: katalog penuh, maksimal %d produk", domain.ErrInvalidState, limit)
	}
	return err
}

func (t *tenant) addProduct(ctx context.Context, tx *sql.Tx, s catalog.SKU) (int64, error) {
	if err := t.freeCode(ctx, tx, s); err != nil {
		return 0, err
	}
	id, err := catalog.Add(ctx, tx, t.store, s)
	if err != nil {
		return 0, err
	}
	return id, catalog.Map(ctx, tx, t.store, id, t.mappings(s))
}

func (t *tenant) updateProduct(ctx context.Context, tx *sql.Tx, s catalog.SKU) error {
	if err := t.freeCode(ctx, tx, s); err != nil {
		return err
	}
	held, err := deals.Held(ctx, tx, t.store, s.ID)
	if err != nil {
		return err
	}
	if s.Kind != catalog.Service && s.Physical < held {
		return fmt.Errorf("%w: %d unit sudah dijanjikan ke buyer, stok tidak bisa kurang dari itu", domain.ErrInvalidState, held)
	}
	if err := catalog.Update(ctx, tx, t.store, s); err != nil {
		return err
	}
	return catalog.Map(ctx, tx, t.store, s.ID, t.mappings(s))
}

// mappings adalah kanal tempat produk dijual. Hanya barang yang stoknya
// disamakan. Di production belum ada kanal.
func (t *tenant) mappings(s catalog.SKU) []catalog.Mapping {
	if s.Kind != catalog.Goods || !t.app.env.Simulated() {
		return nil
	}
	return demo.Mappings(s.Code)
}

func (t *tenant) freeCode(ctx context.Context, tx *sql.Tx, s catalog.SKU) error {
	id, err := catalog.FindCode(ctx, tx, t.store, s.Code)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && id == s.ID) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: kode %s sudah dipakai produk lain", domain.ErrInvalidState, s.Code)
}

type importRow struct {
	Row     int    `json:"row"` // urutan di permintaan, mulai dari 1
	Code    string `json:"code"`
	Name    string `json:"name"`
	Action  string `json:"action"` // create, update, atau error
	Message string `json:"message"`
}

type importResult struct {
	Created int         `json:"created"`
	Updated int         `json:"updated"`
	Failed  int         `json:"failed"`
	Rows    []importRow `json:"rows"`
}

var errDryRun = errors.New("hanya pratinjau")

// importProducts membuat produk baru dan memperbarui yang kodenya sudah ada.
// Baris yang salah dilewati dan dilaporkan. Pratinjau menjalankan langkah yang
// sama lalu membatalkannya, jadi hasilnya sama dengan impor sungguhan.
func (t *tenant) importProducts(r *http.Request, rows []catalog.Draft, dry bool) (any, error) {
	ctx := context.WithoutCancel(r.Context())
	var res importResult
	var changed []int64
	run := func() error {
		return database.Tx(ctx, t.app.db, func(tx *sql.Tx) (err error) {
			if res, changed, err = t.importIn(ctx, tx, rows); err == nil && dry {
				err = errDryRun
			}
			return err
		})
	}
	if dry {
		if err := t.engine.Exclusive(run); !errors.Is(err, errDryRun) {
			return nil, err
		}
		return res, nil
	}
	_, err := t.engine.Do(ctx, "owner", "products_imported", map[string]int{"rows": len(rows)}, func(ctx context.Context) (any, error) {
		if err := run(); err != nil {
			return nil, err
		}
		for _, id := range changed {
			if _, err := t.ledger.Promote(ctx, id); err != nil {
				return nil, err
			}
		}
		return map[string]int{"created": res.Created, "updated": res.Updated, "failed": res.Failed}, nil
	})
	return res, err
}

func (t *tenant) importIn(ctx context.Context, tx *sql.Tx, rows []catalog.Draft) (res importResult, changed []int64, err error) {
	def, err := catalog.LoadDefaults(ctx, tx, t.store)
	if err != nil {
		return res, nil, err
	}
	seen := map[string]bool{}
	for i, d := range rows {
		row := importRow{Row: i + 1}
		if d.Code != nil {
			row.Code = strings.TrimSpace(*d.Code)
		}
		if d.Name != nil {
			row.Name = strings.TrimSpace(*d.Name)
		}
		id, action, err := t.importOne(ctx, tx, d, row.Code, def, seen)
		switch {
		case errors.Is(err, domain.ErrInvalidInput), errors.Is(err, domain.ErrInvalidState):
			// Kedua error ini muncul sebelum ada yang ditulis, jadi transaksinya tetap bersih.
			row.Action, row.Message = "error", reason(err)
			res.Failed++
		case err != nil:
			return res, nil, err
		case action == "create":
			row.Action = action
			res.Created++
		default:
			row.Action = action
			res.Updated++
			changed = append(changed, id)
		}
		res.Rows = append(res.Rows, row)
	}
	return res, changed, nil
}

func (t *tenant) importOne(ctx context.Context, tx *sql.Tx, d catalog.Draft, code string, def catalog.Defaults, seen map[string]bool) (int64, string, error) {
	key := strings.ToLower(code)
	if seen[key] && code != "" {
		return 0, "", fmt.Errorf("%w: kode %s sudah dipakai baris lain di berkas ini", domain.ErrInvalidInput, code)
	}
	seen[key] = true
	id, err := catalog.FindCode(ctx, tx, t.store, code)
	if errors.Is(err, domain.ErrNotFound) {
		s, err := d.New(def)
		if err != nil {
			return 0, "", err
		}
		if err := t.room(ctx, tx); err != nil {
			return 0, "", err
		}
		id, err = t.addProduct(ctx, tx, s)
		return id, "create", err
	}
	if err != nil {
		return 0, "", err
	}
	s, err := catalog.Load(ctx, tx, t.store, id)
	if err != nil {
		return 0, "", err
	}
	if s, err = d.Apply(s); err != nil {
		return 0, "", err
	}
	return id, "update", t.updateProduct(ctx, tx, s)
}

// reason membuang awalan umum, karena pesannya tampil di samping barisnya.
func reason(err error) string {
	s := err.Error()
	for _, e := range []error{domain.ErrInvalidInput, domain.ErrInvalidState} {
		s = strings.TrimPrefix(s, e.Error()+": ")
	}
	return s
}

func (t *tenant) savePhoto(r *http.Request, id int64, data []byte) (any, error) {
	guest, err := t.app.identity.Guest(r.Context(), t.store)
	if err != nil {
		return nil, err
	}
	if err := t.catalog.SavePhoto(r.Context(), id, data, guest); err != nil {
		return nil, err
	}
	return t.state(r.Context())
}
