import type { ReactNode } from "react";
import type { Session, Sku, State } from "./api";
import { ChatList } from "./Chats";
import { Rows } from "./DealBoard";
import { chatDeals, countLabel, sumOf, valueOf, type Deal, type Stage } from "./deals";
import { ago, paymentName, rupiah } from "./format";
import { Head } from "./Shell";
import { GradientCanvas } from "./ui/GradientCanvas";
import { Icon } from "./ui/Icon";
import { Button } from "./ui/ui";

/** Layar pertama: yang perlu diputuskan, angka penting, deal terbaru, dan chat aktif. */
export function Home({ deals, state, sku, session }: { deals: Deal[]; state: State; sku?: Sku; session: Session }) {
  if (!sku) return <Start session={session} state={state} />;
  const by = (s: Stage) => deals.filter((d) => d.stage === s);
  const [first, ...rest] = by("owner").sort((a, b) => a.at - b.at); // yang paling lama menunggu didahulukan
  const [nego, pay, paid] = [by("nego"), by("pay"), by("paid")];
  const chats = chatDeals(deals).filter((d) => d.stage !== "paid" && d.stage !== "lost");

  return (
    <main className="page">
      <Head title="Ringkasan">{session.simulated && <Button tone="light" href="#/beli">Coba jadi buyer</Button>}</Head>
      <div className="home">
        <section aria-label="Perlu keputusan Anda" className="ask">
          <GradientCanvas seed={4} />
          {first ? <Ask deal={first} rest={rest} /> : <Quiet talking={nego.length} any={deals.length > 0} sku={sku} />}
        </section>

        <section aria-label="Angka penting" className="panel figures">
          <dl>
            <Figure label="Terbayar" href="#/deal/paid" value={rupiah(sumOf(paid, valueOf))} note={paid.length ? countLabel(paid) : "Belum ada"} />
            <Figure label="Sisa bersih" value={rupiah(sumOf(paid, (d) => d.demand!.contribution * d.demand!.qty))} note="Setelah modal dan biaya" />
            <Figure label="Menunggu bayar" href="#/deal/pay" value={rupiah(sumOf(pay, valueOf))} note={pay.length ? countLabel(pay) : "Tidak ada tagihan"} />
            <Figure label="Stok bebas" href="#/produk" value={`${sku.available} unit`} note={sku.name} />
          </dl>
        </section>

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
  const { approval: a } = deal;
  const said = deal.messages.findLast((m) => m.sender === "buyer")?.text;
  return (
    <div className="ask-body">
      <h2 className="t-xl">{a ? `${deal.buyer} minta ${rupiah(a.price)}` : `${deal.buyer} menunggu Anda`}</h2>
      <p className="ask-why">
        {a ? `${a.qty} unit, ${paymentName[a.payment]}. ${deal.now}, jadi agen berhenti dan bertanya ke Anda.` : `${deal.now}.`}
      </p>
      {said && <blockquote>“{said}” <span>{ago(deal.at)}</span></blockquote>}
      <Button tone="mint" href={deal.href}>{a ? "Lihat dan putuskan" : "Buka deal"}</Button>
      {rest.length > 0 && (
        <ul aria-label="Juga menunggu Anda">
          {rest.slice(0, 3).map((d) => <li key={d.key}><a href={d.href}><b>{d.buyer}</b><span>{d.now}</span><Icon name="chevronRight" size={16} /></a></li>)}
          {rest.length > 3 && <li><a href="#/deal/owner"><b>{rest.length - 3} deal lain</b><Icon name="chevronRight" size={16} /></a></li>}
        </ul>
      )}
    </div>
  );
}

function Quiet({ talking, any, sku }: { talking: number; any: boolean; sku: Sku }) {
  return (
    <div className="ask-body">
      <h2 className="t-xl">{any ? "Tidak ada yang menunggu Anda" : "Agen siap menerima buyer"}</h2>
      <p className="ask-why">
        {!any ? `${sku.name} dijual mulai ${rupiah(sku.list_price)}. Tawaran di luar batas akan muncul di sini untuk Anda putuskan.`
          : talking ? `Agen sedang menangani ${talking} buyer. Anda dipanggil bila ada tawaran di luar batas.`
          : "Semua tawaran sudah selesai."}
      </p>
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
        {step(1, "Tentukan batas agen", `Sekarang diskon paling besar ${d.max_discount}% dan stok ditahan ${d.hold_minutes} menit. Bisa diganti kapan saja.`, <Button tone="light" href="#/pengaturan">Ubah batas</Button>)}
        {step(2, "Tambah produk", "Isi nama, modal, harga, dan stoknya.", <Button tone="mint" href="#/produk">Tambah produk</Button>)}
        {session.simulated && step(3, "Coba tawar sebagai buyer", "Setelah produknya ada, tawar dari sisi buyer dan lihat cara agen menjawab.")}
      </ol>
    </main>
  );
}
