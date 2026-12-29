package agent_test

import (
	"fmt"
	"strings"
	"testing"

	"ai-deal-closer/internal/agent"
)

const (
	orderStatesNow = `SELECT coalesce(group_concat(p.status || ' ' || p.price, ', '), '') FROM (SELECT * FROM promises ORDER BY id) p`
	askedPriceNow  = `SELECT price FROM demands ORDER BY id DESC LIMIT 1`
)

func (w *world) say(text string) {
	w.t.Helper()
	w.ok(w.Say(w.t.Context(), 1, text))
}

// order memesan satu produk lalu mengiyakan rinciannya.
func (w *world) order(text string) {
	w.t.Helper()
	w.chat(text)
	w.want(`SELECT count(*) FROM promises`, "0")
	w.say("iya benar kak")
}

// placed adalah langkah model untuk order("mau 1, 500rb transfer").
func placed(then ...step) []step {
	return append([]step{calls("submit_offer", `{"qty":1,"price":500000,"payment":"transfer"}`), text("1 pasang Rp500.000, transfer. Sudah benar, Kak?"),
		calls("accept_offer", `{}`), calls("reserve_stock", `{}`), calls("create_payment_link", `{}`), text("Tautannya sudah saya kirim, Kak.")}, then...)
}

func (w *world) stockFree(want int) {
	w.t.Helper()
	n, err := w.l.Available(w.t.Context(), w.sku)
	w.ok(err)
	if n != want {
		w.t.Fatalf("stok bebas %d, mau %d", n, want)
	}
}

// Agen pernah bilang "sudah dibatalkan" sementara tautannya masih bisa dibayar.
func TestBuyerMembatalkanPesanannya(t *testing.T) {
	w := newWorld(t, agent.Rules{})
	free, err := w.l.Available(t.Context(), w.sku)
	w.ok(err)
	w.order("mau 1, 500rb transfer")
	w.stockFree(free - 1)
	w.say("udah dibatalin belum kak?") // hanya bertanya
	w.stockFree(free - 1)
	w.say("aduh uangnya kurang, batalin aja dulu kak")
	w.stockFree(free)
	w.want(demandNow, "released")
	w.want(`SELECT count(*) FROM messages WHERE sender = 'system' AND text LIKE '%dibatalkan. Tautan bayarnya tidak berlaku lagi.'`, "1")
	w.want(`SELECT count(*) FROM audit_traces WHERE tool = 'chat:cancel_order' AND error = ''`, "1")
}

func TestKlaimBatalDanPembatalanTanpaDiminta(t *testing.T) {
	cancel := calls("cancel_order", `{"product_id":1}`)

	// Model mengaku membatalkan tanpa tool, lalu dikoreksi.
	m := &script{steps: placed(text("Siap Kak, pesanannya sudah dibatalkan."), text("Siap Kak, pesanannya sudah dibatalkan."), cancel, text("Pesanannya sudah dibatalkan ya, Kak."))}
	w := newWorld(t, m)
	w.order("mau 1, 500rb transfer")
	w.say("batalin aja kak")
	w.want(runStatus, "done")
	w.want(orderStatesNow, "released 500000")

	// Model yang tidak pernah memanggil tool diteruskan aturan tetap.
	w = newWorld(t, &script{steps: placed(text("Oke Kak, pesanannya sudah saya batalkan."))})
	w.order("mau 1, 500rb transfer")
	w.say("cancel kak")
	w.want(orderStatesNow, "released 500000")

	// Buyer tidak memintanya: ditolak, dan klaimnya tidak terkirim.
	w = newWorld(t, &script{steps: placed(cancel, text("Pesanan Kakak sudah dibatalkan."), text("Pesanan Kakak masih aktif ya."))})
	w.order("mau 1, 500rb transfer")
	for _, q := range []string{"jangan dibatalin ya kak", "kalau dibatalin gimana?"} {
		w.say(q)
		w.want(orderStatesNow, "active 500000")
		w.want(lastMessage, "Pesanan Kakak masih aktif ya.")
	}
}

func TestPesananCODDanLunasTidakDibatalkanAgen(t *testing.T) {
	w := newWorld(t, agent.Rules{})
	w.order("mau 1, 500rb transfer")
	_, err := w.l.ConfirmPayment(t.Context(), w.str(`SELECT payment_token FROM orders`), "uji", 500_000)
	w.ok(err)
	w.say("batalin kak")
	w.want(orderStatesNow, "fulfilled 500000")

	m := &script{steps: []step{calls("submit_offer", codOffer), calls("request_approval", `{"reason":"x"}`), calls("reserve_stock", `{}`), calls("create_payment_link", `{}`), text("Siap Kak."),
		calls("cancel_order", `{"product_id":1}`), text("Saya sampaikan ke admin ya, Kak.")}}
	w = newWorld(t, m)
	w.chat("mau 1, 510rb cod")
	w.want(`SELECT count(*) FROM promises`, "0") // COD selalu menunggu owner
	w.ok(w.l.DecideApproval(t.Context(), 1, true, ""))
	w.ok(w.ResumeApproval(t.Context(), 1))
	w.want(orderStatesNow, "active 510000")
	w.say("batalin kak")
	w.want(orderStatesNow, "active 510000")
	w.want(`SELECT question FROM conversations`, "batalin kak")
}

// Dua pesanan belum dibayar: "batalin" saja tidak cukup jelas.
func TestBatalSalahSatuPesanan(t *testing.T) {
	w := stocked(t, agent.Rules{})
	w.order("mau 1 sepatu ukuran 42, 500rb transfer")
	w.say("tas kanvas krem ada?")
	w.say("mau 2 pcs, transfer")
	w.say("iya kak")
	w.want(orderStatesNow, "active 500000, active 185000")
	w.say("batalin kak")
	w.want(orderStatesNow, "active 500000, active 185000")
	w.say("tasnya aja yang dibatalin, tas kanvas krem")
	w.want(orderStatesNow, "active 500000, released 185000")
}

// Tautan bayar tidak mengunci harga selama belum dibayar.
func TestMenawarSetelahTautanTerkirim(t *testing.T) {
	w := newWorld(t, agent.Rules{})
	free, err := w.l.Available(t.Context(), w.sku)
	w.ok(err)
	w.order("mau 1, 500rb transfer")
	first := w.str(`SELECT payment_token FROM orders`)

	w.say("bisa kurang kak?")
	if got := w.str(lastMessage); !strings.Contains(got, "harga berapa") {
		t.Fatalf("jawaban %q", got)
	}
	w.say("350 deh kak")
	w.want(orderStatesNow, "active 500000") // yang lama tetap berlaku selama ditawar
	w.want(`SELECT terms ->> 'price' FROM offers ORDER BY id DESC LIMIT 1`, "475000")
	w.stockFree(free - 1)

	w.say("oke setuju")
	w.want(orderStatesNow, "released 500000, active 475000")
	w.stockFree(free - 1)
	w.want(`SELECT group_concat(text, ' | ') LIKE '%dibatalkan%Total Rp475.000%' FROM (SELECT text FROM messages WHERE sender = 'system' ORDER BY id)`, "1")

	// Tawaran berikutnya tidak lebih mahal dari yang sudah disepakati.
	w.say("460 deh kak")
	w.say("iya kak")
	w.want(orderStatesNow, "released 500000, released 475000, active 460000")
	w.say("440rb kak")
	w.want(`SELECT max(terms ->> 'price') FROM offers WHERE demand_id = (SELECT max(id) FROM demands)`, "460000")

	// Pesanan yang berjalan dibayar saat buyer masih menawar.
	_, err = w.l.ConfirmPayment(t.Context(), w.str(`SELECT payment_token FROM orders ORDER BY id DESC LIMIT 1`), "uji", 460_000)
	w.ok(err)
	w.want(`SELECT count(*) FROM demands WHERE status IN ('new', 'waitlisted', 'needs_approval', 'reserved')`, "0")
	o, err := w.l.ConfirmPayment(t.Context(), first, "uji", 500_000)
	w.ok(err)
	if o.Status != "refund_due" {
		t.Fatalf("tautan lama yang dibayar: %s", o.Status)
	}
}

func TestSyaratSamaTidakMembuatTautanBaru(t *testing.T) {
	w := newWorld(t, agent.Rules{})
	w.order("mau 1, 500rb transfer")
	w.say("440rb kak")
	w.say("ya udah 500rb transfer deh")
	w.want(orderStatesNow, "active 500000")
	w.want(`SELECT count(*) FROM orders`, "1")
	w.want(`SELECT count(*) FROM demands WHERE status = 'new'`, "0")
}

// Stok untuk jumlah baru kurang: pesanan lama tidak ikut hilang.
func TestTambahJumlahMelebihiStok(t *testing.T) {
	w := newWorld(t, &script{steps: placed(
		calls("submit_offer", `{"qty":900,"price":500000,"payment":"transfer"}`), text("900 pasang, satuannya Rp500.000, total Rp450.000.000, transfer. Sudah benar, Kak?"),
		calls("accept_offer", `{}`), calls("reserve_stock", `{}`), text("Maaf Kak, stoknya kurang. Pesanan yang tadi tetap berlaku."),
	)})
	w.order("mau 1, 500rb transfer")
	w.say("jadi 900 pcs ya")
	w.say("iya kak")
	w.want(`SELECT count(*) FROM audit_traces WHERE tool = 'chat:reserve_stock' AND error LIKE '%yang lama tetap berlaku'`, "1")
	w.want(orderStatesNow, "active 500000")
}

func TestCaraBayarDipastikanSebelumTagihan(t *testing.T) {
	w := newWorld(t, agent.Rules{})
	w.chat("mau 1 pcs dong kak")
	w.want(`SELECT count(*) FROM promises`, "0")
	w.say("transfer aja")
	w.want(orderStatesNow, "active 500000")
}

// "707.499" untuk rumah Rp725 juta pernah dicatat sebagai Rp707.499.
func TestHargaSingkatBarangMahal(t *testing.T) {
	w := newWorld(t, agent.Rules{})
	for _, q := range []string{`UPDATE mandates SET list_price = 725000000, min_price = 690000000`, `UPDATE skus SET cogs = 610000000`} {
		if _, err := w.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	w.chat("kalo 707.499 transfer gimana bisa gk?")
	w.want(askedPriceNow, "707499000")
	w.want(`SELECT count(*) FROM promises`, "0")
	if got := w.str(lastMessage); !strings.Contains(got, "Rp707.499.000") || !strings.Contains(got, "benar") {
		t.Fatalf("jawaban %q", got)
	}
	w.say("iya kak")
	w.want(orderStatesNow, "active 707499000")
}

func TestHargaKiraKira(t *testing.T) {
	for _, s := range []string{"saya cuma punya 400 an dikit", "saya cuma punya 400an kak", "400 ribuan bisa?", "budgetku 400rban"} {
		w := newWorld(t, agent.Rules{})
		w.chat(s)
		w.want(runStatus, "done")
		w.want(askedPriceNow, "400000")
		w.want(`SELECT count(*) FROM offers`, "1")
	}
}

// Buyer menulis harga di atas tawaran kita: hampir selalu salah ketik.
func TestHargaLebihTinggiDariTawaranDitanyakan(t *testing.T) {
	m := &script{steps: []step{
		calls("submit_offer", `{"qty":1,"price":430000,"payment":"transfer"}`), calls("counteroffer", `{}`), text("Saya bisa Rp475.000, Kak."),
		calls("submit_offer", `{"qty":1,"price":499999,"payment":"transfer"}`), text("Rp499.999, Kak? Tadi saya sudah kasih Rp475.000. Mau yang mana?"),
	}}
	w := newWorld(t, m)
	w.chat("1 pasang 430rb transfer ya")
	w.say("499.999 deh kak")
	w.want(runStatus, "done")
	w.want(`SELECT count(*) FROM promises`, "0")
	if got := fmt.Sprint(m.seen[len(m.seen)-1].Messages); !strings.Contains(got, "lebih tinggi dari Rp475.000") {
		t.Fatalf("model tidak diberi tahu: %s", got)
	}
}

// Setelah tautan terkirim, buyer biasa mengirim alamat dan nomor telepon.
func TestAlamatBukanTawaran(t *testing.T) {
	w := newWorld(t, &script{steps: placed(
		text("Siap Kak, alamatnya sudah saya terima."),
	)})
	w.order("mau 1, 500rb transfer")
	for _, s := range []string{"kirim ke Jl. Mawar no 350 ya", "hp saya 081234567890", "udah aku tf 505.000 ya kak"} {
		w.say(s)
		w.want(runStatus, "done")
	}
	w.want(orderStatesNow, "active 500000")
	w.want(`SELECT count(*) FROM demands`, "1")
}

func TestMenolakTanpaMenanyakanHarga(t *testing.T) {
	m := &script{steps: placed(
		text("Rp500.000 transfer sudah paling pas, Kak."), text("Bisa dibahas, Kak. Maunya di berapa?"),
	)}
	w := newWorld(t, m)
	w.order("mau 1, 500rb transfer")
	w.say("emang gk bisa kurang ya?")
	w.want(lastMessage, "Bisa dibahas, Kak. Maunya di berapa?")
}

// Permintaan diskon dibahas dulu, walau buyer sekaligus bilang mau mengambil.
func TestMintaMurahDitanyaMaunyaBerapa(t *testing.T) {
	m := &script{steps: []step{
		text("Oke, Kak. Mau berapa jumlahnya?"),
		text("Masih bisa dibicarakan, Kak. Maunya di harga berapa?"),
	}}
	w := newWorld(t, m)
	w.chat("kalo bisa miring dikit aku ambil 1 kak")
	if got := w.str(lastMessage); !strings.Contains(got, "harga berapa") {
		t.Fatalf("jawaban %q, permintaan diskonnya tidak ditanggapi", got)
	}
}
