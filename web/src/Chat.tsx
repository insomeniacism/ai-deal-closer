import { useEffect, useRef, useState } from "react";
import type { Act } from "./App";
import type { Message, State } from "./api";
import { modelName, parse, rupiah } from "./format";

type Step = { stage: string; title: string; status: "pending" | "active" | "done" };
const openers = ["Bisa 430rb? Bayar transfer", "Mau 1, 510rb, COD ya", "Ukuran 42 masih ada?"];

export function Chat({ state, act, refresh }: { state: State; act: Act; refresh: () => Promise<void> }) {
  const [picked, setPicked] = useState<number | "new" | null>(null);
  const [buyer, setBuyer] = useState("Budi");
  const [text, setText] = useState("");
  const [sending, setSending] = useState("");
  const log = useRef<HTMLOListElement>(null);

  const chats = state.conversations;
  const chat = picked === "new" ? undefined : (chats.find((c) => c.id === picked) ?? chats[0]);
  const messages = chat ? state.messages.filter((m) => m.conversation_id === chat.id).sort((a, b) => a.id - b.id) : [];
  const run = chat && state.runs.find((r) => r.conversation_id === chat.id);
  const plan = parse<Step[]>(chat?.plan ?? "[]", []);
  const thinking = sending !== "" || run?.status === "running";
  // Pesan yang baru dikirim tampil dulu sampai server mengembalikannya.
  const echo = sending && messages.findLast((m) => m.sender === "buyer")?.text !== sending;

  useEffect(() => {
    log.current?.scrollTo({ top: log.current.scrollHeight });
  }, [messages.length, thinking, chat?.id]);

  async function send(value: string) {
    const body = value.trim();
    if (!body || sending) return;
    setSending(body);
    setText("");
    const early = setTimeout(() => void refresh(), 300);
    const ok = chat
      ? await act(`/api/conversations/${chat.id}/messages`, { text: body })
      : await act("/api/conversations", { channel: "whatsapp", buyer: buyer.trim() || "Buyer", text: body });
    clearTimeout(early);
    if (ok) setPicked((p) => (p === "new" ? null : p));
    else setText(body);
    setSending("");
  }

  return (
    <section aria-labelledby="chat" className="card flex flex-col overflow-hidden">
      <div className="flex flex-wrap items-center gap-2 border-b border-line p-4">
        <h2 id="chat" className="mr-auto font-display text-[26px] font-normal">Chat sebagai buyer</h2>
        {chats.length > 0 && (
          <select
            aria-label="Pilih chat"
            className="btn max-w-44 border border-line bg-white py-1 !min-h-10"
            disabled={!!sending}
            value={chat?.id ?? "new"}
            onChange={(e) => setPicked(e.target.value === "new" ? "new" : Number(e.target.value))}
          >
            {chats.map((c) => <option key={c.id} value={c.id}>{c.buyer}</option>)}
            <option value="new">Buyer baru…</option>
          </select>
        )}
      </div>

      {plan.length > 0 && (
        <ol aria-label="Rencana agen" className="grid gap-1 border-b border-line bg-panel/60 px-4 py-3 text-sm">
          {plan.map((s) => (
            <li key={s.stage} className={`flex gap-2 ${s.status === "pending" ? "text-soft" : ""}`}>
              <span aria-hidden className={`mt-1 size-3 flex-none rounded-full border-2 ${
                s.status === "done" ? "border-keep bg-keep" : s.status === "active" ? "border-ink bg-wait" : "border-soft/50"}`} />
              <span className={s.status === "active" ? "font-semibold" : ""}>{s.title}</span>
              <span className="sr-only">{{ done: "selesai", active: "berjalan", pending: "belum" }[s.status]}</span>
            </li>
          ))}
        </ol>
      )}

      <ol ref={log} aria-live="polite" tabIndex={0} aria-label="Isi chat" className="flex h-[340px] flex-col gap-2 overflow-y-auto p-4">
        {!chat && !sending && (
          <li className="text-soft">
            <p>Tawar sepatunya, dan agen akan menjawab. Harga di bawah batas owner tidak akan lolos begitu saja.</p>
            <label className="mt-3 block font-semibold text-ink">
              Nama buyer
              <input className="mt-1 block w-full rounded-md border border-line px-3 py-2 font-normal" maxLength={60} value={buyer} onChange={(e) => setBuyer(e.target.value)} />
            </label>
            <div className="mt-3 flex flex-col items-start gap-2">
              {openers.map((o) => <button key={o} className="btn-plain" onClick={() => send(o)}>{o}</button>)}
            </div>
          </li>
        )}
        {messages.map((m) => <Bubble key={m.id} m={m} state={state} act={act} />)}
        {echo && <li className="ml-auto max-w-[85%] rounded-lg rounded-br-none bg-brand px-3 py-2 text-white opacity-80">{sending}</li>}
        {thinking && <li className="text-soft">Agen sedang mengetik…</li>}
      </ol>

      <form className="flex gap-2 border-t border-line p-3" onSubmit={(e) => { e.preventDefault(); void send(text); }}>
        <input
          aria-label="Pesan buyer" placeholder="Tulis pesan buyer" maxLength={300} value={text} onChange={(e) => setText(e.target.value)}
          className="min-w-0 flex-1 rounded-md border border-line px-3 py-2 placeholder:text-soft"
        />
        <button className="btn-main" disabled={!text.trim() || !!sending}>Kirim</button>
      </form>
      {run && (
        <p className="px-4 pb-3 text-sm text-soft">
          Dijawab {modelName(run.model)}{run.status === "waiting_approval" && ", menunggu keputusan owner"}
          {run.status === "failed" && ", lalu diteruskan ke admin"}
        </p>
      )}
    </section>
  );
}

function Bubble({ m, state, act }: { m: Message; state: State; act: Act }) {
  const [busy, setBusy] = useState(false);
  const bill = state.orders.find((o) => o.id === m.order_id);
  if (m.sender === "system") {
    return (
      <li className="rounded-md border-l-4 border-keep bg-panel px-3 py-2">
        <p>{bill ? `Stok sudah direservasi. Total ${rupiah(bill.amount)}.` : m.text}</p>
        {bill?.status === "pending" && (
          <button
            className="btn-main mt-2"
            disabled={busy}
            onClick={async () => { setBusy(true); await act(`/pay/${bill.payment_token}`); setBusy(false); }}
          >
            Bayar {rupiah(bill.amount)} (simulasi)
          </button>
        )}
        {bill?.status === "paid" && <p className="font-semibold text-keep">Lunas</p>}
        {bill?.status === "refund_due" && <p className="font-semibold text-short">Dibayar terlambat, uang akan dikembalikan</p>}
      </li>
    );
  }
  const mine = m.sender === "buyer";
  return (
    <li className={`max-w-[85%] rounded-lg px-3 py-2 break-words whitespace-pre-line ${mine ? "ml-auto rounded-br-none bg-brand text-white" : "mr-auto rounded-bl-none bg-panel"}`}>
      <span className="sr-only">{mine ? "Buyer: " : "Agen: "}</span>
      {m.text}
    </li>
  );
}
