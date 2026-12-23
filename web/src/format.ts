import type { Demand, DemandStatus, Payment, Trace } from "./api";

export const rupiah = (n: number) => `${n < 0 ? "-" : ""}Rp${Math.abs(n).toLocaleString("id-ID")}`;

export const channelName = (c: string) =>
  ({ whatsapp: "WhatsApp", shopify: "Shopify", shopee: "Shopee", tokopedia: "Tokopedia" })[c] ?? c;

export const paymentName: Record<Payment, string> = { transfer: "transfer", cod: "COD", channel: "checkout kanal" };

export const statusName: Record<DemandStatus, string> = {
  new: "Dalam negosiasi", waitlisted: "Daftar tunggu", needs_approval: "Menunggu owner", reserved: "Stok dijanjikan",
  fulfilled: "Terjual", expired: "Waktu bayar habis", released: "Stok dilepas", rejected: "Ditolak owner",
  conflict: "Bentrok stok",
};

export const costParts: [keyof Demand, string][] = [
  ["channel_fee", "Biaya kanal"], ["payment_fee", "Biaya pembayaran"], ["shipping_subsidy", "Subsidi ongkir"],
  ["promo", "Promo"], ["packing", "Kemasan"], ["expected_loss", "Risiko gagal"],
];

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
  demands_received: "Empat permintaan masuk",
  demand_received: "Permintaan masuk",
  offer_accepted: "Buyer menerima tawaran",
  approval_decided: "Owner memutuskan",
  payment_received: "Pembayaran diterima",
  order_confirmed: "Pesanan masuk dari kanal",
};

const actors: Record<string, string> = {
  agent: "Mesin alokasi", model: "Agen sales", analis_harga: "Analis harga", analis_stok: "Analis stok",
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
