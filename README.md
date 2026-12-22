# AI Deal Closer

Mesin keputusan alokasi deal multi-kanal untuk seller dengan satu gudang fisik — karya untuk **Tech League 2026 (GDGoC IPB)**.

> Kompetitor membantu seller mengelola chat, stok, dan pesanan. Kami membantu seller memutuskan stok sebaiknya dijanjikan kepada siapa, lewat kanal apa, pada harga dan syarat apa, agar deal-nya paling sehat.

Dokumen kebutuhan produk lengkap tersedia di [PRD.md](./PRD.md).

## Tech Stack

- **Backend & Agent Runtime:** Go (single binary + standard `net/http`)
- **Database:** SQLite (WAL mode, transaksi atomik `BEGIN IMMEDIATE` untuk anti-oversell)
- **Real-time:** Server-Sent Events (SSE)
- **Frontend:** React + Vite + TypeScript + Tailwind CSS (disematkan ke binary Go melalui `//go:embed`)

## Struktur Direktori

```text
.
├── cmd/server/         # Entry point HTTP server (nantinya embed web/dist)
├── internal/
│   ├── domain/         # SKU, mandat owner, formula kontribusi bersih
│   ├── ledger/         # Stock ledger & promise ledger transaksional (anti-oversell)
│   ├── agent/          # Agent loop, tool registry/executor, approval pause/resume, trace
│   ├── channel/        # Kontrak ChannelAdapter & simulator kanal (WA, Shopee, Tokopedia/TikTok, Shopify)
│   ├── store/          # Migrasi & query SQLite WAL
│   └── api/            # REST API & SSE stream untuk dashboard
├── web/                # Frontend React + Vite + TypeScript + Tailwind CSS
├── PRD.md              # Product Requirements Document
└── go.mod
```

## Menjalankan Secara Lokal

```bash
go run ./cmd/server
```

Cek health endpoint:

```bash
curl http://localhost:8080/health
```

Variabel lingkungan (semuanya opsional): `PORT` (8080), `DB_PATH` (`deal-closer.db`), dan `PAYMENT_WEBHOOK_SECRET` (wajib bila memakai webhook eksternal).

Menjalankan skenario demo:

```bash
curl -X POST http://localhost:8080/api/demo/run
```

| Endpoint | Fungsi |
|---|---|
| `GET /api/state` | Potret lengkap untuk dashboard |
| `GET /api/events` | Jejak agen langsung (SSE, event `trace`) |
| `POST /api/demo/reset`, `POST /api/demo/run` | Reset data / jalankan skenario emas |
| `POST /api/demands` | Permintaan buyer dari simulator: `channel`, `buyer`, `qty`, `price`, `payment` |
| `POST /api/demands/{id}/accept-offer` | Buyer menerima tawaran balik agen |
| `POST /api/approvals/{id}` | Keputusan owner: `approve`, `note` |
| `POST /pay/{token}` | Simulasi pembayaran sandbox |
| `POST /api/webhooks/payment` | Webhook: `token`, `ref`, `amount`; header `X-Signature` = hex HMAC-SHA256 body |

Planner agen saat ini deterministik; LLM belum terpasang. Semua kanal adalah simulator.

Menjalankan test:

```bash
go test ./...
```
