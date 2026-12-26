import { useEffect, useRef, useState } from "react";
import type { Act } from "./App";
import type { Message, Sku, State } from "./api";
import type { Deal } from "./deals";
import { rupiah, when } from "./format";
import { Button } from "./ui/ui";

/** Simulasi HP buyer. Yang tampil hanya yang memang dilihat buyer. */
export function Buyer({ id, store, state, sku, deals, act, refresh }: {
  id: number; store: string; state: State; sku: Sku; deals: Deal[]; act: Act; refresh: () => Promise<void>;
}) {
  const chat = state.conversations.find((c) => c.id === id);
  const deal = deals.find((d) => d.chat?.id === id);
  const [buyer, setBuyer] = useState("");
  const [text, setText] = useState("");
  const [sending, setSending] = useState("");
  const log = useRef<HTMLOListElement>(null);
  const openers = ["Masih ada?", `Bisa ${Math.round((sku.list_price * 0.86) / 1000)}rb? Bayar transfer`, "Mau 1, COD ya"];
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
    let ok: boolean;
    if (chat) ok = await act(`/api/conversations/${id}/messages`, { text: body });
    else {
      ok = await act("/api/conversations", { channel: "whatsapp", buyer: name, text: body });
      const fresh = ok && await fetch("/api/state").then((r) => r.json() as Promise<State>, () => null);
      const made = fresh && fresh.conversations.find((c) => !known.has(c.id));
      if (made) location.hash = `#/beli/${made.id}`;
    }
    clearTimeout(early);
    if (!ok) setText(body);
    setSending("");
  }

  return (
    <main className="page buyer">
      <div className="buyer-text">
        <h1 className="t-xl">{chat ? `Anda sekarang ${chat.buyer}` : "Tawar sebagai buyer"}</h1>
        <p>Layar HP ini meniru WhatsApp buyer. Agen menjawab dengan aturan yang sama seperti di toko sungguhan.</p>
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
        <header><b>{store}</b><span>{sku.name}</span></header>
        <ol ref={log} tabIndex={0} aria-live="polite" aria-label="Isi chat">
          {!chat && !sending && (
            <li className="phone-start">
              <label>Nama buyer<input maxLength={60} placeholder="Buyer baru" value={buyer} onChange={(e) => setBuyer(e.target.value)} /></label>
              <p>Tulis tawaran sendiri, atau mulai dengan:</p>
              <div>{openers.map((o) => <button key={o} onClick={() => send(o)}>{o}</button>)}</div>
            </li>
          )}
          {messages.map((m) => <Line key={m.id} m={m} state={state} act={act} />)}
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

function Line({ m, state, act }: { m: Message; state: State; act: Act }) {
  const [busy, setBusy] = useState(false);
  const bill = state.orders.find((o) => o.id === m.order_id);
  if (bill) {
    const until = state.promises.find((p) => p.id === bill.promise_id);
    const open = until?.status === "active";
    return (
      <li className="bill">
        <p>Tagihan <b className="t-lg">{rupiah(bill.amount)}</b></p>
        {bill.status === "paid" ? <p className="is-paid">Lunas, terima kasih</p>
          : bill.status === "refund_due" ? <p>Pembayaran terlambat. Uang akan dikembalikan.</p>
          : !open ? <p>Batas waktu bayar sudah lewat.</p>
          : (
            <>
              <p>Stok ditahan sampai {when(until.expires_at)}</p>
              <Button tone="mint" disabled={busy} onClick={async () => { setBusy(true); await act(`/pay/${bill.payment_token}`); setBusy(false); }}>Bayar (simulasi)</Button>
            </>
          )}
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
