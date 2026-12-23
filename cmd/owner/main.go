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

	"ai-deal-closer/internal/modules/identity"
	"ai-deal-closer/internal/platform/config"
	"ai-deal-closer/internal/platform/database"
)

func main() {
	email := flag.String("email", "", "email untuk login")
	store := flag.String("store", "", "nama toko")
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
	if err := identity.New(db, nil).CreateOwner(context.Background(), *email, strings.TrimRight(line, "\r\n"), *store); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Akun %s untuk toko %q dibuat di %s.\n", *email, *store, cfg.DBPath)
}
