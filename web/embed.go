// Package web menyematkan hasil build dashboard ke binary.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// Page melayani halaman dashboard di alamat lain, mis. invoice buyer.
func Page(w http.ResponseWriter, r *http.Request) {
	r2 := r.Clone(r.Context())
	r2.URL.Path = "/"
	w.Header().Set("Referrer-Policy", "no-referrer") // alamatnya memuat token
	w.Header().Set("X-Robots-Tag", "noindex")        // invoice buyer tidak untuk mesin pencari
	Handler().ServeHTTP(w, r2)
}

// Handler melayani dashboard. Tanpa `npm run build`, yang tampil hanya petunjuk.
func Handler() http.Handler {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // path tetap, tidak mungkin salah saat berjalan
	}
	server := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-cache")
		if r.URL.Path == "/" {
			if _, err := fs.Stat(files, "index.html"); err != nil {
				http.Error(w, "Dashboard belum dibangun. Jalankan: cd web && npm ci && npm run build, lalu build ulang server.", http.StatusServiceUnavailable)
				return
			}
		} else if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r) // tanpa daftar isi folder
			return
		} else if strings.HasPrefix(r.URL.Path, "/assets/") {
			if _, err := fs.Stat(files, r.URL.Path[1:]); err == nil {
				h.Set("Cache-Control", "public, max-age=31536000, immutable") // nama file memuat hash
			}
		}
		server.ServeHTTP(w, r)
	})
}
