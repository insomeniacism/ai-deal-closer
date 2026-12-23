package web

import (
	"net/http/httptest"
	"testing"
)

func TestHandler(t *testing.T) {
	for path, want := range map[string][]int{
		"/":           {200, 503}, // 503 bila dashboard belum dibangun
		"/assets/":    {404},
		"/tidak-ada":  {404},
		"/../go.mod":  {404, 400},
		"/assets/x.y": {404},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		r.URL.Path = path
		Handler().ServeHTTP(w, r)
		ok := false
		for _, c := range want {
			ok = ok || w.Code == c
		}
		if !ok {
			t.Errorf("%s: %d, mau %v", path, w.Code, want)
		}
	}
}
