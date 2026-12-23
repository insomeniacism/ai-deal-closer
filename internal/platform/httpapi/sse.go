package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Hub menyiarkan kejadian ke semua koneksi SSE. Nilai nolnya siap dipakai.
type Hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

func (h *Hub) Send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- b:
		default: // klien lambat memuat ulang lewat /api/state
		}
	}
}

func (h *Hub) subscribe() (chan []byte, func()) {
	c := make(chan []byte, 64)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[chan []byte]struct{}{}
	}
	h.subs[c] = struct{}{}
	return c, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs, c)
	}
}

// Serve mengirim setiap nilai sebagai kejadian bernama event.
func (h *Hub) Serve(event string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		c, cancel := h.subscribe()
		defer cancel()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		fmt.Fprint(w, ": terhubung\n\n")
		ping := time.NewTicker(20 * time.Second)
		defer ping.Stop()
		for {
			if err := rc.Flush(); err != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case b := <-c:
				fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
			case <-ping.C:
				fmt.Fprint(w, ": ping\n\n")
			}
		}
	}
}
