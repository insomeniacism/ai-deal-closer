package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const attemptTimeout = 25 * time.Second

// Attempt adalah satu percobaan ke satu model, untuk jejak audit.
type Attempt struct {
	Model string `json:"model"`
	MS    int64  `json:"ms"`
	Error string `json:"error,omitempty"`
}

// Router mencoba model berurutan sampai ada yang menjawab. Model, kunci, atau
// provider yang bermasalah diistirahatkan sesuai jenis errornya.
type Router struct {
	providers []Provider
	fallback  Model // dipakai bila semua provider gagal; boleh nil
	perHour   int   // batas permintaan per jam; 0 berarti tanpa batas
	timeout   time.Duration
	now       func() time.Time

	mu       sync.Mutex
	cooldown map[string]time.Time
	window   time.Time
	used     int
}

func NewRouter(ps []Provider, fallback Model, perHour int) *Router {
	return &Router{providers: ps, fallback: fallback, perHour: perHour, timeout: attemptTimeout,
		now: time.Now, cooldown: map[string]time.Time{}}
}

func (r *Router) Name() string {
	var names []string
	for _, p := range r.providers {
		names = append(names, p.Name)
	}
	if r.fallback != nil {
		names = append(names, r.fallback.Name())
	}
	return strings.Join(names, " > ")
}

func (r *Router) Generate(ctx context.Context, req Request) (Message, error) {
	var attempts []Attempt
	var errs []error
	for _, p := range r.providers {
	models:
		for _, model := range p.Models {
			for i, key := range p.Keys {
				keyID := fmt.Sprintf("%s#%d", p.Name, i)
				modelID := p.Name + "/" + model
				if r.resting(keyID, modelID, modelID+keyID) {
					continue
				}
				if !r.spend() {
					errs = append(errs, errors.New("batas pemakaian LLM per jam tercapai"))
					return r.useFallback(ctx, req, attempts, errs)
				}
				start := r.now()
				actx, cancel := context.WithTimeout(ctx, r.timeout)
				m, err := p.generate(actx, model, key, req)
				timedOut := errors.Is(actx.Err(), context.DeadlineExceeded)
				cancel()
				a := Attempt{Model: modelID, MS: r.now().Sub(start).Milliseconds()}
				if err == nil {
					m.Provider, m.Model = p.Name, modelID
					m.Attempts = append(attempts, a)
					return m, nil
				}
				a.Error = err.Error()
				attempts = append(attempts, a)
				errs = append(errs, fmt.Errorf("%s: %w", modelID, err))
				if ctx.Err() != nil {
					return r.useFallback(ctx, req, attempts, errs)
				}
				var se *StatusError
				switch {
				case timedOut:
					r.rest(modelID, 5*time.Minute)
					continue models
				case !errors.As(err, &se):
					continue models // jaringan atau jawaban kosong: coba model lain, tanpa hukuman
				case se.Code == 401 || se.Code == 403:
					r.rest(keyID, 10*time.Minute)
				case se.Code == 402:
					r.rest(keyID, time.Hour)
				case se.Code == 429:
					wait := 35 * time.Second
					if se.RetryAfter > 0 {
						wait = min(se.RetryAfter, time.Hour)
					}
					r.rest(modelID+keyID, wait)
				case se.Code == 404: // NVIDIA kadang menjawab 404 sesaat untuk model yang masih ada
					r.rest(modelID, 5*time.Minute)
					continue models
				case se.Code == 410:
					r.rest(modelID, time.Hour)
					continue models
				case se.Code >= 500:
					r.rest(modelID, 30*time.Second)
					continue models
				default: // 400 dan sejenisnya: model ini tidak cocok dengan permintaannya
					continue models
				}
			}
		}
	}
	return r.useFallback(ctx, req, attempts, errs)
}

func (r *Router) useFallback(ctx context.Context, req Request, attempts []Attempt, errs []error) (Message, error) {
	if r.fallback == nil {
		return Message{Attempts: attempts}, errors.Join(append(errs, errors.New("semua model gagal atau sedang diistirahatkan"))...)
	}
	// Konteks asal mungkin sudah habis waktunya; fallback tidak memakai jaringan.
	m, err := r.fallback.Generate(context.WithoutCancel(ctx), req)
	m.Provider, m.Model = r.fallback.Name(), r.fallback.Name()
	m.Attempts = attempts
	return m, err
}

func (r *Router) resting(ids ...string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		if r.now().Before(r.cooldown[id]) {
			return true
		}
	}
	return false
}

func (r *Router) rest(id string, d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cooldown[id] = r.now().Add(d)
}

func (r *Router) spend() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if now := r.now(); now.Sub(r.window) >= time.Hour {
		r.window, r.used = now, 0
	}
	if r.perHour > 0 && r.used >= r.perHour {
		return false
	}
	r.used++
	return true
}
