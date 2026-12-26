# AI Deal Closer

Agen penutup transaksi untuk bisnis yang penjualannya masih dinegosiasikan — karya untuk **Tech League 2026 (GDGoC IPB)**.

> Owner memberi mandat, lalu agent menilai tawaran buyer, bernegosiasi harga dan syarat, meminta approval untuk pengecualian, mengunci kesepakatan, dan membawa buyer sampai pembayaran.

Dokumen kebutuhan produk lengkap tersedia di [PRD.md](./PRD.md).

## Tech Stack

- **Backend & Agent Runtime:** Go (single binary + standard `net/http`)
- **Database:** SQLite (WAL mode, transaksi atomik `BEGIN IMMEDIATE` untuk anti-oversell)
- **Real-time:** Server-Sent Events (SSE)
- **Frontend:** React + Vite + TypeScript + Tailwind CSS (disematkan ke binary Go melalui `//go:embed`)

## Struktur Direktori

```text
.
├── cmd/{server,eval,owner}/ # HTTP server, eval agen, pembuatan akun owner
├── openapi/openapi.yaml    # Kontrak API; diperiksa tes, sumber tipe TypeScript
├── internal/
│   ├── app/                # Satu-satunya tempat merangkai modul, agen, dan HTTP
│   ├── domain/             # Formula kontribusi, mandat, peringkat (tanpa I/O)
│   ├── modules/
│   │   ├── identity/       # Toko, pengguna, sesi login
│   │   ├── catalog/        # SKU, mandat, pemetaan kanal
│   │   ├── deals/          # Permintaan, tawaran, approval, janji stok, order (ledger anti-oversell)
│   │   ├── conversations/  # Chat, run agen, tugas sub-agent, jejak audit
│   │   ├── channels/       # Kontrak ChannelAdapter, simulator, webhook pesanan
│   │   └── reports/        # Potret dashboard; tidak punya tabel
│   ├── agent/              # Loop agen, tool, sub-agent; akses data hanya lewat ports.go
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

## Menjalankan Secara Lokal

Butuh Go 1.26+ dan Node 22+.

```bash
cd web && npm ci && npm run build && cd ..   # bangun dashboard, lalu disematkan ke binary
go run ./cmd/server                          # buka http://localhost:8080
```

Tanpa langkah pertama, API tetap jalan dan halaman utama menampilkan petunjuk build. Saat mengubah tampilan, jalankan server lalu `cd web && npm run dev`.

Gambar produk di halaman depan (`web/public/landing/*.webp`) adalah tangkapan layar dashboard. Ambil ulang bila tampilan dashboard atau data contoh berubah.

Halaman pertama menawarkan dua jalan masuk:

- **Coba demo tanpa akun:** aplikasi yang sama, tetapi tokonya sudah berisi delapan deal contoh. Setiap pengunjung mendapat toko sendiri, yang dihapus setelah sesinya habis (7 hari).
- **Owner:** toko kosong yang dimulai dari mengisi produk dan batas agen. Akun dibuat dari terminal, tidak ada pendaftaran lewat web.

  ```bash
  go run ./cmd/owner -email owner@contoh.id -store "Toko Contoh"   # lalu ketik password
  ```

  Untuk pengembangan, tambahkan `-sample` supaya tokonya langsung berisi deal contoh. Data tersimpan di `DB_PATH`, jadi tetap ada setelah server dinyalakan ulang. Pilihan ini ditolak di production.

Sesi disimpan di cookie `HttpOnly`, password memakai Argon2id. Semua tabel operasional punya `store_id`, dan toko selalu diambil dari sesi, bukan dari body atau header. Data dari versi sebelum ada toko dipindah ke toko 1 dan belum punya pemilik.

### Alur aplikasi

Menu samping (tab bawah di HP): Ringkasan, Deal per tahap, Chat, Produk, dan Pengaturan. Kerangkanya di `web/src/Shell.tsx`.

1. **Produk dan batas:** owner menambah produk satu per satu atau mengimpor CSV, lalu mengisi modal, stok, harga terendah, dan sisa bersih minimal. Produk bisa berupa barang, unit tunggal (rumah, mobil), atau jasa.
2. **Negosiasi:** buyer menawar di chat. Agen menghitung sisa bersih lalu menerima atau menawar balik di dalam batas.
3. **Menunggu owner:** tawaran di luar batas berhenti di sini. Owner menyetujui, menawarkan harga lain, menolak, atau mengambil alih chat dan mengunci deal sendiri.
4. **Menunggu bayar:** stok ditahan dan tautan bayar terkirim. Bila lewat waktu, stok dilepas.
5. **Terbayar:** stok fisik berkurang dan semua kanal disamakan.

Data contoh (`internal/demo/sample.go`) dijalankan lewat mesin yang sama dengan jam yang dimundurkan, bukan ditulis langsung ke tabel. Menu **Tes agen** meniru HP buyer karena kanal WhatsApp masih simulasi; di HP tautannya ada di Pengaturan.

Cek health endpoint:

```bash
curl http://localhost:8080/health
```

Variabel lingkungan: `PORT` (8080), `DB_PATH` (`deal-closer.db`), `PAYMENT_WEBHOOK_SECRET` (wajib bila memakai webhook eksternal), dan `APP_ENV`:

| `APP_ENV` | Perilaku |
|---|---|
| `development` (bawaan), `demo` | Data demo, kanal simulator, dan pembayaran sandbox aktif |
| `production` | Wajib ada webhook secret, cookie `Secure`, tanpa endpoint demo. Belum bisa dipakai berjualan: belum ada kanal resmi |

Nilai lain membuat server menolak jalan. Isi `TRUST_PROXY=true` bila server di belakang reverse proxy, supaya batas percobaan login dihitung per alamat pengunjung.

Membuka toko demo lewat API:

```bash
curl -c sesi.txt -X POST http://localhost:8080/api/demo/session
curl -b sesi.txt http://localhost:8080/api/state
```

Setiap rute punya klasifikasi akses (`public`, `auth`, `owner`, `signed`, `demo`) di [`openapi/openapi.yaml`](./openapi/openapi.yaml). Jawaban gagal selalu berbentuk `{"code","message","request_id"}`.

| Endpoint | Fungsi |
|---|---|
| `POST /api/demo/session` | Buat toko demo sendiri |
| `POST /api/login`, `POST /api/logout`, `GET /api/session` | Sesi owner |
| `GET /api/state` | Potret lengkap untuk dashboard |
| `GET /api/events` | Jejak agen langsung (SSE, event `trace`) |
| `POST /api/demo/reset` | Kembalikan data contoh (hanya toko demo) |
| `POST /api/settings/store`, `/password`, `/limits` | Nama toko, password owner, dan batas agen bawaan untuk produk baru |
| `POST /api/settings/costs` | Biaya per cara jual (`costs`): potongan kanal, biaya pembayaran, ongkir, kemasan, promo, risiko COD, dan apakah COD diterima |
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
| `POST /api/conversations/{id}/deal` | Owner mengunci kesepakatan dan mengirim tautan bayar |
| `POST /pay/{token}` | Simulasi pembayaran lewat tautan sendiri (WhatsApp/toko sendiri) |
| `POST /api/simulator/orders/{id}/pay` | Simulasi pembayaran di checkout marketplace |
| `POST /api/webhooks/orders` | Pesanan final marketplace (bertanda tangan): `store_id`, `channel`, `order_id`, `external_sku`, `buyer`, `qty`, `price` |
| `POST /api/webhooks/payment` | Webhook: `token`, `ref`, `amount`; header `X-Signature` = hex HMAC-SHA256 body |

Semua kanal adalah simulator.

### Agen

- **Alokasi antar-permintaan** (`internal/agent/agent.go`) deterministik.
- **Mencari produk** (`internal/modules/catalog/search.go`): agen mencari di katalog dari kata buyer, bertanya bila beberapa cocok, dan menutup tawaran lama saat buyer pindah produk. Keterangan produk hanya dijawab dari isi katalog.
- **Percakapan buyer** (`internal/agent/loop.go`) dijalankan model lewat tool, maksimal 12 langkah per run. Run disimpan tiap langkah, berhenti saat butuh approval owner, dan bisa diteruskan setelah restart.
- **Rencana kerja:** agen memecah deal menjadi tahap (cek, nego, approval, reservasi, bayar). Kemajuannya ditandai server dari hasil tool, bukan dari pengakuan model.
- **Sub-agent** (`internal/agent/subagents.go`), dipisah menurut hak akses:

  | Peran | Boleh melihat | Hasilnya untuk |
  |---|---|---|
  | Sales | Harga normal, stok, dan deal buyer itu sendiri | Buyer |
  | Analis harga | HPP, biaya, mandat (hanya baca) | Kartu approval owner |
  | Analis stok | Stok dan permintaan pesaing (hanya baca) | Kartu approval owner |
  | Pemeriksa | Jawaban sales dan fakta deal | Menahan jawaban yang berisi janji kosong |

  Kedua analis bekerja paralel begitu ada approval. Hasilnya tidak pernah dikirim ke agen sales.
- **Persetujuan buyer dijaga server:** model hanya bisa mencatat harga yang ditulis buyer, dan hanya bisa menerima tawaran yang sudah dilihat buyer. Jawaban seperti "sedang diproses" ditahan bila belum ada yang diproses.
- **Batas wewenang model:** tool terikat ke satu buyer, hasilnya tidak memuat HPP atau batas mandat, tautan bayar ditulis server, dan jawaban dengan nominal tanpa dasar tidak dikirim.
- **Multi-model:** urutan bawaan `nvidia > openrouter > gemini > groq > cerebras`, dengan Nemotron 3.5 Super sebagai utama. Model yang gagal, lambat, atau kena limit diistirahatkan dan diganti otomatis, termasuk di tengah percakapan. Bila semuanya gagal, negosiator berbasis aturan mengambil alih.

Salin `.env.example` menjadi `.env`, isi minimal satu kunci, lalu jalankan server. Eval perilaku dengan model asli:

```bash
go run ./cmd/eval          # tiap model yang punya kunci diuji terpisah
go run ./cmd/eval -rules   # negosiator aturan, tanpa kunci
```

Hasil 23 Desember 2026 lewat NVIDIA, tiap model diuji sendiri tanpa failover:

| Model | Hasil |
|---|---|
| Nemotron 3.5 Super (utama) | 10/11 dan 11/11 di kode terakhir (sekali tidak menyusun rencana, deal tetap benar) |
| Nemotron 3 Ultra (cadangan) | 11/11, diuji sebelum perbaikan terakhir |
| Nemotron 3.5 Lightning (cadangan terakhir) | 8/11 karena perilaku, lalu 4/11 karena timeout; belum diuji ulang |

NVIDIA sempat timeout dan membalas 429 saat beberapa eval berjalan bersamaan, jadi siapkan provider kedua untuk demo.

Pesanan yang sudah final di marketplace langsung mengurangi stok fisik dan tidak bisa dikalahkan buyer lain. Bila stoknya sudah dijanjikan, pesanan ditandai `conflict` untuk admin.

Pemeriksaan (sama dengan yang dijalankan CI):

```bash
make check      # lint, vet, test, race, eval aturan, dan build frontend
make types      # perbarui tipe TypeScript setelah mengubah openapi.yaml
```
