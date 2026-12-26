package catalog

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/database"
	"ai-deal-closer/internal/platform/httpapi"
)

// Foto dikecilkan di browser sebelum dikirim, jadi batas ini longgar untuk foto
// biasa. Toko demo dibuka siapa saja, jadi jatahnya kecil.
const (
	maxPhoto       = 400 << 10
	maxPhotos      = 100 << 20
	maxGuestPhotos = 4 << 20
)

// SavePhoto mengganti foto produk. data kosong menghapusnya.
func (s *Store) SavePhoto(ctx context.Context, skuID int64, data []byte, guest bool) error {
	if len(data) == 0 {
		_, err := s.db.ExecContext(ctx, `DELETE FROM product_photos WHERE sku_id = ? AND store_id = ?`, skuID, s.id)
		return err
	}
	mime := http.DetectContentType(data)
	if len(data) > maxPhoto || !slices.Contains([]string{"image/jpeg", "image/png", "image/webp"}, mime) {
		return fmt.Errorf("%w: foto harus JPG, PNG, atau WebP, maksimal 400 KB", domain.ErrInvalidInput)
	}
	if _, err := s.Load(ctx, skuID); err != nil {
		return err
	}
	var used int
	if err := s.db.QueryRowContext(ctx, `SELECT coalesce(sum(length(data)), 0) FROM product_photos WHERE store_id = ? AND sku_id <> ?`, s.id, skuID).Scan(&used); err != nil {
		return err
	}
	limit := maxPhotos
	if guest {
		limit = maxGuestPhotos
	}
	if used+len(data) > limit {
		return fmt.Errorf("%w: ruang foto toko ini sudah penuh", domain.ErrInvalidState)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO product_photos (store_id, sku_id, mime, data, updated_at) VALUES (?,?,?,?,unixepoch('subsec') * 1000)
		ON CONFLICT (sku_id) DO UPDATE SET mime = excluded.mime, data = excluded.data, updated_at = excluded.updated_at`, s.id, skuID, mime, data)
	return err
}

func (h HTTP) photo(w http.ResponseWriter, r *http.Request) {
	id, err := httpapi.PathID(r)
	var mime string
	var data []byte
	if err == nil {
		err = database.One(r.Context(), h.Catalog.db, []any{&mime, &data}, `SELECT mime, data FROM product_photos WHERE sku_id = ? AND store_id = ?`, id, h.Catalog.id)
	}
	if err != nil {
		httpapi.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable") // alamatnya berganti tiap foto diganti
	_, _ = w.Write(data)
}
