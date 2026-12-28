package agent_test

import (
	"strings"
	"testing"
)

// Dari chat sungguhan: buyer menulis "dua-duanya" lalu ditagih dua pasang.
func TestJumlahHarusDariBuyer(t *testing.T) {
	m := &script{steps: []step{
		calls("submit_offer", `{"qty":2,"price":500000,"payment":"transfer"}`), // tidak pernah disebut
		calls("submit_offer", `{"qty":1,"price":500000,"payment":"transfer"}`),
		calls("reserve_stock", `{}`), // belum dipastikan
		text("Sepatu Hitam Ukuran 42, 1 pasang Rp500.000 transfer. Sudah benar, Kak?"),
		calls("accept_offer", `{}`), calls("reserve_stock", `{}`), text("Siap, Kak."),
	}}
	w := newWorld(t, m)
	w.chat("mau sepatunya dong")
	w.want(`SELECT count(*) FROM promises`, "0")
	w.want(`SELECT group_concat(qty) FROM demands`, "1")
	w.say("iya benar")
	w.want(demandNow, "reserved")
	w.want(`SELECT count(*) FROM audit_traces WHERE tool = 'chat:submit_offer' AND error LIKE '%tidak pernah menyebut jumlah 2%'`, "1")
}

func TestIzinOwnerButuhJumlah(t *testing.T) {
	w := newWorld(t, &script{steps: []step{
		calls("submit_offer", `{"qty":1,"price":400000,"payment":"transfer"}`),
		calls("request_approval", `{"reason":"x"}`),
		text("Mau berapa pasang, Kak, dan bayarnya transfer?"),
	}})
	w.chat("400rb boleh?")
	w.want(`SELECT count(*) FROM approvals`, "0")
	w.want(lastMessage, "Mau berapa pasang, Kak, dan bayarnya transfer?")
}

// Dari chat sungguhan: "saya mau beli sepatu dan stiker" hanya dijawab stikernya.
func TestProdukYangTerlewatDitanyakanServer(t *testing.T) {
	w := stocked(t, &script{steps: []step{
		text("Tas Kanvas Krem mau berapa, Kak?"), text("Tas Kanvas Krem mau berapa, Kak?"),
	}})
	w.ok(w.StartConversation(t.Context(), 0, "whatsapp", "Ani", "tertarik sepatu dan tas"))
	w.want(lastMessage, "Tas Kanvas Krem mau berapa, Kak? Untuk sepatu, mau yang mana, Kak: Sepatu Hitam Ukuran 42, Sepatu Hitam Ukuran 41?")
}

func TestKabarMenungguOwnerTidakDiulang(t *testing.T) {
	const offer = `{"qty":1,"price":440000,"payment":"transfer"}`
	w := newWorld(t, &script{steps: []step{
		calls("submit_offer", offer), calls("request_approval", `{"reason":"x"}`),
		calls("request_approval", `{"reason":"y"}`),
	}})
	w.chat("1 pasang 440rb transfer")
	first := `SELECT count(DISTINCT text) FROM messages WHERE sender = 'agent'`
	w.want(first, "1")
	w.say("gimana kak?")
	w.want(first, "2")
}

// Harga yang disetujui sama dengan yang ditulis owner: izinnya tetap diminta,
// tetapi buyer dan owner diberi tahu bahwa harganya memang dari owner.
func TestHargaDariOwnerDikonfirmasi(t *testing.T) {
	for _, tc := range []struct{ owner, buyer, text, card string }{
		{"kita bisa nya di harga 449.999 kak gimana?", "ya udah 449.999 aja, 1 pasang transfer",
			"Siap Kak, Rp449.999 seperti yang tadi disebut owner. Saya minta konfirmasi terakhir dulu ya, setelah itu tautan bayarnya saya kirim.", "1"},
		{"449.999 belum bisa ya kak", "ayolah 449.999, 1 pasang transfer",
			"Untuk syarat itu saya perlu persetujuan owner dulu, ya. Saya kabari begitu ada jawaban.", "0"},
	} {
		w := newWorld(t, &script{steps: []step{text("Halo Kak, ada yang dicari?"),
			calls("submit_offer", `{"qty":1,"price":449999,"payment":"transfer"}`), calls("request_approval", `{"reason":""}`)}})
		w.chat("halo")
		_, err := w.db.Exec(`INSERT INTO messages (store_id, conversation_id, sender, text, created_at) SELECT store_id, id, 'owner', ?, created_at FROM conversations`, tc.owner)
		w.ok(err)
		w.say(tc.buyer)
		w.want(lastMessage, tc.text)
		w.want(`SELECT count(*) FROM approvals WHERE reason LIKE 'Anda menyebut Rp449.999 di chat, dan pembeli sudah setuju.%'`, tc.card)
		w.want(`SELECT count(*) FROM promises`, "0")
	}
}

func TestInstruksiMengikutiTahap(t *testing.T) {
	m := &script{steps: []step{
		calls("submit_offer", `{"qty":1,"price":500000,"payment":"transfer"}`), calls("reserve_stock", `{}`), text("Siap, Kak."), text("Tautannya di atas ya, Kak."),
	}}
	w := newWorld(t, m)
	w.chat("1 pasang 500rb transfer")
	w.say("oke makasih")
	first, last := m.seen[0].System, m.seen[len(m.seen)-1].System
	if !strings.Contains(first, "Tahap sekarang: membahas pesanan") || strings.Contains(first, "cancel_order") {
		t.Error("tahap pertama salah")
	}
	if !strings.Contains(last, "Tahap sekarang: menunggu pembayaran") || strings.Contains(last, "counteroffer") {
		t.Error("tahap terakhir salah")
	}
}
