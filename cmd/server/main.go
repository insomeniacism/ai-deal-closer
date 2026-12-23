package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/api"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/internal/store"
)

func main() {
	if err := llm.LoadDotEnv(".env"); err != nil {
		log.Fatal(err)
	}
	port := cmp.Or(os.Getenv("PORT"), "8080")
	secret := os.Getenv("PAYMENT_WEBHOOK_SECRET")
	if secret == "" {
		secret = rand.Text()
		log.Print("PAYMENT_WEBHOOK_SECRET kosong: webhook eksternal ditolak, sandbox /pay tetap jalan")
	}

	providers, err := llm.ProvidersFromEnv(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	perHour, err := strconv.Atoi(cmp.Or(os.Getenv("LLM_MAX_CALLS_PER_HOUR"), "300"))
	if err != nil || perHour < 0 {
		log.Fatal("LLM_MAX_CALLS_PER_HOUR harus bilangan bulat, 0 berarti tanpa batas")
	}
	model := llm.NewRouter(providers, agent.Rules{}, perHour)
	log.Printf("urutan model: %s", model.Name())

	db, err := store.Open(cmp.Or(os.Getenv("DB_PATH"), "deal-closer.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	app, err := api.New(ctx, db, []byte(secret), model, nil)
	if err != nil {
		log.Fatal(err)
	}
	// Terpisah, supaya model yang lambat tidak menunda pelepasan reservasi.
	go every(2*time.Second, "tick", func() error { return app.Tick(ctx) })
	go every(2*time.Second, "recover", func() error { return app.Recover(ctx) })
	go every(time.Second, "analis", func() error { return app.BriefApprovals(ctx) })

	// TODO: sematkan hasil build web/dist menggunakan //go:embed.

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           app.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("ai-deal-closer server listening on :%s", port)
	log.Fatal(srv.ListenAndServe())
}

func every(d time.Duration, name string, f func() error) {
	for range time.Tick(d) {
		if err := f(); err != nil {
			log.Printf("%s: %v", name, err)
		}
	}
}
