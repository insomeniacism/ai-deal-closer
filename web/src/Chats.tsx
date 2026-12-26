import type { Act } from "./App";
import { Talk } from "./DealPage";
import { chatDeals, stageName, type Deal } from "./deals";
import { ago, channelName } from "./format";
import { Head } from "./Shell";
import { ChannelIcon } from "./ui/Icon";

/** Kotak masuk: semua chat dari semua kanal, yang terbaru di atas. */
export function Chats({ id, deals, act, simulated }: { id: number; deals: Deal[]; act: Act; simulated: boolean }) {
  const chats = chatDeals(deals);
  const picked = chats.find((d) => d.chat!.id === id);
  const open = picked ?? chats.at(0); // di layar lebar, chat terbaru langsung terbuka
  return (
    <main className={picked ? "page chats is-picked" : "page chats"}>
      <Head title="Chat" />
      {!open ? (
        <section className="panel blank">
          <p>Belum ada chat. Pesan buyer dari kanal akan masuk ke sini.</p>
          {simulated && <a className="link" href="#/beli">Coba kirim pesan sebagai buyer</a>}
        </section>
      ) : (
        <div className="panel inbox">
          <ChatList chats={chats} current={open.chat!.id} />
          <div className="inbox-open">
            <header>
              <a className="link inbox-back" href="#/chat">Semua chat</a>
              <p><b>{open.buyer}</b><span className={`stage is-${open.stage}`}>{stageName[open.stage]}</span></p>
              <a className="link" href={open.href}>Buka deal</a>
              <small className="muted">{open.now}</small>
            </header>
            <Talk key={open.chat!.id} deal={open} act={act} simulated={simulated} />
          </div>
        </div>
      )}
    </main>
  );
}

export function ChatList({ chats, current }: { chats: Deal[]; current?: number }) {
  return (
    <ul className="chat-list">
      {chats.map((d) => {
        const last = d.messages.findLast((m) => m.sender !== "system");
        const who = last?.sender === "buyer" ? "" : last?.sender === "owner" ? "Anda: " : "Agen: ";
        return (
          <li key={d.key}>
            <a href={`#/chat/${d.chat!.id}`} aria-current={d.chat!.id === current ? "true" : undefined}>
              <span className="rows-who"><b>{d.buyer}</b><ChannelIcon channel={d.channel} size={13} /><span className="sr-only">{channelName(d.channel)}</span></span>
              <time className="muted">{ago(last?.created_at ?? d.at)}</time>
              <span className="chat-last">{last ? who + last.text : "Belum ada pesan"}</span>
              {d.stage === "owner" && <span className="dot"><span className="sr-only">Menunggu Anda</span></span>}
            </a>
          </li>
        );
      })}
    </ul>
  );
}
