package app

import (
	"fmt"
	"strings"
	"testing"

	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/platform/config"
)

// Toko pengunjung berisi deal contoh di setiap tahap, hasil mesin yang asli.
func TestDataContohMengisiSetiapTahap(t *testing.T) {
	t.Parallel()
	c := start(t)
	for range 2 { // pengisian ulang memberi hasil yang sama
		s := c.post("/api/demo/reset", "", 200)
		c.check(s, 11, 9, map[string]string{
			"Rani": "fulfilled", "Dimas": "expired", "Fajar": "rejected", "Pembeli Shopee": "fulfilled",
			"Sari": "fulfilled", "Rina": "needs_approval", "Budi": "needs_approval", "Andi": "reserved", "Maya": "new",
		})
		pending := 0
		for _, a := range s.Approvals {
			if a.Status == "pending" {
				pending++
			}
		}
		if len(s.Demands) != 9+len(demo.SampleHistory) || pending != 1 {
			t.Fatalf("%d deal, %d approval menunggu", len(s.Demands), pending)
		}
		if len(s.FollowUps) != 1 || !strings.Contains(s.FollowUps[0].Text, "Kak Rina") {
			t.Fatalf("follow-up contoh %+v", s.FollowUps)
		}
	}
	// Tahap terakhir contoh bisa diteruskan seperti deal biasa.
	s := c.post("/pay/"+orderOf(c.state(), "Andi").Token, "", 200)
	c.check(s, 10, 9, map[string]string{"Andi": "fulfilled"})
}

// Akun percobaan lokal: owner biasa, tokonya sudah berisi data contoh.
func TestOwnerDenganDataContoh(t *testing.T) {
	t.Parallel()
	c := start(t)
	if err := AddSampleOwner(t.Context(), c.srv.db, config.Production, "owner@contoh.test", "kata-sandi-panjang", "Toko"); err == nil {
		t.Fatal("data contoh diterima di production")
	}
	if err := AddSampleOwner(t.Context(), c.srv.db, config.Development, "owner@contoh.test", "kata-sandi-panjang", "Toko"); err != nil {
		t.Fatal(err)
	}
	c.post("/api/login", loginBody, 200)
	s := c.state()
	if len(s.Demands) != 9+len(demo.SampleHistory) {
		t.Fatalf("%d deal contoh", len(s.Demands))
	}
	c.post("/pay/"+orderOf(s, "Andi").Token, "", 200)
	c.post("/api/demo/reset", "", 409)
}

func TestOwnerMulaiDariTokoKosong(t *testing.T) {
	t.Parallel()
	c := start(t)
	addOwner(t, c.srv)
	c.post("/api/login", loginBody, 200)
	if s := c.state(); len(s.SKUs)+len(s.Demands) != 0 {
		t.Fatalf("toko owner terisi: %+v", s.SKUs)
	}
	c.post("/api/conversations", `{"channel":"whatsapp","buyer":"Ani","text":"halo"}`, 404)
	c.post("/api/products", strings.Replace(productBody, `"min_price":170000`, `"min_price":210000`, 1), 400)
	c.check(c.post("/api/products", productBody, 200), 3, 3, nil)
	path := fmt.Sprintf("/api/products/%d", c.state().SKUs[0].ID)

	s := c.talk("Ani", "mau 2 pcs, 200rb transfer", "iya benar kak")
	c.check(s, 3, 1, map[string]string{"Ani": "reserved"})
	c.post(path, strings.Replace(productBody, `"physical_stock":3`, `"physical_stock":1`, 1), 409)

	// Menambah stok langsung memenuhi daftar tunggu dan mengirim tautan bayar.
	s = c.talk("Bima", "mau 2 pcs, 200rb transfer", "iya benar kak")
	c.check(s, 3, 1, map[string]string{"Bima": "waitlisted"})
	s = c.post(path, strings.Replace(productBody, `"physical_stock":3`, `"physical_stock":10`, 1), 200)
	c.check(s, 10, 6, map[string]string{"Bima": "reserved"})
	if orderOf(s, "Bima").Token == "" {
		t.Fatal("tautan bayar belum dibuat")
	}
}

// haggle menawar sampai approval diminta di harga Rp445.000.
func (c *client) haggle(buyer string) (s snapshot, chat string) {
	c.t.Helper()
	s = c.post("/api/conversations", fmt.Sprintf(`{"channel":"whatsapp","buyer":%q,"text":"bisa 430rb transfer?"}`, buyer), 200)
	chat = fmt.Sprintf("/api/conversations/%d", s.Conversations[0].ID)
	c.post(chat+"/messages", `{"text":"440rb deh"}`, 200)
	s = c.post(chat+"/messages", `{"text":"mentok 445rb"}`, 200)
	if s.Approvals[0].Status != "pending" {
		c.t.Fatalf("approval %+v", s.Approvals[0])
	}
	return s, chat
}

func TestOwnerMenawarkanSyaratLain(t *testing.T) {
	t.Parallel()
	c := start(t)
	s, chat := c.haggle("Budi")
	path := fmt.Sprintf("/api/approvals/%d", s.Approvals[0].ID)
	c.post(path, `{"approve":true,"counter":{"price":448000,"payment":"transfer"}}`, 400)
	c.post(path, `{"approve":false,"counter":{"price":440000,"payment":"transfer"}}`, 400)
	s = c.post(path, `{"approve":false,"counter":{"price":448000,"payment":"transfer"}}`, 200)
	if !strings.Contains(s.Messages[0].Text, "Rp448.000") {
		t.Fatalf("tawaran owner tidak sampai ke buyer: %q", s.Messages[0].Text)
	}
	c.check(s, 2, 2, nil)
	c.post(path, `{"approve":true}`, 409)

	// Harga lama tetap tidak boleh dipakai; hanya tawaran owner yang berlaku.
	s = c.post(chat+"/messages", `{"text":"oke setuju"}`, 200)
	c.check(s, 2, 1, map[string]string{"Budi": "reserved"})
	if o := orderOf(s, "Budi"); o.Amount != 448_000 {
		t.Fatalf("tagihan %d", o.Amount)
	}

	// Di luar chat: buyer menerima lewat jalur yang sama dengan tawaran biasa.
	c.acceptCOD()
	s = c.post("/api/demands", `{"channel":"whatsapp","buyer":"Sari","qty":1,"price":510000,"payment":"cod"}`, 200)
	s = c.post(fmt.Sprintf("/api/approvals/%d", s.Approvals[0].ID), `{"approve":false,"counter":{"price":440000,"payment":"transfer"}}`, 200)
	c.check(s, 2, 1, map[string]string{"Sari": "needs_approval"})
	s = c.post(fmt.Sprintf("/api/demands/%d/accept-offer", demandID(s, "Sari")), "", 200)
	c.check(s, 2, 0, map[string]string{"Sari": "reserved"})
}

func TestBuyerMenolakSyaratOwner(t *testing.T) {
	t.Parallel()
	c := start(t)
	s, chat := c.haggle("Budi")
	c.post(fmt.Sprintf("/api/approvals/%d", s.Approvals[0].ID), `{"approve":false,"counter":{"price":448000,"payment":"transfer"}}`, 200)
	s = c.post(chat+"/messages", `{"text":"tetap 445rb"}`, 200)
	c.check(s, 2, 2, map[string]string{"Budi": "needs_approval"})
	if len(s.Approvals) != 2 || s.Approvals[0].Status != "pending" {
		t.Fatalf("harga di bawah izin owner harus ditanyakan lagi: %+v", s.Approvals)
	}
}

func TestOwnerMengambilAlihChat(t *testing.T) {
	t.Parallel()
	c := start(t)
	s, chat := c.haggle("Budi")
	id := s.Approvals[0].ID
	c.post(chat+"/replies", `{"text":"halo"}`, 409)
	c.post(chat+"/deal", `{"qty":1,"price":440000,"payment":"transfer"}`, 409)

	s = c.post(chat+"/takeover", "", 200)
	if !s.Conversations[0].OwnerHandles || s.Approvals[0].Status != "superseded" || s.Runs[0].Status != "superseded" {
		t.Fatalf("chat %+v approval %+v run %+v", s.Conversations[0], s.Approvals[0], s.Runs[0])
	}
	c.post(fmt.Sprintf("/api/approvals/%d", id), `{"approve":true}`, 409)
	runs := len(s.Runs)
	s = c.post(chat+"/messages", `{"text":"ini dengan owner?"}`, 200)
	if len(s.Runs) != runs || s.Messages[0].Sender != "buyer" {
		t.Fatal("agen tetap menjawab chat yang dipegang owner")
	}
	s = c.post(chat+"/replies", `{"text":"Iya, saya owner. 440rb boleh."}`, 200)
	if s.Messages[0].Sender != "owner" {
		t.Fatalf("balasan %+v", s.Messages[0])
	}

	// Owner boleh di bawah mandatnya sendiri, tetapi tidak melebihi stok.
	c.post(chat+"/deal", `{"qty":3,"price":440000,"payment":"transfer"}`, 409)
	c.post(chat+"/deal", `{"qty":0,"price":440000,"payment":"transfer"}`, 400)
	s = c.post(chat+"/deal", `{"qty":1,"price":440000,"payment":"transfer"}`, 200)
	c.check(s, 2, 1, map[string]string{"Budi": "reserved"})
	if o := orderOf(s, "Budi"); o.Amount != 440_000 || !strings.Contains(s.Messages[0].Text, "/i/"+o.Token) {
		t.Fatalf("order %+v, pesan %q", o, s.Messages[0].Text)
	}
	c.post(chat+"/deal", `{"qty":1,"price":440000,"payment":"transfer"}`, 409)

	c.post(chat+"/release", "", 200)
	s = c.post(chat+"/messages", `{"text":"makasih"}`, 200)
	if s.Messages[0].Sender != "agent" {
		t.Fatal("agen tidak kembali menjawab")
	}
	c.post("/api/conversations/999/takeover", "", 404)
}

// Harga yang mungkin salah ketik tidak langsung menahan stok atau ditagih,
// juga ketika buyer lain memicu pembagian stok.
func TestHargaBuyerDikonfirmasiSebelumDitagih(t *testing.T) {
	t.Parallel()
	c := start(t)
	s := c.post("/api/conversations", `{"channel":"whatsapp","buyer":"Budi","text":"mau 1, 499.999 transfer"}`, 200)
	chat := fmt.Sprintf("/api/conversations/%d", s.Conversations[0].ID)
	c.check(s, 2, 2, map[string]string{"Budi": "new"})
	if !strings.Contains(s.Messages[0].Text, "Rp499.999") || !strings.HasSuffix(s.Messages[0].Text, "?") {
		t.Fatalf("buyer tidak ditanya dulu: %q", s.Messages[0].Text)
	}
	s = c.talk("Ani", "mau 1, 500rb transfer", "iya benar kak")
	c.check(s, 2, 1, map[string]string{"Budi": "new", "Ani": "reserved"})

	// Angka yang dikoreksi ditanyakan lagi, lalu "iya" menutup deal di harga itu.
	s = c.post(chat+"/messages", `{"text":"eh salah, 480rb"}`, 200)
	c.check(s, 2, 1, map[string]string{"Budi": "new"})
	s = c.post(chat+"/messages", `{"text":"iya benar"}`, 200)
	c.check(s, 2, 0, map[string]string{"Budi": "reserved"})
	if o := orderOf(s, "Budi"); o.Amount != 480_000 {
		t.Fatalf("tagihan %d", o.Amount)
	}
}
