#!/usr/bin/env bash
# Menjalankan server dengan alamat https sementara, supaya Meta dan DOKU bisa
# mengirim kabar ke laptop ini. Selama jalan, siapa pun yang tahu alamatnya bisa
# membuka aplikasi. Ctrl+C menutup keduanya. Butuh cloudflared.
set -euo pipefail
cd "$(dirname "$0")/.."

port=$(grep -E '^PORT=' .env 2>/dev/null | tail -1 | cut -d= -f2- || true)
port=${PORT:-${port:-8080}}
command -v cloudflared >/dev/null || { echo "cloudflared belum terpasang"; exit 1; }
if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
  echo "Port $port masih dipakai. Hentikan server yang sedang jalan dulu."; exit 1
fi

work=$(mktemp -d)
trap 'kill $(jobs -p) 2>/dev/null || true; rm -rf "$work"' EXIT
go build -o "$work/server" ./cmd/server

cloudflared tunnel --no-autoupdate --url "http://localhost:$port" >"$work/tunnel.log" 2>&1 &
echo "Menunggu alamat publik..."
url=""
for _ in $(seq 60); do
  url=$(grep -oE 'https://[a-z0-9-]+\.trycloudflare\.com' "$work/tunnel.log" | head -1 || true)
  [ -n "$url" ] && break
  sleep 0.5
done
[ -n "$url" ] || { echo "Alamat publik tidak didapat:"; tail -5 "$work/tunnel.log"; exit 1; }

echo
echo "  Alamat aplikasi: $url"
echo "  Callback URL WhatsApp ada di menu Kanal. Alamat ini berganti setiap skrip dijalankan,"
echo "  jadi Callback URL di Meta harus ikut diganti."
echo
PORT=$port PUBLIC_URL=$url TRUST_PROXY=true "$work/server"
