// Package config membaca dan memvalidasi konfigurasi proses dari lingkungan.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"strconv"
)

type Env string

const (
	Development Env = "development"
	Demo        Env = "demo"
	Production  Env = "production"
)

// Simulated melaporkan apakah data demo, kanal simulator, dan pembayaran
// sandbox boleh dipasang.
func (e Env) Simulated() bool { return e == Development || e == Demo }

type Config struct {
	Env             Env
	Port            string
	DBPath          string
	WebhookSecret   string // kosong hanya mungkin di luar production
	LLMCallsPerHour int    // 0 berarti tanpa batas
	TrustProxy      bool   // alamat klien dibaca dari X-Forwarded-For
}

// Load gagal pada nilai yang tidak dikenal, supaya salah ketik APP_ENV tidak
// diam-diam menjalankan mode yang lebih longgar.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Env:           Env(cmp.Or(getenv("APP_ENV"), string(Development))),
		Port:          cmp.Or(getenv("PORT"), "8080"),
		DBPath:        cmp.Or(getenv("DB_PATH"), "deal-closer.db"),
		WebhookSecret: getenv("PAYMENT_WEBHOOK_SECRET"),
	}
	if !c.Env.Simulated() && c.Env != Production {
		return c, fmt.Errorf("APP_ENV %q tidak dikenal, pakai development, demo, atau production", c.Env)
	}
	if n, err := strconv.Atoi(c.Port); err != nil || n < 1 || n > 65535 {
		return c, errors.New("PORT harus angka 1-65535")
	}
	switch v := getenv("TRUST_PROXY"); v {
	case "", "false":
	case "true":
		c.TrustProxy = true
	default:
		return c, fmt.Errorf("TRUST_PROXY %q harus true atau false", v)
	}
	n, err := strconv.Atoi(cmp.Or(getenv("LLM_MAX_CALLS_PER_HOUR"), "300"))
	if err != nil || n < 0 {
		return c, errors.New("LLM_MAX_CALLS_PER_HOUR harus bilangan bulat, 0 berarti tanpa batas")
	}
	c.LLMCallsPerHour = n
	if c.Env == Production && c.WebhookSecret == "" {
		return c, errors.New("PAYMENT_WEBHOOK_SECRET wajib diisi pada production")
	}
	return c, nil
}
