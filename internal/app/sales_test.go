package app

import (
	"encoding/json"
	"fmt"
	"io"
	"testing"
	"time"
)

type salesTotal struct{ Revenue, Profit, Orders int64 }

type salesReport struct {
	Total, Previous salesTotal
	Booking         int64
	Daily           []struct {
		Date string
		salesTotal
	}
	Products []struct {
		SKUID        int64 `json:"sku_id"`
		Name         string
		Qty, Revenue int64
	}
	Channels []struct {
		Channel         string
		Orders, Revenue int64
	}
	Funnel struct{ Chats, Bids, Invoiced, Paid int }
}

func (c *client) sales(days int) (r salesReport) {
	c.t.Helper()
	path := fmt.Sprintf("/api/sales?days=%d", days)
	c.get(path) // memeriksa kontraknya
	res, err := c.http.Get(c.url + path)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err != nil {
		c.t.Fatal(err)
	}
	return r
}

func (c *client) channelOrder(id string, price int) {
	c.t.Helper()
	order := fmt.Sprintf(`{"store_id":%d,"channel":"shopee","order_id":%q,"external_sku":"shopee-SPT-HTM-42","buyer":"Tono","qty":1,"price":%d}`, c.store, id, price)
	c.post("/api/webhooks/orders", order, 200, "X-Signature", sign(order))
}

func TestLaporanPenjualan(t *testing.T) {
	t.Parallel()
	c := start(t)
	c.now = time.Date(2026, 12, 20, 16, 59, 0, 0, time.UTC) // 23.59 WIB tanggal 20
	c.post(fmt.Sprintf("/api/products/%d", c.state().SKUs[0].ID), `{"physical_stock":9}`, 200)
	c.channelOrder("A-1", 500_000)
	c.now = c.now.Add(2 * time.Minute) // 00.01 WIB tanggal 21
	c.channelOrder("A-2", 480_000)

	c.now = time.Date(2026, 12, 27, 3, 0, 0, 0, time.UTC)
	s := c.post("/api/conversations", `{"channel":"whatsapp","buyer":"Andi","text":"Mau 1, 470rb transfer"}`, 200)
	c.post(fmt.Sprintf("/api/conversations/%d/messages", s.Conversations[0].ID), `{"text":"Iya benar"}`, 200)
	c.post("/pay/"+orderOf(c.state(), "Andi").Token, "", 200)
	c.post("/api/conversations", `{"channel":"whatsapp","buyer":"Sari","text":"halo"}`, 200)

	r := c.sales(7) // 21 sampai 27 Desember
	if r.Total != (salesTotal{950_000, 250_000, 2}) || r.Previous != (salesTotal{500_000, 150_000, 1}) {
		t.Fatalf("total %+v, sebelumnya %+v", r.Total, r.Previous)
	}
	if len(r.Daily) != 7 || r.Daily[0].Date != "2026-12-21" || r.Daily[0].Revenue != 480_000 || r.Daily[6].Date != "2026-12-27" || r.Daily[6].Revenue != 470_000 {
		t.Fatalf("harian %+v", r.Daily)
	}
	if len(r.Products) != 1 || r.Products[0].Qty != 2 || r.Products[0].Revenue != 950_000 {
		t.Fatalf("produk %+v", r.Products)
	}
	if len(r.Channels) != 2 || r.Channels[0].Channel != "shopee" || r.Channels[1].Revenue != 470_000 {
		t.Fatalf("kanal %+v", r.Channels)
	}
	if f := r.Funnel; f.Chats != 2 || f.Bids != 1 || f.Invoiced != 1 || f.Paid != 1 {
		t.Fatalf("chat %+v", f)
	}
	if r := c.sales(30); r.Total.Orders != 3 || len(r.Daily) != 30 || r.Previous.Orders != 0 {
		t.Fatalf("30 hari %+v", r.Total)
	}

	// Modal yang diubah kemudian tidak mengubah untung penjualan yang lalu.
	c.post(fmt.Sprintf("/api/products/%d", c.state().SKUs[0].ID), `{"cogs":400000}`, 200)
	s = c.state()
	if got := c.sales(7).Total.Profit; got != 250_000 || s.Sales.Profit != 400_000 {
		t.Fatalf("untung berubah: %d, seluruhnya %d", got, s.Sales.Profit)
	}
	for _, d := range s.Demands {
		if d.Buyer == "Andi" && d.Contribution != 120_000 {
			t.Fatalf("untung di deal %d", d.Contribution)
		}
	}
	res, err := c.http.Get(c.url + "/api/sales?days=9")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatalf("periode bebas diterima: %d", res.StatusCode)
	}
}

// Total di Ringkasan tidak boleh berhenti di 200 deal yang dimuat.
func TestTotalPenjualanLewatDuaRatusDeal(t *testing.T) {
	t.Parallel()
	c := start(t)
	c.post(fmt.Sprintf("/api/products/%d", c.state().SKUs[0].ID), `{"physical_stock":300}`, 200)
	for i := range 205 {
		c.channelOrder(fmt.Sprint("B-", i), 500_000)
	}
	s := c.state()
	if len(s.Demands) != 200 || s.Sales.Orders != 205 || s.Sales.Revenue != 205*500_000 {
		t.Fatalf("%d deal dimuat, total %+v", len(s.Demands), s.Sales)
	}
}
