// Command owner membuat akun pemilik toko. Password dibaca dari stdin supaya
// tidak tercatat di riwayat shell.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"ai-deal-closer/internal/app"
	"ai-deal-closer/internal/modules/identity"
	"ai-deal-closer/internal/platform/config"
	"ai-deal-closer/internal/platform/database"
)

func main() {
	email := flag.String("email", "", "email untuk login")
	store := flag.String("store", "", "nama toko")
	sample := flag.Bool("sample", false, "isi toko dengan data contoh")
	flag.Parse()
	if err := config.LoadDotEnv(".env"); err != nil {
		log.Fatal(err)
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Fprint(os.Stderr, "Password (minimal 12 karakter): ")
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	db, err := database.Open(cfg.DBPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	ctx, password := context.Background(), strings.TrimRight(line, "\r\n")
	if *sample {
		err = app.AddSampleOwner(ctx, db, cfg.Env, *email, password, *store)
	} else {
		_, err = identity.New(db, nil).CreateOwner(ctx, *email, password, *store)
	}
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Akun %s untuk toko %q dibuat di %s.\n", *email, *store, cfg.DBPath)
}
