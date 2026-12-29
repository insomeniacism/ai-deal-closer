package app

import (
	"fmt"
	"strings"
	"testing"
)

// Mengambil alih lalu mengembalikan chat tidak boleh menghilangkan keputusan
// yang masih ditunggu buyer.
func TestPersetujuanKembaliSetelahChatDikembalikan(t *testing.T) {
	t.Parallel()
	c := start(t)
	s, chat := c.haggle("Budi")
	id := s.Approvals[0].ID
	c.post(chat+"/takeover", "", 200)
	s = c.post(chat+"/release", "", 200)
	if a := s.Approvals[0]; a.ID != id || a.Status != "pending" || s.Demands[0].Status != "needs_approval" {
		t.Fatalf("approval %+v, permintaan %+v", a, s.Demands[0])
	}
	messages := len(s.Messages)
	s = c.post(fmt.Sprintf("/api/approvals/%d", id), `{"approve":true}`, 200)
	c.check(s, 2, 1, map[string]string{"Budi": "reserved"})
	if len(s.Messages) != messages+2 { // tautan bayar dan jawaban agen
		t.Errorf("pesan setelah disetujui: %+v", s.Messages[:len(s.Messages)-messages])
	}
}

// Pesan buyer yang belum dibalas owner dijawab agen begitu chat dikembalikan.
func TestAgenMenjawabPesanYangTertinggal(t *testing.T) {
	t.Parallel()
	c := start(t)
	s, chat := c.haggle("Budi")
	id := s.Approvals[0].ID
	c.post(chat+"/takeover", "", 200)
	c.post(chat+"/messages", `{"text":"ya sudah 500rb transfer"}`, 200)
	s = c.post(chat+"/release", "", 200)
	if s.Messages[0].Sender != "agent" {
		t.Errorf("pesan terakhir %+v", s.Messages[0])
	}
	c.check(s, 2, 2, map[string]string{"Budi": "new"})
	s = c.post(chat+"/messages", `{"text":"iya"}`, 200)
	c.check(s, 2, 1, map[string]string{"Budi": "reserved"})
	for _, a := range s.Approvals {
		if a.ID == id && a.Status != "superseded" {
			t.Errorf("approval syarat lama %+v", a)
		}
	}

	// Yang sudah dibalas owner tidak dijawab dua kali.
	s, chat = c.haggle("Cici")
	c.post(chat+"/takeover", "", 200)
	c.post(chat+"/messages", `{"text":"halo?"}`, 200)
	c.post(chat+"/replies", `{"text":"Sebentar ya"}`, 200)
	if s = c.post(chat+"/release", "", 200); s.Messages[0].Sender != "owner" || s.Approvals[0].Status != "pending" {
		t.Errorf("pesan %+v, approval %+v", s.Messages[0], s.Approvals[0])
	}
}

// Deal yang sudah dikunci owner tidak meminta persetujuan lagi.
func TestKunciDealTidakMembukaPersetujuan(t *testing.T) {
	t.Parallel()
	c := start(t)
	_, chat := c.haggle("Budi")
	c.post(chat+"/takeover", "", 200)
	c.post(chat+"/deal", `{"qty":1,"price":440000,"payment":"transfer"}`, 200)
	s := c.post(chat+"/release", "", 200)
	for _, a := range s.Approvals {
		if a.Status == "pending" {
			t.Errorf("approval terbuka lagi: %+v", a)
		}
	}
	c.check(s, 2, 1, map[string]string{"Budi": "reserved"})
}

// Petunjuk server untuk agen tidak boleh sampai ke buyer.
func TestPetunjukAgenTidakTerkirimKeBuyer(t *testing.T) {
	t.Parallel()
	for name, decision := range map[string]string{"setuju": `{"approve":true}`, "tolak": `{"approve":false}`,
		"tawar": `{"approve":false,"counter":{"price":470000,"payment":"transfer"}}`} {
		t.Run(name, func(t *testing.T) {
			c, o := liveShop(t)
			path := c.connectWhatsApp()
			say := func(id, text string) {
				c.whatsapp(path, id, "628111", text, 200)
				c.exchange()
			}
			c.post(fmt.Sprintf("/api/products/%d", c.state().SKUs[0].ID), `{"min_price":460000}`, 200)
			for i, text := range []string{"bisa 430rb transfer?", "440rb deh", "mentok 445rb", "gimana kak?"} {
				say(fmt.Sprintf("wamid.%d", i), text)
			}
			s := c.state()
			if s.Approvals == nil || s.Approvals[0].Status != "pending" {
				t.Fatalf("approval %+v", s.Approvals)
			}
			o.take()
			s = c.post(fmt.Sprintf("/api/approvals/%d", s.Approvals[0].ID), decision, 200)
			c.exchange()
			sent := strings.Join(o.take(), "\n")
			if sent == "" {
				t.Error("buyer tidak dikabari keputusannya")
			}
			for _, m := range append([]row{{Text: sent}}, s.Messages...) {
				if strings.Contains(m.Text, "Panggil ") || strings.Contains(m.Text, "syarat yang diminta buyer") {
					t.Errorf("petunjuk internal terkirim: %s", m.Text)
				}
			}
		})
	}
}

// Bila agen berkata akan bertanya ke admin, pertanyaannya harus sampai ke owner
// dan bertahan sampai owner membalas.
func TestPertanyaanBuyerSampaiKeOwner(t *testing.T) {
	t.Parallel()
	c := shoeShop(t)
	s := c.talk("Ani", "tas kanvas ada?")
	path := fmt.Sprintf("/api/conversations/%d", s.Conversations[0].ID)
	if q := s.Conversations[0].Question; q != "" {
		t.Fatalf("pertanyaan yang sudah dijawab ikut tercatat: %q", q)
	}
	s = c.post(path+"/messages", `{"text":"ongkir ke Jayapura berapa?"}`, 200)
	if q := s.Conversations[0].Question; q != "ongkir ke Jayapura berapa?" || !strings.Contains(s.said(), "admin") {
		t.Fatalf("pertanyaan %q, jawaban %q", q, s.said())
	}
	c.post(path+"/messages", `{"text":"ada garansi?"}`, 200)
	c.post(path+"/messages", `{"text":"mau 1, transfer"}`, 200)
	s = c.post(path+"/messages", `{"text":"iya benar"}`, 200)
	if q := s.Conversations[0].Question; q != "ongkir ke Jayapura berapa? / ada garansi?" || s.Demands[0].Status != "reserved" {
		t.Fatalf("pertanyaan %q, deal %+v", q, s.Demands[0])
	}
	s = c.post(path+"/takeover", "", 200)
	if s.Conversations[0].Question == "" {
		t.Fatal("pertanyaan hilang sebelum dibalas")
	}
	if s = c.post(path+"/replies", `{"text":"Ongkirnya 60 ribu, garansi jahitan 1 bulan"}`, 200); s.Conversations[0].Question != "" {
		t.Fatalf("masih menunggu setelah dibalas: %q", s.Conversations[0].Question)
	}
}
