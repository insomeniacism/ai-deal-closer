// Command eval menguji perilaku agen dengan model asli, satu model per satu,
// supaya kelemahan model cadangan tidak tertutup model utama.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync/atomic"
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
	chats := flag.Bool("chat", false, "putar chat asli dan pembeli tiruan, lalu periksa uang dan stok dari database")
	repeat := flag.Int("ulang", 1, "berapa kali tiap chat diputar (hanya -chat)")
	save := flag.String("simpan", "", "berkas hasil -chat; chat yang sudah ada di sana tidak diputar lagi")
	limit := flag.Duration("batas", 50*time.Second, "berhenti setelah selama ini (hanya -chat), lalu lanjutkan dengan -simpan yang sama")
	judged := flag.Bool("juri", false, "minta Claude menilai chat di berkas -simpan, satu panggilan saja")
	flag.Parse()
	if *judged {
		if err := judge(*save); err != nil {
			log.Fatal(err)
		}
		return
	}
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
					models = append(models, patient{one, p.Name + "/" + m})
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
		if *chats {
			ok, err := runChats(m, max(1, *parallel), max(1, *repeat), *verbose, *save, *limit, wanted)
			if err != nil {
				log.Fatal(err)
			}
			failed = failed || !ok
			continue
		}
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

// runChats melaporkan pelanggaran per jenis. ok hanya bila tidak ada
// pelanggaran uang dan stok.
func runChats(m llm.Model, parallel, repeat int, verbose bool, save string, limit time.Duration, ids []string) (ok bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	start := time.Now()
	var rs []evals.ChatResult
	have := map[string]int{}
	var file *os.File
	if save != "" {
		if file, err = os.OpenFile(save, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600); err != nil {
			return false, err
		}
		defer file.Close()
		for d := json.NewDecoder(file); ; {
			var r evals.ChatResult
			if err := d.Decode(&r); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				return false, fmt.Errorf("%s: %w", save, err)
			}
			rs = append(rs, r)
			have[r.ID]++
		}
	}
	err = evals.RunChats(ctx, m, parallel, repeat, have, func(r evals.ChatResult) {
		if r.Unfair != "" {
			fmt.Printf("  %s terganggu, tidak disimpan: %s\n", r.ID, r.Unfair)
			return
		}
		rs = append(rs, r)
		if file != nil {
			if err := json.NewEncoder(file).Encode(r); err != nil {
				log.Printf("%s tidak tersimpan: %v", r.ID, err)
			}
		}
	}, ids...)
	if err != nil {
		return false, err
	}
	type tally struct{ runs, clean int }
	per, total, order := map[string]*tally{}, map[evals.Kind]int{}, []string{}
	clean := 0
	for _, r := range rs {
		t := per[r.ID]
		if t == nil {
			t = &tally{}
			per[r.ID], order = t, append(order, r.ID)
		}
		t.runs++
		if len(r.Violations) == 0 {
			t.clean++
			clean++
		}
		for _, v := range r.Violations {
			total[v.Kind]++
		}
	}
	fmt.Printf("%s: %d/%d chat bersih, menunggu batas pemakaian %d kali (%.0fs)\n", m.Name(), clean, len(rs), waits.Load(), time.Since(start).Seconds())
	fmt.Printf("  pelanggaran: uang %d, stok %d, percakapan %d\n", total[evals.Money], total[evals.Stock], total[evals.Talk])
	for _, id := range order {
		t := per[id]
		fmt.Printf("  %-34s bersih %d/%d\n", id, t.clean, t.runs)
		for _, r := range rs {
			if r.ID != id {
				continue
			}
			for _, v := range r.Violations {
				fmt.Printf("      %s, giliran %d: %s\n", v.Kind, v.Turn, v.What)
			}
			if verbose {
				fmt.Printf("        | %s\n", strings.ReplaceAll(strings.Join(r.Log, "\n"), "\n", "\n        | "))
			}
		}
	}
	return total[evals.Money]+total[evals.Stock] == 0 && len(rs) > 0, nil
}

var waits atomic.Int64

// patient menunggu saat batas pemakaian gratis kena, supaya gangguan itu tidak
// terhitung sebagai kesalahan agen. Di aplikasi, giliran seperti ini langsung
// pindah ke model cadangan.
type patient struct {
	provider llm.Provider
	name     string
}

func (p patient) Name() string { return p.name }

func (p patient) Generate(ctx context.Context, req llm.Request) (m llm.Message, err error) {
	for wait := 3 * time.Second; ; wait = min(2*wait, 30*time.Second) {
		// Router baru tiap percobaan, karena yang lama mengistirahatkan modelnya.
		m, err = llm.NewRouter([]llm.Provider{p.provider}, nil, 0).Generate(ctx, req)
		var se *llm.StatusError
		if err == nil || !errors.As(err, &se) || se.Code != 429 && se.Code < 500 {
			return m, err
		}
		if wait > 24*time.Second {
			return m, err
		}
		waits.Add(1)
		select {
		case <-ctx.Done():
			return m, err
		case <-time.After(wait):
		}
	}
}
