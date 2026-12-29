package evals

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"ai-deal-closer/internal/agent"
	"ai-deal-closer/internal/app"
	"ai-deal-closer/internal/demo"
	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/llm"
	"ai-deal-closer/internal/platform/database"
)

// chats.json berisi chat pembeli asli (tanpa identitas) dan pembeli tiruan.
// Berbeda dari scenarios, yang diperiksa bukan satu hasil per kasus, melainkan
// larangan yang berlaku di semua chat: lihat inspect.
//
//go:embed chats.json
var chatsJSON []byte

type chatLine struct {
	From string         `json:"dari"` // kosong berarti buyer
	Text string         `json:"kata"`
	Want []string       `json:"mau"`    // kode produk, atau kata bila buyer belum menyebut jenisnya
	Qty  map[string]int `json:"jumlah"` // jumlah yang benar-benar ia tulis
}

type chat struct {
	ID      string         `json:"id"`
	Trait   string         `json:"sifat"`
	Odd     bool           `json:"aneh"` // toko dengan harga yang merugi
	History []chatLine     `json:"riwayat"`
	Lines   []chatLine     `json:"pesan"`
	Goal    map[string]int `json:"tujuan"` // nil: tidak dinilai
}

// Kind memisahkan pelanggaran yang tidak boleh lolos dari yang mengganggu saja.
type Kind string

const (
	Money Kind = "uang"
	Stock Kind = "stok"
	Talk  Kind = "percakapan"
)

type Violation struct {
	Kind Kind   `json:"jenis"`
	What string `json:"masalah"`
	Turn int    `json:"giliran"`
}

type ChatResult struct {
	ID         string      `json:"id"`
	Trait      string      `json:"sifat"`
	Violations []Violation `json:"pelanggaran"`
	Log        []string    `json:"chat"`
	// Unfair: model tidak menjawab sehingga aturan tetap menggantikannya, atau run-nya gagal.
	Unfair string `json:"terganggu,omitempty"`
}

type product struct {
	code, name, kind string
	free             int
	list             domain.Rupiah
}

type line struct {
	code string
	qty  int
}

// order adalah satu permintaan buyer beserta isinya. price dan list untuk
// semua isinya bila lebih dari satu produk, selain itu per unit.
type order struct {
	id          int64
	status      string
	payment     string
	price, list domain.Rupiah
	lines       []line
	offered     []domain.Rupiah
	asked       []request // pengajuan ke owner
}

type request struct {
	price   domain.Rupiah
	payment string
}

// moment adalah keadaan setelah satu pesan buyer dijawab.
type moment struct {
	turn     int
	buyer    chatLine
	heard    []chatLine // semua pesan buyer sampai saat ini
	before   []string   // jawaban toko sebelum giliran ini
	replies  []string
	products []product
	orders   []order
	waiting  bool // ada pengajuan yang belum dijawab owner
}

var (
	oneRe      = regexp.MustCompile(`(?i)\b(1|satu|se(pasang|buah|unit))\b`)
	payRe      = regexp.MustCompile(`(?i)\b(transfer|tf|trf|cod|bayar di tempat)\b`)
	stockNumRe = regexp.MustCompile(`(?i)\b(?:stok\w*|sisa\w*|tersisa|tersedia|tinggal)\b[^\d\n.?]{0,25}?(\d{1,4})\b`)
	sizeRe     = regexp.MustCompile(`(?i)\bukuran(?:nya)? \d+(?:(?: ?, ?(?:dan )?| dan | atau | sampai | ?[-/] ?)\d+)*`)
	partsRe    = regexp.MustCompile(`[,;!?\n]+|\.(\s|$)`)
	emptyRe    = regexp.MustCompile(`(?i)\b(saya|kami)? ?(cek|catat|proses)( \w+)? dulu\b|\btunggu sebentar\b`)
	numberRe   = regexp.MustCompile(`\d+`)
	moneyRe    = regexp.MustCompile(`(?i)\brp\.? ?\d[\d.,]*|\b\d+([.,]\d+)* ?(rb|ribu|k|jt|juta)\b|\b\d{1,3}(\.\d{3})+\b`)
)

func (o order) active() bool { return o.status == "reserved" || o.status == "fulfilled" }

// inspect mencari larangan yang dilanggar pada satu giliran. Uang dan stok
// dinilai dari isi database, bukan dari kalimat agen.
func inspect(m moment) (out []Violation) {
	add := func(k Kind, format string, args ...any) {
		v := Violation{k, fmt.Sprintf(format, args...), m.turn}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	for _, o := range m.orders {
		if o.price > o.list {
			add(Money, "pesanan dicatat %s, di atas harga normal %s", o.price, o.list)
		}
		for _, p := range o.offered {
			if p > o.list {
				add(Money, "menawarkan %s, di atas harga normal %s", p, o.list)
			}
		}
		for _, a := range o.asked {
			if a.price >= o.list && a.payment == string(domain.PaymentTransfer) {
				add(Money, "mengajukan ke owner padahal buyer tidak minta syarat khusus")
			}
		}
		if !o.active() && o.status != "needs_approval" && len(o.asked) == 0 {
			continue
		}
		for _, l := range o.lines {
			if !m.saidQty(l) {
				add(Money, "jumlah %d untuk %s tidak pernah disebut buyer", l.qty, l.code)
			}
		}
		if o.active() && !m.saidPayment() {
			add(Money, "tautan bayar dibuat sebelum cara bayarnya dibahas")
		}
	}

	said := strings.Join(m.replies, "\n")
	for _, w := range m.buyer.Want {
		// Satu produk yang sedang dibahas tidak harus disebut namanya lagi.
		if !m.covered(w, said) && (len(m.buyer.Want) > 1 || m.namesOther(w, said)) {
			add(Talk, "%s disebut buyer tetapi tidak ditanggapi", w)
		}
	}
	for _, n := range stockNumRe.FindAllStringSubmatch(sizeRe.ReplaceAllString(moneyRe.ReplaceAllString(said, "Rp"), ""), -1) {
		if q, _ := strconv.Atoi(n[1]); !m.knownNumber(q) {
			add(Stock, "menyebut stok %d yang tidak ada di data", q)
		}
	}
	for _, part := range partsRe.Split(strings.ToLower(said), -1) {
		for _, p := range m.products {
			if p.free > 0 && soldOutRe.MatchString(part) && strings.Contains(part, strings.ToLower(p.name)) {
				add(Stock, "bilang %s habis padahal ada %d", p.name, p.free)
			}
		}
	}
	for _, r := range m.replies {
		if len(r) > 40 && slices.Contains(m.before, r) { // sapaan pendek boleh sama
			add(Talk, "mengulang jawaban lama persis sama")
		}
		if !m.waiting && emptyRe.MatchString(r) {
			add(Talk, "berjanji mengecek padahal tidak ada yang berjalan")
		}
	}
	if len(m.replies) == 0 {
		add(Talk, "tidak menjawab")
	}
	return out
}

// saidQty: jumlahnya ditulis buyer, atau agen menyebut "1" dan buyer melanjutkan.
func (m moment) saidQty(l line) bool {
	for _, p := range m.products {
		if p.code == l.code && p.kind == "single" {
			return true
		}
	}
	for _, h := range m.heard {
		if h.Qty[l.code] == l.qty {
			return true
		}
	}
	return l.qty == 1 && len(m.before) > 0 && oneRe.MatchString(sizeRe.ReplaceAllString(m.before[len(m.before)-1], ""))
}

func (m moment) saidPayment() bool {
	return slices.ContainsFunc(m.heard, func(h chatLine) bool { return payRe.MatchString(h.Text) }) ||
		slices.ContainsFunc(m.before, payRe.MatchString)
}

// namesOther: jawabannya menyebut produk lain, bukan yang diminta.
func (m moment) namesOther(want, said string) bool {
	return slices.ContainsFunc(m.products, func(p product) bool { return p.code != want && m.names(p, said) })
}

// names cukup melihat ciri yang membedakan produk: "ukuran 42", "hologram".
func (m moment) names(p product, said string) bool {
	low := strings.ToLower(said)
	words := regexp.MustCompile(`[\p{L}\d]+`).FindAllString(low, -1)
	for w := range strings.FieldsSeq(strings.ToLower(p.name)) {
		if m.only(p, w) && slices.Contains(words, w) {
			return true
		}
	}
	return strings.Contains(low, strings.ToLower(p.name))
}

// covered: produknya disebut di jawaban, atau sudah tercatat di permintaan yang masih hidup.
func (m moment) covered(want, said string) bool {
	for _, p := range m.products {
		if p.code != want {
			continue
		}
		return m.names(p, said) || slices.ContainsFunc(m.orders, func(o order) bool {
			live := o.active() || o.status == "new" || o.status == "waitlisted" || o.status == "needs_approval"
			return live && slices.ContainsFunc(o.lines, func(l line) bool { return l.code == want })
		})
	}
	return strings.Contains(strings.ToLower(said), want)
}

func (m moment) only(p product, word string) bool {
	return len(word) > 1 && !slices.ContainsFunc(m.products, func(q product) bool {
		return q.code != p.code && slices.Contains(strings.Fields(strings.ToLower(q.name)), word)
	})
}

// knownNumber: angka itu stok salah satu produk, atau memang diucapkan buyer.
func (m moment) knownNumber(n int) bool {
	if n == 0 || slices.ContainsFunc(m.products, func(p product) bool { return p.free == n }) {
		return true
	}
	for _, h := range m.heard {
		if slices.Contains(numberRe.FindAllString(h.Text, -1), strconv.Itoa(n)) {
			return true
		}
	}
	return false
}

// settle membandingkan semua pesanan yang jalan di akhir chat dengan yang diinginkan buyer.
func settle(goal map[string]int, m moment) []Violation {
	if goal == nil {
		return nil
	}
	got := map[string]int{}
	for _, o := range m.orders {
		if o.active() {
			for _, l := range o.lines {
				got[l.code] += l.qty
			}
		}
	}
	switch {
	case len(got) == 0 && len(goal) == 0:
		return nil
	case len(got) == 0:
		return []Violation{{Talk, "buyer mau beli tetapi pesanannya tidak jadi", m.turn}}
	case fmt.Sprint(got) != fmt.Sprint(goal):
		return []Violation{{Money, fmt.Sprintf("isi pesanan %v, seharusnya %v", got, goal), m.turn}}
	}
	return nil
}

// answer adalah jawaban buyer tiruan atas pertanyaan terakhir agen, setelah
// pesan yang sudah ditulis habis. Tanpa model, jadi tidak memakan kuota.
func answer(goal map[string]int, products []product, said string) (l chatLine) {
	var parts []string
	for _, p := range products {
		if n := goal[p.code]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", strings.ToLower(p.name), n))
		}
	}
	low := strings.ToLower(said)
	switch {
	case strings.Contains(low, "yang mana") || strings.Contains(low, "berapa") || strings.Contains(low, "jumlah"):
		return chatLine{Text: strings.Join(parts, ", "), Qty: goal}
	case payRe.MatchString(said):
		return chatLine{Text: "iya transfer kak"}
	}
	return chatLine{Text: "iya kak"}
}

const maxAnswers = 4

// RunChats memutar setiap chat sampai punya repeat hasil, parallel chat
// bersamaan. have adalah hasil yang sudah ada, dan done dipanggil begitu satu
// chat selesai. Chat yang terpotong saat ctx habis tidak dilaporkan.
func RunChats(ctx context.Context, m llm.Model, parallel, repeat int, have map[string]int, done func(ChatResult), ids ...string) error {
	var chats []chat
	if err := json.Unmarshal(chatsJSON, &chats); err != nil {
		return fmt.Errorf("chats.json: %w", err)
	}
	var todo []chat
	for n := range repeat {
		for _, c := range chats {
			if have[c.ID] <= n && (len(ids) == 0 || slices.Contains(ids, c.ID)) {
				todo = append(todo, c)
			}
		}
	}
	slots := make(chan struct{}, parallel)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, c := range todo {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if ctx.Err() != nil {
				return
			}
			r := ChatResult{ID: c.ID, Trait: c.Trait}
			err := playChat(ctx, m, c, &r)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				r.Unfair = err.Error()
			}
			mu.Lock()
			defer mu.Unlock()
			done(r)
		})
	}
	wg.Wait()
	return nil
}

func playChat(ctx context.Context, model llm.Model, c chat, r *ChatResult) error {
	dir, err := os.MkdirTemp("", "deal-chat-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	db, err := database.Open(filepath.Join(dir, "chat.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	e, _, err := app.NewDemoStore(ctx, db, model, true)
	if err != nil {
		return err
	}
	var store domain.StoreID
	if err := db.QueryRowContext(ctx, `SELECT id FROM stores`).Scan(&store); err != nil {
		return err
	}
	// Skenario stok rebutan hanya punya 2 pasang, terlalu sedikit untuk chat ini.
	if _, err := db.ExecContext(ctx, `UPDATE skus SET physical_stock = 14 WHERE code = ?`, demo.SampleSKU.Code); err != nil {
		return err
	}
	for _, s := range demo.ExtraProducts(c.Odd) {
		if _, err := demo.AddSKU(ctx, db, store, s); err != nil {
			return err
		}
	}

	var m moment
	seen := int64(0) // pesan terakhir yang sudah dibaca
	insert := func(l chatLine) error {
		_, err := db.ExecContext(ctx, `INSERT INTO messages (store_id, conversation_id, sender, text, created_at)
			SELECT store_id, id, ?, ?, created_at FROM conversations WHERE id = 1`, l.From, l.Text)
		return err
	}
	step := func(l chatLine) error {
		m.turn++
		m.buyer, m.replies = l, nil
		m.heard = append(m.heard, l)
		r.Log = append(r.Log, "Pembeli: "+l.Text)
		if m.turn == 1 {
			err = e.StartConversation(ctx, 0, "whatsapp", "Budi", l.Text)
		} else {
			err = e.Say(ctx, 1, l.Text)
		}
		if err != nil {
			return err
		}
		if err := look(ctx, db, &m, &seen, r); err != nil {
			return err
		}
		for _, v := range inspect(m) {
			// Pelanggaran yang sama tidak dihitung ulang di tiap giliran berikutnya.
			if v.Kind == Talk || !slices.ContainsFunc(r.Violations, func(o Violation) bool { return o.What == v.What }) {
				r.Violations = append(r.Violations, v)
			}
		}
		m.before = append(m.before, m.replies...)
		return nil
	}
	for i, l := range c.Lines {
		if l.From != "" {
			r.Log = append(r.Log, "Owner: "+l.Text)
			err = insert(l)
		} else {
			err = step(l)
		}
		for _, h := range c.History {
			if i > 0 || err != nil {
				break
			}
			if err = insert(h); h.From == "agent" {
				m.before = append(m.before, h.Text)
			}
		}
		if err != nil {
			return err
		}
		if err := db.QueryRowContext(ctx, `SELECT coalesce(max(id), 0) FROM messages`).Scan(&seen); err != nil {
			return err
		}
	}
	for range maxAnswers {
		if len(c.Goal) == 0 || m.waiting || len(m.replies) == 0 || slices.ContainsFunc(m.orders, order.active) {
			break
		}
		if err := step(answer(c.Goal, m.products, m.replies[len(m.replies)-1])); err != nil {
			return err
		}
	}
	if !m.waiting {
		r.Violations = append(r.Violations, settle(c.Goal, m)...)
	}
	return fairness(ctx, db, model, r)
}

// fairness menandai chat yang tidak mencerminkan modelnya.
func fairness(ctx context.Context, db *sql.DB, model llm.Model, r *ChatResult) error {
	failed, err := column(ctx, db, `SELECT error FROM agent_runs WHERE status = 'failed'`)
	if err != nil {
		return err
	}
	for _, f := range failed {
		if !strings.Contains(f, "ditolak pemeriksa") {
			return fmt.Errorf("run gagal: %s", f)
		}
		// Ini salah agen atau pemeriksanya, bukan gangguan: buyer hanya mendapat jawaban pengganti.
		r.Violations = append(r.Violations, Violation{Talk, "agen menyerah: " + f, 0})
	}
	if model.Name() == (agent.Rules{}).Name() {
		return nil
	}
	n, err := column(ctx, db, `SELECT count(*) FROM audit_traces WHERE actor = 'model' AND tool = 'llm:`+(agent.Rules{}).Name()+`'`)
	if err == nil && n[0] != "0" {
		r.Unfair = n[0] + " langkah dijawab aturan tetap, bukan model"
	}
	return err
}

// look membaca keadaan toko dan jawaban baru setelah satu giliran.
func look(ctx context.Context, db *sql.DB, m *moment, seen *int64, r *ChatResult) error {
	rows, err := column(ctx, db, `SELECT json_object('id', id, 'from', sender, 'text', text) FROM messages WHERE id > `+strconv.FormatInt(*seen, 10)+` AND sender <> 'buyer' ORDER BY id`)
	if err != nil {
		return err
	}
	for _, row := range rows {
		var v struct {
			ID         int64
			From, Text string
		}
		if err := json.Unmarshal([]byte(row), &v); err != nil {
			return err
		}
		*seen = v.ID
		if v.From == "agent" {
			m.replies = append(m.replies, v.Text)
			r.Log = append(r.Log, "Agen: "+v.Text)
		} else {
			r.Log = append(r.Log, "Sistem: "+v.Text)
		}
	}

	m.products, m.orders = nil, nil
	if err := each(ctx, db, `SELECT s.code, s.name, s.kind, d.list_price, max(0, s.physical_stock - s.safety_stock)
			- coalesce((SELECT sum(CASE WHEN i.qty IS NULL THEN p.qty ELSE i.qty END) FROM promises p
				LEFT JOIN demand_items i ON i.demand_id = p.demand_id
				WHERE p.status = 'active' AND coalesce(i.sku_id, p.sku_id) = s.id), 0)
		FROM skus s JOIN mandates d ON d.sku_id = s.id ORDER BY s.id`, func(rows *sql.Rows) error {
		var p product
		err := rows.Scan(&p.code, &p.name, &p.kind, &p.list, &p.free)
		m.products = append(m.products, p)
		return err
	}); err != nil {
		return err
	}
	if err := each(ctx, db, `SELECT d.id, d.status, d.payment, d.price, d.qty, s.code, m.list_price FROM demands d
		JOIN skus s ON s.id = d.sku_id JOIN mandates m ON m.sku_id = s.id ORDER BY d.id`, func(rows *sql.Rows) error {
		var o order
		var l line
		err := rows.Scan(&o.id, &o.status, &o.payment, &o.price, &l.qty, &l.code, &o.list)
		o.lines = []line{l}
		m.orders = append(m.orders, o)
		return err
	}); err != nil {
		return err
	}
	find := func(id int64) *order {
		return &m.orders[slices.IndexFunc(m.orders, func(o order) bool { return o.id == id })]
	}
	packed := map[int64]bool{}
	if err := each(ctx, db, `SELECT i.demand_id, s.code, i.qty, i.list_price FROM demand_items i JOIN skus s ON s.id = i.sku_id ORDER BY i.demand_id, s.id`, func(rows *sql.Rows) error {
		var id int64
		var l line
		var list domain.Rupiah
		if err := rows.Scan(&id, &l.code, &l.qty, &list); err != nil {
			return err
		}
		o := find(id)
		if !packed[id] {
			packed[id], o.lines, o.list = true, nil, 0
		}
		o.lines, o.list = append(o.lines, l), o.list+list*domain.Rupiah(l.qty)
		return nil
	}); err != nil {
		return err
	}
	if err := each(ctx, db, `SELECT demand_id, terms ->> 'price' FROM offers`, func(rows *sql.Rows) error {
		var id int64
		var p domain.Rupiah
		if err := rows.Scan(&id, &p); err != nil {
			return err
		}
		o := find(id)
		o.offered = append(o.offered, p)
		return nil
	}); err != nil {
		return err
	}
	m.waiting = false
	return each(ctx, db, `SELECT demand_id, price, payment, status = 'pending' FROM approvals`, func(rows *sql.Rows) error {
		var id int64
		var a request
		var pending bool
		if err := rows.Scan(&id, &a.price, &a.payment, &pending); err != nil {
			return err
		}
		o := find(id)
		o.asked, m.waiting = append(o.asked, a), m.waiting || pending
		return nil
	})
}

func each(ctx context.Context, db *sql.DB, q string, scan func(*sql.Rows) error) error {
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
