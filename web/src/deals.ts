import type { Approval, Conversation, Demand, FollowUp, Invoice, Message, Offer, Order, Payment, Run, Sku, State } from "./api";
import { parse, paymentName, profitName, rupiah, when } from "./format";

/** Tahap deal. */
export type Stage = "nego" | "owner" | "pay" | "paid" | "lost";
export const stageName: Record<Stage, string> = {
  nego: "Negosiasi", owner: "Menunggu Anda", pay: "Menunggu bayar", paid: "Terbayar", lost: "Tidak jadi",
};

/** Tahap yang masih atau sudah menghasilkan uang, sesuai urutan jalannya deal. */
export const stages: Stage[] = ["nego", "owner", "pay", "paid"];

export type Terms = { confirm?: boolean; price: number; payment: Payment; contribution: number };
export type Line = { sku: Sku; qty: number; list: number };
export type Deal = {
  key: string; href: string;
  /** Kosong selama buyer belum jelas ingin produk yang mana. */
  sku?: Sku; buyer: string; channel: string; stage: Stage; at: number;
  /** Satu kalimat: apa yang sedang terjadi. */
  now: string;
  /** Tidak bisa selesai tanpa tindakan di luar aplikasi, mis. mengembalikan uang. */
  problem: boolean;
  /** Pertanyaan buyer yang oleh agen dijanjikan jawabannya dari Anda. */
  question?: string;
  /** Isi pesanan beberapa produk; sku-nya gabungan dari semuanya. */
  items?: Line[];
  demand?: Demand; chat?: Conversation; approval?: Approval; order?: Order; offer?: Terms;
  messages: Message[]; run?: Run;
  /** Pesan yang disiapkan untuk buyer yang diam, menunggu Anda mengirimnya. */
  followUp?: FollowUp;
};

export const termsOf = (json: string | null | undefined) => (json ? parse<Terms | null>(json, null) : null);

/** Gabungan beberapa produk, supaya batas dan hitungannya dibaca seperti satu produk. */
function together(items: Line[]): Sku {
  const sum = (f: (s: Sku) => number) => items.reduce((n, i) => n + f(i.sku) * i.qty, 0);
  return {
    ...items[0].sku, kind: "goods", booking_fee: 0,
    name: items.map((i) => (i.qty > 1 ? `${i.qty} × ${i.sku.name}` : i.sku.name)).join(" + "),
    cogs: sum((s) => s.cogs), list_price: sum((s) => s.list_price), min_price: sum((s) => s.min_price),
    available: Math.min(...items.map((i) => (i.sku.kind === "service" ? Infinity : Math.floor(i.sku.available / i.qty)))),
  };
}

const over = ["fulfilled", "expired", "released", "rejected", "conflict", "reserved"];

/** Agen gagal menjawab, dan owner belum membalas sesudahnya. */
const isStuck = (run: Run | undefined, messages: Message[]) =>
  run?.status === "failed" && !messages.some((m) => m.sender === "owner" && m.created_at >= run.updated_at);

/** Chat yang menunggu owner, lepas dari pesanan yang pernah dibuat di sana. */
function calls(state: State, c: Conversation) {
  const messages = state.messages.filter((m) => m.conversation_id === c.id); // terbaru lebih dulu
  return !!c.question || (c.owner_handles ? messages[0]?.sender === "buyer" : isStuck(state.runs.find((r) => r.conversation_id === c.id), messages));
}

/** Satu permintaan adalah satu deal. Chat yang belum menyebut harga juga dihitung. */
export function dealsOf(state: State): Deal[] {
  const skus = new Map(state.skus.map((s) => [s.id, s]));
  const seen = new Set<number>(), asking = new Set<number>();
  const now = new Map(state.conversations.map((c) => [c.id, c.sku_id]));
  const deals: Deal[] = [];
  for (const d of state.demands) { // terbaru lebih dulu
    // Buyer yang pindah produk memulai deal baru; permintaan lamanya bukan yang sedang dibahas.
    const latest = d.conversation_id !== null && !seen.has(d.conversation_id) && !asking.has(d.conversation_id) && holds(d, now.get(d.conversation_id));
    const chat = state.conversations.find((c) => c.id === d.conversation_id);
    // Pesanan yang sudah terkunci atau selesai tidak menutupi permintaan bantuan yang
    // baru: chatnya mendapat kartu sendiri di Menunggu Anda.
    const apart = latest && over.includes(d.status) && calls(state, chat!);
    if (latest && !apart) seen.add(d.conversation_id!);
    if (apart) asking.add(d.conversation_id!);
    const items = d.items.map((i) => ({ sku: skus.get(i.sku_id)!, qty: i.qty, list: i.list_price }));
    deals.push(build(state, items.length ? together(items) : skus.get(d.sku_id)!, d, chat, latest && !apart, items));
  }
  for (const c of state.conversations) if (!seen.has(c.id)) deals.push(build(state, skus.get(c.sku_id ?? 0), undefined, c, true));
  return deals.sort((a, b) => b.at - a.at);
}

const holds = (d: Demand, skuId: number | null | undefined) => d.sku_id === skuId || d.items.some((i) => i.sku_id === skuId);

function build(state: State, sku: Sku | undefined, d: Demand | undefined, chat: Conversation | undefined, latest: boolean, items: Line[] = []): Deal {
  const messages = chat ? state.messages.filter((m) => m.conversation_id === chat.id).reverse() : [];
  const run = chat && latest ? state.runs.find((r) => r.conversation_id === chat.id) : undefined;
  const approval = d && state.approvals.find((a) => a.demand_id === d.id && a.status === "pending");
  const order = d && state.orders.find((o) => o.demand_id === d.id);
  const open: Offer | undefined = d && state.offers.find((o) => o.demand_id === d.id && o.status === "open");
  const promise = d && state.promises.find((p) => p.demand_id === d.id);
  const offer = termsOf(open?.terms) ?? undefined;
  const last = messages.at(-1);
  const mine = latest && !!chat?.owner_handles;
  const question = (latest && chat?.question) || undefined;
  const stuck = isStuck(run, messages);
  const ended = (order?.paid_at ?? 0) || (latest ? last?.created_at : 0) || d?.created_at || chat?.created_at || 0;

  const [stage, now, problem = false] = ((): [Stage, string, boolean?] => {
    if (order?.status === "refund_due") return ["lost", `Dibayar setelah stok dilepas. Kembalikan ${rupiah(order.amount)}`, true];
    switch (d?.status) {
      case "fulfilled": return ["paid", order && order.amount < order.total ? `Booking fee ${rupiah(order.amount)} diterima` : `${profitName(d.contribution)} ${rupiah(Math.abs(d.contribution * d.qty))}`];
      case "expired": return ["lost", "Tidak dibayar sampai batas waktu"];
      case "released": return ["lost", order ? "Pesanan dibatalkan" : promise ? "Stok dilepas" : "Tidak dilanjutkan"];
      case "rejected": return ["lost", `Anda menolak ${rupiah(d.price)}`];
      case "conflict": return ["lost", "Pesanan marketplace masuk saat stok habis", true];
      case "reserved": return ["pay", d.payment === "cod" ? "Dibayar ke kurir saat barang tiba" : promise ? `${sku?.kind === "service" ? "Harus dibayar sebelum" : "Stok ditahan sampai"} ${when(promise.expires_at)}` : "Tautan bayar terkirim"];
    }
    if (mine) return ["owner", last?.sender === "buyer" ? "Buyer menunggu balasan Anda" : "Anda yang membalas chat ini"];
    if (approval) {
      if (approval.contribution < 0) return ["owner", `Rugi ${rupiah(-approval.contribution)} di harga ini`];
      const gap = (sku?.min_price ?? 0) - approval.price;
      return ["owner", gap > 0 ? `${rupiah(gap)} di bawah harga terendah` : approval.payment === "cod" ? "Minta bayar COD" : approval.reason];
    }
    if (stuck) return ["owner", "Agen tidak bisa melanjutkan chat ini"];
    if (question) return ["owner", "Bertanya hal yang belum ada di data toko"];
    if (d?.status === "waitlisted") return ["nego", "Menunggu stok kosong"];
    if (run?.status === "running") return ["nego", "Agen sedang membalas"];
    if (offer?.confirm) return ["nego", `Menunggu buyer memastikan ${rupiah(offer.price)}`];
    if (offer && d && offer.price === d.price) return ["nego", `Agen meminta ${paymentName[offer.payment]}, bukan ${paymentName[d.payment]}`];
    if (offer) return ["nego", `Ditawar balik ${rupiah(offer.price)}, ${paymentName[offer.payment]}`];
    return ["nego", d ? "Agen sedang membahas syaratnya" : sku ? "Bertanya, belum menawar" : "Belum memilih produk"];
  })();

  const href = d ? `#/deal/${d.id}` : `#/deal/c${chat!.id}`; // chat tanpa tawaran belum punya nomor deal
  return {
    key: href, href, sku, stage, now, problem, question, at: ended, buyer: d?.buyer ?? chat!.buyer, channel: d?.channel ?? chat!.channel,
    demand: d, chat, approval, order, offer, messages, run, followUp: chat && latest ? state.follow_ups.find((f) => f.conversation_id === chat.id) : undefined, items: items.length ? items : undefined,
  };
}

/** Perlu tindakan owner, termasuk pertanyaan di deal yang sudah menunggu bayar atau lunas. */
export const needsYou = (d: Deal) => d.stage === "owner" || !!d.question;

/** Satu baris per chat, memakai deal terakhirnya, yang terbaru di atas. */
export function chatDeals(deals: Deal[]) {
  // Tanpa permintaan berarti yang sedang dibahas sekarang, jadi paling baru.
  const order = (d?: Deal) => (d ? (d.demand?.id ?? Infinity) : -1);
  const latest = new Map<number, Deal>();
  for (const d of deals) if (d.chat && order(latest.get(d.chat.id)) < order(d)) latest.set(d.chat.id, d);
  const last = (d: Deal) => d.messages.at(-1)?.created_at ?? d.at;
  return [...latest.values()].sort((a, b) => last(b) - last(a));
}

/** Pesanan yang tidak lagi berubah lewat chat, jadi permintaan berikutnya adalah pesanan baru. */
const closed = (d: Deal) => ["fulfilled", "expired"].includes(d.demand!.status) || (d.demand!.status === "reserved" && d.demand!.payment === "cod");

/**
 * Isi chat dibagi per pesanan, terlama lebih dulu. `from` adalah pesan pertama
 * bagian itu. Tawaran yang diganti sebelum jadi dibeli tetap satu bagian.
 */
export function chatParts(deals: Deal[], chatId: number): { from: number; deal: Deal }[] {
  const own = deals.filter((d) => d.chat?.id === chatId && d.demand).sort((a, b) => a.demand!.id - b.demand!.id);
  const parts: { from: number; deal: Deal }[] = [];
  for (const [i, deal] of own.entries()) {
    if (i && !closed(own[i - 1])) { parts[parts.length - 1].deal = deal; continue; }
    // Dimulai dari pesan buyer yang melahirkan permintaan ini.
    const from = i ? deal.messages.findLast((m) => m.sender === "buyer" && m.created_at <= deal.demand!.created_at)?.id : deal.messages[0]?.id;
    if (from !== undefined) parts.push({ from, deal });
    else if (parts.length) parts[parts.length - 1].deal = deal;
  }
  return parts;
}

/** Pesanan lebih baru di chat yang sama: yang menunggu keputusan dulu, lalu yang sedang dibahas. */
export function newerDeal(deals: Deal[], deal: Deal): Deal | undefined {
  if (!deal.chat || !deal.demand) return;
  const later = deals.filter((d) => d.chat?.id === deal.chat!.id && (d.demand?.id ?? Infinity) > deal.demand!.id);
  return later.find((d) => d.approval) ?? chatDeals(later)[0];
}

/** Status invoice seperti yang dilihat buyer. */
export function invoiceStatus(state: State, o: Order): Invoice["status"] {
  if (o.status !== "pending") return o.status;
  const hold = state.promises.find((p) => p.id === o.promise_id)?.status;
  return hold === "expired" ? "expired" : hold === "released" ? "canceled" : "pending";
}

export const valueOf = (d: Deal) => (d.demand ? d.demand.price * d.demand.qty : 0);
/** Uang yang benar-benar masuk; untuk booking fee lebih kecil dari nilai dealnya. */
export const paidOf = (d: Deal) => d.order?.amount ?? valueOf(d);
export const sumOf = (ds: Deal[], f: (d: Deal) => number) => ds.reduce((n, d) => n + f(d), 0);
export const countLabel = (ds: Deal[]) => `${ds.length} deal`;

/** Harga paling rendah yang boleh disepakati agen tanpa bertanya, sama dengan aturan server. */
export const floorPrice = (s: Pick<Sku, "min_price" | "cogs" | "list_price">) =>
  Math.min(Math.max(s.min_price, s.cogs), Math.max(s.min_price, s.list_price));

/** Cara bayar lewat chat untuk semua produk ini. Unit tunggal seperti rumah tidak pernah COD. */
export const chatPayments = (state: State, skus: Sku[]): Payment[] =>
  state.defaults.accept_cod && skus.every((s) => s.kind !== "single") ? ["transfer", "cod"] : ["transfer"];
