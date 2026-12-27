package llm

import (
	"cmp"
	"fmt"
	"strings"
)

// Urutan bawaan mengikuti Kokoa: Nemotron di NVIDIA lebih dulu, lalu model yang
// sama lewat OpenRouter, baru keluarga model lain.
const defaultOrder = "nvidia,openrouter,gemini,groq,cerebras,lokal"

var catalog = map[string]Provider{
	"nvidia": {
		BaseURL: "https://integrate.api.nvidia.com/v1",
		Models:  []string{"nvidia/nemotron-3.5-super-vl-120b-a12b", "nvidia/nemotron-3-ultra-550b-a55b", "nvidia/nemotron-3.5-lightning-30b-a3b"},
		// Tanpa thinking: balasan chat perlu cepat, dan angka dihitung server.
		Extra: map[string]any{"chat_template_kwargs": map[string]any{"enable_thinking": false}},
	},
	"openrouter": {
		BaseURL: "https://openrouter.ai/api/v1",
		Models:  []string{"nvidia/nemotron-3.5-super-vl:free", "google/gemma-4-31b-it:free", "openrouter/free"},
	},
	"gemini": {
		BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai",
		Models:  []string{"gemini-3.6-flash", "gemini-3.5-flash"},
	},
	"groq": {
		BaseURL: "https://api.groq.com/openai/v1",
		Models:  []string{"openai/gpt-oss-120b", "openai/gpt-oss-20b"},
	},
	"cerebras": {
		BaseURL: "https://api.cerebras.ai/v1",
		Models:  []string{"gpt-oss-120b"},
	},
	// Router atau model di komputer sendiri; alamat dan modelnya wajib diisi.
	"lokal": {},
}

// ProvidersFromEnv membaca AI_PROVIDERS (urutan), lalu <NAMA>_API_KEY dan
// <NAMA>_MODELS untuk tiap provider. Keduanya boleh berisi beberapa nilai
// dipisah koma. Provider tanpa kunci dilewati.
func ProvidersFromEnv(getenv func(string) string) ([]Provider, error) {
	var out []Provider
	for _, name := range list(cmp.Or(getenv("AI_PROVIDERS"), defaultOrder)) {
		p, ok := catalog[name]
		if !ok {
			return nil, fmt.Errorf("provider %q di AI_PROVIDERS tidak dikenal", name)
		}
		p.Name = name
		prefix := strings.ToUpper(name)
		if p.Keys = list(getenv(prefix + "_API_KEY")); len(p.Keys) == 0 {
			continue
		}
		if m := list(getenv(prefix + "_MODELS")); len(m) > 0 {
			p.Models = m
		}
		if u := strings.TrimRight(strings.TrimSpace(getenv(prefix+"_BASE_URL")), "/"); u != "" {
			p.BaseURL = u
		}
		if p.BaseURL == "" || len(p.Models) == 0 {
			return nil, fmt.Errorf("isi %s_BASE_URL dan %s_MODELS untuk provider %q", prefix, prefix, name)
		}
		out = append(out, p)
	}
	return out, nil
}

func list(s string) (out []string) {
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
