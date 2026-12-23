package config

import (
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	for _, c := range []struct {
		name, problem string
		env           map[string]string
	}{
		{"bawaan", "", nil},
		{"demo", "", map[string]string{"APP_ENV": "demo"}},
		{"mode salah ketik", "APP_ENV", map[string]string{"APP_ENV": "prod"}},
		{"production tanpa secret", "PAYMENT_WEBHOOK_SECRET", map[string]string{"APP_ENV": "production"}},
		{"production lengkap", "", map[string]string{"APP_ENV": "production", "PAYMENT_WEBHOOK_SECRET": "x"}},
		{"port salah", "PORT", map[string]string{"PORT": "abc"}},
		{"kuota salah", "LLM_MAX_CALLS_PER_HOUR", map[string]string{"LLM_MAX_CALLS_PER_HOUR": "-1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Load(func(k string) string { return c.env[k] })
			if c.problem == "" && err != nil || c.problem != "" && (err == nil || !strings.Contains(err.Error(), c.problem)) {
				t.Fatalf("error %v, mau yang menyebut %q", err, c.problem)
			}
		})
	}
	if c, _ := Load(func(string) string { return "" }); c.Env != Development || c.Port != "8080" || c.LLMCallsPerHour != 300 {
		t.Fatalf("nilai bawaan %+v", c)
	}
}
