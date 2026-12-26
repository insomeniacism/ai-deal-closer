import { useEffect, useRef, useState } from "react";
import type { Act } from "./App";
import type { Message, Sku, State } from "./api";
import type { Deal } from "./deals";
import { rupiah, when } from "./format";
import { Button } from "./ui/ui";

/** Simulasi HP buyer. Yang tampil hanya yang memang dilihat buyer. */
export function Buyer({ id, gateway, store, state, deals, act, refresh }: {
  id: number; gateway: string; store: string; state: State; deals: Deal[]; act: Act; refresh: () => Promise<void>;
}) {
  const chat = state.conversations.find((c) => c.id === id);
  const deal = deals.find((d) => d.chat?.id === id);
  const sku = state.skus.find((s) => s.id === chat?.sku_id);
  const [buyer, setBuyer] = useState("");
  const [text, setText] = useState("");
  const [sending, setSending] = useState("");
  const log = useRef<HTMLOListElement>(null);
  const openers = suggestions(state.skus);
  const messages = chat ? state.messages.filter((m) => m.conversation_id === id).reverse() : [];
  const typing = !chat?.owner_handles && (sending !== "" || deal?.run?.status === "running");
  // Pesan yang baru dikirim tampil dulu sampai server mengembalikannya.
  const echo = sending && messages.findLast((m) => m.sender === "buyer")?.text !== sending;
  useEffect(() => { log.current?.scrollTo({ top: log.current.scrollHeight }); }, [messages.length, typing]);

  async function send(value: string) {
    const body = value.trim();
    if (!body || sending) return;
    setSending(body);
    setText("");
    const name = buyer.trim() || "Buyer baru";
    const known = new Set(state.conversations.map((c) => c.id));
    const early = setTimeout(() => void refresh(), 300);
    let ok: unknown;
    if (chat) ok = await act(`/api/conversations/${id}/messages`, { text: body });
    else {
      const started = await act("/api/conversations", { channel: "whatsapp", buyer: name, text: body });
      ok = started;
      const made = started?.conversations.find((c) => !known.has(c.id));
      if (made) location.hash = `#/beli/${made.id}`;
    }
    clearTimeout(early);
    if (!ok) setText(body);
    setSending("");
  }

  return (
    <main className="page buyer">
      <div className="buyer-text">
        <h1 className="t-xl">{chat ? `Anda sekarang ${chat.buyer}` : "Tes agen"}</h1>
        <p>Tulis pesan sebagai buyer dan lihat cara agen menjawab, tanpa memakai kanal sungguhan. Yang Anda lakukan di sini masuk ke Deal dan Chat.</p>
        {deal?.approval && <p className="buyer-now">Agen berhenti di sini sampai owner memutuskan.</p>}
        <div className="btns">
          <Button tone={deal?.stage === "owner" ? "mint" : "light"} href={deal?.href ?? "#/"}>{deal ? "Lihat dari sisi toko" : "Kembali ke toko"}</Button>
        </div>
        {state.conversations.length > 0 && (
          <label>Chat lain
            <select value={chat?.id ?? 0} onChange={(e) => { location.hash = `#/beli/${e.target.value === "0" ? "" : e.target.value}`; }}>
              <option value={0}>Buyer baru</option>
              {state.conversations.map((c) => <option key={c.id} value={c.id}>{c.buyer}</option>)}
            </select>
          </label>
        )}
      </div>

      <section aria-label="HP buyer" className="phone">
        <header><b>{store}</b><span>{sku ? sku.name : chat ? "Belum memilih produk" : "Chat baru"}</span></header>
        <ol ref={log} tabIndex={0} aria-live="polite" aria-label="Isi chat">
          {!chat && !sending && (
            <li className="phone-start">
              <label>Nama buyer<input maxLength={60} placeholder="Buyer baru" value={buyer} onChange={(e) => setBuyer(e.target.value)} /></label>
              <p>Tulis pesan sendiri, atau mulai dengan:</p>
              <div>{openers.map((o) => <button key={o} onClick={() => send(o)}>{o}</button>)}</div>
            </li>
          )}
          {messages.map((m) => <Line key={m.id} m={m} state={state} act={act} gateway={gateway} />)}
          {echo && <li className="bubble is-me is-sending"><p>{sending}</p></li>}
          {typing && <li className="phone-note">Toko sedang mengetik…</li>}
        </ol>
        <form onSubmit={(e) => { e.preventDefault(); void send(text); }}>
          <input aria-label="Pesan buyer" placeholder="Tulis pesan" maxLength={300} value={text} onChange={(e) => setText(e.target.value)} />
          <Button type="submit" tone="navy" disabled={!text.trim() || !!sending}>Kirim</Button>
        </form>
      </section>
    </main>
  );
}

/** Contoh pesan dari isi katalog, supaya langsung cocok dengan toko ini. */
function suggestions(skus: Sku[]) {
  const ready = skus.filter((s) => !s.archived && s.available > 0);
  const first = ready[0] ?? skus.find((s) => !s.archived);
  if (!first) return ["Halo, jual apa saja?"];
  const group = ready.map((s) => s.category).find((c, i, all) => c && all.indexOf(c) !== i);
  const other = ready.find((s) => s.kind !== "goods" && s.attributes.length > 0) ?? ready.find((s) => s.category !== first.category);
  return [
    group ? `Ada ${group.toLowerCase()} apa saja?` : `${first.name} masih ada?`,
    `${first.name} bisa ${short(first.list_price * 0.86)}? Transfer`,
    ...(other ? [other.attributes[0] ? `${other.name}, ${other.attributes[0].name.toLowerCase()} berapa?` : `Kalau ${other.name.toLowerCase()} ada?`] : []),
  ];
}

/** Nominal seperti ditulis orang di chat: 430rb, 1,2 juta. */
const short = (n: number) => n < 1e6 ? `${Math.round(n / 1000)}rb` : n < 1e9 ? `${(n / 1e6).toLocaleString("id-ID", { maximumFractionDigits: n < 1e8 ? 1 : 0 })} juta` : `${(n / 1e9).toLocaleString("id-ID", { maximumFractionDigits: 2 })} miliar`;

function Line({ m, state, act, gateway }: { m: Message; state: State; act: Act; gateway: string }) {
  const [busy, setBusy] = useState(false);
  const bill = state.orders.find((o) => o.id === m.order_id);
  if (bill) {
    const until = state.promises.find((p) => p.id === bill.promise_id);
    const open = until?.status === "active";
    const cod = state.demands.find((d) => d.id === bill.demand_id)?.payment === "cod";
    const page = `/i/${bill.payment_token}`;
    return (
      <li className="bill">
        <p>{bill.amount < bill.total ? "Booking fee" : "Tagihan"} <b className="t-lg">{rupiah(bill.amount)}</b></p>
        {bill.status === "paid" ? <p className="is-paid">Lunas, terima kasih</p>
          : bill.status === "refund_due" ? <p>Pembayaran terlambat. Uang akan dikembalikan.</p>
          : !open ? <p>Batas waktu bayar sudah lewat.</p>
          : cod ? <p>Dibayar ke kurir saat barang tiba.</p>
          : (
            <>
              <p>Bayar sebelum {when(until.expires_at)}</p>
              {gateway ? <Button tone="mint" href={page}>Bayar di halaman invoice</Button> : <Button tone="mint" disabled={busy} onClick={async () => { setBusy(true); await act(`/pay/${bill.payment_token}`); setBusy(false); }}>Bayar (simulasi)</Button>}
            </>
          )}
        <a className="link" href={page} target="_blank">Lihat invoice {bill.invoice_number}</a>
      </li>
    );
  }
  if (m.sender === "system") return <li className="phone-note">{m.text}</li>;
  return (
    <li className={m.sender === "buyer" ? "bubble is-me" : "bubble"}>
      <span className="sr-only">{m.sender === "buyer" ? "Anda: " : "Toko: "}</span>
      <p>{m.text}</p>
    </li>
  );
}
