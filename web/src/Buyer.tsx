import { Fragment, useEffect, useRef, useState, type CSSProperties } from "react";
import type { Act } from "./App";
import type { Message, Sku, State } from "./api";
import { Decide, Story, Sums } from "./DealPage";
import { stageName, type Deal } from "./deals";
import { rupiah, stamp, when } from "./format";
import { clock, sameDay } from "./Talk";
import { Icon } from "./ui/Icon";
import { Button, Mark } from "./ui/ui";
import { Select } from "./ui/Select";
import { phone, PhoneTop } from "./PhoneTop";

/** Dua sisi satu chat: HP yang dipegang buyer, dan yang terjadi di toko saat itu juga. */
export function Buyer({ id, gateway, store, state, deals, act, refresh }: {
  id: number; gateway: string; store: string; state: State; deals: Deal[]; act: Act; refresh: () => Promise<void>;
}) {
  const chat = state.conversations.find((c) => c.id === id);
  const deal = deals.find((d) => d.chat?.id === id);
  const [buyer, setBuyer] = useState("");
  const [text, setText] = useState("");
  const [sent, setSent] = useState({ to: 0, text: "" });
  const sending = sent.to === id ? sent.text : "";
  // Ganti buyer membuang draf, tetapi setelan HP dan fokus tetap.
  const [seen, setSeen] = useState(id);
  if (seen !== id) { setSeen(id); setText(""); }
  const [hp, setHp] = useState(phone);
  const log = useRef<HTMLOListElement>(null);
  const messages = chat ? state.messages.filter((m) => m.conversation_id === id).reverse() : [];
  const typing = !chat?.owner_handles && (sending !== "" || deal?.run?.status === "running");
  // Pesan yang baru dikirim tampil dulu sampai server mengembalikannya.
  const echo = sending && messages.findLast((m) => m.sender === "buyer")?.text !== sending;
  const next = typing || !deal ? [] : replies(deal);
  useEffect(() => { log.current?.scrollTo({ top: log.current.scrollHeight }); }, [id, messages.length, typing, next.length]);

  async function send(value: string) {
    const body = value.trim();
    if (!body || sending || hp.plane) return;
    const mine = { to: id, text: body };
    setSent(mine);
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
    setSent((s) => s === mine ? { to: 0, text: "" } : s);
  }

  return (
    <main className="page buyer">
      <header className="buyer-head">
        <div>
          <h1 className="t-xl">Tes agen</h1>
          <p>Menawarlah sebagai buyer lewat HP ini, lalu lihat cara agen menghitung dan menjawabnya.</p>
        </div>
        <div className="buyer-role">
          {state.conversations.length > 0 && (
            <label>Anda berperan sebagai
              <Select value={chat?.id ?? 0} onChange={(v) => { location.hash = `#/beli/${v || ""}`; }}
                options={[{ value: 0, label: "Buyer baru" }, ...state.conversations.map((c) => {
                  const d = deals.find((d) => d.chat?.id === c.id);
                  return { value: c.id, label: c.buyer, note: d && stageName[d.stage] };
                })]} />
            </label>
          )}
          {!chat && <label>Nama buyer<input maxLength={60} placeholder="Buyer baru" value={buyer} onChange={(e) => setBuyer(e.target.value)} /></label>}
        </div>
      </header>

      <section aria-label="HP buyer" className={`phone ${hp.lamp ? "is-lamp" : ""}`}>
        <i className="phone-rim" />
        <div className={`phone-screen ${hp.dark ? "is-dark" : ""}`} style={{ "--dim": 1 - hp.light / 100 } as CSSProperties}>
          <PhoneTop hp={hp} onChange={setHp} last={messages.findLast((m) => m.sender !== "buyer")} store={store} />
          <header>
            {chat && <a href="#/beli" aria-label="Mulai chat baru"><Icon name="chevronRight" size={20} /></a>}
            <span className="phone-shop"><Mark size={22} still /></span>
            <p><b>{store}</b><small>{hp.plane ? "menunggu jaringan…" : typing ? "sedang mengetik…" : "online"}</small></p>
          </header>
          <ol ref={log} tabIndex={0} aria-live="polite" aria-label="Isi chat">
            {!chat && !sending && (
              <li className="phone-start">
                <p>Pilih pesan pertama, atau tulis sendiri di bawah.</p>
                {suggestions(state.skus).map((o) => <button key={o.text} onClick={() => send(o.text)}><small>{o.aim}</small>{o.text}</button>)}
              </li>
            )}
            {messages.map((m, i) => (
              <Fragment key={m.id}>
                {!sameDay(messages[i - 1]?.created_at, m.created_at) && <li className="talk-day">{sameDay(m.created_at, Date.now()) ? "Hari ini" : stamp(m.created_at)}</li>}
                <Line m={m} state={state} act={act} gateway={gateway} />
              </Fragment>
            ))}
            {echo && <li className="bubble is-me is-sending"><p>{sending}</p></li>}
            {typing && <li className="bubble typing"><p><span className="sr-only">Toko sedang mengetik</span><i /><i /><i /></p></li>}
          </ol>
          {next.length > 0 && <div className="phone-next">{next.map((t) => <button key={t} onClick={() => send(t)}>{t}</button>)}</div>}
          <form onSubmit={(e) => { e.preventDefault(); void send(text); }}>
            <input aria-label="Pesan buyer" placeholder={hp.plane ? "Mode pesawat aktif" : "Tulis pesan"} maxLength={300} value={text} onChange={(e) => setText(e.target.value)} />
            <button type="submit" className="send" aria-label="Kirim" disabled={!text.trim() || !!sending || hp.plane}><Icon name="arrowUp" size={20} /></button>
          </form>
        </div>
      </section>

      <section aria-labelledby="sisi-toko" className="panel shop-side">
        <header>
          <h2 id="sisi-toko" className="t-lg">Yang terjadi di toko</h2>
          <p className="muted"><Icon name="eyeOff" size={16} />Buyer tidak melihat bagian ini</p>
        </header>
        {deal ? <ShopSide deal={deal} state={state} act={act} /> : <Before skus={state.skus} />}
      </section>
    </main>
  );
}

function ShopSide({ deal, state, act }: { deal: Deal; state: State; act: Act }) {
  return (
    <>
      <div className="shop-now" aria-live="polite">
        <span className={`stage is-${deal.stage}`}>{stageName[deal.stage]}</span>
        <p>{deal.now}</p>
        <a className="link" href={deal.href}>Buka deal ini</a>
      </div>
      {deal.approval && <Decide a={deal.approval} deal={deal} state={state} act={act} />}
      {deal.demand ? <Sums deal={deal} /> : <p className="shop-wait">Hitungan muncul di sini begitu buyer menyebut harga.</p>}
      <Story deal={deal} state={state} />
    </>
  );
}

/** Sebelum chat dimulai: batas yang sedang diuji, dan apa yang akan terlihat. */
function Before({ skus }: { skus: Sku[] }) {
  const sku = firstReady(skus);
  return (
    <>
      {sku && (
        <section className="sums" aria-labelledby="batas-uji">
          <h3 id="batas-uji">Batas Anda untuk {sku.name}</h3>
          <dl>
            <div><dt>Harga normal</dt><dd>{rupiah(sku.list_price)}</dd></div>
            <div><dt>Harga terendah</dt><dd>{rupiah(sku.min_price)}</dd></div>
            <div><dt>Sisa bersih minimal</dt><dd>{rupiah(sku.min_contribution)}</dd></div>
          </dl>
          <p className="muted">Coba tawar di bawah angka ini. Agen tidak memberi tahu buyer batasnya.</p>
        </section>
      )}
      <section className="shop-guide">
        <h3>Setelah pesan pertama terkirim</h3>
        <ol>
          <li><Icon name="coins" size={18} />Tawaran dihitung sampai sisa bersihnya untuk toko.</li>
          <li><Icon name="approval" size={18} />Kalau di luar batas, tombol keputusannya muncul di sini.</li>
          <li><Icon name="receipt" size={18} />Kalau sepakat, stok ditahan dan invoice masuk ke HP.</li>
        </ol>
      </section>
    </>
  );
}

/** Balasan cepat yang masuk akal untuk keadaan chat sekarang. */
function replies({ stage, offer, demand, sku, messages, chat }: Deal): string[] {
  if (stage !== "nego" || chat?.owner_handles || !messages.length || messages.at(-1)!.sender === "buyer") return [];
  if (offer) return ["Oke setuju", `Kalau ${short(Math.round((offer.price * 0.97) / 5000) * 5000)}?`];
  return sku && !demand ? [`Bisa ${short(sku.list_price * 0.86)}? Transfer`] : [];
}

const firstReady = (skus: Sku[]) => skus.find((s) => !s.archived && s.available > 0) ?? skus.find((s) => !s.archived);

/** Contoh pesan dari isi katalog, supaya langsung cocok dengan toko ini. */
function suggestions(skus: Sku[]): { aim: string; text: string }[] {
  const ready = skus.filter((s) => !s.archived && s.available > 0);
  const first = firstReady(skus);
  if (!first) return [{ aim: "Menyapa", text: "Halo, jual apa saja?" }];
  const group = ready.map((s) => s.category).find((c, i, all) => c && all.indexOf(c) !== i);
  const other = ready.find((s) => s.kind !== "goods" && s.attributes.length > 0) ?? ready.find((s) => s.category !== first.category);
  return [
    { aim: "Bertanya produk", text: group ? `Ada ${group.toLowerCase()} apa saja?` : `${first.name} masih ada?` },
    { aim: "Menawar", text: `${first.name} bisa ${short(first.list_price * 0.86)}? Transfer` },
    ...(other ? [{ aim: "Bertanya detail", text: other.attributes[0] ? `${other.name}, ${other.attributes[0].name.toLowerCase()} berapa?` : `Kalau ${other.name.toLowerCase()} ada?` }] : []),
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
      <li className={`bill is-${bill.status}`}>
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
      <p>{m.text}<time>{clock.format(m.created_at)}{m.sender === "buyer" && <Icon name="check" size={13} />}</time></p>
    </li>
  );
}
