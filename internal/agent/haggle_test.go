package agent_test

import (
	"strings"
	"testing"

	"ai-deal-closer/internal/llm"
)

const (
	offer430 = `{"qty":2,"price":430000,"payment":"transfer"}`
	approval = `SELECT coalesce((SELECT qty || ' x ' || price FROM approvals WHERE status = 'pending'), '')`
	question = `SELECT question FROM conversations`
)

func problems(m *script) (out string) {
	for _, r := range m.seen {
		if last := r.Messages[len(r.Messages)-1]; last.Role == llm.User && strings.Contains(last.Text, "pemeriksa") {
			out += last.Text + "\n"
		}
	}
	return out
}

// Agen berjanji bertanya ke pemilik toko sebelum tawarannya final. Janjinya
// harus menjadi kartu persetujuan, walau model tidak pernah memanggil tool-nya.
func TestJanjiTanyaPemilikMenjadiKartu(t *testing.T) {
	const promise = "Baik Kak, saya minta persetujuan ke pemilik toko untuk Rp430.000 per unit. Tunggu ya Kak."
	m := &script{steps: []step{
		calls("submit_offer", offer430), calls("counteroffer", `{}`), text("Belum bisa Kak. Rp475.000 per unit, total Rp950.000 untuk 2 pasang, transfer. Mau?"),
		text(promise),
	}}
	w := newWorld(t, m)
	w.chat("mau 2 pasang, 430rb per pasang, transfer")
	w.want(approval, "")
	w.ok(w.Say(t.Context(), 1, "budget saya tetap 430rb kak. Bisa tolong tanyakan langsung ke pemilik toko?"))
	w.want(approval, "2 x 430000")
	w.want(demandNow, "needs_approval")
	w.want(runStatus, "waiting_approval")
	w.want(question, "") // kartunya sudah ada, jadi tidak dicatat dua kali
	if !strings.Contains(problems(m), "panggil request_approval") {
		t.Error("model harus diingatkan dulu sebelum server mengambil alih")
	}
}

// Pertanyaan selain harga tetap menjadi catatan, bukan izin harga.
func TestTanyaOngkirBukanIzinHarga(t *testing.T) {
	w := newWorld(t, &script{steps: []step{
		calls("submit_offer", offer430), calls("counteroffer", `{}`), text("Rp475.000 per unit, total Rp950.000 untuk 2 pasang, transfer. Mau?"),
		text("Untuk ongkir ke Jayapura saya tanyakan ke admin dulu ya, Kak."),
	}})
	w.chat("mau 2 pasang, 430rb per pasang, transfer")
	w.ok(w.Say(t.Context(), 1, "ongkir ke Jayapura berapa?"))
	w.want(approval, "")
	w.want(question, "ongkir ke Jayapura berapa?")
}

// Buyer mengulang harga yang sama: tawaran turun ke batas terendah, bukan
// diulang. Dalam satu giliran harganya hanya turun sekali.
func TestBertahanDiHargaSamaMembukaTawaranBerikutnya(t *testing.T) {
	m := &script{steps: []step{
		calls("submit_offer", offer430), calls("counteroffer", `{}`), text("Rp475.000 per unit, total Rp950.000 untuk 2 pasang, transfer. Mau?"),
		text("Maaf Kak, bisanya Rp475.000 per unit."),
		calls("counteroffer", `{}`), calls("counteroffer", `{}`), text("Paling pas Rp450.000 per unit, total Rp900.000 untuk 2 pasang, transfer. Mau?"),
	}}
	w := newWorld(t, m)
	w.chat("mau 2 pasang, 430rb per pasang, transfer")
	w.ok(w.Say(t.Context(), 1, "budget saya mentok di 430rb kak"))
	w.want(`SELECT group_concat(terms ->> 'price' || ' ' || status, ', ') FROM (SELECT * FROM offers ORDER BY id)`, "475000 superseded, 450000 open")
	w.want(lastMessage, "Paling pas Rp450.000 per unit, total Rp900.000 untuk 2 pasang, transfer. Mau?")
	if !strings.Contains(problems(m), "bertahan di Rp430.000") {
		t.Errorf("peringatan tidak sampai ke model: %s", problems(m))
	}
}

// Jumlah yang ditulis toko tanpa harga di kalimatnya tetap dihitung sudah jelas.
func TestJumlahDariTokoTidakDitanyaLagi(t *testing.T) {
	w := newWorld(t, &script{steps: []step{
		calls("submit_offer", `{"qty":1,"price":430000,"payment":"transfer"}`), calls("counteroffer", `{}`),
		text("Ketemu di Rp475.000 transfer, mau? Itu untuk 1 pasang Sepatu Hitam Ukuran 42 ya."),
		calls("submit_offer", `{"qty":1,"price":440000,"payment":"transfer"}`), calls("request_approval", `{"reason":""}`),
	}})
	w.chat("kalau 430rb transfer boleh?")
	w.ok(w.Say(t.Context(), 1, "440rb deh kak"))
	w.want(approval, "1 x 440000")
}

// Ringkasan izin hanya memuat harga pesanan yang sedang diputuskan.
func TestRingkasanTanpaHargaPesananLama(t *testing.T) {
	w := newWorld(t, &script{steps: placed(
		calls("submit_offer", `{"qty":1,"price":440000,"payment":"transfer"}`), calls("request_approval", `{"reason":""}`))})
	w.order("mau 1, 500rb transfer")
	_, err := w.l.ConfirmPayment(t.Context(), w.str(`SELECT payment_token FROM orders`), "uji", 500_000)
	w.ok(err)
	w.ok(w.Say(t.Context(), 1, "mau 1 pasang lagi, 440rb transfer"))
	w.want(`SELECT reason FROM approvals WHERE status = 'pending'`, "Pembeli menawar Rp440.000.")
}

// Pesanan kedua untuk produk yang sama tidak mewarisi jumlah dan cara bayar
// pesanan yang sudah lunas.
func TestPesananKeduaMulaiDariAwal(t *testing.T) {
	m := &script{steps: []step{
		calls("submit_offer", `{"qty":2,"price":500000,"payment":"transfer"}`), text("2 pasang, total Rp1.000.000, transfer. Sudah benar, Kak?"),
		calls("accept_offer", `{}`), calls("reserve_stock", `{}`), calls("create_payment_link", `{}`), text("Tautannya sudah saya kirim, Kak."),
		calls("submit_offer", `{"qty":2,"price":500000,"payment":"transfer"}`), text("Mau berapa pasang, Kak? Bayarnya transfer?"),
	}}
	w := newWorld(t, m)
	w.order("mau 2 pasang, 500rb per pasang transfer")
	_, err := w.l.ConfirmPayment(t.Context(), w.str(`SELECT payment_token FROM orders`), "uji", 1_000_000)
	w.ok(err)
	w.ok(w.Say(t.Context(), 1, "mau lagi dong kak"))
	w.want(`SELECT count(*) FROM demands`, "1") // jumlah 2 yang lama ditolak
	w.want(lastMessage, "Mau berapa pasang, Kak? Bayarnya transfer?")
	sys := m.seen[len(m.seen)-1].System
	if !strings.Contains(sys, "Pesanan sebelumnya sudah selesai") || !strings.Contains(sys, "sudah dibayar") {
		t.Error("model harus tahu pesanan lama sudah selesai, dan tetap ingat isinya")
	}
}
