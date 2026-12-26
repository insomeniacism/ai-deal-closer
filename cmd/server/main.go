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
	"ai-deal-closer/internal/doku"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/internal/modules/channels"
	"ai-deal-closer/internal/platform/config"
	"ai-deal-closer/internal/platform/database"
	"ai-deal-closer/internal/platform/secret"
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
	live := channels.Accounts{Telegram: channels.Telegram{Base: os.Getenv("TELEGRAM_API_URL")}, WhatsApp: channels.WhatsApp{Base: os.Getenv("WHATSAPP_API_URL")}}
	if cfg.SecretKey == "" {
		log.Print("SECRET_KEY kosong: Telegram dan WhatsApp belum bisa disambungkan")
	} else if live.Box, err = secret.New(cfg.SecretKey); err != nil {
		log.Fatal(err)
	}
	var gateway *doku.Client
	if cfg.DokuID == "" {
		log.Print("DOKU_CLIENT_ID kosong: pembayaran disimulasikan")
	} else {
		gateway = &doku.Client{ID: cfg.DokuID, Secret: cfg.DokuKey, Base: os.Getenv("DOKU_API_URL")}
		log.Print("pembayaran: DOKU sandbox")
	}
	a, err := app.New(app.Options{DB: db, TrustProxy: cfg.TrustProxy, Register: cfg.Register, PublicURL: cfg.PublicURL, Gateway: gateway, Channels: live, Env: cfg.Env, WebhookSecret: []byte(cfg.WebhookSecret), Model: model})
	if err != nil {
		log.Fatal(err)
	}
	// Terpisah, supaya model yang lambat tidak menunda pelepasan reservasi.
	go every(2*time.Second, "tick", func() error { return a.Tick(ctx) })
	// Keduanya aman bertumpuk: toko baru tidak menunggu toko yang modelnya lambat.
	go every(2*time.Second, "recover", func() error { return overlap("recover", func() error { return a.Recover(ctx) }) })
	go every(time.Second, "analis", func() error { return overlap("analis", func() error { return a.BriefApprovals(ctx) }) })
	go every(2*time.Second, "telegram", func() error { return a.Listen(ctx) })
	go every(400*time.Millisecond, "kanal", func() error { return overlap("kanal", func() error { return a.Exchange(ctx) }) })
	go every(3*time.Second, "pembayaran", func() error { return overlap("pembayaran", func() error { return a.CheckPayments(ctx) }) })
	go every(10*time.Minute, "bersihkan demo", func() error { return a.Sweep(ctx) })

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           a.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("alamat untuk buyer: %s", cfg.PublicURL)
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
