// Command eval menguji perilaku agen dengan model asli, satu model per satu,
// supaya kelemahan model cadangan tidak tertutup model utama.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/evals"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/internal/platform/config"
)

func main() {
	rules := flag.Bool("rules", false, "uji negosiator berbasis aturan, tanpa kunci API")
	only := flag.String("model", "", "hanya model yang namanya memuat teks ini")
	parallel := flag.Int("parallel", 2, "skenario bersamaan per model")
	verbose := flag.Bool("v", false, "tampilkan jawaban agen")
	ids := flag.String("only", "", "hanya skenario ini, dipisah koma")
	flag.Parse()
	wanted := strings.FieldsFunc(*ids, func(r rune) bool { return r == ',' })

	var models []llm.Model
	if *rules {
		models = append(models, agent.Rules{})
	} else {
		if err := config.LoadDotEnv(".env"); err != nil {
			log.Fatal(err)
		}
		ps, err := llm.ProvidersFromEnv(os.Getenv)
		if err != nil {
			log.Fatal(err)
		}
		for _, p := range ps {
			for _, m := range p.Models {
				if strings.Contains(p.Name+"/"+m, *only) {
					one := p
					one.Models = []string{m}
					models = append(models, named{llm.NewRouter([]llm.Provider{one}, nil, 0), p.Name + "/" + m})
				}
			}
		}
	}
	if len(models) == 0 {
		log.Fatal("tidak ada model untuk diuji: isi kunci API di .env (lihat .env.example) atau pakai -rules")
	}

	failed := false
	for _, m := range models {
		start := time.Now()
		rs := evals.Run(context.Background(), m, max(1, *parallel), wanted...)
		pass := 0
		var detail strings.Builder
		for _, r := range rs {
			mark := "LULUS"
			if r.Problem == "" {
				pass++
			} else {
				mark, failed = "GAGAL", true
			}
			fmt.Fprintf(&detail, "  %s  %-15s %5.1fs  %s\n", mark, r.ID, r.Duration.Seconds(), r.Problem)
			if *verbose {
				for _, t := range r.Replies {
					fmt.Fprintf(&detail, "           > %s\n", t)
				}
			}
		}
		fmt.Printf("%s: %d/%d (%.0fs)\n%s", m.Name(), pass, len(rs), time.Since(start).Seconds(), detail.String())
	}
	if failed {
		os.Exit(1)
	}
}

type named struct {
	llm.Model
	name string
}

func (n named) Name() string { return n.name }
