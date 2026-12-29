import { useState, type ReactNode } from "react";
import type { Session, State } from "./api";
import { needsYou, type Deal } from "./deals";
import { channelName } from "./format";
import { Profile } from "./Profile";
import { Track } from "./Track";
import { ChannelIcon, Icon, type IconName } from "./ui/Icon";
import { Mark } from "./ui/ui";

export type Page = "" | "deal" | "chat" | "penjualan" | "produk" | "beli" | "invoice" | "kanal" | "pengaturan";

const NARROW = "menu-ringkas";

/** Kerangka setelah masuk: menu samping di layar lebar, tab bawah di HP. */
export function Shell({ session, state, deals, page, stage, onRefill, onLeave, children }: {
  session: Session; state: State; deals: Deal[]; page: Page; stage?: string; onRefill: () => void; onLeave: () => void; children: ReactNode;
}) {
  const [narrow, setNarrow] = useState(() => localStorage.getItem(NARROW) === "1");
  const toggle = () => { localStorage.setItem(NARROW, narrow ? "0" : "1"); setNarrow(!narrow); };
  const waiting = deals.filter(needsYou).length;
  const flag = waiting > 0 && <span className="flag" role="img" aria-label={`${waiting} menunggu Anda`} />;

  // `tab`: di tab bawah daftar tahap tidak tampil, jadi menu Deal sendiri yang ditandai.
  const link = (to: Page, icon: IconName, label: string, extra?: ReactNode, tab = false) => (
    <a href={`#/${to}`} className="item" title={narrow ? label : undefined} aria-current={page === to && (tab || !stage) ? "page" : undefined}>
      <Icon name={icon} size={18} /><span className="item-label">{label}</span>{extra}
    </a>
  );
  // Toko demo menampilkan kanal contohnya; toko owner hanya yang sudah tersambung.
  const live = state.accounts.map((a) => a.channel);
  const channels = live.length || !session.guest ? live : ["whatsapp", ...new Set(state.channels.map((c) => c.channel).filter((c) => c !== "whatsapp"))];
  const trouble = state.accounts.some((a) => a.error);

  return (
    <div className={narrow ? "ui app is-narrow" : "ui app"}>
      <aside className="side">
        <div className="side-head">
          <a href="#/pengaturan" className="store" title={narrow ? session.store_name : undefined}>
            <span className="store-mark"><Mark size={24} /></span>
            <span className="item-label"><b>{session.store_name}</b><small>Dealora</small></span>
          </a>
        </div>

        <nav aria-label="Utama" className="side-nav">
          {link("", "dashboard", "Ringkasan")}
          {link("deal", "coins", "Deal")}
          <Track deals={deals} current={page === "deal" ? stage : undefined} narrow={narrow} />
          {link("chat", "chat", "Chat")}
          {link("penjualan", "chart", "Penjualan")}
          <h2 className="side-group">Toko</h2>
          {link("produk", "package", "Produk")}
          {link("invoice", "receipt", "Invoice")}
          {link("kanal", "webhook", "Kanal", trouble && <b className="badge is-alert" aria-label="Ada masalah">!</b>)}
          {link("pengaturan", "mandate", "Pengaturan")}
        </nav>

        <div className="side-foot">
          {channels.length > 0 && (
            <p className="side-channels" title={channels.map(channelName).join(", ")}>
              <span>{channels.map((c) => <ChannelIcon key={c} channel={c} size={14} />)}</span>
              <small>{live.length ? "Terhubung" : "Simulasi"}</small>
            </p>
          )}
          {session.simulated && link("beli", "phone", "Tes agen")}
          <button className="item" onClick={toggle} aria-expanded={!narrow} title={narrow ? "Lebarkan menu" : undefined}>
            <Icon name="panel" size={18} /><span className="item-label">Kecilkan menu</span>
          </button>
          <Profile session={session} narrow={narrow} onRefill={onRefill} onLeave={onLeave} />
        </div>
      </aside>

      <header className="topbar"><Mark size={24} /><b>{session.store_name}</b><Profile top session={session} onRefill={onRefill} onLeave={onLeave} /></header>
      {children}

      <nav aria-label="Utama" className="tabs">
        {link("", "dashboard", "Ringkasan")}
        {link("deal", "coins", "Deal", flag, true)}
        {link("chat", "chat", "Chat")}
        {link("produk", "package", "Produk")}
        {link("pengaturan", "mandate", "Pengaturan")}
      </nav>
    </div>
  );
}

/** Kepala halaman: judul di kiri, tindakan di kanan. */
export function Head({ title, text, children }: { title: string; text?: ReactNode; children?: ReactNode }) {
  return (
    <header className="head">
      <div><h1 className="t-xl">{title}</h1>{text && <p className="muted">{text}</p>}</div>
      {children}
    </header>
  );
}
