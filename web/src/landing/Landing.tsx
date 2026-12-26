import { useEffect, useState } from "react";
import { action, nav } from "./content";
import { Cases, Changes, Closing, Connect, Faq, Features, Hero, Channels, More, Position, Roles, Scenario, Security, Statement, Stats, Steps } from "./sections";
import { Brand, Button } from "../ui/ui";
import "./landing.css";

export type LandingProps = { busy: boolean; onDemo: () => void; onLogin: () => void };

export function Landing(props: LandingProps) {
  return (
    <div className="ui landing" id="top">
      <Nav {...props} />
      <main>
        <Hero {...props} />
        <Channels />
        <Steps />
        <Statement />
        <Stats />
        <Features />
        <Connect />
        <Roles />
        <Changes {...props} />
        <Security />
        <Position {...props} />
        <More {...props} />
        <Scenario {...props} />
        <Cases />
        <Faq />
        <Closing {...props} />
      </main>
    </div>
  );
}

function Nav({ busy, onDemo, onLogin }: LandingProps) {
  const [open, setOpen] = useState(false);
  const close = () => setOpen(false);

  useEffect(() => {
    if (!open) return;
    const key = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    const wide = matchMedia("(min-width: 1200px)");
    const resize = () => wide.matches && setOpen(false);
    document.documentElement.classList.add("no-scroll");
    addEventListener("keydown", key);
    wide.addEventListener("change", resize);
    return () => {
      document.documentElement.classList.remove("no-scroll");
      removeEventListener("keydown", key);
      wide.removeEventListener("change", resize);
    };
  }, [open]);

  return (
    <header className="nav">
      <div className="wrap nav-row">
        <a href="#top" className="nav-logo" onClick={close}><Brand /></a>
        <nav className="nav-links t-xsm" aria-label="Utama">
          {nav.map((l) => <div key={l.href} className="nav-item"><a href={l.href} className="nav-link">{l.label}</a></div>)}
        </nav>
        <div className="nav-side">
          <button type="button" onClick={onLogin} className="nav-login t-xsm">{action.login}<span className="key" aria-hidden="true"><span>L</span></span></button>
          <Button tone="dark" onClick={onDemo} disabled={busy}>{busy ? action.busy : action.demo}</Button>
          <button type="button" className={`burger ${open ? "is-open" : ""}`} aria-expanded={open} aria-controls="menu" aria-label={open ? "Tutup menu" : "Buka menu"} onClick={() => setOpen(!open)}><i /><i /></button>
        </div>
      </div>
      <div id="menu" className={`menu ${open ? "is-open" : ""}`} inert={!open}>
        {nav.map((l) => <a key={l.href} href={l.href} className="menu-link" onClick={close}>{l.label}</a>)}
        <button type="button" className="menu-link" onClick={() => { close(); onLogin(); }}>{action.owner}</button>
      </div>
    </header>
  );
}
