# PRD: Dealora (Tech League 2026)

| Informasi | Detail |
|---|---|
| **Produk** | Dealora (agen penutup transaksi yang dinegosiasikan) |
| **Kompetisi** | Tech League 2026, GDGoC IPB |
| **Status** | Draft v1.0, siap dikunci bersama tim |
| **Tanggal** | 22 Desember 2026 |
| **Tenggat Karya** | 6 Januari 2027 pukul 23.59 WIB (target submit: 5 Januari 2027) |
| **Stack** | Go + SQLite (WAL) + SSE + React/Vite (`//go:embed`) |

---

## 1. Ringkasan Eksekutif & Positioning

### Pitch 1 Kalimat

> Dealora adalah agen penutup transaksi untuk bisnis yang penjualannya masih dinegosiasikan: owner memberi mandat, lalu agent menilai tawaran buyer, bernegosiasi harga dan syarat, meminta approval untuk pengecualian, mengunci kesepakatan, dan membawa buyer sampai pembayaran.

### Pitch 30 Detik

CRM mencatat pelanggan dan percakapan. Qontak membantu buyer membeli lewat chat. Desty/OMS menyinkronkan stok dan memproses pesanan. **Dealora** menutup bagian yang masih dikerjakan tangan: tawar-menawarnya. Saat buyer menawar, agen menghitung kontribusi bersih setelah fee kanal, ongkir, promo, biaya pembayaran, dan risiko gagal bayar/COD; bernegosiasi dalam mandat owner; mereservasi stok tanpa janji bertabrakan (*promise ledger*); meminta approval owner untuk pengecualian; lalu menutup pembayaran dan mengubah permintaan yang tidak terpenuhi menjadi rekomendasi restock.

### Posisi vs Kompetitor

| Lapisan | Peran | Contoh |
|---|---|---|
| **CRM** | Mencatat hubungan dan percakapan | CRM umum |
| **Chat Commerce** | Membantu transaksi lewat chat | Mekari Qontak, Admin Canggih, Cierra |
| **OMS / Sinkronisasi** | Mengelola stok dan pesanan lintas kanal | Mekari Desty, Jubelio, BigSeller, Ginee |
| **Dealora (Kita)** | **Menutup deal yang harganya masih ditawar, di dalam mandat owner** | Lapisan tipis yang berdampingan dengan sistem yang sudah ada |

### Batas Klaim yang Jujur

- **Jawab jika ditanya "Bukankah Mekari bisa membuat ini?"**: Bisa. Kami tidak mengklaim teknologi yang tidak bisa disalin. Beda kami ada pada fokus dan mekanisme keputusannya: agen penutup deal yang sempit dan berdampingan dengan sistem yang sudah dipakai seller, bukan menggantikannya.
- **Jangan diklaim**: "satu-satunya AI sales agent", "pertama yang sinkronisasi stok", "lebih lengkap dari Mekari", atau "agen mengganti semua admin".

---

## 2. Konteks Lomba (Tech League 2026, GDGoC IPB)

### Tenggat Penting

- **Pendaftaran reguler tutup:** 4 Januari 2027 (biaya Rp79.000/tim; **target daftar: 3 Januari 2027**).
- **Karya dikunci:** 6 Januari 2027 pukul 23.59 WIB (**target submit: 5 Januari 2027**).
- **Deployment publik wajib aktif sampai:** 19 Januari 2027.

### Pemetaan ke Bobot Rubrik

| Kriteria | Bobot | Bagaimana Dealora Menjawab |
|---|---:|---|
| **Implementasi Agen & Kolaborasi Manusia** | 25% | Agen melakukan multi-step decision: evaluasi margin, negosiasi/counteroffer, reservasi stok, pause/resume pada **approval gate** owner, dan audit trace tiap tool call. |
| **Fungsionalitas & Kualitas Teknis** | 20% | Vertical slice end-to-end jalan + anti-oversell transaksional (`BEGIN IMMEDIATE`) + toko demo berisi data contoh + automated tests. |
| **Identifikasi Masalah & Nilai Solusi** | 20% | Masalah nyata seller multi-kanal 1 gudang: omzet besar belum tentu profit sehat, COD berisiko, dan oversell lintas kanal. Diperkuat wawancara 2–3 seller. |
| **Arsitektur & Rekayasa Teknis** | 15% | Single binary Go (`//go:embed` React/Vite), SQLite WAL, SSE live trace, kontrak `ChannelAdapter` bersih, dan penegakan mandat server-side. |
| **UI/UX & Poster** | 10% | Dashboard yang mengikuti tahap deal (negosiasi, menunggu owner, menunggu bayar, terbayar), halaman deal dengan chat dan hitungannya, serta toko demo yang terbuka tanpa akun. |
| **Dampak & Keberlanjutan** | 10% | Dampak terukur di kontribusi bersih per unit dan pencegahan oversell; model bisnis berbasis nilai (hipotesis fee per deal tertutup / % kontribusi bersih). |

---

## 3. Masalah, Aktor & 3 Mode Operasi

### Masalah Inti

Seller yang berjualan di banyak kanal (Shopee, Tokopedia/TikTok Shop, Shopify, WhatsApp/toko web) dengan **satu gudang fisik** menghadapi empat kebocoran harian:

1. **Oversell & janji bertabrakan**: unit yang sama dijanjikan ke buyer chat dan checkout marketplace.
2. **Diskon & biaya kanal menggerus margin**: harga jual tertinggi belum tentu menghasilkan kontribusi bersih tertinggi setelah fee kanal, promo, ongkir, dan risiko COD.
3. **Respons lambat**: buyer hilang saat admin masih mengecek stok, ongkir, dan batas diskon manual.
4. **Pengecualian menumpuk di owner**: tidak ada pemisahan tegas antara negosiasi rutin dalam mandat dan pengecualian yang wajib disetujui manusia.

### Aktor

| Aktor | Peran |
|---|---|
| **Owner** | Menetapkan mandat (harga min, kontribusi bersih min, safety stock, durasi reservasi, aturan COD/approval) dan menyetujui pengecualian. |
| **Admin Seller** | Memantau inbox lintas kanal, mengambil alih percakapan sensitif, memeriksa order & stok. |
| **Buyer** | Bertanya, menawar, mengubah metode pembayaran/syarat, memesan, dan membayar lewat kanal pilihannya. |
| **Dealora** | Mengevaluasi permintaan, menghitung kontribusi bersih, bernegosiasi dalam mandat, mereservasi stok, meminta approval, membuat order/payment, dan menyusun usulan restock. |

### Tiga Mode Operasi

Stok terbatas adalah kasus ekstrem untuk memperlihatkan mekanisme secara tajam, **bukan satu-satunya kegunaan produk**:

1. **Stok Melimpah (Mode Margin & Konversi)**: menjaga margin harian: menolak diskon yang merusak margin, memberi counteroffer dalam mandat, menawarkan bundle/varian, dan mendorong DP/transfer untuk COD berisiko.
2. **Stok Mulai Ketat (Mode Prioritas Kanal)**: membatasi diskon/promo pada kanal ber-fee tinggi, menyesuaikan prioritas/kuota kanal, dan memicu sinyal restock sebelum varian laris habis.
3. **Stok Terbatas (Mode Alokasi)**: mengalokasikan unit terakhir berdasarkan kontribusi bersih dan risiko, menempatkan buyer lain ke waitlist/counteroffer, dan mencegah janji ganda melalui *promise ledger*.

---

## 4. Mesin Keputusan & Alur Demo

> **Keputusan 29 Desember 2026:** aplikasi tidak lagi menghitung fee kanal, fee pembayaran, ongkir, promo, kemasan, dan risiko COD. Owner hanya mengisi harga jual, harga terendah, dan modal (sudah termasuk kemasan dan biaya lain). Untung = harga - modal, ongkir dibayar buyer di luar invoice, dan COD adalah satu saklar toko yang selalu butuh persetujuan owner. Rumus, tabel, dan angka kontribusi bersih di dokumen ini adalah rancangan awal.
>
> **Catatan:** Semua angka biaya di bawah adalah **asumsi ilustratif untuk demo**, bukan tarif resmi marketplace, payment gateway, atau ekspedisi. Pada produk nyata, komponen biaya berasal dari konfigurasi seller dan kanal masing-masing.

### Formula Kontribusi Bersih

```text
kontribusi_bersih = harga - HPP - fee_kanal - fee_pembayaran
                    - subsidi_ongkir - promo - packing - expected_loss
```

### Contoh Hitungan: Stok Terbatas

Contoh ini memperlihatkan mesin hitung saat empat buyer berebut dua unit. Kasus ini diuji otomatis, tetapi bukan alur demo.

- **Produk:** Sepatu Hitam Ukuran 42
- **Stok fisik tersisa:** 2 unit
- **HPP:** Rp350.000 / unit
- **Mandat owner:** kontribusi bersih minimum **Rp70.000 / unit**, reservasi maks **15 menit**, pengecualian wajib approval owner.

| Permintaan | Harga | Rincian Biaya Selain HPP | Total Biaya Lain | Kontribusi Bersih | Keputusan Agen |
|---|---:|---|---:|---:|---|
| **WhatsApp** (buyer lama, transfer) | Rp470.000 | packing Rp8rb + subsidi ongkir Rp15rb + pembayaran Rp5rb | Rp28.000 | **Rp92.000** | Dialokasikan (Unit #1) |
| **Shopify** | Rp485.000 | pembayaran Rp12rb + subsidi ongkir Rp20rb + packing Rp8rb + promo Rp7rb | Rp47.000 | **Rp88.000** | Dialokasikan (Unit #2) |
| **Shopee** | Rp500.000 | fee kanal Rp40rb + promo Rp15rb + subsidi ongkir Rp13rb + packing Rp8rb | Rp76.000 | **Rp74.000** | Waitlist #1 / counteroffer bundle |
| **COD** (buyer baru) | Rp510.000 | fee COD Rp15rb + subsidi ongkir Rp25rb + packing Rp8rb + expected loss Rp51rb* | Rp99.000 | **Rp61.000** | Di bawah mandat → minta DP/transfer atau approval owner |

*\*Expected loss COD ilustratif: probabilitas gagal 17% × biaya saat gagal Rp300.000 = Rp51.000 (dihitung dari riwayat perilaku transaksi, bukan label permanen buyer).*

### Perbandingan: Harga Tertinggi vs Mesin Alokasi

| Strategi | Pilihan 2 Unit | Omzet Kotor | Kontribusi Bersih |
|---|---|---:|---:|
| Harga tertinggi (naif) | COD (Rp510rb) + Shopee (Rp500rb) | Rp1.010.000 | **Rp135.000** |
| **Dealora** | **WhatsApp (Rp470rb) + Shopify (Rp485rb)** | **Rp955.000** *(−Rp55rb)* | **Rp180.000** *(+Rp45rb)* |

### Dinamika Agentik (Perubahan Syarat Deal)

Jika buyer COD menerima tawaran pindah ke **transfer penuh** (fee COD dan *expected loss* hilang, biaya pembayaran Rp5.000):

```text
kontribusi_baru = Rp510.000 - Rp350.000 - Rp8.000 - Rp25.000 - Rp5.000 = Rp122.000
```

Permintaan tersebut menjadi paling sehat, tetapi **agen tetap tidak melanggar reservasi aktif di Promise Ledger**. Perubahan peringkat hanya berlaku untuk unit yang belum terkunci atau jika reservasi aktif kedaluwarsa/dilepas.

### Alur Demo (90 Detik – 3 Menit)

Demo adalah aplikasi yang sama dengan yang dipakai owner. Bedanya hanya tokonya sudah berisi sembilan deal contoh di berbagai tahap dan riwayat penjualan dua bulan (stok awal 14, stok ditahan 2 jam):

1. **Lihat deal yang berjalan.** Layar utama membuka tawaran yang menunggu owner: Budi minta Rp445.000, sisa bersihnya Rp67.000, kurang Rp3.000 dari batas.
2. **Putuskan.** Owner membaca chat, hitungan, dan pendapat dua analis, lalu menyetujui, menawarkan Rp448.000, menolak, atau mengambil alih chat.
3. **Tawar sebagai buyer.** Di layar HP buyer, tawar serendah mungkin dan lihat agen menawar balik di dalam batas.
4. **Bayar.** Pembayaran simulasi masuk, deal pindah ke Terbayar, dan stok semua kanal disamakan.

---

## 5. Ruang Lingkup MVP (Strict Scope Cut) vs Out of Scope

Karena tenggat kunci karya adalah **6 Januari 2027**, ruang lingkup dipotong tegas ke satu jalur emas:

### Wajib MVP

1. **Katalog Internal & Mandat Owner (1 Gudang):** SKU internal, pemetaan SKU lintas kanal, HPP, harga normal/minimum, kontribusi bersih minimum, *safety stock*, durasi reservasi, dan aturan approval.
2. **Stock Ledger & Promise Ledger Transaksional:** anti-oversell menggunakan transaksi `BEGIN IMMEDIATE` di SQLite WAL, mencatat setiap janji harga/stok/status beserta waktu kedaluwarsa dan pelepasan otomatis.
3. **4 Kanal Simulator (`ChannelAdapter`):** WhatsApp/Toko Sendiri, Shopify, Shopee, dan Tokopedia/TikTok Shop, dilabeli jujur sebagai simulator/sandbox, memakai kontrak adapter yang sama dengan integrasi produksi.
4. **Dealora Engine:** 8 core tools (+ usulan restock), kalkulasi kontribusi bersih deterministik, negosiasi/counteroffer dalam mandat server-side, dan *pause/resume* saat menunggu approval owner.
5. **Human-in-the-Loop Approval Gate:** kartu approval lengkap (konteks buyer, kanal, stok, selisih margin, alasan agen, dampak approve/reject) di dashboard web.
6. **Order & Payment Sandbox + Webhook:** pembuatan tautan pembayaran sandbox; webhook pembayaran memicu pengurangan stok fisik, penutupan reservasi, dan sinkronisasi stok ke semua kanal.
7. **Kartu Ringkas *Unmet Demand → Usulan Restock*:** merangkum permintaan waitlist/gagal menjadi rekomendasi jumlah restock (tanpa alur PO supplier penuh).
8. **Command Center UI (React + Vite) + SSE:** daftar deal per tahap, halaman deal (chat, ambil alih, keputusan, hitungan, riwayat, langkah agen), produk dan batas agen, serta simulasi HP buyer.
9. **Follow-up dengan persetujuan owner:** buyer yang diam 3 jam setelah dijawab, atau yang sisa waktu bayarnya tinggal seperempat, diusulkan ke owner beserta pesannya. Server menyusun teksnya dari harga dan stok tercatat; tidak ada yang terkirim tanpa tombol Kirim, dan satu deal paling banyak mendapat satu follow-up.
10. **Pemantauan penjualan:** omzet, untung, dan pesanan 7 atau 30 hari dibandingkan periode sebelumnya, omzet harian, produk terlaris, hasil per kanal, dan tahap terjauh chat.

### Opsional (Hanya Jika Core Selesai Sebelum 2 Januari 2027)

- Notifikasi & tombol approval nyata melalui **Telegram Bot** (webhook/long-polling).
- Integrasi nyata **Payment Gateway Sandbox** (DOKU Checkout) atau **Shopify Development Store**.

### Sengaja Di Luar Scope MVP (Masuk Roadmap Proposal)

- Laporan harga akhir bulan lengkap.
- Alur Purchase Order (PO) supplier multi-vendor.
- Approval partner resmi semua marketplace.
- Scraping Seller Center atau otomasi akun pribadi.
- Multi-gudang / WMS kompleks.
- Pembayaran uang sungguhan.
- Retur/refund lengkap & iklan marketplace.

---

## 6. Spesifikasi Agen, Tool Calling & Guardrails

### Daftar Tool Agen

| Tool | Fungsi |
|---|---|
| `evaluate_demand` | Mengambil SKU, stok tersedia, komponen biaya, dan menghitung kontribusi bersih serta status terhadap mandat owner. |
| `allocate_stock` | Memeringkat permintaan yang belum terkomitmen berdasarkan kontribusi bersih, risiko, dan mandat/kuota kanal. |
| `counteroffer` | Menyusun tawaran balik dalam batas mandat (harga, bundle, varian pengganti, atau syarat DP/transfer). |
| `reserve_stock` | Mereservasi stok secara atomik di *stock/promise ledger* dengan batas waktu (TTL). |
| `expire_reservation` | Melepas reservasi yang kedaluwarsa dan mempromosikan posisi teratas di waitlist. |
| `request_approval` | Menjeda alur agen dan membuat kartu approval owner untuk pengecualian di luar mandat. |
| `create_payment_link` | Membuat order dan tautan pembayaran sandbox (untuk WA/toko sendiri; kanal marketplace mengikuti aturan checkout asal). |
| `sync_channel_stock` | Mendorong stok tersedia terbaru (setelah reservasi dan *safety stock*) ke seluruh `ChannelAdapter`. |
| `propose_restock_from_unmet_demand` | *(Pendukung)* Mengubah daftar waitlist/permintaan gagal menjadi kartu rekomendasi restock ringkas. |

### Guardrails & Batas Etis

- **Penegakan Mandat Server-Side:** Validasi harga minimum, kontribusi bersih minimum, dan batas reservasi **wajib dijalankan di kode Go (`internal/domain` & `internal/modules/deals`)**, bukan hanya mengandalkan system prompt LLM.
- **Komitmen Marketplace Tidak Dilanggar:** Pesanan marketplace yang sudah terkonfirmasi adalah komitmen final. Agen tidak boleh membatalkannya demi buyer lain yang lebih menguntungkan. Alokasi & ranking hanya berlaku **sebelum komitmen** (permintaan chat/direct dan pengaturan kuota kanal).
- **Kepatuhan Kanal:** Agen tidak memindahkan buyer marketplace keluar platform untuk menghindari biaya/aturan.
- **Transparansi Risiko:** Estimasi risiko/expected loss berbasis perilaku transaksi yang relevan dan selalu ditampilkan rinciannya di UI/approval card, bukan atribut pribadi yang dilindungi.

---

## 7. Arsitektur Teknis & Skema Data Inti

### Diagram Arsitektur

```text
+-------------------------------------------------------------------+
|  Browser (Juri / Owner / Admin)                                   |
|  React + Vite + TypeScript + Tailwind SPA (embedded //go:embed)   |
|  - Deal per tahap        - Produk & batas agen                    |
|  - Chat, approval, SSE   - Simulasi HP buyer                      |
+-------------------------------+-----------------------------------+
                                | HTTP REST + SSE
+-------------------------------v-----------------------------------+
|  Go Server (cmd/server + internal/app), Single Binary             |
|  +-----------------------+  +----------------------------------+  |
|  | internal/agent        |  | internal/{domain,modules/deals}  |  |
|  | - Agent Loop          |  | - Kalkulasi Kontribusi Bersih    |  |
|  | - Tool Registry       +->| - Guardrail Mandat Server-Side   |  |
|  | - Approval Pause/Res. |  | - Promise Ledger Anti-Oversell   |  |
|  | - Audit Trace         |  | - TTL Expiry & Waitlist Promoter |  |
|  +-----------+-----------+  +----------------+-----------------+  |
|              |                               |                    |
|              v                               v                    |
|  +-----------------------+  +----------------------------------+  |
|  | modules/channels      |  | platform/database (SQLite WAL)   |  |
|  | ChannelAdapter        |  | Transaksi atomik BEGIN IMMEDIATE |  |
|  | - WA / Toko Sendiri   |  | + Persistensi state & audit log  |  |
|  | - Shopify (sim)       |  +----------------------------------+  |
|  | - Shopee (sim)        |                                        |
|  | - Tokopedia/TT (sim)  |  Eksternal (opsional / adapter):       |
|  +-----------------------+  - LLM Provider (+ mode replay demo)   |
|                             - Telegram Bot Approval / Webhook Bayar|
+-------------------------------------------------------------------+
```

### Kontrak `ChannelAdapter`

Setiap kanal (simulator maupun integrasi resmi di masa depan) mengimplementasikan kontrak yang sama: `connect`, `importProducts`, `mapExternalSku`, `pushStock`, `pullOrders`, `receiveOrderWebhook`, `sendBuyerMessage`, `createCheckout`, `updateFulfillment`, dan `healthCheck`.

### Tabel SQLite Inti (WAL Mode)

| Tabel | Kegunaan |
|---|---|
| `skus` | Master produk/varian internal, stok fisik, *safety stock*, HPP. |
| `channel_mappings` | Pemetaan ID listing/varian kanal ke `sku_id` internal & stok terakhir tersinkron. |
| `mandates` | Aturan owner per SKU: harga min, kontribusi bersih min, TTL reservasi, aturan COD/approval. |
| `demands` | Permintaan buyer dari berbagai kanal (belum/sedang/selesai diproses). |
| `cost_components` | Rincian biaya per permintaan (fee kanal, fee bayar, ongkir, promo, packing, expected loss). |
| `allocations` | Keputusan alokasi unit beserta peringkat dan alasan kalkulasi. |
| `promises` | *Promise ledger*: janji stok/harga/syarat, status (`active`, `fulfilled`, `expired`, `released`), waktu kedaluwarsa. |
| `approvals` | Antrean approval pengecualian mandat dan keputusan owner (approve/reject + catatan). |
| `orders` | Order yang terbentuk, tautan pembayaran sandbox, status pembayaran. |
| `unmet_demands` | Waitlist dan permintaan yang tidak terpenuhi untuk rekomendasi restock. |
| `audit_traces` | Log terstruktur tiap langkah agen, argumen tool call, hasil, durasi, dan aktor. |

---

## 8. Kriteria Penerimaan & Strategi Pengujian

### Kriteria Penerimaan (Acceptance Criteria)

- Toko demo terbuka dengan deal contoh di setiap tahap, dan semua aksi owner serta buyer berjalan di atasnya seperti di toko asli.
- Skenario 2 unit vs 4 permintaan memilih alokasi dengan kontribusi **Rp180.000**, bukan Rp135.000 (diuji otomatis).
- Total reservasi aktif di `promises` **tidak pernah melebihi** stok tersedia (`stok_fisik - safety_stock`).
- Permintaan di bawah mandat **selalu** memicu `request_approval` atau counteroffer (ditegakkan server-side meskipun LLM mencoba meloloskannya).
- Webhook pembayaran sandbox mengurangi stok fisik, menutup reservasi, dan menyinkronkan stok ke keempat kanal ke nilai yang sama.
- Saat reservasi kedaluwarsa, stok kembali tersedia dan posisi teratas di waitlist menerima penawaran otomatis.

### Strategi Pengujian

- **Unit Test (`go test ./...`):**
  - Kalkulasi kontribusi bersih dan skenario perpindahan COD → transfer (Rp61rb → Rp122rb).
  - Validasi mandat server-side (menolak harga/kontribusi di bawah batas tanpa approval).
  - **Concurrency / race condition test:** dua goroutine mencoba mereservasi 1 unit terakhir secara bersamaan → tepat 1 berhasil, 1 ditolak.
  - Kedaluwarsa reservasi & promosi waitlist.
- **Behavioral Eval:** replay skenario 4 buyer secara deterministik (bisa jalan tanpa bergantung pada latensi/rate limit LLM saat live demo).
- **Uji Deployment:** uji URL publik dari jaringan lain dan mode incognito sebelum submit.

---

## 9. Jadwal Eksekusi (23 Des 2026 – 5 Jan 2027) & Checklist Artefak

### Milestone Harian

| Tanggal | Target Utama |
|---|---|
| **23 Des** | Kunci tim (2–4 orang), kapten, dan pembagian peran (backend/agent, frontend, data/validasi, proposal/poster/video). |
| **24 Des** | Kunci satu kalimat masalah & skenario demo 90 detik–3 menit. |
| **24–26 Des** | Wawancara cepat 2–3 seller/admin; simpan kutipan asli untuk proposal (jangan mengarang angka dampak). |
| **26 Des** | Bekukan MVP, kontrak API/tool, dan skema SQLite. |
| **27–29 Des** | **Vertical slice end-to-end jalan:** demand → evaluasi margin → tool call → approval → reservasi/payment → sync stok → audit trace. |
| **30 Des–2 Jan** | Polish UI Command Center, toko demo berisi data contoh, uji race condition & error recovery, deploy publik. Bekukan fitur inti 2 Jan. |
| **3 Jan** | **Daftar & bayar** Tech League 2026 (Rp79.000/tim), jangan tunggu batas akhir 4 Jan. |
| **2–5 Jan** | Finalisasi proposal, poster, video demo, dan surat orisinalitas. |
| **5 Jan** | **Submit dengan buffer** & verifikasi semua tautan di mode incognito (batas akhir: 6 Jan 23.59 WIB). |

### Checklist Artefak Resmi

- [ ] **Proposal Teknis:** PDF maks 10 MB, maks 10 halaman isi (di luar sampul, daftar pustaka, dan lampiran).
- [ ] **Poster:** JPG/PNG potret 4:5, minimal 1080×1350 px, maks 5 MB, memuat QR menuju preview karya.
- [ ] **Surat Orisinalitas:** PDF maks 2 MB memakai template panitia, ditandatangani ketua (deklarasikan penggunaan AI sesuai aturan).
- [ ] **Repo Publik:** GitHub/GitLab bersih (audit `.env`/secret sebelum publikasi).
- [ ] **Aplikasi Ter-deploy:** aktif terus hingga **19 Januari 2027**.
- [ ] **Video Demo:** 90 detik – 3 menit (YouTube Unlisted atau Google Drive publik).
