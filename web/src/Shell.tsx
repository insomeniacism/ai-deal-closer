import { useState, type ReactNode } from "react";
import type { Session, State } from "./api";
import { stageName, stages, type Deal } from "./deals";
import { channelName } from "./format";
import { ChannelIcon, Icon, type IconName } from "./ui/Icon";
import { Mark } from "./ui/ui";

export type Page = "" | "deal" | "chat" | "produk" | "beli" | "pengaturan";

const NARROW = "menu-ringkas";

/** Kerangka setelah masuk: menu samping di layar lebar, tab bawah di HP. */
export function Shell({ session, state, deals, page, stage, onLeave, children }: {
  session: Session; state: State; deals: Deal[]; page: Page; stage?: string; onLeave: () => void; children: ReactNode;
}) {
  const [narrow, setNarrow] = useState(() => localStorage.getItem(NARROW) === "1");
  const toggle = () => { localStorage.setItem(NARROW, narrow ? "0" : "1"); setNarrow(!narrow); };
  const waiting = deals.filter((d) => d.stage === "owner").length;
  const badge = waiting > 0 && <b className="badge" aria-label={`${waiting} menunggu Anda`}>{waiting}</b>;

  // `tab`: daftar tahap tidak tampil, jadi menu Deal sendiri yang ditandai.
  const link = (to: Page, icon: IconName, label: string, extra?: ReactNode, tab = narrow) => (
    <a href={`#/${to}`} className="item" title={narrow ? label : undefined} aria-current={page === to && (tab || !stage) ? "page" : undefined}>
      <Icon name={icon} size={18} /><span className="item-label">{label}</span>{extra}
    </a>
  );
  const channels = [...new Set(state.channels.map((c) => c.channel))];

  return (
    <div className={narrow ? "ui app is-narrow" : "ui app"}>
      <aside className="side">
        <div className="side-head">
          <a href="#/pengaturan" className="store" title={narrow ? session.store_name : undefined}>
            <span className="store-mark"><Mark size={18} /></span>
            <span className="item-label"><b>{session.store_name}</b><small>AI Deal Closer</small></span>
          </a>
        </div>

        <nav aria-label="Utama" className="side-nav">
          {link("", "dashboard", "Ringkasan")}
          {link("deal", "coins", "Deal", badge)}
          <ul className="track" aria-label="Deal menurut tahap">
            {stages.map((s) => {
              const n = deals.filter((d) => d.stage === s).length;
              return (
                <li key={s} className={`is-${s}${n ? "" : " is-empty"}`}>
                  <a href={`#/deal/${s}`} aria-current={page === "deal" && stage === s ? "page" : undefined}>{stageName[s]}<span>{n}</span></a>
                </li>
              );
            })}
          </ul>
          {link("chat", "chat", "Chat")}
          <h2 className="side-group">Toko</h2>
          {link("produk", "package", "Produk")}
          {link("pengaturan", "mandate", "Pengaturan")}
          {session.simulated && (
            <>
              <h2 className="side-group">Uji coba</h2>
              {link("beli", "phone", "Coba jadi buyer")}
            </>
          )}
        </nav>

        <div className="side-foot">
          {channels.length > 0 && (
            <p className="side-channels" title={channels.map(channelName).join(", ")}>
              <span>{channels.map((c) => <ChannelIcon key={c} channel={c} size={14} />)}</span>
              <small>{session.simulated ? "Kanal simulasi" : "Kanal terhubung"}</small>
            </p>
          )}
          <button className="item" onClick={toggle} aria-expanded={!narrow} title={narrow ? "Lebarkan menu" : undefined}>
            <Icon name="panel" size={18} /><span className="item-label">Kecilkan menu</span>
          </button>
          <button className="item" onClick={onLeave} title={narrow ? "Keluar" : undefined}>
            <Icon name="logout" size={18} /><span className="item-label">Keluar</span>
          </button>
        </div>
      </aside>

      <header className="topbar"><Mark size={18} /><b>{session.store_name}</b></header>
      {children}

      <nav aria-label="Utama" className="tabs">
        {link("", "dashboard", "Ringkasan")}
        {link("deal", "coins", "Deal", badge, true)}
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
