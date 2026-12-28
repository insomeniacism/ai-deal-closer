import type { Invoice, Payment, Trace } from "./api";

export const rupiah = (n: number) => `${n < 0 ? "-" : ""}Rp${Math.abs(n).toLocaleString("id-ID")}`;

export const channelName = (c: string) =>
  ({ whatsapp: "WhatsApp", telegram: "Telegram", shopify: "Shopify", shopee: "Shopee", tokopedia: "Tokopedia & TikTok Shop" })[c] ?? c;

export const paymentName: Record<Payment, string> = { transfer: "transfer", cod: "COD", channel: "checkout kanal" };

export const invoiceName: Record<Invoice["status"], string> = {
  pending: "Belum dibayar", paid: "Lunas", refund_due: "Kembalikan dana", expired: "Kedaluwarsa", canceled: "Dibatalkan",
};

export const costParts: ["channel_fee" | "payment_fee" | "shipping_subsidy" | "promo" | "packing" | "expected_loss", string][] = [
  ["channel_fee", "Biaya kanal"], ["payment_fee", "Biaya pembayaran"], ["shipping_subsidy", "Ongkir ditanggung toko"],
  ["promo", "Promo"], ["packing", "Kemasan"], ["expected_loss", "Risiko paket kembali"],
];

const clock = new Intl.DateTimeFormat("id-ID", { hour: "2-digit", minute: "2-digit" });
const day = new Intl.DateTimeFormat("id-ID", { weekday: "long", hour: "2-digit", minute: "2-digit" });
const relative = new Intl.RelativeTimeFormat("id-ID", { numeric: "auto" });

/** Jam saja untuk hari ini, dengan nama hari untuk hari lain. */
export const when = (ms: number) => (new Date(ms).toDateString() === new Date().toDateString() ? clock : day).format(ms);

const date = new Intl.DateTimeFormat("id-ID", { day: "numeric", month: "short" });

/** Penanda singkat seperti di daftar chat: jam hari ini, "Kemarin", lalu tanggal. */
export function stamp(ms: number) {
  const days = Math.round((new Date().setHours(0, 0, 0, 0) - new Date(ms).setHours(0, 0, 0, 0)) / 86_400_000);
  return days <= 0 ? clock.format(ms) : days === 1 ? "Kemarin" : date.format(ms);
}

export function ago(ms: number) {
  const min = Math.round((Date.now() - ms) / 60_000);
  if (min < 1) return "baru saja";
  if (min < 60) return relative.format(-min, "minute");
  return min < 1440 ? relative.format(-Math.round(min / 60), "hour") : relative.format(-Math.round(min / 1440), "day");
}

export function parse<T>(text: string, fallback: T): T {
  try {
    return JSON.parse(text) ?? fallback;
  } catch {
    return fallback;
  }
}

const tools: Record<string, string> = {
  evaluate_demand: "Menghitung sisa bersih",
  allocate_stock: "Memeringkat permintaan",
  counteroffer: "Membuat tawaran balik",
  reserve_stock: "Mereservasi stok",
  replace_order: "Mengganti pesanan dengan syarat baru",
  cancel_order: "Membatalkan pesanan atas permintaan buyer",
  expire_reservation: "Melepas reservasi lewat waktu",
  request_approval: "Meminta persetujuan owner",
  create_payment_link: "Membuat tautan bayar",
  sync_channel_stock: "Menyamakan stok kanal",
  propose_restock_from_unmet_demand: "Menghitung usulan restock",
  set_plan: "Menyusun rencana",
  get_deal_context: "Memeriksa stok dan status deal",
  submit_offer: "Mencatat permintaan buyer",
  accept_offer: "Menerapkan tawaran yang disetujui",
  get_deal_economics: "Membaca harga dan biaya",
  get_stock_position: "Membaca stok dan pesaing",
  submit_findings: "Menyerahkan hasil analisis",
  submit_verdict: "Menilai jawaban",
  demand_received: "Permintaan masuk",
  offer_accepted: "Buyer menerima tawaran",
  approval_decided: "Owner memutuskan",
  payment_received: "Pembayaran diterima",
  order_confirmed: "Pesanan masuk dari kanal",
  product_saved: "Produk dan batas disimpan",
  product_archived: "Status jual produk diubah",
  costs_saved: "Biaya dan cara bayar disimpan",
  products_imported: "Produk diimpor dari CSV",
  chat_taken_over: "Chat diambil alih",
  chat_released: "Chat dikembalikan ke agen",
  owner_replied: "Owner membalas",
  cod_received: "Uang COD diterima",
  order_canceled: "Pesanan dibatalkan",
  channel_connected: "Kanal disambungkan",
  channel_disconnected: "Kanal diputus",
  deal_closed: "Owner mengunci kesepakatan",
};

const actors: Record<string, string> = {
  agent: "Mesin hitung", model: "Agen sales", analis_harga: "Analis harga", analis_stok: "Analis stok",
  pemeriksa: "Pemeriksa", buyer: "Buyer", owner: "Owner", payment: "Pembayaran", channel: "Kanal",
};

export const actorName = (t: Trace) => (t.tool.startsWith("chat:") ? "Agen sales" : (actors[t.actor] ?? t.actor));

export function toolName(t: Trace) {
  if (t.tool.startsWith("llm:")) return t.tool === "llm:aturan-tetap" ? "Memilih langkah (aturan)" : "Berpikir";
  const name = t.tool.replace("chat:", "");
  return tools[name] ?? name;
}

export const modelName = (m: string) => (m === "aturan-tetap" ? "aturan tetap, tanpa LLM" : (m.split("/").pop() ?? m));

export function duration(us: number) {
  return us < 1000 ? "<1 md" : us < 1_000_000 ? `${Math.round(us / 1000)} md` : `${(us / 1e6).toFixed(1).replace(".", ",")} dtk`;
}
