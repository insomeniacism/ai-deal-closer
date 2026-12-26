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
	Auth   Access = "auth"   // membuka atau menutup sesi, dengan batas percobaan
	Owner  Access = "owner"  // data dan keputusan toko; wajib punya sesi
	Signed Access = "signed" // sistem luar dengan X-Signature
	Token  Access = "token"  // buyer yang memegang tautan invoice; tokennya rahasia
	Demo   Access = "demo"   // simulator; wajib punya sesi, tidak pernah dipasang di production
)

type Route struct {
	Method, Path string
	Access       Access
	Handler      http.HandlerFunc
}

func (r Route) Pattern() string { return r.Method + " " + r.Path }

// Act menjalankan aksi manusia atau sistem luar, membiarkan agen menanggapi,
// lalu mengembalikan state terbaru.
type Act func(r *http.Request, actor, action string, args any, f func(context.Context) (any, error)) (any, error)

var (
	ErrSignature = errors.New("tanda tangan webhook tidak valid")
	ErrLogin     = errors.New("sesi habis, silakan masuk lagi")
	ErrBadLogin  = errors.New("email atau password salah")
	ErrClosed    = errors.New("pendaftaran belum dibuka")
	// ErrRateLimited dipakai semua pembatas, termasuk kapasitas demo.
	ErrRateLimited = errors.New("terlalu banyak permintaan, coba lagi nanti")
	errCrossSite   = errors.New("permintaan dari situs lain ditolak")
	errNoRoute     = errors.New("alamat tidak ditemukan")
)

// OK adalah jawaban untuk aksi tanpa data.
var OK = map[string]bool{"ok": true}

// Mount memasang semua rute. allow memutuskan akses tiap permintaan dan
// mengembalikan context yang dibawa ke handler.
func Mount(routes []Route, allow func(*http.Request, Access) (context.Context, error)) http.Handler {
	mux := http.NewServeMux()
	for _, rt := range routes {
		mux.HandleFunc(rt.Pattern(), func(w http.ResponseWriter, r *http.Request) {
			ctx, err := allow(r, rt.Access)
			if err != nil {
				WriteError(w, r, err)
				return
			}
			rt.Handler(w, r.WithContext(ctx))
		})
	}
	missing := func(w http.ResponseWriter, r *http.Request) { WriteError(w, r, errNoRoute) }
	mux.HandleFunc("/", missing)
	mux.HandleFunc("GET /api/", missing) // bukan halaman dashboard
	// Menolak POST lintas situs dari browser; webhook server tidak terpengaruh.
	guard := http.NewCrossOriginProtection()
	guard.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { WriteError(w, r, errCrossSite) }))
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
			WriteError(w, r, err)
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
	{ErrBadLogin, http.StatusUnauthorized, "invalid_login"},
	{ErrRateLimited, http.StatusTooManyRequests, "rate_limited"},
	{ErrClosed, http.StatusForbidden, "register_closed"},
	{errCrossSite, http.StatusForbidden, "cross_site"},
	{errNoRoute, http.StatusNotFound, "not_found"},
	{domain.ErrInvalidInput, http.StatusBadRequest, "invalid_input"},
	{domain.ErrNotFound, http.StatusNotFound, "not_found"},
	{domain.ErrInvalidState, http.StatusConflict, "invalid_state"},
	{domain.ErrInsufficientStock, http.StatusConflict, "insufficient_stock"},
	{domain.ErrOutsideMandate, http.StatusConflict, "outside_mandate"},
}

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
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

func ReadJSON(r *http.Request, v any) error { return ReadLargeJSON(r, v, maxBody) }

// ReadLargeJSON adalah ReadJSON dengan batas ukuran sendiri, untuk impor dan foto.
func ReadLargeJSON(r *http.Request, v any, limit int64) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, limit)).Decode(v); err != nil {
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
