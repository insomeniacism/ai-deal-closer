import { useState } from "react";
import type { Act } from "./App";
import type { Approval, Payment, Sku, State, Task } from "./api";
import { chatPayments, floorPrice, invoiceStatus, newerDeal, stageName, termsOf, valueOf, type Deal, type Line } from "./deals";
import { ago, channelLabel, channelName, invoiceName, isSimulated, modelName, parse, paymentName, profitName, rupiah, when } from "./format";
import { Talk } from "./Talk";
import { Traces } from "./Traces";
import { ChannelIcon, Icon } from "./ui/Icon";
import { Info } from "./ui/Info";
import { ask } from "./ui/Confirm";
import { MoneyInput } from "./ui/MoneyInput";
import { Button } from "./ui/ui";
import { Select } from "./ui/Select";

type Props = { deal: Deal; state: State; act: Act };

export function DealPage({ deal, deals, state, act, simulated }: Props & { deals: Deal[]; simulated: boolean }) {
  const { demand: d, chat } = deal;
  const newer = newerDeal(deals, deal);
  // Chatnya satu untuk semua pesanan buyer ini, jadi keadaan chat diambil dari yang terbaru.
  const talk = newer ? { ...deal, run: newer.run, question: newer.question, followUp: newer.followUp } : deal;
  const runs = new Set(state.runs.filter((r) => r.conversation_id === chat?.id).map((r) => r.id));
  const traces = state.traces.filter((t) => t.run_id !== null && runs.has(t.run_id));
  return (
    <main className={chat ? "page is-fit" : "page"}>
      <header className="deal-head">
        <a className="link" href="#/deal">Semua deal</a>
        <h1 className="t-xl">{title(deal)}</h1>
        <p>
          <span className={`stage is-${deal.stage}`}>{stageName[deal.stage]}</span>
          {deal.items
            ? deal.items.map((i) => <a key={i.sku.id} className="link" href={`#/produk/${i.sku.id}`}>{i.qty} × {i.sku.name}</a>)
            : deal.sku && <a className="link" href={`#/produk/${deal.sku.id}`}>{deal.sku.name}</a>}
          <span><ChannelIcon channel={deal.channel} size={14} />{channelLabel(deal.channel)}{isSimulated(deal.channel) && <Info label={`Penjelasan pesanan ${channelName(deal.channel)}`} text={`Toko ini belum tersambung ke ${channelName(deal.channel)}. Pesanan ini contoh dari simulator, untuk menunjukkan bahwa stok semua kanal ikut disamakan saat ada pesanan masuk.`} />}</span>
          {d && <span>{!deal.items && deal.sku?.kind === "goods" ? `${d.qty} unit, ` : ""}{paymentName[d.payment]}</span>}
          <span className={deal.problem ? "is-short" : ""}>{deal.now}</span>
        </p>
      </header>
      <div className={chat ? "panel deal" : "panel deal is-single"}>
        {chat && <Talk focus deal={talk} deals={deals} act={act} simulated={simulated} />}
        <div className="deal-side" tabIndex={-1}>
          {newer && <Newer deal={newer} state={state} act={act} />}
          {deal.approval && <Decide a={deal.approval} deal={deal} state={state} act={act} />}
          {chat?.owner_handles && deal.stage === "owner" && <Close deal={deal} state={state} act={act} />}
          {deal.order && d && d.payment !== "channel" && <Bill deal={deal} state={state} act={act} />}
          {d && <Sums deal={deal} />}
          <Story deal={deal} state={state} />
          {traces.length > 0 && <Traces traces={traces} />}
        </div>
      </div>
    </main>
  );
}

/** Buyer memesan lagi di chat yang sama. Keputusannya bisa diambil tanpa pindah halaman. */
function Newer({ deal, state, act }: Props) {
  if (deal.approval) return <Decide a={deal.approval} deal={deal} state={state} act={act} from="Pesanan baru di chat ini" />;
  return (
    <section aria-labelledby="pesanan-baru" className="newer">
      <h2 id="pesanan-baru" className="t-lg">{deal.demand ? "Pesanan baru di chat ini" : `${deal.buyer} menulis lagi`}</h2>
      <p>{deal.demand && `${rupiah(valueOf(deal))}. `}{deal.now}.</p>
      <Button tone="light" href={deal.href}>{deal.demand ? "Buka pesanan baru" : "Buka"}</Button>
    </section>
  );
}

function title({ demand: d, buyer, stage, order }: Deal) {
  if (!d) return `${buyer} bertanya`;
  const total = rupiah(d.price * d.qty);
  if (stage === "paid") return `${buyer} membayar ${order ? rupiah(order.amount) : total}`;
  if (stage === "pay") return `${buyer} sepakat di ${total}`;
  return `${buyer} minta ${rupiah(d.price)}${d.items.length ? ` untuk ${d.items.length} produk` : ""}`;
}

/* ---------- Keputusan owner ---------- */

const advice: Record<string, string> = { approve: "menyarankan setuju", reject: "menyarankan tolak", counter: "menyarankan tawar balik" };
const stockAdvice: Record<string, string> = { approve: "stok cukup", reject: "stok kurang", counter: "stok mepet" };

export function Decide({ a, deal, state, act, from }: Props & { a: Approval; from?: string }) {
  const sku = deal.sku!; // approval selalu menyangkut satu produk
  const [busy, setBusy] = useState(false);
  const [other, setOther] = useState(false);
  // Alasan agen tidak memutuskan sendiri, dengan batas yang sama seperti di halaman produk.
  const why = [
    a.price < sku.min_price && `Harganya di bawah harga terendah Anda, ${rupiah(sku.min_price)}.`,
    a.contribution < 0 ? `Toko rugi ${rupiah(-a.contribution)}${deal.items ? "" : " per unit"} di harga ini.` : "",
    a.payment === "cod" && "Bayarnya COD, dan setiap pesanan COD perlu izin Anda.",
    sku.available < a.qty && "Stok bebas tidak cukup. Bila disetujui, buyer masuk daftar tunggu.",
  ].filter(Boolean);
  const decide = async (body: object) => {
    setBusy(true);
    await act(`/api/approvals/${a.id}`, body);
    setBusy(false);
  };
  return (
    <section aria-labelledby="putuskan" className="decide">
      {from && <p className="decide-from">{from} <a href={deal.href}>Lihat detail</a></p>}
      <h2 id="putuskan" className="t-lg">Setujui {rupiah(a.price)}?</h2>
      <dl>
        <div><dt>Permintaan</dt><dd>{deal.items ? `${deal.items.length} produk` : `${a.qty} unit`}, {paymentName[a.payment]}</dd></div>
        <div><dt>{profitName(a.contribution)}{!deal.items && a.qty > 1 && " per unit"}</dt><dd>{rupiah(Math.abs(a.contribution))}</dd></div>
        <div><dt>Harga terendah Anda</dt><dd>{rupiah(sku.min_price)}</dd></div>
      </dl>
      {a.reason && <p className="decide-sum"><b>Ringkasan chat</b>{a.reason}</p>}
      {why.length > 0 && <ul>{why.map((w) => <li key={String(w)}>{w}</li>)}</ul>}
      <Finding title="Analis harga" task={state.tasks.find((t) => t.approval_id === a.id && t.role === "analis_harga")} />
      <Finding title="Analis stok" task={state.tasks.find((t) => t.approval_id === a.id && t.role === "analis_stok")} />
      {other ? (
        <TermsForm
          state={state} sku={sku} items={deal.items} payment="transfer" busy={busy} submit="Kirim tawaran ini"
          onCancel={() => setOther(false)}
          onSubmit={(t) => decide({ approve: false, counter: { price: t.price, payment: t.payment } })}
        />
      ) : (
        <div className="decide-btns">
          <Button tone="mint" disabled={busy} onClick={() => decide({ approve: true })}>{`Setujui ${rupiah(a.price)}`}</Button>
          <Button tone="light" disabled={busy} onClick={() => setOther(true)}>Tawarkan harga lain</Button>
          <Button tone="light" disabled={busy} onClick={() => decide({ approve: false })}>Tolak</Button>
        </div>
      )}
    </section>
  );
}

function Finding({ title, task }: { title: string; task?: Task }) {
  const f = parse<{ recommendation?: string; summary?: string }>(task?.result ?? "{}", {});
  if (!task || task.status === "running") return <p className="finding">{title} sedang menilai…</p>;
  if (task.status === "failed") return <p className="finding">{title} gagal menilai. Angka di atas tetap bisa dipakai.</p>;
  return (
    <details className="finding">
      <summary><span>{title} <b>{f.recommendation && ((task.role === "analis_stok" ? stockAdvice : advice)[f.recommendation] ?? f.recommendation)}</b></span><Icon name="chevronDown" size={16} /></summary>
      <p>{f.summary}</p>
    </details>
  );
}

/** Owner memegang chat: setelah sepakat, ia mengunci sendiri syaratnya. */
const TOGETHER = -1; // semua isi pesanan yang sedang dibahas

function Close({ deal, state, act }: Props) {
  const [busy, setBusy] = useState(false);
  const selling = state.skus.filter((s) => !s.archived || s.id === deal.sku?.id);
  const [choice, setChoice] = useState(deal.items ? TOGETHER : deal.sku?.id ?? 0);
  const items = choice === TOGETHER ? deal.items : undefined;
  const sku = items ? deal.sku : selling.find((s) => s.id === choice);
  const known = items || (sku && !deal.items && sku.id === deal.sku?.id) ? deal.demand : undefined;
  return (
    <section aria-labelledby="kunci" className="decide">
      <h2 id="kunci" className="t-lg">Sudah sepakat dengan {deal.buyer}?</h2>
      <p>Isi syaratnya. Stok langsung ditahan dan tautan bayar terkirim ke chat.</p>
      {selling.length > 1 && (
        <label className="pick-product">Produk
          <Select value={choice} onChange={setChoice}
            options={[...(deal.items ? [{ value: TOGETHER, label: deal.sku!.name, note: rupiah(deal.sku!.list_price) }] : []), ...(deal.sku ? [] : [{ value: 0, label: "Pilih produk" }]), ...selling.map((s) => ({ value: s.id, label: s.name, note: rupiah(s.list_price) }))]} />
        </label>
      )}
      {sku && <TermsForm
        key={choice} state={state} sku={sku} items={items} busy={busy} submit="Kunci dan kirim tautan" withQty={!items && sku.kind !== "single"}
        price={known?.price} payment={known?.payment ?? "transfer"} qty={known?.qty}
        onSubmit={async (t) => { setBusy(true); await act(`/api/conversations/${deal.chat!.id}/deal`, { ...t, sku_id: sku.id, ...(items && { package: true }) }); setBusy(false); }}
      />}
    </section>
  );
}

function TermsForm({ state, sku, items, busy, submit, onSubmit, onCancel, withQty, ...init }: {
  state: State; sku: Sku; items?: Line[]; busy: boolean; submit: string; withQty?: boolean;
  price?: number; payment: Payment; qty?: number;
  onSubmit: (t: { qty: number; price: number; payment: Payment }) => void; onCancel?: () => void;
}) {
  const ways = chatPayments(state, items?.map((i) => i.sku) ?? [sku]);
  const [payment, setPayment] = useState<Payment>(ways.includes(init.payment) ? init.payment : "transfer");
  const [price, setPrice] = useState(init.price ?? floorPrice(sku));
  const [qty, setQty] = useState(init.qty ?? 1);
  const profit = price - sku.cogs;
  return (
    <form className="terms" onSubmit={(e) => { e.preventDefault(); onSubmit({ qty, price, payment }); }}>
      <label>{items ? "Harga semuanya" : "Harga per unit"}<MoneyInput value={price} onChange={setPrice} /></label>
      {withQty && <label className="is-qty">Jumlah<input type="number" min={1} max={1000} required value={qty} onChange={(e) => setQty(Number(e.target.value))} /></label>}
      <label>Cara bayar
        <Select value={payment} onChange={setPayment} options={ways.map((p) => ({ value: p, label: paymentName[p] }))} />
      </label>
      <p aria-live="polite">{profitName(profit)} {rupiah(Math.abs(profit))}{items ? "" : " per unit"}{price < sku.min_price && `, ${rupiah(sku.min_price - price)} di bawah harga terendah`}</p>
      <div className="decide-btns">
        <Button type="submit" tone="mint" disabled={busy || price <= 0}>{submit}</Button>
        {onCancel && <Button tone="light" onClick={onCancel}>Batal</Button>}
      </div>
    </form>
  );
}

/* ---------- Invoice, hitungan, dan riwayat ---------- */

function Bill({ deal, state, act }: Props) {
  const o = deal.order!;
  const [busy, setBusy] = useState(false);
  const status = invoiceStatus(state, o);
  const cod = deal.demand!.payment === "cod";
  const run = async (action: string) => {
    setBusy(true);
    await act(`/api/orders/${o.id}/${action}`);
    setBusy(false);
  };
  return (
    <section aria-labelledby="invoice" className="sums">
      <h2 id="invoice" className="t-lg">Invoice</h2>
      <dl>
        <div><dt>Nomor</dt><dd><a className="link" href={`/i/${o.payment_token}`} target="_blank">{o.invoice_number}</a></dd></div>
        <div><dt>Status</dt><dd><InvoiceStage status={status} /></dd></div>
        <div><dt>{o.amount < o.total ? "Booking fee" : "Ditagih"}</dt><dd>{rupiah(o.amount)}</dd></div>
        {o.amount < o.total && <div><dt>Sisa, diurus toko dengan buyer</dt><dd>{rupiah(o.total - o.amount)}</dd></div>}
      </dl>
      {status === "pending" && (
        <div className="btns">
          {cod && <Button tone="navy" disabled={busy} onClick={() => run("received")}>Uang COD sudah diterima</Button>}
          <Button tone="light" disabled={busy} onClick={async () => {
            if (await ask({ title: `Batalkan pesanan ${deal.buyer}?`, text: "Stoknya dilepas dan buyer akan dikabari.", yes: "Batalkan pesanan" })) void run("cancel");
          }}>Batalkan pesanan</Button>
        </div>
      )}
    </section>
  );
}

export function InvoiceStage({ status }: { status: ReturnType<typeof invoiceStatus> }) {
  const tone = { pending: "pay", paid: "paid", refund_due: "error", expired: "lost", canceled: "lost" }[status];
  return <span className={`stage is-${tone}`}>{invoiceName[status]}</span>;
}

export function Sums({ deal }: { deal: Deal }) {
  const sku = deal.sku!;
  const d = deal.demand!;
  return (
    <section aria-labelledby="hitungan" className="sums">
      <h2 id="hitungan" className="t-lg">{deal.items ? "Hitungan semua produk" : "Hitungan per unit"}</h2>
      <dl>
        <div><dt>Harga dari buyer</dt><dd>{rupiah(d.price)}</dd></div>
        <div><dt>Modal</dt><dd>-{rupiah(d.cogs)}</dd></div>
        <div className={d.contribution < 0 ? "is-total is-short" : "is-total"}><dt>{profitName(d.contribution)}</dt><dd>{rupiah(Math.abs(d.contribution))}</dd></div>
        <div className="muted"><dt>Harga terendah Anda</dt><dd>{rupiah(sku.min_price)}</dd></div>
      </dl>
      <p className="muted">Buyer dan agen yang membalas chat tidak melihat hitungan ini.</p>
    </section>
  );
}

type Event = { at: number; text: string; note?: string };

export function Story({ deal, state }: { deal: Deal; state: State }) {
  const { demand: d, chat, order } = deal;
  const events: Event[] = [];
  if (chat) events.push({ at: chat.created_at, text: `${deal.buyer} memulai chat` });
  if (d) {
    const asked = state.approvals.filter((a) => a.demand_id === d.id);
    for (const a of asked) {
      const terms = `${rupiah(a.price)}, ${paymentName[a.payment]}`;
      const direct = a.decided_at === a.created_at; // dicatat saat owner mengunci deal di chat
      if (!direct) events.push({ at: a.created_at, text: `Agen meminta izin untuk ${terms}`, note: a.reason });
      if (!a.decided_at) continue;
      const counter = termsOf(a.counter);
      events.push({ at: a.decided_at, text: counter
        ? `Anda menawarkan ${rupiah(counter.price)}, ${paymentName[counter.payment]}`
        : a.status === "superseded" ? a.note || "Permintaan izin ditutup"
        : `Anda ${a.status === "rejected" ? "menolak" : "menyetujui"} ${terms}` });
    }
    for (const o of state.offers.filter((o) => o.demand_id === d.id)) {
      const t = termsOf(o.terms);
      if (!t || asked.some((a) => a.counter && a.decided_at === o.created_at)) continue;
      events.push({ at: o.created_at, text: `Agen ${t.confirm ? "memastikan harga" : "menawar"} ${rupiah(t.price)}, ${paymentName[t.payment]}`, note: o.status === "accepted" ? (t.confirm ? "Dibenarkan buyer" : "Diterima buyer") : undefined });
    }
    if (!chat) events.push({ at: d.created_at, text: d.external_order_id ? `Pesanan masuk dari ${channelLabel(d.channel)}, sudah dibayar di sana` : "Permintaan masuk" });
    if (order) events.push({ at: order.created_at, text: `Stok ditahan dan invoice ${rupiah(order.amount)} dibuat` });
    if (order?.paid_at) events.push({ at: order.paid_at, text: `${deal.buyer} membayar ${rupiah(order.amount)}` });
    if (d.status === "expired") {
      const p = state.promises.find((p) => p.demand_id === d.id);
      if (p) events.push({ at: p.expires_at, text: "Batas waktu bayar lewat, stok dilepas" });
    }
  }
  events.sort((a, b) => a.at - b.at);
  return (
    <section aria-labelledby="riwayat" className="story">
      <h2 id="riwayat" className="t-lg">Riwayat deal</h2>
      <ol>{events.map((e, i) => <li key={i}><time title={ago(e.at)}>{when(e.at)}</time><p>{e.text}{e.note && <span className="muted">{e.note}</span>}</p></li>)}</ol>
      {deal.run && <p className="muted">Chat dijawab {modelName(deal.run.model)}.</p>}
    </section>
  );
}
