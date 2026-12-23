package api

import (
	"context"
	"database/sql"

	"ai-deal-closer/internal/demo"
)

// state adalah potret lengkap untuk dashboard, dibaca dalam satu transaksi.
func (s *Server) state(ctx context.Context) (any, error) {
	sku, err := s.skuID(ctx)
	if err != nil {
		return nil, err
	}
	restock, err := s.engine.ProposeRestock(ctx, sku)
	if err != nil {
		return nil, err
	}
	naive, engine := demo.Compare()
	out := map[string]any{"restock": restock, "comparison": map[string]any{"naive": naive, "engine": engine}}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for key, q := range map[string]string{
		"skus": `SELECT s.*, m.list_price, m.min_price, m.min_contribution, m.reservation_ttl_ms,
			max(0, s.physical_stock - s.safety_stock - (SELECT coalesce(sum(qty), 0) FROM promises
				WHERE sku_id = s.id AND status = 'active')) AS available
			FROM skus s JOIN mandates m ON m.sku_id = s.id`,
		"demands": `SELECT d.*, c.*, s.cogs, d.price - s.cogs - c.channel_fee - c.payment_fee - c.shipping_subsidy
			- c.promo - c.packing - c.expected_loss AS contribution
			FROM demands d JOIN skus s ON s.id = d.sku_id JOIN cost_components c ON c.demand_id = d.id
			ORDER BY d.id DESC LIMIT 200`,
		"promises":      `SELECT * FROM promises ORDER BY id DESC LIMIT 200`,
		"approvals":     `SELECT * FROM approvals ORDER BY id DESC LIMIT 200`,
		"orders":        `SELECT o.*, p.demand_id FROM orders o JOIN promises p ON p.id = o.promise_id ORDER BY o.id DESC LIMIT 200`,
		"offers":        `SELECT id, demand_id, json(terms) AS terms, status, created_at FROM offers ORDER BY id DESC LIMIT 200`,
		"conversations": `SELECT * FROM conversations ORDER BY id DESC LIMIT 200`,
		"messages":      `SELECT * FROM messages ORDER BY id DESC LIMIT 500`,
		"tasks":         `SELECT * FROM agent_tasks ORDER BY id DESC LIMIT 200`,
		"runs": `SELECT id, conversation_id, model, status, steps, approval_id, error, created_at, updated_at
			FROM agent_runs ORDER BY id DESC LIMIT 200`,
		"channels": `SELECT * FROM channel_mappings ORDER BY channel`,
		"traces":   `SELECT * FROM audit_traces ORDER BY id DESC LIMIT 200`,
	} {
		if out[key], err = rowsToMaps(ctx, tx, q); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func rowsToMaps(ctx context.Context, tx *sql.Tx, q string) ([]map[string]any, error) {
	rows, err := tx.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			m[c] = vals[i]
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
