package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fixed struct{}

func (fixed) Name() string { return "cadangan" }
func (fixed) Generate(context.Context, Request) (Message, error) {
	return Message{Text: "dari cadangan"}, nil
}

const okText = `{"choices":[{"message":{"content":"<think>rahasia</think> Halo"},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"completion_tokens":3}}`

// fake menjawab per "model|kunci" dan mencatat urutan panggilan.
func fake(t *testing.T, answer func(model, key string, w http.ResponseWriter)) (url string, seen *[]string, last *string) {
	seen, last = &[]string{}, new(string)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var in struct{ Model string }
		_ = json.Unmarshal(b, &in)
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		*seen = append(*seen, in.Model+"|"+key)
		*last = string(b)
		answer(in.Model, key, w)
	}))
	t.Cleanup(ts.Close)
	return ts.URL, seen, last
}

func TestFailoverDanMasaIstirahat(t *testing.T) {
	url, seen, _ := fake(t, func(model, key string, w http.ResponseWriter) {
		switch {
		case key == "mati":
			w.WriteHeader(401)
		case model == "penuh":
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(429)
		case model == "hilang":
			w.WriteHeader(404)
		case model == "kosong":
			io.WriteString(w, `{"choices":[{"message":{"content":""},"finish_reason":"stop"}]}`)
		default:
			io.WriteString(w, okText)
		}
	})
	now := time.Now()
	r := NewRouter([]Provider{
		{Name: "a", BaseURL: url, Keys: []string{"mati", "k1"}, Models: []string{"penuh", "hilang", "kosong"}},
		{Name: "b", BaseURL: url, Keys: []string{"k2"}, Models: []string{"sehat"}},
	}, fixed{}, 0)
	r.now = func() time.Time { return now }

	ask := func(want string) Message {
		t.Helper()
		*seen = nil
		m, err := r.Generate(t.Context(), Request{System: "s", Messages: []Message{{Role: User, Text: "hai"}}})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(*seen, " "); got != want {
			t.Fatalf("urutan %q, mau %q", got, want)
		}
		return m
	}
	m := ask("penuh|mati penuh|k1 hilang|k1 kosong|k1 sehat|k2")
	if m.Text != "Halo" || m.Model != "b/sehat" || m.TokensIn != 7 || len(m.Attempts) != 5 {
		t.Fatalf("%+v", m)
	}
	ask("kosong|k1 sehat|k2")
	now = now.Add(2 * time.Minute)
	ask("penuh|k1 kosong|k1 sehat|k2")
	now = now.Add(2 * time.Hour)
	ask("penuh|mati penuh|k1 hilang|k1 kosong|k1 sehat|k2")
}

func TestTimeoutDanBatasPemakaianMemakaiCadangan(t *testing.T) {
	url, _, _ := fake(t, func(_, _ string, w http.ResponseWriter) {
		time.Sleep(200 * time.Millisecond)
		io.WriteString(w, okText)
	})
	r := NewRouter([]Provider{{Name: "a", BaseURL: url, Keys: []string{"k"}, Models: []string{"lambat"}}}, fixed{}, 0)
	r.timeout = 30 * time.Millisecond
	if m, err := r.Generate(t.Context(), Request{}); err != nil || m.Model != "cadangan" || len(m.Attempts) != 1 {
		t.Fatalf("%+v %v", m, err)
	}
	if !r.resting("a/lambat") {
		t.Error("model lambat harus diistirahatkan")
	}

	url, seen, _ := fake(t, func(_, _ string, w http.ResponseWriter) { io.WriteString(w, okText) })
	r = NewRouter([]Provider{{Name: "a", BaseURL: url, Keys: []string{"k"}, Models: []string{"cepat"}}}, fixed{}, 2)
	for range 3 {
		if _, err := r.Generate(t.Context(), Request{}); err != nil {
			t.Fatal(err)
		}
	}
	if len(*seen) != 2 {
		t.Errorf("%d permintaan, batasnya 2", len(*seen))
	}
}

func TestErrorTidakMembocorkanKunci(t *testing.T) {
	url, _, _ := fake(t, func(_, key string, w http.ResponseWriter) {
		w.WriteHeader(400)
		io.WriteString(w, "bad key "+key)
	})
	_, err := NewRouter([]Provider{{Name: "a", BaseURL: url, Keys: []string{"sangat-rahasia"}, Models: []string{"m"}}}, nil, 0).
		Generate(t.Context(), Request{})
	if err == nil || strings.Contains(err.Error(), "sangat-rahasia") {
		t.Fatal(err)
	}
}

func TestToolCallDanPindahProvider(t *testing.T) {
	const reply = `{"choices":[{"message":{"content":null,"tool_calls":[
		{"id":"1","type":"function","function":{"name":"a","arguments":"{\"x\":1}"},"extra_content":{"google":{"thought_signature":"TTD"}}},
		{"id":"2","type":"function","function":{"name":"b","arguments":{"y":2}}},
		{"id":"3","type":"function","function":{"name":"c","arguments":"{rusak"}},
		{"id":"4","type":"function","function":{"name":"d","arguments":""}}]},"finish_reason":"tool_calls"}]}`
	url, _, last := fake(t, func(_, _ string, w http.ResponseWriter) { io.WriteString(w, reply) })
	gen := func(name string, ms []Message) Message {
		t.Helper()
		m, err := NewRouter([]Provider{{Name: name, BaseURL: url, Keys: []string{"k"}, Models: []string{"m"}}}, nil, 0).
			Generate(t.Context(), Request{Messages: ms, Tools: []ToolDef{{Name: "a", Parameters: json.RawMessage(`{}`)}}})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := gen("gemini", nil)
	var args []string
	for _, c := range m.Calls {
		args = append(args, string(c.Args))
	}
	if got := strings.Join(args, " "); got != `{"x":1} {"y":2} "{rusak" {}` {
		t.Fatalf("argumen %s", got)
	}

	gen("gemini", []Message{m})
	if !strings.Contains(*last, `"thought_signature":"TTD"`) || strings.Contains(*last, foreignSignature) {
		t.Error("signature Gemini sendiri harus dikirim balik apa adanya")
	}
	gen("nvidia", []Message{m})
	if strings.Contains(*last, "extra_content") {
		t.Error("signature Gemini tidak boleh dikirim ke provider lain")
	}
	m.Provider = "nvidia"
	gen("gemini", []Message{m})
	if strings.Contains(*last, "TTD") || strings.Count(*last, foreignSignature) != 1 {
		t.Errorf("riwayat provider lain: %s", *last)
	}
}

func TestKonfigurasiProvider(t *testing.T) {
	env := map[string]string{"NVIDIA_API_KEY": "a, b", "GEMINI_API_KEY": "g", "GEMINI_MODELS": "x,y"}
	ps, err := ProvidersFromEnv(func(k string) string { return env[k] })
	if err != nil || len(ps) != 2 || ps[0].Name != "nvidia" || len(ps[0].Keys) != 2 || strings.Join(ps[1].Models, ",") != "x,y" {
		t.Fatalf("%+v %v", ps, err)
	}
	env["AI_PROVIDERS"] = "gemini,nvidia"
	if ps, _ = ProvidersFromEnv(func(k string) string { return env[k] }); ps[0].Name != "gemini" {
		t.Error("urutan AI_PROVIDERS diabaikan")
	}
	env["AI_PROVIDERS"] = "nvida"
	if _, err = ProvidersFromEnv(func(k string) string { return env[k] }); err == nil {
		t.Error("salah ketik nama provider harus ditolak")
	}
}

func TestProviderLokal(t *testing.T) {
	env := map[string]string{"LOKAL_API_KEY": "k", "LOKAL_BASE_URL": "http://localhost:1/v1/", "LOKAL_MODELS": "a,b"}
	ps, err := ProvidersFromEnv(func(k string) string { return env[k] })
	if err != nil || len(ps) != 1 || ps[0].BaseURL != "http://localhost:1/v1" || len(ps[0].Models) != 2 {
		t.Fatalf("provider lokal: %+v, %v", ps, err)
	}
	delete(env, "LOKAL_MODELS")
	if _, err := ProvidersFromEnv(func(k string) string { return env[k] }); err == nil {
		t.Fatal("tanpa model harus ditolak")
	}
}
