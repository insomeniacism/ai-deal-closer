import { useRef, type ReactNode } from "react";
import type { Item, Point } from "./content";
import { Icon, type IconName } from "./Icon";
import { useInView } from "./hooks";

/** Tombol dengan teks yang bergulir ke atas saat disentuh kursor. */
export function Button({ tone, href, onClick, disabled, type = "button", icon, className = "", children }: {
  tone: "mint" | "light" | "navy" | "dark"; href?: string; onClick?: () => void; disabled?: boolean;
  type?: "button" | "submit"; icon?: ReactNode; className?: string; children: string;
}) {
  const inner = <>{icon}<span className="roll" data-text={children}><span>{children}</span></span></>;
  const cls = `btn btn-${tone} ${className}`;
  return href ? <a className={cls} href={href}>{inner}</a> : <button type={type} className={cls} onClick={onClick} disabled={disabled}>{inner}</button>;
}

export function ArrowLink({ href, label, className = "" }: { href: string; label: string; className?: string }) {
  return <a className={`arrow-link t-sm ${className}`} href={href}>{label}<Icon name="arrowUpRight" size={14} stroke={3} /></a>;
}

/** Rak dengan satu unit terjanji, sama dengan public/icon.svg. */
export function Mark({ size }: { size: number }) {
  return <svg width={size} height={size} viewBox="0 0 20 15" aria-hidden="true"><path d="M0 0h20v4H0z" fill="currentColor" /><path d="M0 8h13v7H0z" fill="var(--mark, currentColor)" /></svg>;
}

export function Brand() {
  return <span className="brand"><Mark size={20} />AI Deal Closer</span>;
}

export function Shimmer({ children }: { children: ReactNode }) {
  return <span className="shimmer">{children}</span>;
}

export function Reveal({ children, delay = 0 }: { children: ReactNode; delay?: number }) {
  const ref = useRef<HTMLDivElement>(null);
  const seen = useInView(ref, { once: true, amount: 0.3 });
  return <div ref={ref} className={`reveal ${seen ? "is-in" : ""}`} style={{ transitionDelay: `${delay}s` }}>{children}</div>;
}

export function Heading({ eyebrow, title, text, className = "" }: { eyebrow: string; title: string; text?: string; className?: string }) {
  return (
    <div className={`heading ${className}`}>
      <Reveal><p className="eyebrow">{eyebrow}</p></Reveal>
      <Reveal delay={0.1}><h2 className="t-xl">{title}</h2></Reveal>
      {text && <Reveal delay={0.2}><p className="t-md muted heading-text">{text}</p></Reveal>}
    </div>
  );
}

export function CheckList({ items, accent = false }: { items: Item[]; accent?: boolean }) {
  return (
    <ul className={`checks t-sm ${accent ? "accent" : ""}`}>
      {items.map((it) => (
        <li key={it.text}>
          <Icon name="check" size={16} stroke={3} />
          <span>{it.text}</span>
          {it.tip && (
            <button type="button" className="tip" aria-label={it.tip}>
              <Icon name="info" size={14} stroke={3} />
              <span className="tip-box t-xs" aria-hidden="true">{it.tip}</span>
            </button>
          )}
        </li>
      ))}
    </ul>
  );
}

export function Points({ items }: { items: Point[] }) {
  return (
    <div className="points">
      {items.map((p) => (
        <div key={p.title}><h3 className="t-sm"><Icon name={p.icon} size={14} stroke={2.5} />{p.title}</h3><p className="t-xsm">{p.text}</p></div>
      ))}
    </div>
  );
}

export function Stat({ value, label }: { value: string; label: string }) {
  return <div className="stat"><p className="t-xl">{value}</p><p className="stat-label t-sm muted">{label}</p></div>;
}

/** Isi lipatan dengan tinggi yang dianimasikan. */
export function Fold({ open, id, children }: { open: boolean; id: string; children: ReactNode }) {
  return <div id={id} className={`fold ${open ? "is-open" : ""}`} inert={!open}><div>{children}</div></div>;
}

export function IconDisc({ name }: { name: IconName }) {
  return <span className="disc"><Icon name={name} size={16} stroke={2.25} /></span>;
}
