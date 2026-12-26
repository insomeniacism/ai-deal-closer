import { useRef, type ReactNode } from "react";
import type { Item, Point } from "./content";
import { Icon, type IconName } from "../ui/Icon";
import { useInView } from "./hooks";

export function ArrowLink({ href, label, className = "" }: { href: string; label: string; className?: string }) {
  return <a className={`arrow-link t-sm ${className}`} href={href}>{label}<Icon name="arrowUpRight" size={14} stroke={3} /></a>;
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
        <div key={p.title} className={p.more && "is-wide"}><h3 className="t-sm">{[p, ...p.more ?? []].map((n) => <span key={n.title}><Icon name={n.icon} size={14} />{n.title}</span>)}</h3><p className="t-xsm">{p.text}</p></div>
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
