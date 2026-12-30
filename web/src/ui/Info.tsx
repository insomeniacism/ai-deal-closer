import { useId, useRef, type ToggleEvent } from "react";
import { Icon } from "./Icon";

/** Tombol "i" yang membuka penjelasan singkat. Bisa diklik, disentuh, atau dibuka dengan keyboard. */
export function Info({ label, text }: { label: string; text: string }) {
  const id = useId();
  const button = useRef<HTMLButtonElement>(null);

  // Ada di lapisan teratas browser: Esc dan klik di luar menutupnya sendiri.
  function place(e: ToggleEvent<HTMLSpanElement>) {
    if (e.newState !== "open") return;
    const r = button.current!.getBoundingClientRect(), el = e.currentTarget;
    const width = Math.min(280, innerWidth - 24);
    el.style.width = `${width}px`;
    el.style.left = `${Math.max(12, Math.min(r.left - 12, innerWidth - width - 12))}px`;
    const below = innerHeight - r.bottom > 160;
    el.style.top = below ? `${r.bottom + 6}px` : "auto";
    el.style.bottom = below ? "auto" : `${innerHeight - r.top + 6}px`;
  }
  return (
    <>
      <button ref={button} type="button" className="info" popoverTarget={id} aria-label={label}><Icon name="info" size={16} /></button>
      <span id={id} popover="auto" className="info-text" onBeforeToggle={place}>{text}</span>
    </>
  );
}
