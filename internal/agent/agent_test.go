package agent_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/channel"
	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/ledger"
	"ai-deal-closer/internal/store"
)

func TestToolTidakBisaMelewatiMandatDanKanalPulih(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sku, err := demo.Reset(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	l := ledger.New(db, nil)
	var chs []channel.Adapter
	sims := map[string]*channel.Simulator{}
	for _, n := range demo.Channels {
		sims[n] = channel.NewSimulator(n, channel.Policy{})
		chs = append(chs, sims[n])
	}
	var last agent.Trace
	e := agent.New(db, l, agent.Config{Notify: func(t agent.Trace) { last = t }}, chs...)

	// Seperti LLM nakal: langsung memanggil reserve_stock untuk COD 61rb.
	id, err := l.AddDemand(ctx, demo.Demands(sku)[3])
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.Execute(ctx, "reserve_stock", json.RawMessage(fmt.Sprintf(`{"demand_id":%d}`, id)))
	if !errors.Is(err, ledger.ErrOutsideMandate) || last.Error == "" {
		t.Fatalf("error %v, jejak %+v", err, last)
	}

	sims["shopee"].SetDown(errors.New("gangguan"))
	if err := e.Tick(ctx, sku); err != nil {
		t.Fatal(err)
	}
	if last.Error == "" || sims["shopify"].Stock("shopify-SPT-HTM-42") != 2 {
		t.Fatal("gangguan satu kanal harus tercatat tanpa menghentikan kanal lain")
	}
	sims["shopee"].SetDown(nil)
	if err := e.Tick(ctx, sku); err != nil {
		t.Fatal(err)
	}
	if got := sims["shopee"].Stock("shopee-SPT-HTM-42"); got != 2 {
		t.Fatalf("stok Shopee setelah pulih: %d", got)
	}
}
