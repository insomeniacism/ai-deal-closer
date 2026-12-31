package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/internal/modules/conversations"
)

const (
	maxSteps       = 12               // panggilan model per run
	maxCorrections = 2                // jawaban yang boleh ditulis ulang per run
	maxRepeats     = 2                // panggilan identik yang masih dijalankan
	modelTimeout   = 75 * time.Second // mencakup semua percobaan ke model cadangan
	maxText        = 1000
	// Kalimat boleh bervariasi; harga, stok, dan status tetap diperiksa server.
	chatTemperature = 0.6
)

const (
	textWaiting  = "Untuk syarat itu saya perlu persetujuan owner dulu, ya. Saya kabari begitu ada jawaban."
	textStill    = "Permintaannya sudah saya teruskan ke owner dan masih menunggu jawabannya, Kak. Begitu dijawab, langsung saya kabari di sini."
	textConfirm  = "Saya minta konfirmasi terakhir dulu ya, setelah itu tautan bayarnya saya kirim."
	textHandover = "Maaf, permintaan ini saya teruskan ke admin kami supaya tidak salah informasi."
)

type run struct {
	id, convID  int64
	status      string
	steps       int
	transcript  []llm.Message
	approvalID  int64
	pendingCall string
	errText     string
	model       string // model terakhir yang menjawab
}

type conversation = conversations.Conversation

// inbound membungkus teks sebagai JSON, sehingga buyer tidak bisa memalsukan
// kejadian sistem lewat isi pesannya.
type inbound struct {
	From string `json:"dari"`
	Text string `json:"pesan"`
}

type runKey struct{}

func (e *Engine) lockFor(convID int64) *sync.Mutex {
	m, _ := e.convLocks.LoadOrStore(convID, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// StartConversation membuka chat baru dari buyer dan langsung menanggapinya.
func (e *Engine) StartConversation(ctx context.Context, skuID int64, channelName, buyer, text string) error {
	ch, err := e.channel(channelName)
	if err != nil {
		return fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}
	if !ch.Policy().DirectNegotiation {
		return fmt.Errorf("%w: negosiasi lewat chat tidak diizinkan di %s", domain.ErrInvalidInput, channelName)
	}
	id, err := e.cfg.Chats.Open(ctx, skuID, channelName, buyer)
	if err != nil {
		return err
	}
	return e.Say(ctx, id, text)
}

// Say menyimpan pesan buyer lalu menjalankan agen sampai menjawab atau menunggu
// approval. Run lama yang masih menunggu approval digantikan run baru.
func (e *Engine) Say(ctx context.Context, convID int64, text string) error {
	if text == "" || len(text) > maxText {
		return fmt.Errorf("%w: pesan harus 1-%d karakter", domain.ErrInvalidInput, maxText)
	}
	c, err := e.cfg.Chats.Load(ctx, convID)
	if err != nil {
		return err
	}
	if c.OwnerHandles {
		return e.cfg.Chats.AddMessage(ctx, convID, "buyer", text)
	}
	return e.startRun(ctx, convID, text, "")
}

// errAnswered: pesan terakhir di chat bukan dari buyer, jadi tidak ada yang dijawab.
var errAnswered = errors.New("tidak ada pesan yang menunggu jawaban")

// AnswerPending menjawab pesan buyer yang tertinggal saat chat kembali ke agen.
func (e *Engine) AnswerPending(ctx context.Context, convID int64) error {
	if err := e.startRun(ctx, convID, "", ""); !errors.Is(err, errAnswered) {
		return err
	}
	return nil
}

// startRun memulai giliran agen. said adalah pesan baru buyer; note adalah
// petunjuk server yang hanya dibaca agen dan tidak pernah masuk ke chat.
func (e *Engine) startRun(ctx context.Context, convID int64, said, note string) error {
	l := e.lockFor(convID)
	l.Lock()
	defer l.Unlock()
	return e.startRunLocked(ctx, convID, said, note)
}

func (e *Engine) startRunLocked(ctx context.Context, convID int64, said, note string) error {
	c, err := e.cfg.Chats.Load(ctx, convID)
	if err != nil {
		return err
	}
	r := &run{convID: convID, status: "running"}
	r.id, err = e.cfg.Chats.StartRun(ctx, convID, said, e.model.Name(), func(ms []conversations.Message) (string, error) {
		r.transcript = history(ms)
		if note != "" {
			r.transcript = append(r.transcript, wrap("sistem", note))
		} else if len(ms) == 0 || ms[len(ms)-1].Sender != "buyer" {
			return "", errAnswered
		}
		b, err := json.Marshal(r.transcript)
		return string(b), err
	})
	if err != nil {
		return err
	}
	return e.loop(ctx, c, r)
}

// history menyusun riwayat chat untuk model. Hasil tool dari run lama tidak
// dibawa; model mengambil keadaan terbaru lewat get_deal_context.
func history(ms []conversations.Message) (out []llm.Message) {
	for _, m := range ms {
		switch m.Sender {
		case "agent":
			out = append(out, llm.Message{Role: llm.Assistant, Text: m.Text})
		case "owner":
			out = append(out, wrap("owner", m.Text))
		case "system":
			out = append(out, wrap("sistem", m.Text))
		default:
			out = append(out, wrap("buyer", m.Text))
		}
	}
	return out
}

func wrap(from, text string) llm.Message {
	b, _ := json.Marshal(inbound{from, text}) // dua string tidak bisa gagal
	return llm.Message{Role: llm.User, Text: string(b)}
}

// loop menjalankan run sampai selesai, gagal, atau menunggu approval. Setiap
// langkah disimpan lebih dulu, jadi run bisa diteruskan setelah restart.
func (e *Engine) loop(ctx context.Context, c conversation, r *run) error {
	err := e.steps(ctx, c, r)
	if errors.Is(err, conversations.ErrRunClosed) {
		return nil // owner mengambil alih; jawaban agen dibuang
	}
	return err
}

func (e *Engine) steps(ctx context.Context, c conversation, r *run) error {
	ctx = context.WithValue(ctx, runKey{}, r.id)
	corrections, hinted := 0, map[string]bool{}
	model := e.model
	for {
		for _, call := range unresolved(r.transcript) {
			n := repeats(r.transcript, call)
			res, approvalID, err := e.callBuyerTool(context.WithValue(ctx, insistKey{}, n > 1), c, call, n)
			if err != nil {
				return err
			}
			if approvalID != 0 {
				r.status, r.approvalID, r.pendingCall = "waiting_approval", approvalID, call.ID
				text, err := e.waitingText(ctx, c)
				if err != nil {
					return err
				}
				return e.finish(ctx, r, text)
			}
			r.transcript = append(r.transcript, res)
			if err := e.save(ctx, r); err != nil {
				return err
			}
			if call.Name == "choose_product" || call.Name == "submit_package" {
				if c, err = e.cfg.Chats.Load(ctx, c.ID); err != nil {
					return err
				}
			}
		}
		if r.steps >= maxSteps {
			return e.fail(ctx, r, errors.New("batas langkah agen tercapai"))
		}
		goods, _, err := e.storefront(ctx)
		if err != nil {
			return err
		}
		facts, _, err := e.chatFacts(ctx, c)
		if err != nil {
			return err
		}
		// Tidak memegang e.mu: pembayaran dan buyer lain tetap berjalan
		// selama model berpikir.
		sheet, err := e.sheet(ctx, c)
		if err != nil {
			return err
		}
		if sheet != "" {
			sheet = "\n\nCatatan pesanan (dibaca server dari chat):" + sheet
		}
		rules, err := e.instructions(ctx, c, r.id)
		if err != nil {
			return err
		}
		m, err := e.askModel(ctx, model, "model", r.steps+1, llm.Request{System: rules + goods + facts + sheet, Messages: slices.Clone(r.transcript), Tools: buyerToolDefs, Temperature: chatTemperature})
		if errors.Is(err, errRecord) {
			return err
		}
		r.steps++
		r.model = m.Model
		if err != nil {
			return e.fail(ctx, r, err)
		}
		uniqueCallIDs(r.transcript, m.Calls)
		r.transcript = append(r.transcript, m)

		if len(m.Calls) == 0 {
			bad, err := e.unbackedAmounts(ctx, c, r.transcript, m.Text)
			if err != nil {
				return err
			}
			problem, hint := "", "" // hint: diingatkan sekali saja, maksud kalimatnya tetap dinilai model
			claim, err := e.falseClaim(ctx, c, m.Text)
			if err != nil {
				return err
			}
			unrecorded, err := e.unrecordedPrice(ctx, c)
			if err != nil {
				return err
			}
			agreed, err := e.offerAgreed(ctx, c)
			if err != nil {
				return err
			}
			d, err := e.currentDemand(ctx, c)
			if err != nil {
				return err
			}
			// Izin harga yang sedang ditunggu sudah punya kartu sendiri di dashboard.
			waiting := d != nil && d.Status == "needs_approval"
			asksOwner := asksOwnerRe.MatchString(m.Text) && !waiting
			var h haggle
			if d != nil && d.Status == "new" {
				if h, err = e.haggle(ctx, c, *d, m.Text); err != nil {
					return err
				}
			}
			if h.owner && hinted["final"] && !hinted["izin"] && requiredTool(r.transcript) == "" && !unrecorded {
				// Sudah diingatkan, tetapi izinnya tetap hanya dijanjikan. Server yang
				// memintanya, supaya owner mendapat kartu untuk diputuskan.
				hinted["izin"] = true
				ask := use("request_approval", map[string]any{"reason": ""})
				uniqueCallIDs(r.transcript[:len(r.transcript)-1], ask.Calls)
				r.transcript[len(r.transcript)-1] = ask
				if err := e.save(ctx, r); err != nil {
					return err
				}
				continue
			}
			final := (h.owner || asksOwner && h.final) && !hinted["final"]
			next := requiredTool(r.transcript)
			if next != "" {
				problem = "deal belum diproses, panggil " + next + " dulu sebelum menjawab buyer"
			} else if unrecorded {
				problem = "buyer menyebut harga baru yang belum dicatat, panggil submit_offer dengan harga itu dulu, atau submit_package bila untuk beberapa produk sekaligus"
			} else if agreed && !hinted["setuju"] {
				hint = "setuju"
				problem = "buyer tampaknya menyetujui tawaran yang masih terbuka. Bila benar, panggil accept_offer sekarang. Bila tidak, ulangi jawaban Anda"
			} else if final {
				hint = "final"
				problem = "buyer menunggu keputusan harga dari owner, panggil request_approval sekarang. Bila yang ditanyakan bukan harga, ulangi jawaban Anda"
			} else if h.stuck && !hinted["bertahan"] {
				hint = "bertahan"
				problem = fmt.Sprintf("buyer bertahan di %s setelah membaca tawaran kita. Jangan mengulang harga yang sama. Panggil counteroffer sekarang, lalu sebutkan harga barunya", d.Price)
			} else if key, text, err := e.saleHint(ctx, c, m.Text); err != nil {
				return err
			} else if key != "" && !hinted[key] {
				hint, problem = key, text
			} else if asksOwner && !hinted["keterangan"] && !readProduct(r.transcript, c.SKUID) {
				hint = "keterangan"
				problem = "Anda belum membaca keterangan produknya. Panggil choose_product atau search_products dulu, mungkin jawabannya ada di sana. Bila pertanyaannya bukan tentang produk, ulangi jawaban Anda"
			} else if claim != "" {
				problem = claim
			} else if len(bad) > 0 {
				problem = fmt.Sprintf("nominal %v tidak berasal dari tool. Bila itu permintaan buyer, catat dulu dengan submit_offer", bad)
			} else {
				v, err := e.review(ctx, c, r, m.Text)
				if err != nil {
					return err
				}
				if !v.OK {
					problem = cmp.Or(v.Problem, "menjanjikan hal di luar data")
				}
			}
			if problem == "" {
				r.status = "done"
				if asksOwner { // dicatat dulu, supaya janjinya tidak pernah kosong
					if err := e.noteForOwner(ctx, c.ID); err != nil {
						return err
					}
				}
				if hinted["lengkap"] { // sudah diingatkan; yang masih terlewat ditanyakan server
					ask, err := e.askLeft(ctx, c, m.Text)
					if err != nil {
						return err
					}
					m.Text += ask
				}
				return e.finish(ctx, r, m.Text)
			}
			// Yang macet tinggal pencatatannya: buyer sudah jelas, tetapi model terus
			// menjawab tanpa memanggil tool. Aturan tetap yang meneruskan giliran ini.
			undone := next != "" || unrecorded || agreed || hinted["paket"] || hinted["beli"] || hinted["produk"] || hinted["batal"]
			if hint != "" {
				hinted[hint] = true
			} else if corrections == maxCorrections && undone && model != llm.Model(Rules{}) {
				model, corrections = Rules{}, 0
			} else if corrections == maxCorrections {
				return e.fail(ctx, r, errors.New("jawaban ditolak pemeriksa: "+problem))
			}
			if hint == "" {
				corrections++
			}
			r.transcript = append(r.transcript, wrap("pemeriksa", "Jawaban tadi tidak dikirim: "+problem+". Perbaiki sekarang."))
		}
		if err := e.save(ctx, r); err != nil {
			return err
		}
	}
}

// unresolved mengembalikan panggilan tool terakhir yang belum punya hasil.
func unresolved(ms []llm.Message) []llm.Call {
	done := map[string]bool{}
	for _, m := range slices.Backward(ms) {
		switch m.Role {
		case llm.Tool:
			done[m.CallID] = true
		case llm.Assistant:
			return slices.DeleteFunc(slices.Clone(m.Calls), func(c llm.Call) bool { return done[c.ID] })
		default:
			return nil
		}
	}
	return nil
}

var (
	stallRe       = regexp.MustCompile(`(?i)\b(mohon tunggu|tunggu sebentar|tunggu ya|(akan|sedang|segera)( segera)?( saya| kami)? (mem|di)?(proses|teruskan|lanjutkan))`)
	toolNameRe    = regexp.MustCompile(`\b[a-z]+(_[a-z]+)+\b`)
	payNowRe      = regexp.MustCompile(`(?i)\b(silakan|silahkan|tinggal|langsung)( langsung| segera| lakukan| melakukan| selesaikan)* (transfer|tf|bayar|pembayaran\w*)\b`)
	linkClaimRe   = regexp.MustCompile(`(?i)\b(tautan|link)\b`)
	newLinkRe     = regexp.MustCompile(`(?i)\b(tautan|link)( \w+)? (baru|terbaru|pengganti\w*)\b`)
	conditionalRe = regexp.MustCompile(`(?i)\b(jika|bila|kalau|apabila|setelah|begitu|apakah)\b`)
	sentenceRe    = regexp.MustCompile(`[!?\n]+|\.(\s|$)`)
)

// falseClaim mencari jawaban yang mengaku ada proses berjalan atau tautan
// terkirim padahal database berkata lain. Hasilnya koreksi untuk model.
func (e *Engine) falseClaim(ctx context.Context, c conversation, text string) (string, error) {
	if strings.HasPrefix(strings.TrimSpace(text), "{") {
		return "jawaban harus kalimat biasa untuk buyer, bukan JSON", nil
	}
	if toolNameRe.MatchString(text) {
		return "jangan menyebut nama tool atau istilah sistem ke buyer", nil
	}
	v, err := e.dealContext(ctx, c)
	if err != nil {
		return "", err
	}
	facts := v.Description
	for _, a := range v.Attributes {
		facts += "\n" + a.Value
	}
	if p := emptyPromise(text, facts); p != "" {
		return p, nil
	}
	f, err := e.cfg.Catalog.Search(ctx, "")
	if err != nil {
		return "", err
	}
	free, err := e.cfg.Deals.Levels(ctx)
	if err != nil {
		return "", err
	}
	said := []string{}
	for _, last := range []func() (string, error){
		func() (string, error) { return e.cfg.Chats.LastSaid(ctx, c.ID, "buyer") },
		func() (string, error) { return e.cfg.Chats.LastFromStore(ctx, c.ID) },
	} {
		t, err := last()
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return "", err
		}
		said = append(said, t)
	}
	other := talkedProduct(f.Selling, c.SKUID, said[0], text, said[1])
	if other != nil && v.Deal != nil && slices.ContainsFunc(v.Deal.Items, func(l lineView) bool { return l.ProductID == other.ID }) {
		other = nil // salah satu isi pesanan yang sedang dibahas
	}
	talked := c.SKUID
	if other != nil {
		talked = other.ID
	}
	orders, err := e.cfg.Deals.ChatOrders(ctx, c.ID, maxChatOrders)
	if err != nil {
		return "", err
	}
	if falseCancel(orders, text) {
		return "pesanan buyer masih aktif dan bisa ditagih, jadi jangan bilang sudah batal. Bila ia memang minta batal, panggil cancel_order sekarang", nil
	}
	if p := wrongStock(f.Selling, free, talked, text); p != "" {
		return p, nil
	}
	stall, link, pay := false, false, false
	for _, s := range sentenceRe.Split(text, -1) {
		if !conditionalRe.MatchString(s) {
			stall = stall || stallRe.MatchString(s)
			pay = pay || payNowRe.MatchString(s)
			link = link || linkClaimRe.MatchString(s) && !hedgeRe.MatchString(s)
		}
	}
	if !stall && !link && !pay {
		return "", nil
	}
	if v.Held != nil && !stall && !newLinkRe.MatchString(text) {
		return "", nil // tautan pesanan yang sedang ditawar ulang memang masih berlaku
	}
	hint := v.Hint
	if other != nil { // deal produk lama tidak membuktikan apa-apa untuk produk ini
		hint = fmt.Sprintf("Untuk memesan %s, panggil choose_product dengan product_id %d, lalu submit_offer.", other.Name, other.ID)
		if !link {
			v.Deal = nil
		}
	}
	if v.Deal != nil && !running(v.Deal.Status) && !(link && v.LinkSent) {
		v.Deal = nil
	}
	if v.Deal != nil && v.Deal.Status != "new" && (!link || v.LinkSent || v.Deal.Status == "waitlisted") {
		return "", nil
	}
	if pay && !stall && !link {
		if v.Deal != nil && v.Deal.Status != "new" {
			return "", nil
		}
		return "Anda menyuruh buyer membayar, padahal pesanannya belum dibuat dan tautan bayarnya belum ada. Panggil submit_offer sekarang dengan harga yang disepakati", nil
	}
	return "Anda mengaku ada proses atau tautan, padahal belum ada yang dijalankan. " + hint, nil
}

var (
	assentRe = regexp.MustCompile(`(?i)\b(setuju|deal|oke?|okay|okey|okeh|mau|boleh|sip|jadi|gas|ambil|ya|iya|yup|betul|benar|bener|lanjut)\b`)
	doubtRe  = regexp.MustCompile(`(?i)\?|\b(tidak|tdk|nggak|enggak|gak|ga|belum|jangan|batal|tapi|nanti|pikir)\b`)
)

// offerAgreed melaporkan bahwa buyer baru saja menyetujui dengan jelas, tetapi
// tawaran kita masih terbuka karena model belum menerapkannya.
func (e *Engine) offerAgreed(ctx context.Context, c conversation) (bool, error) {
	d, err := e.currentDemand(ctx, c)
	if err != nil || d == nil || !undecided(d.Status) {
		return false, err
	}
	if _, err := e.cfg.Deals.OpenOffer(ctx, d.ID); errors.Is(err, domain.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return e.checkOfferSeen(ctx, c, d) == nil && e.checkSaidYes(ctx, c, *d) == nil, nil
}

// requiredTool membaca next_tool dari tool terakhir yang mengubah deal. Kosong
// bila tidak ada, atau bila langkah itu sudah dicoba (berhasil maupun gagal).
func requiredTool(ms []llm.Message) string {
	for _, m := range slices.Backward(ms) {
		if m.Role != llm.Tool || slices.Contains([]string{"get_deal_context", "set_plan", "search_products"}, m.Name) {
			continue
		}
		var res struct {
			Data struct {
				NextTool string `json:"next_tool"`
			} `json:"data"`
		}
		if json.Unmarshal([]byte(m.Text), &res) != nil {
			return ""
		}
		return res.Data.NextTool
	}
	return ""
}

// repeats menghitung panggilan identik (nama dan argumen sama) dalam run ini,
// termasuk call sendiri.
func repeats(ms []llm.Message, call llm.Call) (n int) {
	for _, m := range ms {
		for _, c := range m.Calls {
			if c.Name == call.Name && string(c.Args) == string(call.Args) {
				n++
			}
		}
	}
	return n
}

// uniqueCallIDs mengisi ID yang kosong atau kembar; tidak semua provider
// memberi ID unik.
func uniqueCallIDs(ms []llm.Message, calls []llm.Call) {
	seen := map[string]bool{"": true}
	for _, m := range ms {
		for _, c := range m.Calls {
			seen[c.ID] = true
		}
	}
	for i := range calls {
		if seen[calls[i].ID] {
			calls[i].ID = fmt.Sprintf("call_%d_%d", len(ms), i)
		}
		seen[calls[i].ID] = true
	}
}

func toolResult(c llm.Call, v any, callErr error) (llm.Message, error) {
	body := map[string]any{"ok": callErr == nil}
	if callErr != nil {
		body["error"] = callErr.Error()
	} else {
		body["data"] = v
	}
	b, err := json.Marshal(body)
	return llm.Message{Role: llm.Tool, CallID: c.ID, Name: c.Name, Text: string(b)}, err
}

// ResumeApproval meneruskan percakapan setelah owner memutuskan approval.
func (e *Engine) ResumeApproval(ctx context.Context, approvalID int64) error {
	a, err := e.cfg.Deals.Approval(ctx, approvalID)
	if err != nil || a.ConversationID == 0 {
		return err
	}
	convID := a.ConversationID
	if c, err := e.cfg.Chats.Load(ctx, convID); err != nil || c.OwnerHandles {
		return err
	}
	l := e.lockFor(convID)
	l.Lock()
	defer l.Unlock()
	runID, err := e.cfg.Chats.WaitingRun(ctx, approvalID)
	if errors.Is(err, domain.ErrNotFound) {
		// Buyer sempat mengirim pesan lain, jadi run yang menunggu sudah diganti.
		text := "Owner menolak syarat yang diminta buyer."
		switch {
		case a.Countered:
			text = "Owner tidak menyetujui syarat yang diminta buyer, tetapi memberi tawaran lain. Panggil counteroffer untuk mengambilnya, lalu sampaikan."
		case a.Status == "approved":
			text = "Owner menyetujui syarat yang diminta buyer. Panggil reserve_stock sekarang, lalu kabari buyer."
		}
		return e.startRunLocked(ctx, convID, "", text)
	}
	if err != nil {
		return err
	}
	return e.continueRun(ctx, runID)
}

// continueRun meneruskan run tersimpan. Pemanggil memegang kunci percakapan.
func (e *Engine) continueRun(ctx context.Context, runID int64) error {
	saved, err := e.cfg.Chats.LoadRun(ctx, runID)
	if err != nil {
		return err
	}
	r := &run{id: saved.ID, convID: saved.ConvID, status: saved.Status, steps: saved.Steps, pendingCall: saved.PendingCall}
	decision, err := e.decision(ctx, saved)
	if err != nil {
		return err
	}
	switch {
	case r.status == "waiting_approval" && decision != "pending":
	case r.status == "running":
	default:
		return nil // sudah ditangani proses lain
	}
	if err := json.Unmarshal([]byte(saved.Transcript), &r.transcript); err != nil {
		return err
	}
	c, err := e.cfg.Chats.Load(ctx, r.convID)
	if err != nil {
		return err
	}
	if r.status == "waiting_approval" {
		for _, call := range unresolved(r.transcript) {
			if call.ID != r.pendingCall {
				continue
			}
			res := approvalResult{Decision: decision}
			switch res.Decision {
			case "approved":
				res.NextTool = "reserve_stock"
			case countered:
				res.NextTool = "counteroffer" // mengembalikan tawaran dari owner
			}
			m, err := toolResult(call, res, nil)
			if err != nil {
				return err
			}
			r.transcript = append(r.transcript, m)
		}
		if err := e.progress(ctx, r.convID, "approval_decided", nil); err != nil {
			return err
		}
		r.status, r.approvalID, r.pendingCall = "running", 0, ""
		if err := e.save(ctx, r); err != nil {
			return err
		}
	}
	return e.loop(ctx, c, r)
}

// decision adalah status approval yang ditunggu run, atau "" bila tidak ada.
func (e *Engine) decision(ctx context.Context, r conversations.Run) (string, error) {
	if r.Status != "waiting_approval" {
		return "", nil
	}
	a, err := e.cfg.Deals.Approval(ctx, r.ApprovalID)
	if a.Countered {
		return countered, err
	}
	return a.Status, err
}

// countered: owner menolak syarat buyer dan memberi syarat lain.
const countered = "countered"

// Recover meneruskan run yang terputus karena restart. Percakapan yang
// sedang dikerjakan proses ini terkunci, jadi dilewati.
func (e *Engine) Recover(ctx context.Context) error {
	runs, err := e.cfg.Chats.UnfinishedRuns(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range runs {
		decision, err := e.decision(ctx, r)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if decision == "pending" {
			continue
		}
		l := e.lockFor(r.ConvID)
		if !l.TryLock() {
			continue
		}
		errs = append(errs, e.continueRun(ctx, r.ID))
		l.Unlock()
	}
	return errors.Join(errs...)
}

func (e *Engine) fail(ctx context.Context, r *run, cause error) error {
	log.Printf("run %d gagal: %v", r.id, cause)
	r.status, r.errText = "failed", cause.Error()
	if err := e.noteForOwner(ctx, r.convID); err != nil {
		return err
	}
	return e.finish(ctx, r, textHandover)
}

func (e *Engine) save(ctx context.Context, r *run) error {
	s, err := r.stored()
	if err != nil {
		return err
	}
	return e.cfg.Chats.SaveRun(ctx, s)
}

// finish menyimpan status akhir (atau jeda) bersama pesan untuk buyer.
func (e *Engine) finish(ctx context.Context, r *run, text string) error {
	s, err := r.stored()
	if err != nil {
		return err
	}
	return e.cfg.Chats.FinishRun(ctx, s, text)
}

func (r *run) stored() (conversations.Run, error) {
	b, err := json.Marshal(r.transcript)
	return conversations.Run{ID: r.id, ConvID: r.convID, Status: r.status, Model: r.model, Steps: r.steps,
		Transcript: string(b), ApprovalID: r.approvalID, PendingCall: r.pendingCall, Error: r.errText}, err
}

// unbackedAmounts mengembalikan nominal dalam jawaban yang tidak berasal dari
// harga normal, hasil pencarian produk, keterangan produk, syarat deal, tawaran
// terbuka, atau total tagihannya.
func (e *Engine) unbackedAmounts(ctx context.Context, c conversation, ms []llm.Message, text string) ([]domain.Rupiah, error) {
	said := domain.ParseAmounts(text)
	if len(said) == 0 {
		return nil, nil
	}
	v, err := e.dealContext(ctx, c)
	if err != nil {
		return nil, err
	}
	qty := domain.Rupiah(1)
	if v.Deal != nil {
		qty = domain.Rupiah(v.Deal.Qty)
	}
	allowed := map[domain.Rupiah]bool{v.ListPrice: true, v.ListPrice * qty: true, v.BookingFee: true}
	_, prices, err := e.storefront(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range prices {
		allowed[p] = true
		for _, s := range said { // total untuk beberapa unit, dari harga daftar
			if p > 0 && s%p == 0 && s/p <= 1_000 && slices.Contains(quantities(ms), int(s/p)) {
				allowed[s] = true
			}
		}
	}
	f, err := e.cfg.Catalog.Search(ctx, "")
	if err != nil {
		return nil, err
	}
	var together domain.Rupiah // harga normal semua produk yang disebut di jawaban
	for _, s := range f.Selling {
		if strings.Contains(strings.ToLower(text), strings.ToLower(s.Name)) {
			together += s.Mandate.ListPrice
		}
	}
	allowed[together] = true
	_, orders, err := e.chatFacts(ctx, c)
	if err != nil {
		return nil, err
	}
	for _, o := range orders {
		allowed[o.Price], allowed[o.Total], allowed[o.Amount], allowed[o.Total-o.Amount] = true, true, true, true
	}
	for _, m := range ms {
		var res struct {
			Data searchResult `json:"data"`
		}
		if m.Role == llm.Tool && m.Name == "search_products" && json.Unmarshal([]byte(m.Text), &res) == nil {
			for _, p := range res.Data.Matches {
				allowed[p.ListPrice] = true
			}
		}
	}
	fromOwner, err := e.saidAmounts(ctx, c.ID, "owner")
	if err != nil {
		return nil, err
	}
	for _, r := range fromOwner { // sudah dibaca buyer
		allowed[r] = true
	}
	facts := v.Description
	for _, a := range v.Attributes {
		facts += "\n" + a.Value
	}
	for _, r := range domain.ParseAmounts(facts) {
		allowed[r] = true
	}
	if v.Deal != nil && len(v.Deal.Items) > 0 {
		allowed[v.Deal.ListTotal], allowed[v.Deal.ListTotal-v.Deal.Price] = true, true
		for _, l := range v.Deal.Items {
			allowed[l.ListPrice], allowed[l.ListPrice*domain.Rupiah(l.Qty)] = true, true
		}
		if v.OpenOffer != nil {
			allowed[v.Deal.ListTotal-v.OpenOffer.Price] = true
		}
	}
	if v.Held != nil {
		allowed[v.Held.Price], allowed[v.Held.Price*domain.Rupiah(v.Held.Qty)] = true, true
	}
	if d, err := e.currentDemand(ctx, c); err != nil {
		return nil, err
	} else if d != nil {
		offered, err := e.cfg.Deals.OfferedPrices(ctx, d.ID)
		if err != nil {
			return nil, err
		}
		for _, p := range offered { // tawaran kita sebelumnya, sudah dibaca buyer
			allowed[p], allowed[p*qty] = true, true
		}
	}
	if v.Deal != nil {
		allowed[v.Deal.Price], allowed[v.Deal.Price*qty], allowed[v.Deal.Price*qty-v.BookingFee] = true, true, true
	}
	if v.OpenOffer != nil {
		allowed[v.OpenOffer.Price], allowed[v.OpenOffer.Price*qty] = true, true
	}
	return slices.DeleteFunc(said, func(r domain.Rupiah) bool { return allowed[r] }), nil
}

var smallNumberRe = regexp.MustCompile(`\b\d{1,3}\b`)

// quantities adalah angka kecil dari pesan terakhir buyer, yang bisa jadi jumlah.
func quantities(ms []llm.Message) (out []int) {
	in := lastInbound(ms).Text
	for _, s := range smallNumberRe.FindAllString(in, -1) {
		n, _ := strconv.Atoi(s)
		out = append(out, n)
	}
	for _, w := range strings.Fields(strings.ToLower(in)) {
		if i := slices.Index(numbers, w); i > 0 {
			out = append(out, i)
		}
	}
	return out
}
