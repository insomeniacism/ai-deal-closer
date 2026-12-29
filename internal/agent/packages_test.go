package agent_test

import (
	"fmt"
	"strings"
	"testing"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/llm"
)

// stocked menambah ukuran 41 dan tas, jadi toko menjual tiga produk.
func stocked(t *testing.T, m llm.Model) *world {
	t.Helper()
	w := newWorld(t, m)
	for _, p := range []string{
		`91, 'SPT-41', 'Sepatu Hitam Ukuran 41', 5, 350000, 500000, 450000`,
		`92, 'TAS-01', 'Tas Kanvas Krem', 3, 95000, 185000, 165000`,
	} {
		var v [7]string
		for i, s := range strings.Split(p, ", ") {
			v[i] = s
		}
		for _, q := range []string{
			fmt.Sprintf(`INSERT INTO skus (id, store_id, code, name, physical_stock, safety_stock, cogs, kind, category, description, attributes, archived, booking_fee)
				SELECT %s, store_id, %s, %s, %s, 0, %s, 'goods', '', '', '[]', 0, 0 FROM skus LIMIT 1`, v[0], v[1], v[2], v[3], v[4]),
			fmt.Sprintf(`INSERT INTO mandates (sku_id, store_id, list_price, min_price, reservation_ttl_ms)
				SELECT id, store_id, %s, %s, 7200000 FROM skus WHERE id = %s`, v[5], v[6], v[0]),
		} {
			if _, err := w.db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
	}
	return w
}

func (w *world) pack(args string) string {
	return strings.ReplaceAll(args, "SKU", fmt.Sprint(w.sku))
}

func (w *world) lines(want string) {
	w.t.Helper()
	w.want(`SELECT coalesce((SELECT group_concat(sku_id || 'x' || qty, ' ') FROM (SELECT sku_id, qty FROM demand_items WHERE demand_id = (SELECT max(id) FROM demands) ORDER BY rowid)), '')`,
		strings.ReplaceAll(want, "SKU", fmt.Sprint(w.sku)))
}

// Pesan Fali di toko sungguhan: dulu ditolak tiga kali lalu dilempar ke admin.
func TestDuaProdukSatuInvoice(t *testing.T) {
	w := stocked(t, agent.Rules{})
	w.chat("sepatu ukuran 42 nya 1 sama 41 nya juga 1")
	w.want(`SELECT count(*) FROM orders`, "0") // cara bayarnya belum disebut, jadi dipastikan dulu
	w.ok(w.Say(t.Context(), 1, "iya kak"))
	w.want(demandNow, "reserved")
	w.lines("SKUx1 91x1")
	w.want(`SELECT count(*) || ' ' || max(total) FROM orders`, "1 1000000")
	w.want(`SELECT count(*) FROM messages WHERE order_id IS NOT NULL`, "1")
	if _, err := w.l.ConfirmPayment(t.Context(), w.str(`SELECT payment_token FROM orders`), "uji", 1_000_000); err != nil {
		t.Fatal(err)
	}
	w.want(`SELECT physical_stock FROM skus WHERE id = 91`, "4")
}

// Model yang hanya berjanji mencatat tidak membuat pembeli dilempar ke admin.
func TestModelTidakMencatatDiteruskanAturan(t *testing.T) {
	w := stocked(t, &script{steps: []step{text("Baik Kak, saya catat dulu ya.")}})
	w.chat("sepatu ukuran 42 nya 1 sama 41 nya juga 1")
	w.want(runStatus, "done")
	w.want(`SELECT count(*) FROM demand_items`, "2")
	w.want(lastMessage, "Bisa, Kak. Saya pastikan dulu ya: 1 x Sepatu Hitam Ukuran 42 dan 1 x Sepatu Hitam Ukuran 41, total Rp1.000.000, belum termasuk ongkir, bayar transfer. Sudah benar?")

	w = newWorld(t, &script{steps: []step{text("Maaf Kak, Rp449.000 belum bisa.")}})
	w.chat("Aku cuma bisa di 449.000 kak gimana ya? 1 pasang, transfer")
	w.want(runStatus, "done")
	w.want(`SELECT price FROM demands`, "449000")
}

func TestPotonganPaketDikonfirmasiLaluSatuTautan(t *testing.T) {
	m := &script{}
	w := stocked(t, m)
	pack := w.pack(`{"items":[{"product_id":SKU,"qty":1},{"product_id":92,"qty":1}],"total_price":650000,"payment":"transfer"}`)
	m.steps = []step{
		calls("submit_package", pack), calls("reserve_stock", `{}`), // belum diiyakan
		text("Bisa Kak. 1 Sepatu Hitam Ukuran 42 dan 1 Tas Kanvas Krem jadi Rp650.000 dari Rp685.000, transfer. Sudah benar?"),
		calls("accept_offer", `{}`), calls("reserve_stock", `{}`), calls("create_payment_link", `{}`), text("Siap Kak, tautannya sudah saya kirim."),
	}
	w.chat("ambil sepatu 42 sama tas ya, totalnya 650rb transfer")
	w.want(runStatus, "done")
	w.want(`SELECT count(*) FROM promises`, "0")
	w.ok(w.Say(t.Context(), 1, "iya benar"))
	w.want(demandNow, "reserved")
	w.want(`SELECT count(*) || ' ' || max(total) FROM orders`, "1 650000")
}

func TestPaketMenjagaBatasDanStok(t *testing.T) {
	m := &script{}
	w := stocked(t, m)
	m.steps = []step{
		calls("submit_package", w.pack(`{"items":[{"product_id":SKU,"qty":1},{"product_id":92,"qty":1}],"total_price":400000,"payment":"transfer"}`)), // tidak pernah disebut
		calls("submit_package", w.pack(`{"items":[{"product_id":SKU,"qty":1},{"product_id":92,"qty":9}],"payment":"transfer"}`)),                      // stok tas 3
		calls("submit_package", w.pack(`{"items":[{"product_id":SKU,"qty":1},{"product_id":SKU,"qty":1}],"payment":"transfer"}`)),
		calls("submit_package", w.pack(`{"items":[{"product_id":SKU,"qty":1},{"product_id":92,"qty":1}],"total_price":550000,"payment":"transfer"}`)),
		calls("reserve_stock", `{}`), // di bawah batas gabungan 615 ribu
		calls("submit_offer", `{"qty":1,"price":550000,"payment":"transfer"}`),
		calls("counteroffer", `{}`),
		text("Maaf Kak, segitu belum dapat. Saya kabari pilihannya ya."),
	}
	w.chat("sepatu 42 sama tas 550rb ya")
	w.want(`SELECT count(*) FROM audit_traces WHERE tool LIKE 'chat:%' AND error <> ''`, "5")
	w.want(`SELECT count(*) || ' ' || max(qty) || ' ' || max(price) FROM demands`, "1 1 550000")
	w.want(`SELECT count(*) FROM promises`, "0")
	w.want(`SELECT (terms ->> 'price') BETWEEN 615000 AND 685000 FROM offers`, "1")
}

func TestIsiPaketBisaBerubah(t *testing.T) {
	m := &script{}
	w := stocked(t, m)
	m.steps = []step{
		calls("submit_package", w.pack(`{"items":[{"product_id":SKU,"qty":1},{"product_id":92,"qty":1}],"total_price":650000,"payment":"transfer"}`)), text("Totalnya Rp650.000 transfer, sudah benar Kak?"),
		calls("submit_package", w.pack(`{"items":[{"product_id":SKU,"qty":1},{"product_id":91,"qty":1},{"product_id":92,"qty":1}],"payment":"transfer"}`)),
		text("Jadi 1 ukuran 42, 1 ukuran 41, dan 1 tas, total Rp1.185.000, transfer. Sudah benar?"),
		calls("accept_offer", `{}`), calls("reserve_stock", `{}`), text("Siap Kak, totalnya Rp1.185.000, tautannya sudah saya kirim."),
	}
	w.chat("sepatu 42 sama tas 650rb, masing-masing 1, transfer")
	w.ok(w.Say(t.Context(), 1, "tambah yang ukuran 41 deh, harga normal gapapa"))
	w.want(`SELECT count(*) FROM orders`, "0")
	w.say("iya benar")
	w.want(demandNow, "reserved")
	w.lines("SKUx1 91x1 92x1")
	w.want(`SELECT group_concat(status, ' ') FROM (SELECT status FROM demands ORDER BY id)`, "released reserved")
	w.want(`SELECT count(*) || ' ' || max(total) FROM orders`, "1 1185000")
}

func TestAgenMeneruskanPembicaraanOwner(t *testing.T) {
	m := &script{steps: []step{text("Halo Kak, ada yang dicari?"),
		calls("submit_offer", `{"qty":1,"price":449000,"payment":"transfer"}`),
		calls("counteroffer", `{}`), // akan lebih mahal dari harga owner
		calls("request_approval", `{"reason":"Pembeli minta sedikit di bawah harga dari owner."}`)}}
	w := newWorld(t, m)
	w.chat("halo")
	if _, err := w.db.Exec(`INSERT INTO messages (store_id, conversation_id, sender, text, created_at) SELECT store_id, id, 'owner', 'kita bisanya di harga Rp449.999 kak, gimana?', created_at FROM conversations`); err != nil {
		t.Fatal(err)
	}
	w.ok(w.Say(t.Context(), 1, "Aku cuma bisa di 449.000 kak gimana ya? 1 pasang, transfer"))
	w.want(`SELECT count(*) FROM offers`, "0")
	w.want(runStatus, "waiting_approval")
	last := m.seen[len(m.seen)-1].Messages
	if !strings.Contains(fmt.Sprint(last), `"dari":"owner"`) {
		t.Errorf("pesan owner tidak dikenali model: %v", last)
	}

	// Harga dari owner boleh diulang agen.
	m.steps = append(m.steps, text("Kalau Rp449.999 seperti tadi, gimana Kak?"))
	w.ok(w.Say(t.Context(), 1, "gimana kak?"))
	w.want(lastMessage, "Kalau Rp449.999 seperti tadi, gimana Kak?")
}
