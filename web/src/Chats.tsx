import { useState } from "react";
import type { Act } from "./App";
import { photoUrl } from "./Catalog";
import { needsYou, chatDeals, stageName, type Deal } from "./deals";
import { channelName, paymentName, profitName, rupiah, stamp } from "./format";
import { kinds } from "./kinds";
import { Avatar, Talk } from "./Talk";
import { Icon } from "./ui/Icon";
import { Button } from "./ui/ui";

/** Kotak masuk seperti aplikasi chat: daftar, percakapan, dan ringkasan dealnya. */
export function Chats({ id, deals, act, simulated }: { id: number; deals: Deal[]; act: Act; simulated: boolean }) {
  const chats = chatDeals(deals);
  const [find, setFind] = useState("");
  const [mine, setMine] = useState(false);
  const picked = chats.find((d) => d.chat!.id === id);
  const open = picked ?? chats.at(0); // di layar lebar, chat terbaru langsung terbuka
  const waiting = chats.filter(needsYou);
  const word = find.trim().toLowerCase();
  const shown = (mine ? waiting : chats).filter((d) => !word || [d.buyer, d.sku?.name, ...d.messages.map((m) => m.text)].some((t) => t?.toLowerCase().includes(word)));

  if (!open) {
    return (
      <main className="page">
        <header className="head"><h1 className="t-xl">Chat</h1></header>
        <section className="panel blank">
          <p>Belum ada chat. Pesan buyer dari kanal akan masuk ke sini.</p>
          {simulated && <a className="link" href="#/beli">Tes agen dengan pesan pertama</a>}
        </section>
      </main>
    );
  }
  return (
    <main className={picked ? "chats is-picked" : "chats"}>
      <div className="chats-side">
        <header>
          <h1 className="t-xl">Chat</h1>
          <label className="search"><Icon name="search" size={16} /><input type="search" aria-label="Cari chat" placeholder="Cari nama, produk, atau isi pesan" value={find} onChange={(e) => setFind(e.target.value)} /></label>
          <div className="chips is-always" role="group" aria-label="Saring chat">
            <button aria-pressed={!mine} onClick={() => setMine(false)}>Semua <span>{chats.length}</span></button>
            <button aria-pressed={mine} onClick={() => setMine(true)}>Menunggu Anda <span>{waiting.length}</span></button>
          </div>
        </header>
        {shown.length ? <ChatList chats={shown} current={open.chat!.id} /> : <p className="none muted">{word ? "Tidak ada chat yang cocok." : "Tidak ada chat yang menunggu Anda."}</p>}
      </div>
      <div className="chats-open">
        <header>
          <a className="inbox-back" href="#/chat" aria-label="Semua chat"><Icon name="chevronRight" size={22} /></a>
          <Avatar name={open.buyer} channel={open.channel} />
          <p><b>{open.buyer}</b><small className="muted">{channelName(open.channel)}{open.sku && `, ${open.sku.name}`}</small></p>
          <span className={`stage is-${open.stage}`}>{stageName[open.stage]}</span>
          <Button tone="light" href={open.href}>Buka deal</Button>
        </header>
        <Talk key={open.chat!.id} deal={open} deals={deals} act={act} simulated={simulated} />
      </div>
      <Brief d={open} />
    </main>
  );
}

/** Ringkasan deal di sebelah chat, untuk layar lebar. */
function Brief({ d }: { d: Deal }) {
  const photo = d.sku && photoUrl(d.sku);
  const unit = d.demand && d.demand.qty > 1 ? " per unit" : "";
  return (
    <aside className="chats-brief" aria-label="Ringkasan deal">
      {d.sku ? (
        <a href={`#/produk/${d.sku.id}`}>
          <span className="brief-photo">{photo ? <img src={photo} alt="" /> : <Icon name={kinds[d.sku.kind].icon} size={28} />}</span>
          <b>{d.sku.name}</b>
        </a>
      ) : <p><b>Belum memilih produk</b></p>}
      <p className={d.problem ? "is-short" : "muted"}>{d.now}</p>
      <dl>
        {d.sku && <div><dt>Harga jual</dt><dd>{rupiah(d.sku.list_price)}</dd></div>}
        {d.demand && <div><dt>Harga dari buyer</dt><dd>{rupiah(d.demand.price)}</dd></div>}
        {d.offer && d.offer.price !== d.demand?.price && <div><dt>Tawaran agen</dt><dd>{rupiah(d.offer.price)}</dd></div>}
        {d.demand && <div><dt>{d.items ? "Isi" : "Jumlah"}</dt><dd>{d.items ? `${d.items.length} produk` : d.demand.qty}</dd></div>}
        {d.demand && <div><dt>Cara bayar</dt><dd>{paymentName[d.demand.payment]}</dd></div>}
        {d.demand && <div className="is-total"><dt>{profitName(d.demand.contribution)}{unit}</dt><dd className={d.demand.contribution < 0 ? "is-short" : ""}>{rupiah(Math.abs(d.demand.contribution))}</dd></div>}
      </dl>
      {d.approval && <Button tone="mint" href={d.href}>Lihat dan putuskan</Button>}
    </aside>
  );
}

export function ChatList({ chats, current }: { chats: Deal[]; current?: number }) {
  return (
    <ul className="chat-list">
      {chats.map((d) => {
        const last = d.messages.findLast((m) => m.sender !== "system");
        const who = last?.sender === "buyer" ? "" : last?.sender === "owner" ? "Anda: " : "Agen: ";
        return (
          <li key={d.chat!.id}>
            <a href={`#/chat/${d.chat!.id}`} aria-current={d.chat!.id === current ? "true" : undefined}>
              <Avatar name={d.buyer} channel={d.channel} />
              <b>{d.buyer}<span className="sr-only">, {channelName(d.channel)}</span></b>
              <time className="muted">{stamp(last?.created_at ?? d.at)}</time>
              <span className="chat-last">{d.run?.status === "running" ? <em>Agen sedang membalas…</em> : last ? who + last.text : "Belum ada pesan"}</span>
              {needsYou(d) && <span className="dot"><span className="sr-only">Menunggu Anda</span></span>}
            </a>
          </li>
        );
      })}
    </ul>
  );
}
