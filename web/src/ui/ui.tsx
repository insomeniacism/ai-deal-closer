import { useEffect, useId, useRef } from "react";
import type { ReactNode } from "react";
import "./base.css";

/** Tombol dengan teks yang bergulir ke atas saat disentuh kursor. */
export function Button({ tone, href, onClick, disabled, type = "button", icon, className = "", children }: {
  tone: "mint" | "light" | "navy" | "dark"; href?: string; onClick?: () => void; disabled?: boolean;
  type?: "button" | "submit"; icon?: ReactNode; className?: string; children: string;
}) {
  const inner = <>{icon}<span className="roll" data-text={children}><span>{children}</span></span></>;
  const cls = `btn btn-${tone} ${className}`;
  return href ? <a className={cls} href={href}>{inner}</a> : <button type={type} className={cls} onClick={onClick} disabled={disabled}>{inner}</button>;
}

/** Dua tangan saling menggenggam, sama dengan public/icon.svg. */
export function Mark({ size, still = false }: { size: number; still?: boolean }) {
  const id = useId();
  const svg = useRef<SVGSVGElement>(null);
  // Saat tautan atau logonya disentuh kursor, kedua tangan lepas lalu menggenggam lagi. Selalu diselesaikan sampai akhir.
  useEffect(() => {
    const el = svg.current!;
    if (still) return;
    const host = el.closest("a") ?? el;
    const start = () => el.classList.add("is-grip");
    const end = (e: AnimationEvent) => { if (e.animationName === "grip-late") el.classList.remove("is-grip"); };
    host.addEventListener("pointerenter", start);
    el.addEventListener("animationend", end);
    return () => { host.removeEventListener("pointerenter", start); el.removeEventListener("animationend", end); };
  }, [still]);
  const line = { fill: "none", strokeWidth: 9, strokeLinecap: "round" } as const;
  return (
    <svg ref={svg} width={size} height={size} viewBox="7 6 50 50" aria-hidden="true">
      <mask id={id} maskUnits="userSpaceOnUse" x="0" y="0" width="64" height="64"><path d="M0 0h64v64H0z" fill="#fff" /><path d="M32 31a9.5 9.5 0 0 1 19 0a19 19 0 0 1-19 19" {...line} stroke="#000" strokeWidth={16} pathLength={1} /></mask>
      <path d="M32 31a9.5 9.5 0 0 1-19 0a19 19 0 0 1 34-11.6" {...line} stroke="currentColor" pathLength={1} mask={`url(#${id})`} />
      <path d="M32 31a9.5 9.5 0 0 1 19 0a19 19 0 0 1-19 19H14" {...line} stroke="var(--mark, currentColor)" pathLength={1} />
    </svg>
  );
}

export function Brand() {
  return <span className="brand"><Mark size={24} />Dealora</span>;
}
