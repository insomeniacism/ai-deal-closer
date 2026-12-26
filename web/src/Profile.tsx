import { useId, useRef, useState, type ToggleEvent } from "react";
import type { Session } from "./api";
import { Icon, type IconName } from "./ui/Icon";

/** Tombol profil dan menunya: di bawah menu samping, atau di bilah atas pada HP. */
export function Profile({ session, narrow = false, top = false, onRefill, onLeave }: {
  session: Session; narrow?: boolean; top?: boolean; onRefill: () => void; onLeave: () => void;
}) {
  const id = useId();
  const button = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const name = session.guest ? "Pengunjung demo" : session.email;
  const role = session.guest ? "Tanpa akun" : "Owner";
  const face = <span className="face" aria-hidden="true">{session.guest ? <Icon name="user" size={16} /> : initials(session.store_name)}</span>;

  // Menu ada di lapisan teratas browser: Esc dan klik di luar menutupnya sendiri.
  function place(e: ToggleEvent<HTMLDivElement>) {
    if (e.newState !== "open") return;
    const r = button.current!.getBoundingClientRect(), el = e.currentTarget;
    if (top) { el.style.top = `${r.bottom + 6}px`; el.style.right = "12px"; }
    else { el.style.bottom = `${innerHeight - r.top + 8}px`; el.style.left = `${r.left}px`; }
  }
  const item = (icon: IconName, label: string, to: string | (() => void)) => {
    const inner = <><Icon name={icon} size={18} />{label}</>;
    const close = () => menu.current?.hidePopover();
    return typeof to === "string" ? <a href={to} onClick={close}>{inner}</a> : <button type="button" onClick={() => { close(); to(); }}>{inner}</button>;
  };

  return (
    <>
      <button ref={button} type="button" className={top ? "topbar-face" : "item who"} popoverTarget={id} aria-expanded={open} aria-label={`Akun: ${name}`} title={narrow ? name : undefined}>
        {face}{!top && <><span className="item-label"><b>{name}</b><small>{role}</small></span><Icon name="chevronDown" size={16} /></>}
      </button>
      <div ref={menu} id={id} popover="auto" className="who-menu" onBeforeToggle={place} onToggle={(e) => setOpen(e.newState === "open")}>
        <p>{face}<span><b>{session.store_name}</b><small>{session.guest ? "Toko demo, tanpa akun" : session.email}</small></span></p>
        {!session.guest && item("user", "Akun dan password", "#/pengaturan/akun")}
        {item("mandate", "Pengaturan toko", "#/pengaturan")}
        {session.guest && item("refresh", "Kembalikan data contoh", onRefill)}
        <hr />
        {item("logout", "Keluar", onLeave)}
      </div>
    </>
  );
}

/** Huruf awal dua kata pertama; kata "Toko" dilewati karena hampir semua nama memakainya. */
function initials(store: string) {
  const words = store.split(/\s+/).filter(Boolean);
  const rest = words.length > 1 && /^toko$/i.test(words[0]) ? words.slice(1) : words;
  return rest.slice(0, 2).map((w) => [...w][0].toUpperCase()).join("");
}
