package catalog

import (
	"fmt"
	"net/http"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/platform/httpapi"
)

// HTTP menerima produk dan batas agen dari owner.
type HTTP struct {
	Catalog *Store
	// Save membuat produk (id 0) atau memperbaruinya.
	Save func(r *http.Request, id int64, d Draft) (any, error)
	// Import menyimpan banyak produk sekaligus; dry hanya memeriksa.
	Import       func(r *http.Request, rows []Draft, dry bool) (any, error)
	Archive      func(r *http.Request, id int64, archived bool) (any, error)
	SavePhoto    func(r *http.Request, id int64, data []byte) (any, error)
	SaveDefaults func(*http.Request, Defaults) (any, error)
}

func (h HTTP) Routes() []httpapi.Route {
	return []httpapi.Route{
		{Method: "POST", Path: "/api/products", Access: httpapi.Owner, Handler: httpapi.Handle(h.create)},
		{Method: "POST", Path: "/api/products/import", Access: httpapi.Owner, Handler: httpapi.Handle(h.importRows)},
		{Method: "POST", Path: "/api/products/{id}", Access: httpapi.Owner, Handler: httpapi.Handle(h.update)},
		{Method: "POST", Path: "/api/products/{id}/archive", Access: httpapi.Owner, Handler: httpapi.Handle(h.archive)},
		{Method: "GET", Path: "/api/products/{id}/photo", Access: httpapi.Owner, Handler: h.photo},
		{Method: "POST", Path: "/api/products/{id}/photo", Access: httpapi.Owner, Handler: httpapi.Handle(h.savePhoto)},
		{Method: "POST", Path: "/api/settings/limits", Access: httpapi.Owner, Handler: httpapi.Handle(h.saveDefaults)},
	}
}

func (h HTTP) create(r *http.Request) (any, error) {
	var d Draft
	if err := httpapi.ReadJSON(r, &d); err != nil {
		return nil, err
	}
	return h.Save(r, 0, d)
}

func (h HTTP) update(r *http.Request) (any, error) {
	id, err := httpapi.PathID(r)
	if err != nil {
		return nil, err
	}
	var d Draft
	if err := httpapi.ReadJSON(r, &d); err != nil {
		return nil, err
	}
	return h.Save(r, id, d)
}

// MaxImport adalah batas baris satu kali impor.
const MaxImport = 1000

func (h HTTP) importRows(r *http.Request) (any, error) {
	var in struct {
		DryRun bool    `json:"dry_run"`
		Rows   []Draft `json:"rows"`
	}
	if err := httpapi.ReadLargeJSON(r, &in, 4<<20); err != nil {
		return nil, err
	}
	if len(in.Rows) == 0 || len(in.Rows) > MaxImport {
		return nil, fmt.Errorf("%w: sekali impor 1 sampai 1.000 baris", domain.ErrInvalidInput)
	}
	return h.Import(r, in.Rows, in.DryRun)
}

func (h HTTP) archive(r *http.Request) (any, error) {
	id, err := httpapi.PathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Archived *bool `json:"archived"`
	}
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	if in.Archived == nil {
		return nil, fmt.Errorf("%w: archived wajib diisi", domain.ErrInvalidInput)
	}
	return h.Archive(r, id, *in.Archived)
}

func (h HTTP) savePhoto(r *http.Request) (any, error) {
	id, err := httpapi.PathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Data []byte `json:"data"` // base64; kosong untuk menghapus
	}
	if err := httpapi.ReadLargeJSON(r, &in, maxPhoto*2); err != nil {
		return nil, err
	}
	return h.SavePhoto(r, id, in.Data)
}
