// Package httpapi berisi perangkat HTTP bersama: registry rute, amplop error,
// pembacaan body, dan SSE. Aturan bisnis tetap berada di modul.
package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"

	"ai-deal-closer/internal/domain"
)

// Access adalah klasifikasi wajib setiap rute.
type Access string

const (
	Public Access = "public" // boleh dibuka siapa saja
	Owner  Access = "owner"  // data dan keputusan toko
	Signed Access = "signed" // sistem luar dengan X-Signature
	Demo   Access = "demo"   // simulator; tidak pernah dipasang di production
)

type Route struct {
	Method, Path string
	Access       Access
	Handler      http.HandlerFunc
}

func (r Route) Pattern() string { return r.Method + " " + r.Path }

// Act menjalankan aksi manusia atau sistem luar, membiarkan agen menanggapi,
// lalu mengembalikan state terbaru. f menerima SKU aktif.
type Act func(r *http.Request, actor, action string, args any, f func(ctx context.Context, skuID int64) (any, error)) (any, error)

var (
	ErrSignature = errors.New("tanda tangan webhook tidak valid")
	ErrLogin     = errors.New("perlu login owner")
	errCrossSite = errors.New("permintaan dari situs lain ditolak")
	errNoRoute   = errors.New("alamat tidak ditemukan")
)

// Mount memasang semua rute. allow memutuskan akses tiap permintaan.
func Mount(routes []Route, allow func(*http.Request, Access) error) http.Handler {
	mux := http.NewServeMux()
	for _, rt := range routes {
		mux.HandleFunc(rt.Pattern(), func(w http.ResponseWriter, r *http.Request) {
			if err := allow(r, rt.Access); err != nil {
				writeError(w, r, err)
				return
			}
			rt.Handler(w, r)
		})
	}
	missing := func(w http.ResponseWriter, r *http.Request) { writeError(w, r, errNoRoute) }
	mux.HandleFunc("/", missing)
	mux.HandleFunc("GET /api/", missing) // bukan halaman dashboard
	// Menolak POST lintas situs dari browser; webhook server tidak terpengaruh.
	guard := http.NewCrossOriginProtection()
	guard.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeError(w, r, errCrossSite) }))
	next := guard.Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := rand.Text()[:12]
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestKey{}, id)))
	})
}

type requestKey struct{}

// Handle mengubah fungsi menjadi handler JSON.
func Handle(f func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := f(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	}
}

// Error adalah bentuk semua jawaban gagal.
type Error struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

var statuses = []struct {
	err    error
	status int
	code   string
}{
	{ErrSignature, http.StatusUnauthorized, "invalid_signature"},
	{ErrLogin, http.StatusUnauthorized, "login_required"},
	{errCrossSite, http.StatusForbidden, "cross_site"},
	{errNoRoute, http.StatusNotFound, "not_found"},
	{domain.ErrInvalidInput, http.StatusBadRequest, "invalid_input"},
	{domain.ErrNotFound, http.StatusNotFound, "not_found"},
	{domain.ErrInvalidState, http.StatusConflict, "invalid_state"},
	{domain.ErrInsufficientStock, http.StatusConflict, "insufficient_stock"},
	{domain.ErrOutsideMandate, http.StatusConflict, "outside_mandate"},
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	id, _ := r.Context().Value(requestKey{}).(string)
	for _, s := range statuses {
		if errors.Is(err, s.err) {
			writeJSON(w, s.status, Error{s.code, err.Error(), id})
			return
		}
	}
	log.Printf("%s %s [%s]: %v", r.Method, r.Pattern, id, err) // pola rute, karena path bisa memuat token bayar
	writeJSON(w, http.StatusInternalServerError, Error{"internal", "terjadi kesalahan di server", id})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

const maxBody = 1 << 16

func ReadJSON(r *http.Request, v any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(v); err != nil {
		return fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}
	return nil
}

// ReadSigned membaca body bertanda tangan: header X-Signature berisi hex
// HMAC-SHA256 dari body mentah.
func ReadSigned(r *http.Request, secret []byte, v any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		return err
	}
	sig, err := hex.DecodeString(r.Header.Get("X-Signature"))
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	if err != nil || !hmac.Equal(sig, mac.Sum(nil)) {
		return ErrSignature
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}
	return nil
}

func PathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: id", domain.ErrInvalidInput)
	}
	return id, nil
}
