import { useEffect, useRef, useState, type FormEvent } from "react";
import type { Act } from "./App";
import type { Approval, Message, Payment, Sku, State, Task } from "./api";
import { floorPrice, invoiceStatus, ratesFor, stageName, termsOf, totalCost, type Deal } from "./deals";
import { ago, channelName, costParts, invoiceName, modelName, parse, paymentName, rupiah, when } from "./format";
import { Traces } from "./Traces";
import { ChannelIcon } from "./ui/Icon";
import { MoneyInput } from "./ui/MoneyInput";
import { Button } from "./ui/ui";

type Props = { deal: Deal; state: State; act: Act };

export function DealPage({ deal, state, act, simulated }: Props & { simulated: boolean }) {
  const { demand: d, chat } = deal;
  const runs = new Set(state.runs.filter((r) => r.conversation_id === chat?.id).map((r) => r.id));
  const traces = state.traces.filter((t) => t.run_id !== null && runs.has(t.run_id));
  return (
    <main className="page">
      <header className="deal-head">
        <a className="link" href="#/deal">Semua deal</a>
        <h1 className="t-xl">{title(deal)}</h1>
        <p>
          <span className={`stage is-${deal.stage}`}>{stageName[deal.stage]}</span>
          {deal.sku && <a className="link" href={`#/produk/${deal.sku.id}`}>{deal.sku.name}</a>}
          <span><ChannelIcon channel={deal.channel} size={14} />{channelName(deal.channel)}</span>
          {d && <span>{deal.sku?.kind === "goods" ? `${d.qty} unit, ` : ""}{paymentName[d.payment]}</span>}
          <span className={deal.problem ? "is-short" : ""}>{deal.now}</span>
        </p>
      </header>
      <div className={chat ? "panel deal" : "panel deal is-single"}>
        {chat && <Talk deal={deal} act={act} simulated={simulated} />}
        <div className="deal-side">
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

function title({ demand: d, buyer, stage, order }: Deal) {
  if (!d) return `${buyer} bertanya`;
  const total = rupiah(d.price * d.qty);
  if (stage === "paid") return `${buyer} membayar ${order ? rupiah(order.amount) : total}`;
  if (stage === "pay") return `${buyer} sepakat di ${total}`;
  return `${buyer} minta ${rupiah(d.price)}`;
}

/* ---------- Chat dari sisi toko ---------- */

export function Talk({ deal, act, simulated }: { deal: Deal; act: Act; simulated: boolean }) {
  const chat = deal.chat!;
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const log = useRef<HTMLOListElement>(null);
  const { messages } = deal;
  useEffect(() => { log.current?.scrollTo({ top: log.current.scrollHeight }); }, [messages.length]);

  const run = async (path: string, body?: unknown) => {
    setBusy(true);
    const ok = await act(`/api/conversations/${chat.id}/${path}`, body);
    setBusy(false);
    return ok;
  };
  async function send(e: FormEvent) {
    e.preventDefault();
    if (text.trim() && (await run("replies", { text: text.trim() }))) setText("");
  }

  return (
    <section aria-label={`Chat dengan ${deal.buyer}`} className="talk">
      <ol ref={log} tabIndex={0} aria-label="Isi chat">
        {messages.map((m, i) => <Bubble key={m.id} m={m} buyer={deal.buyer} state={deal} first={messages[i - 1]?.sender !== m.sender} />)}
        {deal.run?.status === "running" && <li className="muted">Agen sedang membalas…</li>}
      </ol>
      <div className="talk-foot">
        {chat.owner_handles ? (
          <>
            <form onSubmit={send}>
              <input aria-label={`Balas ${deal.buyer}`} placeholder={`Balas ${deal.buyer}`} maxLength={500} value={text} onChange={(e) => setText(e.target.value)} />
              <Button type="submit" tone="navy" disabled={busy || !text.trim()}>Kirim</Button>
            </form>
            <p className="muted">Agen diam di chat ini. <button className="link" disabled={busy} onClick={() => run("release")}>Kembalikan ke agen</button></p>
          </>
        ) : (
          <p className="muted">
            Agen yang membalas chat ini. <button className="link" disabled={busy} onClick={() => run("takeover")}>Ambil alih chat</button>
          </p>
        )}
        {simulated && !chat.contact && <p className="muted"><a className="link" href={`#/beli/${chat.id}`}>Balas sebagai {deal.buyer}</a> (simulasi)</p>}
      </div>
    </section>
  );
}

function Bubble({ m, buyer, state, first }: { m: Message; buyer: string; state: Deal; first: boolean }) {
  if (m.sender === "system") {
    const what = !m.order_id ? m.text : m.order_id === state.order?.id ? `Invoice ${state.order!.invoice_number} terkirim` : "Invoice terkirim";
    return <li className="talk-note">{what} <time>{when(m.created_at)}</time><Undelivered m={m} /></li>;
  }
  const who = m.sender === "buyer" ? buyer : m.sender === "owner" ? "Anda" : "Agen";
  return (
    <li className={m.sender === "buyer" ? "bubble" : `bubble is-shop is-${m.sender}`}>
      {first ? <small>{who}, {when(m.created_at)}</small> : <span className="sr-only">{who}: </span>}
      <p>{m.text}</p>
      <Undelivered m={m} />
    </li>
  );
}

function Undelivered({ m }: { m: Message }) {
  if (m.delivery === "failed") return <small className="is-short">Tidak terkirim. {m.delivery_error}</small>;
  if (m.delivery === "pending" && m.delivery_error) return <small className="is-short">Belum terkirim, dicoba lagi otomatis. {m.delivery_error}</small>;
  return null;
}

/* ---------- Keputusan owner ---------- */

const advice: Record<string, string> = { approve: "menyarankan setuju", reject: "menyarankan tolak", counter: "menyarankan tawar balik" };

function Decide({ a, deal, state, act }: Props & { a: Approval }) {
  const sku = deal.sku!; // approval selalu menyangkut satu produk
  const [busy, setBusy] = useState(false);
  const [other, setOther] = useState(false);
  const gap = sku.min_contribution - a.contribution;
  const decide = async (body: object) => {
    setBusy(true);
    await act(`/api/approvals/${a.id}`, body);
    setBusy(false);
  };
  return (
    <section aria-labelledby="putuskan" className="decide">
      <h2 id="putuskan" className="t-lg">Setujui harga ini?</h2>
      <p>
        Toko menyimpan {rupiah(a.contribution)} per unit{gap > 0 ? `, kurang ${rupiah(gap)} dari batas Anda` : ", masih di atas batas Anda, tetapi syaratnya perlu izin"}.
        {sku.available < a.qty && " Stok bebas tidak cukup, jadi buyer masuk daftar tunggu bila disetujui."}
      </p>
      <Finding title="Analis harga" task={state.tasks.find((t) => t.approval_id === a.id && t.role === "analis_harga")} />
      <Finding title="Analis stok" task={state.tasks.find((t) => t.approval_id === a.id && t.role === "analis_stok")} />
      {other ? (
        <TermsForm
          state={state} sku={sku} channel={deal.channel} payment="transfer" busy={busy} submit="Kirim tawaran ini"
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
  return <p className="finding"><b>{title} {f.recommendation && (advice[f.recommendation] ?? f.recommendation)}.</b> {f.summary}</p>;
}

/** Owner memegang chat: setelah sepakat, ia mengunci sendiri syaratnya. */
function Close({ deal, state, act }: Props) {
  const [busy, setBusy] = useState(false);
  const selling = state.skus.filter((s) => !s.archived || s.id === deal.sku?.id);
  const [choice, setChoice] = useState(deal.sku?.id ?? 0);
  const sku = selling.find((s) => s.id === choice);
  const known = sku && sku.id === deal.sku?.id ? deal.demand : undefined;
  return (
    <section aria-labelledby="kunci" className="decide">
      <h2 id="kunci" className="t-lg">Sudah sepakat dengan {deal.buyer}?</h2>
      <p>Isi syaratnya. Stok langsung ditahan dan tautan bayar terkirim ke chat.</p>
      {selling.length > 1 && (
        <label className="pick-product">Produk
          <select value={choice} onChange={(e) => setChoice(Number(e.target.value))}>
            {!deal.sku && <option value={0}>Pilih produk</option>}
            {selling.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
          </select>
        </label>
      )}
      {sku && <TermsForm
        key={sku.id} state={state} sku={sku} channel={deal.channel} busy={busy} submit="Kunci dan kirim tautan" withQty={sku.kind !== "single"}
        price={known?.price} payment={known?.payment ?? "transfer"} qty={known?.qty}
        onSubmit={async (t) => { setBusy(true); await act(`/api/conversations/${deal.chat!.id}/deal`, { ...t, sku_id: sku.id }); setBusy(false); }}
      />}
    </section>
  );
}

function TermsForm({ state, sku, channel, busy, submit, onSubmit, onCancel, withQty, ...init }: {
  state: State; sku: Sku; channel: string; busy: boolean; submit: string; withQty?: boolean;
  price?: number; payment: Payment; qty?: number;
  onSubmit: (t: { qty: number; price: number; payment: Payment }) => void; onCancel?: () => void;
}) {
  const ways = ratesFor(state, sku.kind).filter((c) => c.channel === channel);
  const cost = (p: Payment) => { const c = ways.find((c) => c.payment === p); return c ? totalCost(c, sku.kind, sku.list_price) : 0; };
  const [payment, setPayment] = useState<Payment>(ways.some((c) => c.payment === init.payment) ? init.payment : "transfer");
  const [price, setPrice] = useState(init.price ?? floorPrice(sku, cost(init.payment)));
  const [qty, setQty] = useState(init.qty ?? 1);
  const left = price - sku.cogs - cost(payment);
  return (
    <form className="terms" onSubmit={(e) => { e.preventDefault(); onSubmit({ qty, price, payment }); }}>
      <label>Harga per unit<MoneyInput value={price} onChange={setPrice} /></label>
      {withQty && <label className="is-qty">Jumlah<input type="number" min={1} max={1000} required value={qty} onChange={(e) => setQty(Number(e.target.value))} /></label>}
      <label>Cara bayar
        <select value={payment} onChange={(e) => setPayment(e.target.value as Payment)}>
          {ways.map((c) => <option key={c.payment} value={c.payment}>{paymentName[c.payment]}</option>)}
        </select>
      </label>
      <p aria-live="polite">Toko menyimpan {rupiah(left)} per unit{left < sku.min_contribution && `, kurang ${rupiah(sku.min_contribution - left)} dari batas`}</p>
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
          <Button tone="light" disabled={busy} onClick={() => { if (confirm(`Batalkan pesanan ${deal.buyer} dan lepas stoknya? Buyer akan dikabari.`)) void run("cancel"); }}>Batalkan pesanan</Button>
        </div>
      )}
    </section>
  );
}

export function InvoiceStage({ status }: { status: ReturnType<typeof invoiceStatus> }) {
  const tone = { pending: "pay", paid: "paid", refund_due: "error", expired: "lost", canceled: "lost" }[status];
  return <span className={`stage is-${tone}`}>{invoiceName[status]}</span>;
}

function Sums({ deal }: { deal: Deal }) {
  const sku = deal.sku!;
  const d = deal.demand!;
  const gap = sku.min_contribution - d.contribution;
  return (
    <section aria-labelledby="hitungan" className="sums">
      <h2 id="hitungan" className="t-lg">Hitungan per unit</h2>
      <dl>
        <div><dt>Harga dari buyer</dt><dd>{rupiah(d.price)}</dd></div>
        <div><dt>Modal</dt><dd>-{rupiah(d.cogs)}</dd></div>
        {costParts.filter(([k]) => d[k] > 0).map(([k, label]) => <div key={k}><dt>{label}</dt><dd>-{rupiah(d[k])}</dd></div>)}
        <div className={gap > 0 ? "is-total is-short" : "is-total"}><dt>Sisa untuk toko</dt><dd>{rupiah(d.contribution)}</dd></div>
        <div className="muted"><dt>Batas Anda</dt><dd>{rupiah(sku.min_contribution)}</dd></div>
      </dl>
      <p className="muted">Buyer dan agen yang membalas chat tidak melihat hitungan ini.</p>
    </section>
  );
}

type Event = { at: number; text: string; note?: string };

function Story({ deal, state }: { deal: Deal; state: State }) {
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
      events.push({ at: o.created_at, text: `Agen menawar ${rupiah(t.price)}, ${paymentName[t.payment]}`, note: o.status === "accepted" ? "Diterima buyer" : undefined });
    }
    if (!chat) events.push({ at: d.created_at, text: d.external_order_id ? `Pesanan masuk dari ${channelName(d.channel)}, sudah dibayar di sana` : "Permintaan masuk" });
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
