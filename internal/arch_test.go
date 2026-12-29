// Package internal_test menjaga batas antar-paket (lihat README, bagian Struktur).
package internal_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "ai-deal-closer/"

type file struct {
	path, pkg string // relatif terhadap akar repo
	imports   []string
	strings   []string
}

func sources(t *testing.T) (out []file) {
	t.Helper()
	for _, root := range []string{"../internal", "../cmd"} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			parsed, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
			if err != nil {
				return err
			}
			rel := strings.TrimPrefix(filepath.ToSlash(p), "../")
			f := file{path: rel, pkg: path.Dir(rel)}
			for _, i := range parsed.Imports {
				s, _ := strconv.Unquote(i.Path.Value)
				f.imports = append(f.imports, s)
			}
			ast.Inspect(parsed, func(n ast.Node) bool {
				if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
					s, _ := strconv.Unquote(l.Value)
					f.strings = append(f.strings, s)
				}
				return true
			})
			out = append(out, f)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(out) < 20 {
		t.Fatalf("hanya %d berkas terbaca", len(out))
	}
	return out
}

func under(pkg, dir string) bool { return pkg == dir || strings.HasPrefix(pkg, dir+"/") }

// Paket internal yang boleh dipakai tiap bagian. Bagian yang tidak terdaftar gagal.
var allowed = map[string][]string{
	"internal/domain":                nil,
	"internal/platform":              {"internal/domain", "internal/platform"},
	"internal/llm":                   nil,
	"internal/doku":                  {"internal/domain"},
	"internal/modules/catalog":       {"internal/domain", "internal/platform"},
	"internal/modules/channels":      {"internal/domain", "internal/platform"},
	"internal/modules/conversations": {"internal/domain", "internal/platform"},
	"internal/modules/identity":      {"internal/domain", "internal/platform"},
	"internal/modules/deals":         {"internal/domain", "internal/platform", "internal/modules/catalog"},
	"internal/modules/followups":     {"internal/domain", "internal/platform", "internal/modules/catalog", "internal/modules/conversations", "internal/modules/deals"},
	"internal/modules/reports": {"internal/domain", "internal/platform", "internal/modules/catalog", "internal/modules/channels",
		"internal/modules/conversations", "internal/modules/deals", "internal/modules/followups"},
	"internal/agent": {"internal/domain", "internal/llm", "internal/modules"},
	"internal/demo":  {"internal/domain", "internal/modules", "internal/platform"},
	"internal/app":   {"internal", "web"},
	"internal/evals": {"internal/agent", "internal/app", "internal/demo", "internal/domain", "internal/llm", "internal/platform"},
	"cmd":            {"internal"},
}

// Pustaka yang dilarang. Agen dan domain tidak boleh menyentuh SQL atau HTTP.
var forbidden = map[string][]string{
	"internal/domain": {"net/http", "database/sql", "modernc.org"},
	"internal/agent":  {"net/http", "database/sql", "modernc.org"},
	"internal/doku":   {"database/sql", "modernc.org"},
	"internal/llm":    {"database/sql", "modernc.org"},
}

func TestArahDependensi(t *testing.T) {
	for _, f := range sources(t) {
		part := ""
		for p := range allowed {
			if under(f.pkg, p) && len(p) > len(part) {
				part = p
			}
		}
		if part == "" {
			t.Errorf("%s: paket belum punya aturan dependensi", f.path)
			continue
		}
		for _, imp := range f.imports {
			if slices.ContainsFunc(forbidden[part], func(p string) bool { return under(imp, p) }) {
				t.Errorf("%s tidak boleh mengimpor %s", f.path, imp)
			}
			local, ok := strings.CutPrefix(imp, module)
			if ok && !under(local, part) && !slices.ContainsFunc(allowed[part], func(p string) bool { return under(local, p) }) {
				t.Errorf("%s tidak boleh mengimpor %s", f.path, local)
			}
		}
	}
}

// Pemilik setiap tabel. Modul lain harus lewat fungsi pemiliknya.
var owners = map[string]string{
	"skus": "catalog", "mandates": "catalog", "mandate_defaults": "catalog", "product_photos": "catalog", "channel_mappings": "catalog",
	"demands": "deals", "demand_items": "deals", "holds": "deals", "allocations": "deals", "promises": "deals",
	"channel_accounts": "channels", "channel_inbox": "channels", "approvals": "deals", "offers": "deals", "orders": "deals", "unmet_demands": "deals",
	"conversations": "conversations", "messages": "conversations", "agent_runs": "conversations",
	"agent_tasks": "conversations", "follow_ups": "followups", "audit_traces": "conversations",
	"stores": "identity", "users": "identity", "store_members": "identity", "sessions": "identity",
}

var (
	tableRe  = regexp.MustCompile(`\b(?:FROM|JOIN|INTO|UPDATE)\s+([a-z_]+)`)
	createRe = regexp.MustCompile(`CREATE (?:TABLE|VIEW) (?:new_)?([a-z_]+)`)
	starRe   = regexp.MustCompile(`(?i)SELECT\s+(\w+\.)?\*`)
)

func TestTabelHanyaDisentuhPemiliknya(t *testing.T) {
	for _, f := range sources(t) {
		if f.pkg == "internal/evals" {
			continue // penguji membaca hasil akhir langsung dari database
		}
		for _, s := range f.strings {
			if starRe.MatchString(s) {
				t.Errorf("%s: SELECT * membocorkan kolom baru, sebutkan kolomnya", f.path)
			}
			for _, m := range tableRe.FindAllStringSubmatch(s, -1) {
				if owner, ok := owners[m[1]]; ok && f.pkg != "internal/modules/"+owner {
					t.Errorf("%s menyentuh tabel %s milik modul %s", f.path, m[1], owner)
				}
			}
		}
	}
}

// Fungsi yang memang bekerja lintas toko: pencarian token bayar yang rahasia dan
// pekerja latar yang hanya mengambil daftar toko.
var acrossStores = []string{
	`SELECT store_id FROM orders WHERE payment_token = ?`,
	`SELECT payment_token FROM orders WHERE invoice_number = ?`,
	`UPDATE orders SET checked_at = ?1 WHERE status = 'pending'`,
	`SELECT DISTINCT p.store_id FROM promises p`,
	`SELECT DISTINCT store_id FROM approvals WHERE status = 'pending'`,
	`SELECT DISTINCT store_id FROM channel_inbox`,
	`SELECT DISTINCT m.store_id FROM conversations c`,
	`SELECT store_id FROM channel_accounts WHERE channel = ? AND external_id = ?`,
	`SELECT count(*) FROM channel_accounts WHERE webhook_key = ?`,
	`SELECT store_id, channel, external_id, name, cursor, connected_at, secret FROM channel_accounts`,
	`SELECT DISTINCT store_id FROM agent_runs WHERE status IN`,
}

var scopedRe = regexp.MustCompile(`store_id = (?:\?|d\.store_id)|\(store_id, `)

func TestSetiapQueryDibatasiToko(t *testing.T) {
	for _, f := range sources(t) {
		if !under(f.pkg, "internal/modules") || f.pkg == "internal/modules/identity" {
			continue
		}
		for _, s := range f.strings {
			tables := tableRe.FindAllStringSubmatch(s, -1)
			if len(tables) == 0 || owners[tables[0][1]] == "" || scopedRe.MatchString(s) {
				continue
			}
			if !slices.ContainsFunc(acrossStores, func(p string) bool { return strings.HasPrefix(s, p) }) {
				t.Errorf("%s: query tanpa store_id: %s", f.path, s)
			}
		}
	}
}

func TestSetiapTabelPunyaPemilik(t *testing.T) {
	files, err := filepath.Glob("platform/database/migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("migrasi tidak ditemukan: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range createRe.FindAllStringSubmatch(string(b), -1) {
			if owners[m[1]] == "" && !slices.Contains([]string{"cost_components", "channel_costs"}, m[1]) { // dihapus lagi di 012
				t.Errorf("tabel %s di %s belum punya modul pemilik", m[1], f)
			}
		}
	}
}
