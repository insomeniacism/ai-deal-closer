import { Fragment, useEffect, useLayoutEffect, useRef, useState, type FormEvent } from "react";
import type { Act } from "./App";
import type { Message } from "./api";
import { paymentName, rupiah, stamp } from "./format";
import { chatParts, stageName, valueOf, type Deal } from "./deals";
import { FollowUpCard } from "./FollowUp";
import { ChannelIcon, Icon } from "./ui/Icon";
import { Button } from "./ui/ui";

/** Inisial buyer dengan logo kanalnya. Warnanya tetap untuk nama yang sama. */
export function Avatar({ name, channel }: { name: string; channel: string }) {
  const tone = [...name].reduce((n, c) => (n * 31 + c.codePointAt(0)!) % 9973, 7) % 5;
  const initials = name.split(/\s+/).slice(0, 2).map((w) => [...w][0]?.toUpperCase()).join("");
  return <span className={`avatar tone-${tone}`} aria-hidden="true">{initials}<span><ChannelIcon channel={channel === "tokopedia" ? "tiktok" : channel} size={11} /></span></span>;
}

export const clock = new Intl.DateTimeFormat("id-ID", { hour: "2-digit", minute: "2-digit" });
export const sameDay = (a?: number, b?: number) => !!a && !!b && new Date(a).toDateString() === new Date(b).toDateString();

/** Isi satu chat dari sisi toko, dengan kolom balas. `focus`: pesan pesanan sebelum deal ini diredupkan. */
export function Talk({ deal, deals, act, simulated, focus }: { deal: Deal; deals: Deal[]; act: Act; simulated: boolean; focus?: boolean }) {
  const chat = deal.chat!;
  const parts = chatParts(deals, chat.id);
  const start = focus ? (parts.findLast((p) => p.deal.demand!.id <= (deal.demand?.id ?? Infinity))?.from ?? 0) : 0;
  const { messages } = deal;
  const [text, setText] = useState("");
  const [sending, setSending] = useState("");
  const [busy, setBusy] = useState(false);
  const [below, setBelow] = useState(false); // ada pesan baru di bawah layar
  const log = useRef<HTMLOListElement>(null);
  const atEnd = useRef(true);
  const last = messages.at(-1)?.id;
  const typing = deal.run?.status === "running";
  const toEnd = () => log.current?.scrollTo({ top: log.current.scrollHeight });

  // Ikut turun hanya bila pembaca memang sedang di bawah.
  useLayoutEffect(() => {
    if (atEnd.current) toEnd();
    else setBelow(true);
  }, [last]);
  useLayoutEffect(() => { if (atEnd.current) toEnd(); }, [typing, sending]);
  useEffect(() => {
    const el = log.current!;
    const on = () => {
      atEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 60;
      if (atEnd.current) setBelow(false);
    };
    el.addEventListener("scroll", on, { passive: true });
    return () => el.removeEventListener("scroll", on);
  }, []);

  const run = async (path: string, body?: unknown) => {
    setBusy(true);
    const ok = await act(`/api/conversations/${chat.id}/${path}`, body);
    setBusy(false);
    return ok;
  };
  async function send(e: FormEvent) {
    e.preventDefault();
    const body = text.trim();
    if (!body || busy) return;
    atEnd.current = true;
    setSending(body); // tampil dulu, tanpa menunggu server
    setText("");
    if (!(await run("replies", { text: body }))) setText(body);
    setSending("");
  }
  const echo = sending && messages.findLast((m) => m.sender === "owner")?.text !== sending;

  return (
    <section aria-label={`Chat dengan ${deal.buyer}`} className="talk">
      <ol ref={log} tabIndex={0} aria-label="Isi chat">
        {messages.map((m, i) => (
          <Fragment key={m.id}>
            {!sameDay(messages[i - 1]?.created_at, m.created_at) && <li className="talk-day">{sameDay(m.created_at, Date.now()) ? "Hari ini" : stamp(m.created_at)}</li>}
            {parts.length > 1 && parts.map((p, n) => p.from === m.id && <Part key={p.from} deal={p.deal} number={n + 1} current={!!focus && p.from === start} />)}
            <Line m={m} deal={deals.find((d) => d.order && d.order.id === m.order_id) ?? deal} first={messages[i - 1]?.sender !== m.sender} old={m.id < start} />
          </Fragment>
        ))}
        {echo && <li className="bubble is-shop is-owner is-sending"><p>{sending}</p></li>}
        {typing && <li className="bubble is-shop typing"><p><span className="sr-only">Agen sedang membalas</span><i /><i /><i /></p></li>}
      </ol>
      {below && <button className="talk-new" onClick={toEnd}>Pesan baru<Icon name="chevronDown" size={14} /></button>}
      <div className="talk-foot">
        {deal.followUp && <FollowUpCard key={deal.followUp.kind} deal={deal} f={deal.followUp} act={act} />}
        {chat.owner_handles ? (
          <>
            <form onSubmit={send}>
              <input aria-label={`Balas ${deal.buyer}`} placeholder={`Tulis balasan untuk ${deal.buyer}`} maxLength={500} value={text} onChange={(e) => setText(e.target.value)} />
              <button type="submit" className="send" aria-label="Kirim" disabled={busy || !text.trim()}><Icon name="arrowUp" size={20} /></button>
            </form>
            <p className="muted">Agen diam di chat ini. <button className="link" disabled={busy} onClick={() => run("release")}>Kembalikan ke agen</button></p>
          </>
        ) : (
          <div className="talk-auto">
            {deal.question
              ? <p><b>Agen menunggu jawaban Anda</b><small className="muted">“{deal.question}”</small></p>
              : <p><b>Agen yang membalas chat ini</b><small className="muted">Ambil alih bila Anda ingin menjawab sendiri.</small></p>}
            <Button tone="light" disabled={busy} onClick={() => run("takeover")}>{deal.question ? "Jawab sendiri" : "Ambil alih chat"}</Button>
          </div>
        )}
        {simulated && !chat.contact && <p className="muted"><a className="link" href={`#/beli/${chat.id}`}>Balas sebagai {deal.buyer}</a> (simulasi)</p>}
      </div>
    </section>
  );
}

/** Batas antara dua pesanan di chat yang sama. */
function Part({ deal, number, current }: { deal: Deal; number: number; current: boolean }) {
  const label = `Pesanan ${number}, ${rupiah(valueOf(deal))}`;
  return (
    <li className="talk-part">
      <p>{current ? <b>{label}</b> : <a href={deal.href}>{label}</a>}<span className={`stage is-${deal.stage}`}>{stageName[deal.stage]}</span></p>
    </li>
  );
}

function Line({ m, deal, first, old }: { m: Message; deal: Deal; first: boolean; old: boolean }) {
  const time = <time>{clock.format(m.created_at)}{m.delivery === "sent" && <><Icon name="check" size={13} /><span className="sr-only">terkirim</span></>}</time>;
  if (m.sender === "system") {
    const o = m.order_id !== null && m.order_id === deal.order?.id ? deal.order : undefined;
    if (!o) return <li className={old ? "talk-note is-old" : "talk-note"}><p>{m.order_id ? "Invoice terkirim" : m.text} {time}</p><Undelivered m={m} /></li>;
    return (
      <li className={`bubble is-shop talk-bill${old ? " is-old" : ""}`}>
        <a href={`/i/${o.payment_token}`} target="_blank">
          <Icon name="receipt" size={20} />
          <span><b>{rupiah(o.amount)}</b><small>{o.amount < o.total ? "Booking fee, " : ""}{o.invoice_number}</small></span>
          <Icon name="arrowUpRight" size={16} />
        </a>
        <p>{o.status === "paid" ? "Sudah dibayar" : `Invoice dikirim, ${paymentName[deal.demand!.payment]}`}{time}</p>
        <Undelivered m={m} />
      </li>
    );
  }
  const buyer = m.sender === "buyer";
  const who = buyer ? deal.buyer : m.sender === "owner" ? "Anda" : "Agen";
  return (
    <li className={`bubble${buyer ? "" : ` is-shop is-${m.sender}`}${old ? " is-old" : ""}`}>
      {first && !buyer ? <small>{who}</small> : <span className="sr-only">{who}: </span>}
      <p>{m.text}{time}</p>
      <Undelivered m={m} />
    </li>
  );
}

function Undelivered({ m }: { m: Message }) {
  if (m.delivery === "failed") return <small className="is-short">Tidak terkirim. {m.delivery_error}</small>;
  if (m.delivery === "pending" && m.delivery_error) return <small className="is-short">Belum terkirim, dicoba lagi otomatis. {m.delivery_error}</small>;
  return null;
}
