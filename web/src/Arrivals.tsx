import { useEffect, useState } from "react";
import { needsYou, type Deal } from "./deals";
import { rupiah } from "./format";
import { Icon } from "./ui/Icon";
import { Button } from "./ui/ui";

/** Satu hal yang menunggu owner. Permintaan izin baru di chat yang sama dihitung hal baru. */
const keyOf = (d: Deal) => (d.approval ? `izin-${d.approval.id}` : d.question ? `tanya-${d.chat?.id}-${d.question}` : `chat-${d.chat?.id ?? d.key}`);

/** Chat yang dipegang owner hanya menunggu bila buyer yang terakhir menulis. */
const waits = (d: Deal) => needsYou(d) && (!!d.approval || !!d.question || d.messages.at(-1)?.sender === "buyer" || d.run?.status === "failed");

function text(d: Deal) {
  if (d.approval) return `minta ${rupiah(d.approval.price)}, menunggu keputusan Anda`;
  return d.question ? `bertanya: “${d.question}”` : "menunggu balasan Anda";
}

/** Pemberitahuan saat ada yang baru menunggu owner, di halaman mana pun ia berada. */
export function Arrivals({ deals, page, id }: { deals: Deal[]; page: string; id: string }) {
  const waiting = deals.filter(waits);
  const [seen, setSeen] = useState(() => new Set(waiting.map(keyOf))); // yang sudah ada saat dibuka tampil di Ringkasan
  // Ringkasan memuat semuanya; halaman deal dan chat memuat milik buyer itu.
  const here = page === "deal" ? deals.find((d) => d.href === `#/deal/${id}`)?.chat?.id : page === "chat" ? Number(id) : undefined;
  const open = (d: Deal) => page === "" || (!!here && d.chat?.id === here);
  const close = (keys: string[]) => setSeen((old) => new Set([...old, ...keys]));

  const shownHere = waiting.filter((d) => open(d) && !seen.has(keyOf(d))).map(keyOf);
  useEffect(() => { if (shownHere.length) close(shownHere); }, [shownHere.join()]);

  const fresh = waiting.filter((d) => !open(d) && !seen.has(keyOf(d)));
  return (
    <div className="arrivals" role="status">
      {fresh.slice(0, 3).map((d) => (
        <div key={keyOf(d)} className="arrival">
          <p><b>{d.buyer}</b> {text(d)}</p>
          <Button tone="mint" href={!d.approval && d.chat ? `#/chat/${d.chat.id}` : d.href}>{d.approval ? "Lihat dan putuskan" : "Buka chat"}</Button>
          <button className="arrival-close" aria-label={`Tutup pemberitahuan ${d.buyer}`} onClick={() => close([keyOf(d)])}><Icon name="close" size={16} /></button>
        </div>
      ))}
      {fresh.length > 3 && <a className="arrival" href="#/deal/owner">{fresh.length - 3} lagi menunggu Anda</a>}
    </div>
  );
}
