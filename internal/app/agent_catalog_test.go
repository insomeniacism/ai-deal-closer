package app

import (
	"fmt"
	"strings"
	"testing"
)

const costBody = `{"costs":[{"channel":"whatsapp","payment":"transfer","active":true,"channel_fee_bps":0,"payment_fee":1000,"shipping_subsidy":2000,"promo":0,"packing":3000,"expected_loss":0},
	{"channel":"whatsapp","payment":"cod","active":false,"channel_fee_bps":0,"payment_fee":0,"shipping_subsidy":0,"promo":0,"packing":0,"expected_loss":0}]}`

// shoeShop: dua sepatu hitam yang hanya beda ukuran, tas, rumah, dan jasa.
func shoeShop(t *testing.T) *client {
	c := ownerShop(t)
	c.post("/api/products/import", `{"dry_run":false,"rows":[
		{"code":"H41","name":"Sepatu Hitam Ukuran 41","category":"Sepatu","cogs":300000,"list_price":500000,"min_price":450000,"physical_stock":3},
		{"code":"H42","name":"Sepatu Hitam Ukuran 42","category":"Sepatu","cogs":300000,"list_price":500000,"min_price":450000,"physical_stock":3},
		{"code":"TAS","name":"Tas Kanvas Krem","category":"Tas","cogs":90000,"list_price":185000,"min_price":165000,"physical_stock":3},
		{"code":"RMH","name":"Rumah Tipe 45","kind":"single","category":"Properti","cogs":600000000,"list_price":725000000,"min_price":690000000,"physical_stock":1,
			"description":"Siap huni, garansi struktur 5 tahun.","attributes":[{"name":"Luas tanah","value":"72 m²"}]},
		{"code":"CUCI","name":"Cuci Karpet","kind":"service","category":"Jasa","cogs":25000,"list_price":90000,"min_price":80000}]}`, 200)
	return c
}

func (c *client) talk(buyer string, texts ...string) (s snapshot) {
	c.t.Helper()
	for i, text := range texts {
		path, body := "/api/conversations", fmt.Sprintf(`{"channel":"whatsapp","buyer":%q,"text":%q}`, buyer, text)
		if i > 0 {
			path, body = fmt.Sprintf("/api/conversations/%d/messages", s.Conversations[0].ID), fmt.Sprintf(`{"text":%q}`, text)
		}
		s = c.post(path, body, 200)
	}
	return s
}

// said adalah jawaban terakhir agen.
func (s snapshot) said() string {
	for _, m := range s.Messages {
		if m.Sender == "agent" {
			return m.Text
		}
	}
	return ""
}

func TestAgenMencariProduk(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, product string
		price         int64 // 0: belum ada permintaan
		reply         []string
		texts         []string
	}{
		{"hanya menyapa", "", 0, []string{"Sepatu", "Tas"}, []string{"halo kak"}},
		{"dua yang cocok", "", 0, []string{"Ukuran 41", "Ukuran 42"}, []string{"ada sepatu hitam?"}},
		{"menyambung pesan", "Sepatu Hitam Ukuran 41", 0, []string{"Ukuran 41", "Rp500.000"}, []string{"ada sepatu hitam?", "yang 41"}},
		{"harga sebelum produk jelas", "Sepatu Hitam Ukuran 42", 460_000, nil, []string{"sepatu hitam bisa 460rb transfer?", "42"}},
		{"langsung lengkap", "Tas Kanvas Krem", 180_000, nil, []string{"Tas kanvas 180rb transfer ya"}},
		{"ukuran tidak dijual", "", 0, []string{"Ukuran 41"}, []string{"sepatu hitam 39 ada?"}},
		{"tidak dijual", "", 0, []string{"belum ada"}, []string{"jual kulkas?"}},
		{"keterangan", "Rumah Tipe 45", 0, []string{"Luas tanah: 72 m²"}, []string{"rumah tipe 45, luas tanah berapa?"}},
		{"deskripsi owner bukan janji kosong", "Rumah Tipe 45", 0, []string{"garansi struktur"}, []string{"minta detail rumah dong"}},
		{"rumah tidak COD", "Rumah Tipe 45", 0, []string{"tidak bisa dibayar COD"}, []string{"mau rumah, cod bisa?"}},
		{"kata yang kebetulan sama", "Tas Kanvas Krem", 0, nil, []string{"tas masih ada?", "rumah saya di Cimahi, bisa dikirim?"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := shoeShop(t)
			s := c.talk("Ani", tc.texts...)
			got := ""
			if id := s.Conversations[0].SKUID; id != 0 {
				for _, k := range s.SKUs {
					if k.ID == id {
						got = k.Name
					}
				}
			}
			var price int64
			if len(s.Demands) > 0 {
				price = s.Demands[0].Price
			}
			if got != tc.product || price != tc.price {
				t.Errorf("produk %q harga %d, mau %q %d; jawaban %q", got, price, tc.product, tc.price, s.said())
			}
			for _, w := range tc.reply {
				if !strings.Contains(s.said(), w) {
					t.Errorf("jawaban %q tidak memuat %q", s.said(), w)
				}
			}
		})
	}
}

// Pindah produk menutup tawaran lama, dan harga lama tidak terbawa.
func TestPindahProduk(t *testing.T) {
	t.Parallel()
	c := shoeShop(t)
	s := c.talk("Ani", "sepatu hitam 41 bisa 400rb? transfer")
	if s.Demands[0].Status != "new" {
		t.Fatalf("%+v", s.Demands[0])
	}
	say := func(text string) snapshot {
		return c.post(fmt.Sprintf("/api/conversations/%d/messages", s.Conversations[0].ID), fmt.Sprintf(`{"text":%q}`, text), 200)
	}
	s = say("kalau tas kanvas ada?")
	if s.Demands[0].Status != "released" || !strings.Contains(s.said(), "Tas Kanvas Krem tersedia") {
		t.Fatalf("%+v %q", s.Demands[0], s.said())
	}
	s = say("mau 1, transfer")
	if d := s.Demands[0]; d.Status != "reserved" || d.Price != 185_000 {
		t.Fatalf("%+v %q", d, s.said())
	}
	if k := skuOf(t, s, "Sepatu Hitam Ukuran 41"); k.Available != 3 {
		t.Errorf("stok sepatu %d", k.Available)
	}
	// Deal yang sudah ditahan tetap berjalan saat buyer menanyakan produk lain.
	s = say("ada jasa cuci karpet juga?")
	if s.Demands[0].Status != "reserved" || strings.Contains(s.said(), "stok") {
		t.Fatalf("%+v %q", s.Demands[0], s.said())
	}
}

func TestOwnerMemilihProdukDiChat(t *testing.T) {
	t.Parallel()
	c := shoeShop(t)
	s := c.talk("Ani", "halo kak")
	path := fmt.Sprintf("/api/conversations/%d", s.Conversations[0].ID)
	c.post(path+"/takeover", "", 200)
	c.post(path+"/deal", `{"qty":1,"price":500000,"payment":"transfer"}`, 400) // produknya belum jelas
	s = c.post(path+"/deal", fmt.Sprintf(`{"sku_id":%d,"qty":1,"price":185000,"payment":"transfer"}`, skuOf(t, s, "Tas Kanvas Krem").ID), 200)
	if d := s.Demands[0]; d.Status != "reserved" || d.SKUID != skuOf(t, s, "Tas Kanvas Krem").ID {
		t.Fatalf("%+v", d)
	}
}

func TestBiayaToko(t *testing.T) {
	t.Parallel()
	c := shoeShop(t)
	bad := strings.NewReplacer
	c.post("/api/settings/costs", bad(`"payment":"transfer","active":true`, `"payment":"transfer","active":false`).Replace(costBody), 400)
	c.post("/api/settings/costs", bad(`"packing":3000`, `"packing":-1`).Replace(costBody), 400)
	c.post("/api/settings/costs", bad(`"channel":"whatsapp"`, `"channel":"telepon"`).Replace(costBody), 400)
	c.post("/api/settings/costs", bad(`"active":true,"channel_fee_bps":0`, `"active":true,"channel_fee_bps":500`).Replace(costBody), 400)
	c.post("/api/settings/costs", costBody, 200)

	// Barang: modal 90.000 + biaya 6.000. Rumah hanya kena biaya pembayaran.
	s := c.talk("Ani", "tas kanvas 185rb transfer")
	if d := s.Demands[0]; d.Contribution != 89_000 {
		t.Errorf("tas %+v", d)
	}
	s = c.talk("Bima", "rumah tipe 45, 725 juta transfer")
	if d := s.Demands[0]; d.Contribution != 124_999_000 || d.Status != "reserved" {
		t.Errorf("rumah %+v %q", d, s.said())
	}
	s = c.talk("Citra", "tas kanvas mau 1, COD ya")
	if len(s.Demands) != 2 || !strings.Contains(s.said(), "tidak bisa dibayar COD") {
		t.Errorf("%d permintaan, %q", len(s.Demands), s.said())
	}
}
