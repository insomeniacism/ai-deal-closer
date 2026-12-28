import type { Approval, Conversation, Demand, Invoice, Kind, Message, Offer, Order, Payment, Run, Sku, State } from "./api";
import { parse, paymentName, rupiah, when } from "./format";

/** Tahap deal. */
export type Stage = "nego" | "owner" | "pay" | "paid" | "lost";
export const stageName: Record<Stage, string> = {
  nego: "Negosiasi", owner: "Menunggu Anda", pay: "Menunggu bayar", paid: "Terbayar", lost: "Tidak jadi",
};

/** Tahap yang masih atau sudah menghasilkan uang, sesuai urutan jalannya deal. */
export const stages: Stage[] = ["nego", "owner", "pay", "paid"];

export type Terms = { confirm?: boolean; price: number; payment: Payment; contribution: number };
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
  demand?: Demand; chat?: Conversation; approval?: Approval; order?: Order; offer?: Terms;
  messages: Message[]; run?: Run;
};

export const termsOf = (json: string | null | undefined) => (json ? parse<Terms | null>(json, null) : null);

/** Satu permintaan adalah satu deal. Chat yang belum menyebut harga juga dihitung. */
export function dealsOf(state: State): Deal[] {
  const skus = new Map(state.skus.map((s) => [s.id, s]));
  const seen = new Set<number>();
  const now = new Map(state.conversations.map((c) => [c.id, c.sku_id]));
  const deals: Deal[] = [];
  for (const d of state.demands) { // terbaru lebih dulu
    // Buyer yang pindah produk memulai deal baru; permintaan lamanya bukan yang sedang dibahas.
    const latest = d.conversation_id !== null && !seen.has(d.conversation_id) && now.get(d.conversation_id) === d.sku_id;
    if (latest) seen.add(d.conversation_id!);
    deals.push(build(state, skus.get(d.sku_id)!, d, state.conversations.find((c) => c.id === d.conversation_id), latest));
  }
  for (const c of state.conversations) if (!seen.has(c.id)) deals.push(build(state, skus.get(c.sku_id ?? 0), undefined, c, true));
  return deals.sort((a, b) => b.at - a.at);
}

function build(state: State, sku: Sku | undefined, d: Demand | undefined, chat: Conversation | undefined, latest: boolean): Deal {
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
  // Agen gagal menjawab, dan owner belum membalas sesudahnya.
  const stuck = run?.status === "failed" && !messages.some((m) => m.sender === "owner" && m.created_at >= run.updated_at);
  const ended = (order?.paid_at ?? 0) || (latest ? last?.created_at : 0) || d?.created_at || chat?.created_at || 0;

  const [stage, now, problem = false] = ((): [Stage, string, boolean?] => {
    if (order?.status === "refund_due") return ["lost", `Dibayar setelah stok dilepas. Kembalikan ${rupiah(order.amount)}`, true];
    switch (d?.status) {
      case "fulfilled": return ["paid", order && order.amount < order.total ? `Booking fee ${rupiah(order.amount)} diterima` : `Sisa bersih ${rupiah(d.contribution * d.qty)}`];
      case "expired": return ["lost", "Tidak dibayar sampai batas waktu"];
      case "released": return ["lost", order ? "Pesanan dibatalkan" : promise ? "Stok dilepas" : "Buyer memilih produk lain"];
      case "rejected": return ["lost", `Anda menolak ${rupiah(d.price)}`];
      case "conflict": return ["lost", "Pesanan marketplace masuk saat stok habis", true];
      case "reserved": return ["pay", d.payment === "cod" ? "Dibayar ke kurir saat barang tiba" : promise ? `${sku?.kind === "service" ? "Harus dibayar sebelum" : "Stok ditahan sampai"} ${when(promise.expires_at)}` : "Tautan bayar terkirim"];
    }
    if (mine) return ["owner", last?.sender === "buyer" ? "Buyer menunggu balasan Anda" : "Anda yang membalas chat ini"];
    if (approval) {
      const gap = (sku?.min_contribution ?? 0) - approval.contribution;
      return ["owner", gap > 0 ? `Sisa bersih kurang ${rupiah(gap)} dari minimal` : approval.reason];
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
    demand: d, chat, approval, order, offer, messages, run,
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

/** Harga terendah yang boleh dipakai agen tanpa bertanya, untuk satu cara jual. */
export const floorPrice = (sku: Pick<Sku, "min_price" | "cogs" | "min_contribution">, costs: number) =>
  Math.max(sku.min_price, sku.cogs + costs + sku.min_contribution);

export type Rate = State["costs"][number];

/** Biaya per unit. Hanya barang yang kena ongkir, kemasan, dan risiko COD. */
export const totalCost = (c: Rate, kind: Kind, price: number) =>
  Math.floor((price * c.channel_fee_bps) / 10_000) + c.payment_fee + c.promo + (kind === "goods" ? c.shipping_subsidy + c.packing + c.expected_loss : 0);

/** Cara jual yang berlaku untuk satu jenis produk, sama dengan aturan server. */
export const ratesFor = (state: State, kind: Kind) => state.costs.filter((c) => c.active &&
  (kind === "goods" || (kind === "single" ? c.payment === "transfer" : c.payment !== "channel")));
