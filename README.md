# Dealora

Agen AI yang melayani tawar-menawar di chat sampai pembeli membayar, di dalam batas harga yang ditentukan pemilik toko. Karya untuk **Tech League 2026 (GDGoC IPB)**, cabang Software Development, dengan tema *Agentic Era: Human-AI Collaboration in the Digital Economy*.

**Aplikasi berjalan:** [dealora.insm.web.id](https://dealora.insm.web.id) (klik **Coba demo**, tanpa akun)

![Dashboard owner Dealora](web/public/landing/dashboard.webp)

Model mengusulkan, server memeriksa batasnya, dan owner memutuskan pengecualian. Dokumen kebutuhan produk ada di [PRD.md](./PRD.md).

**Daftar isi:** [Fitur utama](#fitur-utama-key-features) | [Tech stack](#tech-stack) | [Prasyarat](#prasyarat-system-prerequisites) | [Variabel lingkungan](#variabel-lingkungan-environment-variables) | [Mulai](#mulai-getting-started) | [Contoh pemakaian](#contoh-pemakaian-usage-example) | [Akun demo](#akun-demo-demo-credentials) | [Dokumentasi teknis](#dokumentasi-teknis) | [Lisensi dan sumber](#lisensi-dan-sumber-license--acknowledgments)

## Fitur utama (Key features)

1. **Mandate & Policy Engine (batas harga dan validasi untung).** Owner mengisi harga jual, harga terendah, modal, stok, batas waktu bayar, dan boleh tidaknya COD. Server memeriksa ulang setiap tawaran terhadap batas itu, jadi keputusan harga tidak bergantung pada model AI.
2. **Autonomous Negotiation Agent (agen negosiasi di chat).** Agen mencari produk, mencatat tawaran, dan menawar balik lewat *tool calling*, juga untuk beberapa produk dalam satu pesanan. Harga balasannya dihitung server, tidak lebih rendah dari harga terendah maupun modal.
3. **Human-in-the-Loop Approval Gate (kartu persetujuan owner).** Tawaran di luar batas dan setiap pesanan COD menghentikan agen. Owner menyetujui, menawarkan harga lain, menolak, atau mengambil alih chat.
4. **Automated Invoicing & Payment Link (invoice dan tautan bayar otomatis).** Invoice dibuat setelah buyer mengiyakan isi, jumlah, harga, dan cara bayarnya. Untuk buyer yang diam tiga jam atau yang invoicenya hampir lewat batas, server menyiapkan pesan follow-up. Owner mengirim, mengubah, atau melewatinya.
5. **Cross-Channel Inventory Mapping & Reservation (reservasi stok lintas kanal).** Produk di semua kanal memakai satu stok. Stok ditahan saat invoice dibuat dan dilepas bila tidak dibayar tepat waktu. Dua buyer tidak bisa mendapat unit terakhir yang sama.

**Fitur pendukung:** halaman Penjualan (omzet, untung, dan jumlah pesanan 7 atau 30 hari, produk terlaris, hasil per kanal, dan berapa chat yang sampai dibayar) serta jejak keputusan yang mencatat setiap langkah agen dan keputusan owner di halaman deal.

Chat berjalan di Telegram dan WhatsApp. Marketplace (Shopify, Shopee, Tokopedia, TikTok Shop) masih **simulator**.

Pembayaran memakai DOKU *sandbox* atau simulasi, jadi tidak ada uang sungguhan yang berpindah.

## Tech stack

| Bagian | Teknologi |
|---|---|
| Backend dan agen | Go 1.26+ dengan `net/http`, tanpa *framework* agen; satu berkas program |
| Database | SQLite mode WAL lewat `modernc.org/sqlite` 1.64.0; stok dijaga transaksi `BEGIN IMMEDIATE` |
| Pembaruan langsung | Server-Sent Events (SSE) |
| Frontend | React 19.3, TypeScript 7.1, Vite 8.4, Tailwind CSS 4.3; disematkan ke program Go lewat `//go:embed` |
| Model AI | Nemotron 3.5 Super lewat NVIDIA NIM, dengan cadangan Gemini dan provider lain; aturan tetap bila semuanya gagal |
| Layanan luar | DOKU Checkout (*sandbox*), Telegram Bot API, WhatsApp Cloud API |
| Kontrak dan CI | OpenAPI (diperiksa `kin-openapi` 0.154.0), GitHub Actions |

## Prasyarat (System prerequisites)

| Kebutuhan | Keterangan |
|---|---|
| Go 1.26 atau lebih baru | Tidak perlu compiler C |
| Node.js 22 atau lebih baru dan npm | Hanya untuk membangun tampilan |
| Git | Untuk mengunduh kode |
| `make` dan compiler C (`gcc`) | Opsional, hanya untuk menjalankan semua pemeriksaan lewat `make check` |

Database tidak perlu dipasang. Kunci AI juga opsional: tanpa kunci, tawaran dijawab aturan tetap.

## Variabel lingkungan (Environment variables)

Semua variabel opsional di mode `development`. Salin `.env.example` menjadi `.env`, lalu isi yang dipakai. Jangan pernah memasukkan `.env` ke git.

| Variabel | Bawaan | Fungsi |
|---|---|---|
| `APP_ENV` | `development` | Mode jalan; lihat tabel di bawah |
| `PORT` | `8080` | Port server |
| `DB_PATH` | `deal-closer.db` | Lokasi berkas SQLite |
| `PUBLIC_URL` | `http://localhost:PORT` | Alamat yang dibuka buyer, Meta, dan DOKU |
| `NVIDIA_API_KEY`, `GEMINI_API_KEY`, `OPENROUTER_API_KEY`, `GROQ_API_KEY`, `CEREBRAS_API_KEY` | kosong | Kunci AI. Cukup satu; beberapa kunci dipisah koma |
| `AI_PROVIDERS` | `nvidia,openrouter,gemini,groq,cerebras,lokal` | Urutan provider. Yang tidak punya kunci dilewati |
| `<PROVIDER>_MODELS`, `<PROVIDER>_BASE_URL` | per provider | Mengganti daftar model atau alamatnya, misalnya `GEMINI_MODELS` |
| `LOKAL_API_KEY`, `LOKAL_BASE_URL`, `LOKAL_MODELS` | kosong | Model di komputer sendiri yang memakai format API OpenAI; isi ketiganya |
| `LLM_MAX_CALLS_PER_HOUR` | `300` | Batas panggilan AI per jam untuk seluruh aplikasi; `0` tanpa batas |
| `DOKU_CLIENT_ID`, `DOKU_SECRET_KEY` | kosong | DOKU *sandbox*. Kosong berarti pembayaran disimulasikan |
| `SECRET_KEY` | kosong | Mengunci token kanal di database, minimal 32 karakter. Wajib untuk Telegram dan WhatsApp |
| `PAYMENT_WEBHOOK_SECRET` | kosong | Memeriksa webhook pembayaran dari luar; wajib di `production` |
| `REGISTER` | `true` di `development`, selain itu `false` | Pendaftaran akun owner lewat web |
| `TRUST_PROXY` | `false` | Isi `true` bila server di belakang *reverse proxy*, supaya batas percobaan login dihitung per alamat pengunjung |
| `DOKU_API_URL`, `TELEGRAM_API_URL`, `WHATSAPP_API_URL` | alamat resmi | Mengganti alamat API, dipakai saat pengujian |

| `APP_ENV` | Perilaku |
|---|---|
| `development`, `demo` | Toko demo, kanal simulator, dan pembayaran *sandbox* aktif |
| `production` | Wajib ada `PAYMENT_WEBHOOK_SECRET`, cookie `Secure`, tanpa endpoint demo. Belum bisa dipakai berjualan karena kanalnya baru dipasang di mode demo |

Nilai yang tidak dikenal membuat server menolak jalan.

## Mulai (Getting started)

```bash
git clone https://github.com/insomeniacism/ai-deal-closer.git
cd ai-deal-closer
cd web && npm ci && npm run build && cd ..   # bangun tampilan, lalu disematkan ke program Go
go run ./cmd/server                          # buka http://localhost:8080
```

Memakai kunci AI atau layanan lain:

```bash
cp .env.example .env     # isi kuncinya; server membacanya sendiri saat dinyalakan
go run ./cmd/server
```

Memastikan server hidup:

```bash
curl http://localhost:8080/health
```

Tanpa membangun tampilan, API tetap jalan dan halaman utama menampilkan petunjuknya. Saat mengubah tampilan, jalankan server lalu `cd web && npm run dev`.

### Menyambungkan layanan sungguhan

Salin `.env.example` ke `.env`, isi yang dipakai, lalu jalankan ulang server. Semuanya boleh dikerjakan terpisah dan dalam urutan apa pun; yang kosong tetap simulasi. Jangan pernah memasukkan kunci ke git atau chat.

**1. AI.** Buat kunci gratis di [build.nvidia.com](https://build.nvidia.com) (`NVIDIA_API_KEY`), dan satu cadangan di [Google AI Studio](https://aistudio.google.com/apikey) (`GEMINI_API_KEY`) atau [openrouter.ai](https://openrouter.ai) (`OPENROUTER_API_KEY`). Bila semua gagal, agen memakai aturan tetap. Uji dengan `go run ./cmd/eval`.

**2. Telegram.** Tidak butuh alamat publik.
1. Isi `SECRET_KEY` dengan hasil `openssl rand -hex 32`.
2. Kirim `/newbot` ke [@BotFather](https://t.me/BotFather) dan salin tokennya.
3. Masuk dengan akun owner, buka **Kanal**, tempel tokennya. Satu bot hanya boleh dipakai satu server yang sedang jalan.

**3. DOKU sandbox.** Daftar di [sandbox.doku.com](https://sandbox.doku.com/bo/sandbox-registration), lalu isi `DOKU_CLIENT_ID` dan `DOKU_SECRET_KEY`. Hanya sandbox yang dipakai, jadi tidak ada uang sungguhan. Status pembayaran ditanyakan berkala ke DOKU, sehingga tetap jalan tanpa alamat publik; notifikasi DOKU dipakai bila `PUBLIC_URL` https.

**4. WhatsApp.** Butuh alamat https, karena Meta mengirim pesan ke server ini.
1. Buat aplikasi di [Meta for Developers](https://developers.facebook.com/apps), tambahkan WhatsApp, dan daftarkan nomor penerima uji di API Setup.
2. Jalankan `scripts/publik.sh` (butuh `cloudflared`). Selama jalan, aplikasi bisa dibuka siapa pun yang tahu alamatnya.
3. Buka alamat yang tercetak, masuk, lalu di **Kanal** isi phone number ID, access token, dan app secret.
4. Tempel Callback URL dan verify token dari halaman itu ke Meta (WhatsApp, Configuration), lalu subscribe `messages`.

Token sementara dari API Setup berlaku beberapa jam; untuk lebih lama pakai token system user. Alamat dari `scripts/publik.sh` berganti setiap dijalankan, jadi Callback URL harus ikut diganti. Setelah di-deploy, isi `PUBLIC_URL` dengan alamat tetapnya. WhatsApp hanya menerima balasan biasa dalam 24 jam sejak pesan terakhir buyer.

## Contoh pemakaian (Usage example)

### Mencoba alur lengkap di demo

1. Buka [dealora.insm.web.id](https://dealora.insm.web.id) dan klik **Coba demo**. Tokonya sudah berisi sembilan deal contoh dan riwayat penjualan dua bulan.
2. Buka **Tes agen**, lalu tulis sebagai buyer: `sepatu hitam 42 bisa 460rb? ambil 1, transfer`.
3. Agen mengulang rinciannya atau menawar balik. Jawab `iya benar`, lalu tautan invoice muncul di chat.
4. Buka tautan itu dan bayar. Di aplikasi live, pembayarannya lewat halaman uji DOKU; di komputer sendiri tanpa kunci DOKU, tombol **Bayar (simulasi)** langsung melunasinya. Dealnya lalu pindah ke **Terbayar**.
5. Untuk melihat persetujuan owner, buka deal **Budi** di **Menunggu Anda**. Ia minta Rp445.000, di bawah harga terendah Rp450.000. Setujui, tawarkan harga lain, atau tolak.
6. Di **Ringkasan**, kirim pesan di **Perlu follow-up** untuk Rina yang belum membalas, lalu balas sebagai Rina di **Tes agen**. Hasil penjualannya ada di menu **Penjualan**.
7. Buka **Langkah agen** di halaman deal untuk melihat tool yang dipanggil dan hasilnya.

### Tahap sebuah deal

1. **Produk dan batas:** owner menambah produk satu per satu atau mengimpor CSV, lalu mengisi harga jual, harga terendah, modal, dan stok. Untung adalah harga dikurangi modal; kemasan dan biaya lain dimasukkan owner ke modal, dan ongkir dibayar buyer di luar invoice. Produk bisa berupa barang, unit tunggal (rumah, mobil), atau jasa.
2. **Negosiasi:** buyer menawar di chat. Agen boleh turun sampai harga terendah, dan tidak di bawah modal.
3. **Menunggu owner:** tawaran di luar batas berhenti di sini sampai owner memutuskan.
4. **Menunggu bayar:** stok ditahan dan tautan invoice (`/i/TOKEN`) terkirim ke chat. Unit tunggal bisa memakai *booking fee*. COD hanya ada bila owner menyalakannya; uangnya dibayar ke kurir, lalu owner menandainya. Bila lewat waktu, stok dilepas dan buyer dikabari.
5. **Terbayar:** buyer dikabari, stok fisik berkurang, dan stok di semua kanal disamakan.

### Lewat API

```bash
curl -c sesi.txt -X POST http://localhost:8080/api/demo/session   # buat toko demo
curl -b sesi.txt http://localhost:8080/api/state                  # lihat isinya
```

## Akun demo (Demo credentials)

**Tidak perlu email atau password.** Klik **Coba demo** di [dealora.insm.web.id](https://dealora.insm.web.id). Setiap pengunjung mendapat toko sendiri yang tidak terlihat pengunjung lain, dan toko itu dihapus setelah 7 hari. Isinya bisa dikembalikan ke awal lewat **Pengaturan**, **Kembalikan data contoh**.

Semua nama buyer, produk, dan transaksi di toko demo adalah data buatan.

Saat dijalankan sendiri, akun owner bisa dibuat dari terminal:

```bash
go run ./cmd/owner -email owner@contoh.id -store "Toko Contoh" -sample   # lalu ketik password
```

`-sample` mengisi toko dengan deal contoh dan ditolak di `production`. Tanpa itu, tokonya kosong.

## Dokumentasi teknis

### Struktur direktori

```text
.
├── cmd/{server,eval,owner}/ # HTTP server, eval agen, pembuatan akun owner
├── openapi/openapi.yaml    # Kontrak API; diperiksa tes, sumber tipe TypeScript
├── internal/
│   ├── app/                # Satu-satunya tempat merangkai modul, agen, dan HTTP
│   ├── domain/             # Untung, batas harga, peringkat (tanpa I/O)
│   ├── modules/
│   │   ├── identity/       # Toko, pengguna, sesi login
│   │   ├── catalog/        # SKU, mandat, pemetaan kanal
│   │   ├── deals/          # Permintaan, tawaran, approval, janji stok, order (ledger anti-oversell)
│   │   ├── conversations/  # Chat, run agen, tugas sub-agent, jejak audit
│   │   ├── channels/       # Telegram, WhatsApp, simulator marketplace, webhook pesanan
│   │   ├── followups/      # Usulan follow-up dan keputusan owner atasnya
│   │   └── reports/        # Potret dashboard dan laporan penjualan; tidak punya tabel
│   ├── agent/              # Loop agen, tool, sub-agent; akses data hanya lewat ports.go
│   ├── doku/               # Klien DOKU Checkout (sandbox)
│   ├── llm/                # Klien provider dan failover
│   ├── evals/              # Skenario perilaku agen
│   ├── demo/               # Data dan endpoint simulasi, hanya dipasang app
│   └── platform/           # config, database (migrasi), httpapi (rute, error, SSE)
├── web/                    # Frontend React + Vite + TypeScript + Tailwind CSS
│   ├── src/landing/        # Halaman depan: teks di content.ts, gaya di landing.css
│   ├── src/ui/             # Token, tombol, ikon, dan gradien bersama; gaya dashboard di src/dashboard.css
└── PRD.md
```

Batas ini dijaga `internal/arch_test.go`: arah import, dan setiap tabel hanya boleh disentuh modul pemiliknya. Agen tidak punya akses SQL, dan portnya tidak memuat aksi untuk memutuskan approval atau mengonfirmasi pembayaran.

### Keamanan

Sesi disimpan di cookie `HttpOnly`, dan password memakai Argon2id. Semua tabel operasional punya `store_id`, dan toko selalu diambil dari sesi, bukan dari body atau header. Token kanal dienkripsi di database.

### Cara kerja agen

- **Alokasi antar-permintaan** (`internal/agent/agent.go`) deterministik.
- **Mencari produk** (`internal/modules/catalog/search.go`): agen mencari di katalog dari kata buyer, bertanya bila beberapa cocok, dan menutup tawaran lama saat buyer pindah produk. Keterangan produk hanya dijawab dari isi katalog.
- **Percakapan buyer** (`internal/agent/loop.go`) dijalankan model lewat tool, maksimal 12 langkah per run. Run disimpan tiap langkah, berhenti saat butuh approval owner, dan bisa diteruskan setelah restart.
- **Rencana kerja:** agen memecah deal menjadi tahap (cek, nego, approval, reservasi, bayar). Kemajuannya ditandai server dari hasil tool, bukan dari pengakuan model.
- **Sub-agent** (`internal/agent/subagents.go`), dipisah menurut hak akses:

  | Peran | Boleh melihat | Hasilnya untuk |
  |---|---|---|
  | Sales | Harga jual, stok, dan deal buyer itu sendiri | Buyer |
  | Analis harga | Harga, modal, dan batas toko (hanya baca) | Kartu approval owner |
  | Analis stok | Stok dan permintaan pesaing (hanya baca) | Kartu approval owner |
  | Pemeriksa | Jawaban sales dan fakta deal | Menahan jawaban yang berisi janji kosong |

  Kedua analis bekerja paralel begitu ada approval. Hasilnya tidak pernah dikirim ke agen sales.
- **Persetujuan buyer dijaga server:** model hanya bisa mencatat harga yang ditulis buyer, dan hanya bisa menerima tawaran yang sudah dilihat buyer. Jawaban seperti "sedang diproses" ditahan bila belum ada yang diproses.
- **Follow-up** (`internal/modules/followups`) diusulkan aturan server, bukan model. Teksnya disusun dari harga, stok, dan tagihan yang tercatat, jadi tidak memakai kuota AI dan tidak bisa menjanjikan diskon baru. Satu deal paling banyak mendapat satu follow-up, dan tidak ada usulan untuk buyer yang sudah menolak atau chat yang dipegang owner.
- **Batas wewenang model:** tool terikat ke satu buyer, hasilnya tidak memuat HPP atau batas mandat, tautan bayar ditulis server, dan jawaban dengan nominal tanpa dasar tidak dikirim.
- **Multi-model:** urutan bawaan `nvidia > openrouter > gemini > groq > cerebras`, dengan Nemotron 3.5 Super sebagai utama. Model yang gagal, lambat, atau kena limit diistirahatkan dan diganti otomatis, termasuk di tengah percakapan. Bila semuanya gagal, negosiator berbasis aturan mengambil alih.

### Endpoint

Setiap rute punya klasifikasi akses (`public`, `auth`, `owner`, `signed`, `token`, `demo`) di [`openapi/openapi.yaml`](./openapi/openapi.yaml). Jawaban gagal selalu berbentuk `{"code","message","request_id"}`.

| Endpoint | Fungsi |
|---|---|
| `POST /api/demo/session` | Buat toko demo sendiri |
| `POST /api/login`, `POST /api/logout`, `GET /api/session` | Sesi owner |
| `GET /api/state` | Potret lengkap untuk dashboard |
| `GET /api/sales?days=7` | Laporan penjualan 7 atau 30 hari (WIB) dan periode sebelumnya |
| `GET /api/events` | Jejak agen langsung (SSE, event `trace`) |
| `POST /api/demo/reset` | Kembalikan data contoh (hanya toko demo) |
| `POST /api/settings/store`, `/password`, `/limits` | Nama toko, password owner, isian awal produk baru (diskon dan waktu bayar; produk yang sudah ada tidak berubah), dan apakah toko menerima COD |
| `POST /api/products`, `POST /api/products/{id}` | Tambah atau ubah produk; isian yang tidak disebut tidak berubah |
| `POST /api/products/{id}/archive` | Berhenti menjual atau menjual lagi: `archived` |
| `GET`, `POST /api/products/{id}/photo` | Foto produk; `data` base64, kosong untuk menghapus |
| `POST /api/products/import` | Impor sampai 1.000 baris: `rows`, `dry_run`. Kode yang sama diperbarui, baris yang salah dilewati |
| `POST /api/demands` | Permintaan buyer dari simulator: `channel`, `buyer`, `qty`, `price`, `payment`, dan `sku_id` bila produknya lebih dari satu |
| `POST /api/demands/{id}/accept-offer` | Buyer menerima tawaran balik agen |
| `POST /api/approvals/{id}` | Keputusan owner: `approve`, `note`; penolakan boleh membawa `counter` (`price`, `payment`) |
| `POST /api/conversations` | Buka chat buyer (kanal langsung saja): `channel`, `buyer`, `text`. Tanpa `sku_id`, agen mencari produknya dari pesan buyer |
| `POST /api/conversations/{id}/messages` | Pesan buyer berikutnya: `text` |
| `POST /api/conversations/{id}/takeover`, `/release` | Owner mengambil alih chat / mengembalikannya ke agen |
| `POST /api/conversations/{id}/replies` | Balasan owner di chat yang diambil alih: `text` |
| `POST /api/conversations/{id}/follow-up`, `/follow-up/skip` | Kirim (`text`) atau lewati follow-up yang diusulkan; `409` bila keadaan chatnya sudah berubah |
| `POST /api/conversations/{id}/deal` | Owner mengunci kesepakatan dan mengirim tautan bayar |
| `GET /i/{token}`, `GET /api/invoices/{token}` | Halaman invoice buyer dan isinya |
| `POST /api/invoices/{token}/pay` | Buka halaman bayar DOKU; tanpa DOKU langsung lunas (simulasi) |
| `POST /api/orders/{id}/received`, `/cancel` | Uang COD diterima / batalkan pesanan yang belum dibayar |
| `POST /api/channels/{channel}/connect`, `/disconnect` | Sambungkan atau putuskan `telegram` dan `whatsapp` |
| `GET`, `POST /api/webhooks/whatsapp/{key}` | Webhook Meta, dibuktikan dengan `X-Hub-Signature-256` |
| `POST /api/webhooks/doku` | Notifikasi DOKU, dibuktikan dengan `Signature` |
| `POST /pay/{token}` | Simulasi pembayaran lewat tautan sendiri (WhatsApp/toko sendiri) |
| `POST /api/simulator/orders/{id}/pay` | Simulasi pembayaran di checkout marketplace |
| `POST /api/webhooks/orders` | Pesanan final marketplace (bertanda tangan): `store_id`, `channel`, `order_id`, `external_sku`, `buyer`, `qty`, `price` |
| `POST /api/webhooks/payment` | Webhook: `token`, `ref`, `amount`; header `X-Signature` = hex HMAC-SHA256 body |

Telegram dan WhatsApp tersambung sungguhan bila diisi. Shopify, Shopee, serta Tokopedia & TikTok Shop adalah simulator.

Pesanan yang sudah final di marketplace langsung mengurangi stok fisik dan tidak bisa dikalahkan buyer lain. Bila stoknya sudah dijanjikan, pesanan ditandai `conflict` untuk admin.

### Pengujian

```bash
make check      # lint, vet, test, race, eval aturan, dan build tampilan (sama dengan CI)
make types      # perbarui tipe TypeScript setelah mengubah openapi.yaml
```

Perilaku agen diuji dengan 36 skenario percakapan. Tiap skenario memeriksa hasil di database, bukan hanya kalimatnya.

```bash
go run ./cmd/eval -rules   # aturan tetap, tanpa kunci; ikut dijalankan CI
go run ./cmd/eval          # tiap model yang punya kunci diuji terpisah
go run ./cmd/eval -chat -model gemini -simpan hasil.jsonl   # percakapan utuh; ulangi untuk melanjutkan
go run ./cmd/eval -juri -simpan hasil.jsonl                 # nilai percakapannya dengan Claude Code, satu panggilan
```

| Diuji | Hasil |
|---|---|
| Aturan tetap, 29 Desember 2026 | 36 dari 36 skenario |
| Nemotron 3.5 Super, 28 Desember 2026 | 24 dari 25 skenario yang ada saat itu |

Layanan AI gratis punya batas pemakaian, jadi siapkan lebih dari satu provider untuk demo.

Gambar di halaman depan (`web/public/landing/*.webp`) adalah tangkapan layar dashboard dengan data contoh. Ambil ulang bila tampilannya berubah.

## Lisensi dan sumber (License & acknowledgments)

**Hak cipta © 2026 Tim Dealora.** Kode ini dibuka untuk ditinjau dalam rangka Tech League 2026. Penggunaan ulang, penyalinan, atau penyebaran di luar penilaian lomba memerlukan izin tertulis dari tim. Komponen pihak ketiga di bawah ini tetap mengikuti lisensinya masing-masing.

| Komponen | Lisensi |
|---|---|
| Go dan `golang.org/x/crypto` | BSD-3-Clause |
| `modernc.org/sqlite` | BSD-3-Clause |
| `kin-openapi` (hanya untuk tes) | MIT |
| React, React DOM, Vite, Tailwind CSS | MIT |
| TypeScript | Apache-2.0 |
| Font Funnel Display dan Funnel Sans, lewat Fontsource | OFL-1.1 |
| Ikon Lucide | ISC |
| Logo kanal dari Simple Icons | CC0-1.0 |

- **Desain:** konsep halaman depan (gradien, garis bingkai, dan huruf) terinspirasi template [Sola](https://sola.framer.media) untuk Framer. Susunan tiap bagian dan geraknya dikerjakan ulang untuk Dealora. Teks, warna, gambar produk, dan logo Dealora dibuat untuk proyek ini.
- **Layanan:** NVIDIA NIM, Gemini API, DOKU, Telegram Bot API, dan WhatsApp Cloud API dipakai menurut ketentuan masing-masing.
- **Merek:** WhatsApp, Telegram, Shopee, Shopify, Tokopedia, dan TikTok Shop milik pemiliknya masing-masing. Dealora tidak berafiliasi dengan mereka.
