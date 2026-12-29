import type { ReactNode } from "react";
import type { Act } from "./App";
import type { Session, State } from "./api";
import { ChatList } from "./Chats";
import { Rows } from "./DealBoard";
import { needsYou, chatDeals, countLabel, sumOf, valueOf, type Deal, type Stage } from "./deals";
import { ago, paymentName, rupiah } from "./format";
import { FollowUps } from "./FollowUp";
import { Head } from "./Shell";
import { GradientCanvas } from "./ui/GradientCanvas";
import { Icon } from "./ui/Icon";
import { Button } from "./ui/ui";

/** Layar pertama: yang perlu diputuskan, angka penting, deal terbaru, dan chat aktif. */
export function Home({ deals, state, session, act }: { deals: Deal[]; state: State; session: Session; act: Act }) {
  const selling = state.skus.filter((s) => !s.archived);
  if (selling.length === 0) return <Start session={session} state={state} />;
  const by = (s: Stage) => deals.filter((d) => d.stage === s);
  const [first, ...rest] = deals.filter(needsYou).sort((a, b) => a.at - b.at); // yang paling lama menunggu didahulukan
  const [nego, pay, paid] = [by("nego"), by("pay"), by("paid")];
  const empty = selling.filter((s) => s.available === 0).length;
  const losing = selling.filter((s) => s.list_price < s.cogs).length;
  const chats = chatDeals(deals).filter((d) => d.stage !== "paid" && d.stage !== "lost");

  return (
    <main className="page">
      <Head title="Ringkasan" />
      <div className="home">
        {first ? (
          <section aria-label="Perlu keputusan Anda" className="ask"><GradientCanvas seed={4} /><Ask deal={first} rest={rest} /></section>
        ) : deals.length ? (
          <section aria-label="Perlu keputusan Anda" className="ask is-quiet"><Quiet nego={nego} pay={pay} paid={paid} /></section>
        ) : (
          <section aria-label="Agen siap" className="ask"><GradientCanvas seed={4} /><Ready selling={selling.length} live={state.accounts.length > 0} session={session} /></section>
        )}

        <section aria-label="Angka penting" className="panel figures">
          <dl>
            <Figure label="Terbayar" href="#/penjualan" value={rupiah(state.sales.revenue)} note={state.sales.orders ? `${state.sales.orders} pesanan` : "Belum ada"} />
            <Figure label="Untung" href="#/penjualan" value={rupiah(state.sales.profit)} note="Harga dikurangi modal" />
            <Figure label="Menunggu bayar" href="#/deal/pay" value={rupiah(sumOf(pay, valueOf))} note={pay.length ? countLabel(pay) : "Tidak ada tagihan"} />
            <Figure label="Produk dijual" href="#/produk" value={String(selling.length)} note={losing ? `${losing} harganya rugi` : empty ? `${empty} habis` : "Semua tersedia"} />
          </dl>
          <p className="only-small"><a className="link" href="#/penjualan">Lihat perkembangan penjualan</a></p>
        </section>

        <FollowUps deals={deals} act={act} />

        <section aria-labelledby="terbaru" className="panel">
          <h2 id="terbaru">Deal terbaru{deals.length > 0 && <a className="link" href="#/deal">Lihat semua</a>}</h2>
          {deals.length ? <Rows deals={deals.slice(0, 6)} /> : <p className="muted">Tawaran pertama dari buyer akan muncul di sini.</p>}
        </section>

        <section aria-labelledby="chat-aktif" className="panel">
          <h2 id="chat-aktif">Chat aktif{chats.length > 0 && <a className="link" href="#/chat">Buka chat</a>}</h2>
          {chats.length ? <ChatList chats={chats.slice(0, 5)} /> : <p className="muted">Tidak ada percakapan yang berjalan.</p>}
        </section>
      </div>
    </main>
  );
}

function Figure({ label, value, note, href }: { label: string; value: string; note: string; href?: string }) {
  return <div><dt>{href ? <a href={href}>{label}</a> : label}<small>{note}</small></dt><dd>{value}</dd></div>;
}

function Ask({ deal, rest }: { deal: Deal; rest: Deal[] }) {
  const { approval: a, question: q } = deal;
  const said = q ?? deal.messages.findLast((m) => m.sender === "buyer")?.text;
  return (
    <div className="ask-body">
      <h2 className="t-xl">{a ? `${deal.buyer} minta ${rupiah(a.price)}` : q ? `${deal.buyer} bertanya ke Anda` : `${deal.buyer} menunggu Anda`}</h2>
      <p className="ask-why">
        {a ? `${deal.sku!.name}${a.qty > 1 ? `, ${a.qty} unit` : ""}, ${paymentName[a.payment]}. ${deal.now}, jadi agen berhenti dan bertanya ke Anda.` : q && deal.run?.status !== "failed" ? "Jawabannya belum ada di data toko, jadi agen bilang akan ditanyakan ke Anda." : `${deal.now}.`}
      </p>
      {said && <blockquote>“{said}” <span>{ago(deal.at)}</span></blockquote>}
      <Button tone="mint" href={!a && q ? `#/chat/${deal.chat!.id}` : deal.href}>{a ? "Lihat dan putuskan" : q ? "Jawab di chat" : "Buka deal"}</Button>
      {rest.length > 0 && (
        <ul aria-label="Juga menunggu Anda">
          {rest.slice(0, 3).map((d) => <li key={d.key}><a href={d.href}><b>{d.buyer}</b><span>{d.question && !d.approval ? `“${d.question}”` : d.now}</span><Icon name="chevronRight" size={16} /></a></li>)}
          {rest.length > 3 && <li><a href="#/deal/owner"><b>{rest.length - 3} deal lain</b><Icon name="chevronRight" size={16} /></a></li>}
        </ul>
      )}
    </div>
  );
}

/** Tidak ada yang perlu diputuskan: tampilkan yang sedang dikerjakan agen. */
function Quiet({ nego, pay, paid }: { nego: Deal[]; pay: Deal[]; paid: Deal[] }) {
  const running = [...nego, ...pay];
  const rows = (running.length ? running : paid).slice(0, 3);
  const doing = [nego.length && `menawar dengan ${nego.length} buyer`, pay.length && `menunggu ${pay.length} pembayaran`].filter(Boolean).join(" dan ");
  return (
    <div className="ask-body">
      <h2 className="t-xl">Tidak ada yang menunggu Anda</h2>
      <p className="ask-why">
        {doing ? `Agen sedang ${doing}. Tawaran di luar batas akan muncul di sini untuk Anda putuskan.` : "Semua tawaran sudah selesai. Tawaran baru di luar batas akan muncul di sini."}
      </p>
      {rows.length > 0 && (
        <ul aria-label={running.length ? "Sedang ditangani agen" : "Terakhir terbayar"}>
          {rows.map((d) => <li key={d.key}><a href={d.href}><b>{d.buyer}</b><span>{d.now}</span><time>{ago(d.at)}</time><Icon name="chevronRight" size={16} /></a></li>)}
        </ul>
      )}
    </div>
  );
}

/** Produk sudah ada, tetapi belum ada buyer. */
function Ready({ selling, live, session }: { selling: number; live: boolean; session: Session }) {
  const connect = !live && !session.guest;
  return (
    <div className="ask-body">
      <h2 className="t-xl">Agen siap menerima buyer</h2>
      <p className="ask-why">
        {selling} produk siap ditawar. {connect ? "Sambungkan Telegram atau WhatsApp supaya buyer bisa mulai chat." : "Tawaran di luar batas akan muncul di sini untuk Anda putuskan."}
      </p>
      {connect ? <Button tone="mint" href="#/kanal">Sambungkan kanal</Button> : session.simulated && <Button tone="mint" href="#/beli">Tes agen</Button>}
    </div>
  );
}

/** Toko baru: langkah yang membuat agen bisa mulai bekerja. */
function Start({ session, state }: { session: Session; state: State }) {
  const step = (n: number, title: string, text: ReactNode, action?: ReactNode) => (
    <li><span className="step-no" aria-hidden="true">{n}</span><div><h2>{title}</h2><p className="muted">{text}</p></div>{action}</li>
  );
  const d = state.defaults;
  return (
    <main className="page">
      <Head title={`Siapkan ${session.store_name}`} text="Agen mulai bekerja setelah tahu apa yang dijual dan sampai mana boleh menawar." />
      <ol className="panel setup">
        {step(1, "Cek isian awal produk", `Harga terendah produk baru terisi ${d.max_discount}% di bawah harga jual, dan waktu bayarnya ${d.hold_minutes} menit. Keduanya bisa diganti di tiap produk.`, <Button tone="light" href="#/pengaturan">Ubah isian awal</Button>)}
        {step(2, "Tambah produk", <>Satu per satu, atau <a className="link" href="#/produk/impor">impor banyak dari CSV</a>.</>, <Button tone="mint" href="#/produk/baru">Tambah produk</Button>)}
        {session.simulated && step(3, "Tes agen", "Setelah produknya ada, tulis pesan sebagai buyer dan lihat cara agen menjawab.")}
      </ol>
    </main>
  );
}
