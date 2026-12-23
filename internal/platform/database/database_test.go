package database

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// Database dari sebelum ada toko harus naik versi tanpa kehilangan baris.
func TestMigrasiDariVersiTanpaToko(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lama.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"001_core", "002_flow", "003_subagents"} {
		b, err := migrations.ReadFile("migrations/" + f + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(b)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`PRAGMA user_version = 3;
		INSERT INTO skus VALUES (1, 'A', 'Sepatu', 2, 0, 350000);
		INSERT INTO mandates VALUES (1, 500000, 450000, 70000, 900000, 0);
		INSERT INTO channel_mappings VALUES ('whatsapp', 1, 'wa-A', 2);
		INSERT INTO conversations (id, sku_id, channel, buyer, created_at) VALUES (4, 1, 'whatsapp', 'Budi', 1);
		INSERT INTO demands (id, sku_id, channel, buyer, qty, price, payment, conversation_id, created_at) VALUES (7, 1, 'whatsapp', 'Budi', 1, 500000, 'transfer', 4, 1);
		INSERT INTO cost_components VALUES (7, 0, 5000, 15000, 0, 8000, 0);
		INSERT INTO allocations VALUES (1, 7, 1, 1, 'reserved', '', 1);
		INSERT INTO promises (id, demand_id, sku_id, qty, price, payment, created_at, expires_at) VALUES (3, 7, 1, 1, 500000, 'transfer', 1, 2);
		INSERT INTO approvals (id, demand_id, qty, price, payment, contribution, reason, created_at) VALUES (2, 7, 1, 1, 'cod', 1, '', 1);
		INSERT INTO offers VALUES (1, 7, '{}', 'open', 1);
		INSERT INTO orders (id, promise_id, amount, payment_token, created_at) VALUES (5, 3, 500000, 'TOKEN', 1);
		INSERT INTO agent_runs (id, conversation_id, model, transcript, approval_id, created_at, updated_at) VALUES (6, 4, 'm', '[]', 2, 1, 1);
		INSERT INTO messages (conversation_id, sender, text, order_id, created_at) VALUES (4, 'system', 'bayar', 5, 1);
		INSERT INTO audit_traces (run_id, actor, tool, args, result, duration_us, created_at) VALUES (6, 'agent', 't', '{}', '{}', 1, 1);
		INSERT INTO agent_tasks (role, approval_id, created_at, updated_at) VALUES ('analis_harga', 2, 1, 1);`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	if db, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, table := range []string{"skus", "mandates", "channel_mappings", "conversations", "demands", "cost_components", "allocations",
		"promises", "approvals", "offers", "orders", "agent_runs", "messages", "audit_traces", "agent_tasks"} {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM ` + table + ` WHERE store_id = 1`).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: %d baris, %v", table, n, err)
		}
	}
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Error("ada foreign key yang menggantung")
	}
	var leftover int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE name LIKE 'new\_%' ESCAPE '\' OR sql LIKE '%new\_%' ESCAPE '\'`).Scan(&leftover); err != nil || leftover != 0 {
		t.Errorf("%d objek masih memakai nama sementara (%v)", leftover, err)
	}
}
