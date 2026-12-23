package main

import (
	"context"
	"crypto/rand"
	"log"
	"net/http"
	"os"
	"time"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/app"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/internal/platform/config"
	"ai-deal-closer/internal/platform/database"
)

func main() {
	if err := config.LoadDotEnv(".env"); err != nil {
		log.Fatal(err)
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	if cfg.WebhookSecret == "" { // config menolaknya di production
		cfg.WebhookSecret = rand.Text()
		log.Print("PAYMENT_WEBHOOK_SECRET kosong: webhook eksternal ditolak, sandbox /pay tetap jalan")
	}
	providers, err := llm.ProvidersFromEnv(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	model := llm.NewRouter(providers, agent.Rules{}, cfg.LLMCallsPerHour)
	log.Printf("mode: %s, urutan model: %s", cfg.Env, model.Name())

	db, err := database.Open(cfg.DBPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	a, err := app.New(app.Options{DB: db, TrustProxy: cfg.TrustProxy, Env: cfg.Env, WebhookSecret: []byte(cfg.WebhookSecret), Model: model})
	if err != nil {
		log.Fatal(err)
	}
	// Terpisah, supaya model yang lambat tidak menunda pelepasan reservasi.
	go every(2*time.Second, "tick", func() error { return a.Tick(ctx) })
	// Keduanya aman bertumpuk: toko baru tidak menunggu toko yang modelnya lambat.
	go every(2*time.Second, "recover", func() error { return overlap("recover", func() error { return a.Recover(ctx) }) })
	go every(time.Second, "analis", func() error { return overlap("analis", func() error { return a.BriefApprovals(ctx) }) })
	go every(10*time.Minute, "bersihkan demo", func() error { return a.Sweep(ctx) })

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           a.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("ai-deal-closer server listening on :%s", cfg.Port)
	log.Fatal(srv.ListenAndServe())
}

func overlap(name string, f func() error) error {
	go func() {
		if err := f(); err != nil {
			log.Printf("%s: %v", name, err)
		}
	}()
	return nil
}

func every(d time.Duration, name string, f func() error) {
	for range time.Tick(d) {
		if err := f(); err != nil {
			log.Printf("%s: %v", name, err)
		}
	}
}
