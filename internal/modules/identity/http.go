package identity

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ai-deal-closer/internal/platform/httpapi"
)

const cookieName = "deal_session"

// HTTP melayani login dan sesi.
type HTTP struct {
	Service   *Service
	Guests    bool   // pengunjung boleh membuat toko demo
	Live      bool   // kanal sungguhan bisa disambungkan
	PublicURL string // alamat yang bisa dibuka buyer dan Meta
	Gateway   bool   // pembayaran lewat DOKU, bukan simulasi
	Secure    bool   // cookie selalu Secure; bila false, mengikuti skema permintaan
	ClientIP  func(*http.Request) string
	Logins    *httpapi.Limiter
	Starts    *httpapi.Limiter
	Register  bool // pendaftaran akun owner lewat web dibuka
}

type sessionView struct {
	StoreID   int64  `json:"store_id"`
	StoreName string `json:"store_name"`
	Email     string `json:"email"`
	Guest     bool   `json:"guest"`
	Simulated bool   `json:"simulated"` // alat uji dan data contoh tersedia
	Live      bool   `json:"live"`      // boleh menyambungkan kanal sungguhan
	PublicURL string `json:"public_url"`
	Gateway   string `json:"gateway"` // doku, atau kosong bila pembayarannya simulasi
}

type registerView struct {
	Open bool `json:"open"`
}

func (h HTTP) Routes() []httpapi.Route {
	out := []httpapi.Route{
		{Method: "GET", Path: "/api/session", Access: httpapi.Owner, Handler: httpapi.Handle(func(r *http.Request) (any, error) {
			return h.view(From(r.Context())), nil
		})},
		{Method: "POST", Path: "/api/login", Access: httpapi.Auth, Handler: h.login},
		{Method: "GET", Path: "/api/register", Access: httpapi.Public, Handler: httpapi.Handle(func(*http.Request) (any, error) {
			return registerView{h.Register}, nil
		})},
		{Method: "POST", Path: "/api/register", Access: httpapi.Auth, Handler: h.register},
		{Method: "POST", Path: "/api/settings/store", Access: httpapi.Owner, Handler: httpapi.Handle(h.rename)},
		{Method: "POST", Path: "/api/settings/password", Access: httpapi.Owner, Handler: httpapi.Handle(h.password)},
		{Method: "POST", Path: "/api/logout", Access: httpapi.Auth, Handler: h.logout},
	}
	if h.Guests {
		out = append(out, httpapi.Route{Method: "POST", Path: "/api/demo/session", Access: httpapi.Auth, Handler: h.startGuest})
	}
	return out
}

func (h HTTP) view(p Principal) sessionView {
	v := sessionView{StoreID: int64(p.Store), StoreName: p.StoreName, Email: p.Email, Guest: p.Guest, Simulated: h.Guests, Live: h.Live && !p.Guest, PublicURL: h.PublicURL}
	if h.Gateway {
		v.Gateway = "doku"
	}
	return v
}

func (h HTTP) rename(r *http.Request) (any, error) {
	var in struct {
		Name string `json:"name"`
	}
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	p := From(r.Context())
	var err error
	p.StoreName, err = h.Service.RenameStore(r.Context(), p.Store, in.Name)
	return h.view(p), err
}

func (h HTTP) password(r *http.Request) (any, error) {
	var in struct {
		Current string `json:"current"`
		Next    string `json:"next"`
	}
	if err := httpapi.ReadJSON(r, &in); err != nil {
		return nil, err
	}
	p := From(r.Context())
	if !h.Logins.Allow(fmt.Sprintf("password:%d", p.UserID)) {
		return nil, httpapi.ErrRateLimited
	}
	return httpapi.OK, h.Service.ChangePassword(r.Context(), p.UserID, token(r), in.Current, in.Next)
}

type principalKey struct{}

// Authorize menaruh pemilik sesi di context, atau gagal dengan ErrLogin.
func (h HTTP) Authorize(r *http.Request) (context.Context, error) {
	p, err := h.Service.Authenticate(r.Context(), token(r))
	return context.WithValue(r.Context(), principalKey{}, p), err
}

// From mengembalikan pemilik sesi. Hanya dipanggil di balik Authorize.
func From(ctx context.Context) Principal { return ctx.Value(principalKey{}).(Principal) }

func token(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func (h HTTP) login(w http.ResponseWriter, r *http.Request) {
	httpapi.Handle(func(r *http.Request) (any, error) {
		var in struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := httpapi.ReadJSON(r, &in); err != nil {
			return nil, err
		}
		if !h.Logins.Allow("ip:"+h.ClientIP(r)) || !h.Logins.Allow("email:"+strings.ToLower(in.Email)) {
			return nil, httpapi.ErrRateLimited
		}
		t, err := h.Service.Login(r.Context(), in.Email, in.Password)
		if err != nil {
			return nil, err
		}
		return h.replace(w, r, t)
	})(w, r)
}

// register membuat akun owner beserta tokonya, lalu langsung masuk.
func (h HTTP) register(w http.ResponseWriter, r *http.Request) {
	httpapi.Handle(func(r *http.Request) (any, error) {
		if !h.Register {
			return nil, httpapi.ErrClosed
		}
		var in struct {
			StoreName string `json:"store_name"`
			Email     string `json:"email"`
			Password  string `json:"password"`
		}
		if err := httpapi.ReadJSON(r, &in); err != nil {
			return nil, err
		}
		if !h.Logins.Allow("register:" + h.ClientIP(r)) {
			return nil, httpapi.ErrRateLimited
		}
		if _, err := h.Service.CreateOwner(r.Context(), in.Email, in.Password, in.StoreName); err != nil {
			return nil, err
		}
		t, err := h.Service.Login(r.Context(), in.Email, in.Password)
		if err != nil {
			return nil, err
		}
		return h.replace(w, r, t)
	})(w, r)
}

func (h HTTP) startGuest(w http.ResponseWriter, r *http.Request) {
	httpapi.Handle(func(r *http.Request) (any, error) {
		if p, err := h.Service.Authenticate(r.Context(), token(r)); err == nil {
			return h.view(p), nil // klik dua kali tidak membuat dua toko
		}
		if !h.Starts.Allow(h.ClientIP(r)) {
			return nil, httpapi.ErrRateLimited
		}
		t, err := h.Service.StartGuest(r.Context())
		if err != nil {
			return nil, err
		}
		return h.replace(w, r, t)
	})(w, r)
}

// replace mengganti sesi lama di browser ini dengan yang baru.
func (h HTTP) replace(w http.ResponseWriter, r *http.Request, t string) (any, error) {
	if old := token(r); old != "" {
		if err := h.Service.Logout(r.Context(), old); err != nil {
			return nil, err
		}
	}
	p, err := h.Service.Authenticate(r.Context(), t)
	if err != nil {
		return nil, err
	}
	h.setCookie(w, r, t, int(SessionTTL/time.Second))
	return h.view(p), nil
}

func (h HTTP) logout(w http.ResponseWriter, r *http.Request) {
	httpapi.Handle(func(r *http.Request) (any, error) {
		if err := h.Service.Logout(r.Context(), token(r)); err != nil {
			return nil, err
		}
		h.setCookie(w, r, "", -1)
		return httpapi.OK, nil
	})(w, r)
}

func (h HTTP) setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: h.Secure || r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"})
}
