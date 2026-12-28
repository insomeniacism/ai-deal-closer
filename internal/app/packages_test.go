package app

import (
	"fmt"
	"strings"
	"testing"
)

func TestPaketLewatApprovalDanOwner(t *testing.T) {
	t.Parallel()
	c := shoeShop(t)
	s := c.talk("Fali", "mau sepatu hitam ukuran 42 sama tas kanvas krem, totalnya 500rb transfer", "520rb deh kak", "mentok 530rb kak")
	if len(s.Approvals) == 0 || s.Approvals[0].Status != "pending" || s.Approvals[0].Price != 530_000 {
		t.Fatalf("approval %+v, jawaban %q", s.Approvals, s.said())
	}
	// Owner menawar balik untuk semuanya; biayanya dihitung dari kedua produk.
	s = c.post(fmt.Sprintf("/api/approvals/%d", s.Approvals[0].ID), `{"approve":false,"counter":{"price":600000,"payment":"transfer"}}`, 200)
	if !strings.Contains(s.said(), "600.000") {
		t.Fatalf("jawaban %q", s.said())
	}
	chat := fmt.Sprintf("/api/conversations/%d", s.Conversations[0].ID)
	c.post(chat+"/takeover", "", 200)
	c.post(chat+"/deal", `{"package":true,"qty":2,"price":590000,"payment":"transfer"}`, 409)
	s = c.post(chat+"/deal", `{"package":true,"qty":1,"price":590000,"payment":"transfer"}`, 200)
	if o := orderOf(s, "Fali"); o.Amount != 590_000 || o.Status != "pending" || len(s.Orders) != 1 {
		t.Fatalf("order %+v", s.Orders)
	}
	for _, name := range []string{"Sepatu Hitam Ukuran 42", "Tas Kanvas Krem"} {
		if p := skuOf(t, s, name); p.Available != 2 || p.PhysicalStock != 3 {
			t.Errorf("stok %+v", p)
		}
	}
	got := c.raw("GET", "/api/invoices/"+orderOf(s, "Fali").Token)
	for _, want := range []string{`"items":[{"name":"Sepatu Hitam Ukuran 42","qty":1,"price":500000},{"name":"Tas Kanvas Krem","qty":1,"price":185000}]`, `"total":590000`} {
		if !strings.Contains(got, want) {
			t.Errorf("invoice tanpa %s: %s", want, got)
		}
	}
	c.post(fmt.Sprintf("/api/orders/%d/cancel", s.Orders[0].ID), "", 200)
	if p := skuOf(t, c.state(), "Tas Kanvas Krem"); p.Available != 3 {
		t.Errorf("stok tidak kembali: %+v", p)
	}
}

// Owner bisa mengunci satu produk saja walau yang dibahas agen beberapa.
func TestOwnerMengunciSebagianPaket(t *testing.T) {
	t.Parallel()
	c := shoeShop(t)
	s := c.talk("Fali", "mau sepatu hitam ukuran 42 sama tas kanvas krem, totalnya 650rb transfer")
	chat := fmt.Sprintf("/api/conversations/%d", s.Conversations[0].ID)
	c.post(chat+"/takeover", "", 200)
	s = c.post(chat+"/deal", fmt.Sprintf(`{"sku_id":%d,"qty":1,"price":180000,"payment":"transfer"}`, skuOf(t, s, "Tas Kanvas Krem").ID), 200)
	if d := s.Demands; len(d) != 2 || d[0].Status != "reserved" || d[1].Status != "released" {
		t.Fatalf("%+v", d)
	}
	if skuOf(t, s, "Sepatu Hitam Ukuran 42").Available != 3 || skuOf(t, s, "Tas Kanvas Krem").Available != 2 {
		t.Errorf("stok %+v", s.SKUs)
	}
}
