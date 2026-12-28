package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"
)

func photoBody(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`{"data":%q}`, base64.StdEncoding.EncodeToString(b.Bytes()))
}

func ownerShop(t *testing.T) *client {
	c := start(t)
	addOwner(t, c.srv)
	c.post("/api/login", loginBody, 200)
	return c
}

func skuOf(t *testing.T, s snapshot, name string) row {
	t.Helper()
	for _, k := range s.SKUs {
		if k.Name == name {
			return k
		}
	}
	t.Fatalf("produk %s tidak ada", name)
	return row{}
}

// imported mengirim baris impor dan mengembalikan hasilnya.
func (c *client) imported(dry bool, rows string) (res importResult) {
	c.t.Helper()
	body := fmt.Sprintf(`{"dry_run":%t,"rows":[%s]}`, dry, rows)
	req, _ := http.NewRequest("POST", c.url+"/api/products/import", strings.NewReader(body))
	r, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(&res); err != nil || r.StatusCode != 200 {
		c.t.Fatalf("impor %d: %v", r.StatusCode, err)
	}
	return res
}

// Dua produk punya stok, tawaran, dan sinkron kanal sendiri-sendiri.
func TestBanyakProdukTidakSalingMemakaiStok(t *testing.T) {
	t.Parallel()
	c := ownerShop(t)
	c.post("/api/products", productBody, 200)
	c.post("/api/products", productBody, 409) // kode sama
	s := c.post("/api/products", strings.NewReplacer("KMJ-01", "TAS-01", "Kemeja Flanel", "Tas", `"physical_stock":3`, `"physical_stock":1`).Replace(productBody), 200)
	shirt, bag := skuOf(t, s, "Kemeja Flanel"), skuOf(t, s, "Tas")

	start := `{"sku_id":%d,"channel":"whatsapp","buyer":%q,"text":"mau 1, 200rb transfer"}`
	c.post("/api/conversations", fmt.Sprintf(start, 999, "Ani"), 404)
	s = c.post("/api/conversations", fmt.Sprintf(start, bag.ID, "Ani"), 200)
	if b, k := skuOf(t, s, "Tas"), skuOf(t, s, "Kemeja Flanel"); b.Available != 0 || k.Available != 3 {
		t.Fatalf("tas %+v, kemeja %+v", b, k)
	}
	for _, ch := range s.Channels {
		want := 3
		if ch.SKUID == bag.ID {
			want = 0
		}
		if ch.Synced == nil || *ch.Synced != want {
			t.Errorf("kanal %+v, mau %d", ch, want)
		}
	}
	s = c.post("/api/conversations", fmt.Sprintf(start, bag.ID, "Bima"), 200)
	if s.Demands[0].Status != "waitlisted" || s.Restock.Qty != 1 {
		t.Fatalf("%+v restock %d", s.Demands[0], s.Restock.Qty)
	}
	// Menambah stok kemeja tidak menolong antrean tas; menambah stok tas ya.
	s = c.post(fmt.Sprintf("/api/products/%d", shirt.ID), `{"physical_stock":9}`, 200)
	if s.Demands[0].Status != "waitlisted" {
		t.Fatalf("%+v", s.Demands[0])
	}
	s = c.post(fmt.Sprintf("/api/products/%d", bag.ID), `{"physical_stock":2}`, 200)
	if s.Demands[0].Status != "reserved" || orderOf(s, "Bima").Token == "" {
		t.Fatalf("%+v", s.Demands[0])
	}
}

func TestProdukArsipTidakDijual(t *testing.T) {
	t.Parallel()
	c := ownerShop(t)
	id := c.post("/api/products", productBody, 200).SKUs[0].ID
	path := fmt.Sprintf("/api/products/%d", id)
	s := c.post(path+"/archive", `{"archived":true}`, 200)
	if !s.SKUs[0].Archived || s.SKUs[0].Available != 0 || *s.Channels[0].Synced != 0 {
		t.Fatalf("%+v %+v", s.SKUs[0], s.Channels[0])
	}
	c.post("/api/conversations", fmt.Sprintf(`{"sku_id":%d,"channel":"whatsapp","buyer":"Ani","text":"halo"}`, id), 404)
	c.check(c.post(path+"/archive", `{"archived":false}`, 200), 3, 3, nil)
}

func TestJasaDanUnitTunggal(t *testing.T) {
	t.Parallel()
	c := ownerShop(t)
	s := c.post("/api/products", `{"code":"J","name":"Cuci","kind":"service","cogs":20000,"list_price":100000,"physical_stock":7}`, 200)
	if k := s.SKUs[0]; k.PhysicalStock != 0 || k.Available == 0 || len(s.Channels) != 0 {
		t.Fatalf("%+v, %d kanal", k, len(s.Channels))
	}
	// Jasa bisa dibayar berkali-kali tanpa menyentuh stok.
	for _, who := range []string{"Ani", "Bima"} {
		s = c.post("/api/conversations", fmt.Sprintf(`{"channel":"whatsapp","buyer":%q,"text":"mau 1, 100rb transfer"}`, who), 200)
		s = c.post("/pay/"+orderOf(s, who).Token, "", 200)
	}
	if s.Demands[0].Status != "fulfilled" || s.SKUs[0].PhysicalStock != 0 {
		t.Fatalf("%+v %+v", s.Demands[0], s.SKUs[0])
	}
	c.post("/api/products", `{"code":"R","name":"Rumah","kind":"single","cogs":600000000,"list_price":725000000,"physical_stock":2}`, 400)
	s = c.post("/api/products", `{"code":"R","name":"Rumah","kind":"single","cogs":600000000,"list_price":725000000}`, 200)
	if k := skuOf(t, s, "Rumah"); k.PhysicalStock != 1 || k.MinPrice != 652_500_000 { // diskon bawaan 10%
		t.Fatalf("%+v", k)
	}
}

func TestImporProduk(t *testing.T) {
	t.Parallel()
	c := ownerShop(t)
	c.post("/api/products", productBody, 200)
	rows := `{"code":"kmj-01","physical_stock":5},
		{"code":"TAS-01","name":"Tas","cogs":90000,"list_price":155500},
		{"code":"TAS-01","name":"Tas lagi","cogs":90000,"list_price":150000},
		{"code":"X","name":"Tanpa modal","list_price":1000},
		{"name":"Tanpa kode","cogs":1,"list_price":1000}`
	dry := c.imported(true, rows)
	if s := c.state(); len(s.SKUs) != 1 || s.SKUs[0].PhysicalStock != 3 {
		t.Fatalf("pratinjau menyimpan: %+v", s.SKUs)
	}
	got := c.imported(false, rows)
	if fmt.Sprint(dry) != fmt.Sprint(got) || got.Created != 1 || got.Updated != 1 || got.Failed != 3 {
		t.Fatalf("pratinjau %+v\nhasil %+v", dry, got)
	}
	if m := got.Rows[2].Message; !strings.Contains(m, "baris lain") {
		t.Errorf("pesan baris ganda: %q", m)
	}
	s := c.state()
	if k := skuOf(t, s, "Kemeja Flanel"); k.PhysicalStock != 5 || k.MinPrice != 170_000 {
		t.Errorf("kolom yang tidak disebut ikut berubah: %+v", k)
	}
	if k := skuOf(t, s, "Tas"); k.MinPrice != 140_000 { // 139.950 dibulatkan ke atas
		t.Errorf("harga terendah bawaan: %+v", k)
	}
}

// Katalog penuh tetap cepat: impor 1.000 baris, lalu dashboard dimuat.
func TestImporSeribuBaris(t *testing.T) {
	t.Parallel()
	c := ownerShop(t)
	var rows []string
	for i := range 1000 {
		rows = append(rows, fmt.Sprintf(`{"code":"P-%d","name":"Produk %d","cogs":1000,"list_price":90000,"physical_stock":%d}`, i, i, i%9))
	}
	if got := c.imported(false, strings.Join(rows, ",")); got.Created != 1000 {
		t.Fatalf("%d dibuat, %d gagal", got.Created, got.Failed)
	}
	if s := c.state(); len(s.SKUs) != 1000 {
		t.Fatalf("%d produk", len(s.SKUs))
	}
}

func TestFotoHanyaUntukTokonya(t *testing.T) {
	t.Parallel()
	c := ownerShop(t)
	path := fmt.Sprintf("/api/products/%d/photo", c.post("/api/products", productBody, 200).SKUs[0].ID)
	c.post(path, fmt.Sprintf(`{"data":%q}`, base64.StdEncoding.EncodeToString([]byte("<svg onload=alert(1)>"))), 400)
	if s := c.post(path, photoBody(t), 200); s.SKUs[0].PhotoVersion == 0 {
		t.Fatal("foto tidak tersimpan")
	}
	c.get(path)
	c.visitor()
	c.post(path, photoBody(t), 404)
	req, _ := http.NewRequest("GET", c.url+path, nil)
	c.do(req, "", 404)
}

// Dari chat sungguhan: produk Rp10 dengan modal Rp15 dan biaya Rp28.000. Agen
// tidak boleh menawar lebih mahal dari harga normal, dan izin owner menutupnya.
func TestHargaNormalDiBawahBatas(t *testing.T) {
	t.Parallel()
	c := ownerShop(t)
	c.post("/api/products", `{"code":"B","name":"Baju putih ukuran M","cogs":15,"list_price":10,"min_price":1,"min_contribution":9,"physical_stock":1000,"safety_stock":100}`, 200)
	s := c.post("/api/conversations", `{"channel":"whatsapp","buyer":"Ani","text":"mau 10 pcs, harga 10 rupiah transfer"}`, 200)
	for _, m := range s.Messages {
		if strings.Contains(m.Text, "28.0") {
			t.Fatalf("menawar di atas harga normal: %q", m.Text)
		}
	}
	if len(s.Approvals) != 1 || s.Approvals[0].Status != "pending" {
		t.Fatalf("approval %+v, pesan %q", s.Approvals, s.Messages[0].Text)
	}
	s = c.post(fmt.Sprintf("/api/approvals/%d", s.Approvals[0].ID), `{"approve":true}`, 200)
	if o := orderOf(s, "Ani"); o.Amount != 100 {
		t.Fatalf("tagihan %d, demand %+v", o.Amount, s.Demands[0])
	}
}
