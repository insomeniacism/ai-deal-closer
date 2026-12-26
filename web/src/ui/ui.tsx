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

/** Rak dengan satu unit terjanji, sama dengan public/icon.svg. */
export function Mark({ size }: { size: number }) {
  return <svg width={size} height={size} viewBox="0 0 20 15" aria-hidden="true"><path d="M0 0h20v4H0z" fill="currentColor" /><path d="M0 8h13v7H0z" fill="var(--mark, currentColor)" /></svg>;
}

export function Brand() {
  return <span className="brand"><Mark size={20} />AI Deal Closer</span>;
}
