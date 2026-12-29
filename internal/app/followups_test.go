package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/followups"
)

// quietChat membuka chat yang ditawar balik agen, lalu buyernya diam selama d.
func (c *client) quietChat(buyer, text string, d time.Duration) (snapshot, string) {
	c.t.Helper()
	s := c.post("/api/conversations", fmt.Sprintf(`{"channel":"whatsapp","buyer":%q,"text":%q}`, buyer, text), 200)
	c.now = c.now.Add(d)
	return c.state(), fmt.Sprintf("/api/conversations/%d", s.Conversations[0].ID)
}

func last(s snapshot) row { return s.Messages[0] } // terbaru lebih dulu

func TestFollowUpMenungguKeputusanOwner(t *testing.T) {
	t.Parallel()
	c := start(t)
	s, chat := c.quietChat("Rina Sari", "Sepatu ukuran 42 bisa 430rb? Transfer", 3*time.Hour-time.Minute)
	if len(s.FollowUps) != 0 {
		t.Fatalf("diusulkan terlalu cepat: %+v", s.FollowUps)
	}
	c.now = c.now.Add(time.Minute)
	s = c.state()
	sent := len(s.Messages)
	if len(s.FollowUps) != 1 || s.FollowUps[0].Kind != "quiet" || s.FollowUps[0].DemandID == 0 {
		t.Fatalf("usulan %+v", s.FollowUps)
	}
	text := s.FollowUps[0].Text
	if !strings.HasPrefix(text, "Halo Kak Rina, Sepatu Hitam Ukuran 42 masih tersedia di harga Rp") || strings.Contains(text, "430.000") {
		t.Fatalf("teks %q", text)
	}
	if n := len(c.state().Messages); n != sent {
		t.Fatal("pesan terkirim tanpa keputusan owner")
	}
	s = c.post(chat+"/follow-up", fmt.Sprintf(`{"text":%q}`, text), 200)
	if m := last(s); m.Text != text || m.Sender != "agent" || len(s.FollowUps) != 0 {
		t.Fatalf("setelah dikirim: %+v, %+v", m, s.FollowUps)
	}
	c.now = c.now.Add(24 * time.Hour)
	if s = c.state(); len(s.FollowUps) != 0 {
		t.Fatalf("diusulkan dua kali: %+v", s.FollowUps)
	}
	c.post(chat+"/follow-up", `{"text":"lagi"}`, 409)
	c.post(chat+"/follow-up/skip", "", 409)

	// Buyer mengiyakan follow-up, dan agen melanjutkan sampai tagihan.
	s = c.post(chat+"/messages", `{"text":"Oke setuju"}`, 200)
	if o := orderOf(s, "Rina Sari"); o.Status != "pending" || o.Amount <= 430_000 {
		t.Fatalf("pesanan setelah follow-up: %+v", o)
	}
}

func TestFollowUpDiubahAtauDilewati(t *testing.T) {
	t.Parallel()
	c := start(t)
	s, chat := c.quietChat("Rina", "Sepatu ukuran 42 bisa 430rb? Transfer", 4*time.Hour)
	if len(s.FollowUps) != 1 {
		t.Fatalf("usulan %+v", s.FollowUps)
	}
	s = c.post(chat+"/follow-up", `{"text":"  Halo Rina, masih saya simpan ya  "}`, 200)
	if m := last(s); m.Sender != "owner" || m.Text != "Halo Rina, masih saya simpan ya" {
		t.Fatalf("pesan yang diubah %+v", m)
	}
	_, chat = c.quietChat("Tono", "Sepatu ukuran 42 bisa 430rb? Transfer", 4*time.Hour)
	c.post(chat+"/follow-up", `{"text":" "}`, 400)
	before := len(c.state().Messages)
	if s = c.post(chat+"/follow-up/skip", "", 200); len(s.FollowUps) != 0 || len(s.Messages) != before {
		t.Fatalf("setelah dilewati: %+v", s.FollowUps)
	}
}

func TestFollowUpTidakDiusulkan(t *testing.T) {
	t.Parallel()
	c := start(t)
	ask := "Sepatu ukuran 42 bisa 430rb? Transfer"
	list := func() []followups.View { // langsung ke modulnya, karena sesi demo juga habis setelah tujuh hari
		t.Helper()
		s, err := c.srv.tenant(t.Context(), domain.StoreID(c.store))
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.followUps().List(t.Context(), c.srv.db)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	for name, change := range map[string]func(chat string){
		"dipegang owner": func(chat string) { c.post(chat+"/takeover", "", 200) },
		"buyer menolak":  func(chat string) { c.post(chat+"/messages", `{"text":"Gak jadi deh kak"}`, 200) },
		"stok habis": func(string) {
			c.post(fmt.Sprintf("/api/products/%d", c.state().SKUs[0].ID), `{"physical_stock":0}`, 200)
		},
		"menunggu izin owner": func(chat string) {
			for _, text := range []string{"440rb deh", "mentok 445rb"} { // tawaran balik habis, jadi agen meminta izin
				c.post(chat+"/messages", fmt.Sprintf(`{"text":%q}`, text), 200)
			}
		},
	} {
		c.clean()
		_, chat := c.quietChat("Rina", ask, 0)
		change(chat)
		c.now = c.now.Add(4 * time.Hour)
		if got := list(); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Setelah tujuh hari, balasan buyer memulai chat baru.
	c.clean()
	c.quietChat("Rina", ask, 0)
	c.now = c.now.Add(7*24*time.Hour - time.Minute)
	if got := list(); len(got) != 1 {
		t.Errorf("belum tujuh hari: %+v", got)
	}
	c.now = c.now.Add(time.Minute)
	if got := list(); len(got) != 0 {
		t.Errorf("sudah tujuh hari: %+v", got)
	}
	c.visitor()
	// Toko lain tidak bisa memutuskan follow-up toko ini.
	c.clean()
	_, chat := c.quietChat("Rina", ask, 4*time.Hour)
	c.visitor()
	c.post(chat+"/follow-up", `{"text":"halo"}`, 409)
}

func TestFollowUpTagihanHampirLewat(t *testing.T) {
	t.Parallel()
	c := start(t)
	s := c.post("/api/conversations", `{"channel":"whatsapp","buyer":"Andi","text":"Mau 1, 480rb transfer"}`, 200)
	chat := fmt.Sprintf("/api/conversations/%d", s.Conversations[0].ID)
	s = c.post(chat+"/messages", `{"text":"Iya benar"}`, 200)
	o := orderOf(s, "Andi")
	if o.Status != "pending" {
		t.Fatalf("belum ada tagihan: %+v", s.Messages)
	}
	c.now = c.now.Add(demo.Mandate.ReservationTTL*3/4 - time.Second)
	if s = c.state(); len(s.FollowUps) != 0 {
		t.Fatalf("diingatkan terlalu cepat: %+v", s.FollowUps)
	}
	c.now = c.now.Add(time.Second)
	s = c.state()
	if len(s.FollowUps) != 1 || s.FollowUps[0].Kind != "unpaid" || s.FollowUps[0].DueAt == 0 ||
		!strings.Contains(s.FollowUps[0].Text, "/i/"+o.Token) || !strings.Contains(s.FollowUps[0].Text, "Rp480.000") || !strings.Contains(s.FollowUps[0].Text, "16.15 WIB") {
		t.Fatalf("usulan %+v", s.FollowUps)
	}
	// Buyer membayar sebelum owner menekan Kirim.
	c.post("/pay/"+o.Token, "", 200)
	c.post(chat+"/follow-up", fmt.Sprintf(`{"text":%q}`, s.FollowUps[0].Text), 409)
}
