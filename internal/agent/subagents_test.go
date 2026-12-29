package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/llm"
)

// peran mengarahkan permintaan ke model tiruan menurut sub-agent pemanggilnya.
type peran struct {
	mu                          sync.Mutex
	sales, harga, stok, periksa *script
}

func (*peran) Name() string { return "tiruan" }

func (p *peran) Generate(ctx context.Context, r llm.Request) (llm.Message, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.sales
	switch r.Tools[0].Name {
	case "get_deal_economics":
		s = p.harga
	case "get_stock_position":
		s = p.stok
	case "submit_verdict":
		s = p.periksa
	}
	return s.Generate(ctx, r)
}

func findings(rec, summary string) step {
	b, _ := json.Marshal(map[string]any{"recommendation": rec, "summary": summary, "points": []string{}})
	return calls("submit_findings", string(b))
}

func TestAnalisHanyaMelaporKeOwner(t *testing.T) {
	p := &peran{
		sales: &script{steps: []step{calls("submit_offer", codOffer), calls("request_approval", `{"reason":"pelanggan lama"}`),
			calls("reserve_stock", `{}`), text("Beres ya.")}},
		harga: &script{steps: []step{
			findings("approve", "langsung saja"), // tanpa data
			calls("get_deal_economics", `{}`),
			findings("approve", "Untung Rp999.000"), // nominal karangan
			calls("reserve_stock", `{}`),            // bukan haknya
			findings("counter", "Untung Rp160.000, harga terendah Rp450.000."),
		}},
		stok: &script{steps: []step{text("menurut saya bagus")}}, // tidak pernah menyerahkan hasil
	}
	w := newWorld(t, p)
	w.chat("COD 510rb, 1 pasang")
	w.ok(w.BriefApprovals(t.Context()))
	w.want(`SELECT status || ' ' || (result ->> 'recommendation') || ' ' || (result ->> 'summary') FROM agent_tasks WHERE role = 'analis_harga'`,
		"done counter Untung Rp160.000, harga terendah Rp450.000.")
	w.want(`SELECT status FROM agent_tasks WHERE role = 'analis_stok'`, "failed")
	w.want(`SELECT count(*) FROM promises`, "0")
	n := len(p.harga.seen)
	w.ok(w.BriefApprovals(t.Context())) // sudah selesai: tidak diulang
	if len(p.harga.seen) != n {
		t.Error("analisis yang selesai dijalankan lagi")
	}

	w.ok(w.l.DecideApproval(t.Context(), 1, true, ""))
	w.ok(w.ResumeApproval(t.Context(), 1))
	b, err := json.Marshal(p.sales.seen)
	w.ok(err)
	for _, secret := range []string{"160000", "160.000", "450.000", "350000", "counter\\"} {
		if strings.Contains(string(b), secret) {
			t.Errorf("agen sales menerima data analis: %q", secret)
		}
	}
	if b, _ := json.Marshal(p.harga.seen); !strings.Contains(string(b), "350000") {
		t.Error("analis harga seharusnya melihat HPP")
	}
}

func TestAnalisTerputusDiulang(t *testing.T) {
	w := newWorld(t, &script{steps: []step{calls("submit_offer", codOffer), calls("request_approval", `{"reason":"x"}`)}})
	w.chat("COD 510rb, 1 pasang")
	_, err := w.db.Exec(`INSERT INTO agent_tasks (store_id, role, approval_id, created_at, updated_at) VALUES (1, 'analis_harga', 1, 0, 0)`)
	w.ok(err)
	w.restart(agent.Rules{})
	w.ok(w.BriefApprovals(t.Context()))
	w.want(`SELECT count(*) FROM agent_tasks WHERE status = 'done'`, "2")
}

func TestPemeriksaMenahanJanjiKosong(t *testing.T) {
	p := &peran{
		sales:   &script{steps: []step{text("Pasti sampai besok kak!"), text("Soal pengiriman, admin akan konfirmasi.")}},
		periksa: &script{steps: []step{calls("submit_verdict", `{"ok":false,"problem":"menjanjikan waktu kirim"}`), calls("submit_verdict", `{"ok":true,"problem":""}`)}},
	}
	w := newWorld(t, p)
	w.chat("besok sampai?")
	w.want(`SELECT count(*) FROM messages WHERE text LIKE '%Pasti%'`, "0")
	w.want(lastMessage, "Soal pengiriman, admin akan konfirmasi.")

	// Pemeriksa rusak: aturan tetap yang memutuskan, bukan diloloskan.
	p.periksa = &script{steps: []step{text("ok aja")}}
	p.sales = &script{steps: []step{text("Dijamin sampai besok!")}}
	w.ok(w.Say(t.Context(), 1, "yakin?"))
	w.want(runStatus, "failed")
	w.want(`SELECT count(*) FROM messages WHERE text LIKE '%Dijamin%'`, "0")
}

func TestRencanaDitandaiServer(t *testing.T) {
	w := newWorld(t, &script{steps: []step{
		calls("set_plan", `{"steps":[{"stage":"cek","title":"Cek"},{"stage":"nego","title":"Nego"},{"stage":"bayar","title":"Bayar","status":"done"}]}`),
		calls("set_plan", `{"steps":[{"stage":"cek","title":"Cek"},{"stage":"nego","title":"Nego"},{"stage":"bayar","title":"Bayar"}]}`),
		calls("get_deal_context", `{}`),
		calls("submit_offer", `{"qty":1,"price":430000,"payment":"transfer"}`),
		text("Sebentar ya, sedang diproses."), // ditolak: tawaran balik belum dibuat
		calls("counteroffer", `{}`),
		text("Bisa di Rp475.000, transfer."),
	}})
	w.chat("1 pasang 430rb")
	w.want(`SELECT count(*) FROM messages WHERE text LIKE '%diproses%'`, "0")
	w.want(lastMessage, "Bisa di Rp475.000, transfer.")
	w.want(`SELECT group_concat((value ->> 'stage') || '=' || (value ->> 'status')) FROM conversations, json_each(plan)`,
		"cek=done,nego=active,bayar=pending")
}

func TestRencanaIkutTahapApproval(t *testing.T) {
	w := newWorld(t, agent.Rules{})
	w.chat("1 pasang 430rb transfer")
	w.ok(w.Say(t.Context(), 1, "440rb aja"))
	w.ok(w.Say(t.Context(), 1, "tetap 440rb"))
	w.ok(w.l.DecideApproval(t.Context(), 1, true, ""))
	w.ok(w.ResumeApproval(t.Context(), 1))
	w.want(`SELECT group_concat((value ->> 'stage') || '=' || (value ->> 'status')) FROM conversations, json_each(plan)`,
		"cek=done,nego=done,approval=done,reservasi=done,bayar=done")
}

func TestModelTidakBisaBersepakatAtasNamaBuyer(t *testing.T) {
	w := newWorld(t, &script{steps: []step{
		calls("submit_offer", `{"qty":1,"price":470000,"payment":"transfer"}`), // buyer tidak pernah menyebutnya
		calls("submit_offer", `{"qty":1,"price":430000,"payment":"transfer"}`),
		calls("counteroffer", `{}`, "accept_offer", `{}`), // buyer belum melihat tawaran
		text("Bisa di 475rb, setuju?"),
		calls("accept_offer", `{}`), // buyer menawar 440, belum setuju
		calls("submit_offer", `{"qty":1,"price":440000,"payment":"transfer"}`),
		calls("counteroffer", `{}`),
		text("Mentoknya 450rb ya, setuju?"),
		text("Terima kasih! Saya akan memproses pesanan Anda. Mohon tunggu sebentar."), // ditolak
		calls("accept_offer", `{}`),
		calls("reserve_stock", `{}`),
		text("Siap, Rp450.000."),
	}})
	w.chat("430 bisa ga? 1 pasang, transfer")
	w.want(`SELECT count(*) FROM promises`, "0")
	w.want(`SELECT group_concat(price) FROM demands`, "430000")
	w.ok(w.Say(t.Context(), 1, "440 aja"))
	w.want(`SELECT count(*) FROM promises`, "0")
	w.ok(w.Say(t.Context(), 1, "ok"))
	w.want(`SELECT d.price || ' ' || d.status FROM demands d`, "450000 reserved")
	w.want(lastMessage, "Siap, Rp450.000.")
	w.want(`SELECT count(*) FROM messages WHERE text LIKE '%Mohon tunggu%'`, "0")
}

func TestApprovalMemakaiHargaTerakhirBuyer(t *testing.T) {
	w := newWorld(t, &script{steps: []step{
		calls("submit_offer", `{"qty":1,"price":430000,"payment":"transfer"}`),
		calls("counteroffer", `{}`),
		text("Bisa di 475rb?"),
		calls("request_approval", `{"reason":"buyer minta 440rb"}`), // 440rb belum dicatat
		calls("submit_offer", `{"qty":1,"price":440000,"payment":"transfer"}`),
		calls("request_approval", `{"reason":"buyer minta 440rb"}`),
	}})
	w.chat("1 pasang 430rb transfer")
	w.ok(w.Say(t.Context(), 1, "440 aja, tanya owner"))
	w.want(`SELECT group_concat(price) FROM approvals`, "440000")
	w.want(runStatus, "waiting_approval")
}

func TestHargaBaruHarusDicatatSebelumMenjawab(t *testing.T) {
	w := newWorld(t, &script{steps: []step{
		calls("submit_offer", `{"qty":1,"price":430000,"payment":"transfer"}`),
		calls("counteroffer", `{}`),
		text("Bisa di 475rb?"),
		text("Harga terendah kami 475rb."), // ditolak: 440rb belum dicatat
		calls("submit_offer", `{"qty":1,"price":440000,"payment":"transfer"}`),
		calls("counteroffer", `{}`),
		text("Bisa di Rp450.000."),
		text("Ongkir dikonfirmasi admin."),
	}})
	w.chat("1 pasang 430rb transfer")
	w.ok(w.Say(t.Context(), 1, "440rb aja"))
	w.want(lastMessage, "Bisa di Rp450.000.")
	w.want(`SELECT count(*) FROM messages WHERE text LIKE '%terendah%'`, "0")
	w.ok(w.Say(t.Context(), 1, "ongkirnya 20rb ya?")) // bukan tawaran harga
	w.want(lastMessage, "Ongkir dikonfirmasi admin.")
}

func TestPersetujuanBuyerTidakDiabaikan(t *testing.T) {
	w := newWorld(t, &script{steps: []step{
		calls("submit_offer", `{"qty":1,"price":430000,"payment":"transfer"}`),
		calls("counteroffer", `{}`),
		text("Bisa di 475rb?"),
		text("Baik, kabari saja."),                       // buyer ragu: tidak perlu diingatkan
		text("Admin akan segera mengonfirmasi pesanan."), // buyer setuju: ditahan
		calls("accept_offer", `{}`),
		calls("reserve_stock", `{}`),
		text("Siap, Rp475.000."),
	}})
	w.chat("1 pasang 430rb transfer")
	w.ok(w.Say(t.Context(), 1, "oke nanti saya pikir dulu"))
	w.want(lastMessage, "Baik, kabari saja.")
	w.ok(w.Say(t.Context(), 1, "oke setuju, saya ambil"))
	w.want(lastMessage, "Siap, Rp475.000.")
	w.want(`SELECT count(*) FROM messages WHERE text LIKE 'Admin akan%'`, "0")
}

// Terjadi di demo: buyer membalas follow-up dengan "oke kak, lanjut ya", tetapi
// model mencatat harga tawaran toko sebagai tawaran buyer. Alokasi untuk buyer
// lain sudah mengubah status deal-nya menjadi needs_approval.
func TestSetujuSetelahFollowUpTidakDitanyaHargaLagi(t *testing.T) {
	m := &script{steps: []step{
		calls("submit_offer", `{"qty":1,"price":430000,"payment":"transfer"}`),
		calls("counteroffer", `{}`),
		text("Bisa di 475rb untuk 1 pasang, bayar transfer. Setuju?"),
		calls("submit_offer", `{"qty":1,"price":475000,"payment":"transfer"}`),
		text("Maaf Kak, saya salah tangkap. Harga berapa yang Kak mau?"),
		calls("accept_offer", `{}`),
		calls("reserve_stock", `{}`),
		text("Siap, Rp475.000."),
	}}
	w := newWorld(t, m)
	w.chat("1 pasang 430rb transfer")
	_, err := w.db.ExecContext(t.Context(), `UPDATE demands SET status = 'needs_approval'`)
	w.ok(err)
	w.ok(w.Say(t.Context(), 1, "oke kak, lanjut ya"))
	w.want(lastMessage, "Siap, Rp475.000.")
	w.want(`SELECT price || ' ' || status FROM demands`, "475000 reserved")
	w.want(`SELECT count(*) FROM messages WHERE text LIKE '%salah tangkap%'`, "0")
	ms := m.seen[4].Messages
	if got := ms[len(ms)-1].Text; !strings.Contains(got, "accept_offer") {
		t.Errorf("penolakan tidak menunjuk alat yang benar: %s", got)
	}
}
