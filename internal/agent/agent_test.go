package agent_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/channels"
	"ai-deal-closer/internal/modules/conversations"
	"ai-deal-closer/internal/modules/deals"
	"ai-deal-closer/internal/modules/identity"
	"ai-deal-closer/internal/platform/database"
)

func TestToolTidakBisaMelewatiMandatDanKanalPulih(t *testing.T) {
	ctx := t.Context()
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := identity.CreateStore(ctx, db, "Uji", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	sku, err := demo.Reset(ctx, db, store)
	if err != nil {
		t.Fatal(err)
	}
	l := deals.New(db, store, nil)
	var chs []channels.Adapter
	sims := map[string]*channels.Simulator{}
	for _, n := range demo.Channels {
		sims[n] = channels.NewSimulator(n, channels.Policy{})
		chs = append(chs, sims[n])
	}
	var last agent.Trace
	e := agent.New(agent.Config{Deals: l, Catalog: catalog.New(db, store), Chats: conversations.New(db, store, nil), Notify: func(t agent.Trace) { last = t }}, chs...)

	// Seperti LLM nakal: langsung memanggil reserve_stock untuk COD 61rb.
	id, err := l.AddDemand(ctx, demo.Demands(sku)[3])
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.Execute(ctx, "reserve_stock", json.RawMessage(fmt.Sprintf(`{"demand_id":%d}`, id)))
	if !errors.Is(err, domain.ErrOutsideMandate) || last.Error == "" {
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
