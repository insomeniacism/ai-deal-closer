import { useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import { Icon } from "./Icon";

type Option<T> = { value: T; label: string; note?: string };

/** Pilihan tunggal dengan daftar sendiri. Fokus tetap di tombol; daftarnya dibaca lewat aria-activedescendant. */
export function Select<T extends string | number>({ value, options, onChange, id, label, className = "" }: {
  value: T; options: Option<T>[]; onChange: (v: T) => void; id?: string; label?: string; className?: string;
}) {
  const list = useId();
  const button = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLUListElement>(null);
  const typed = useRef({ text: "", at: 0 });
  const [open, setOpen] = useState(false);
  const [on, setOn] = useState(0);
  const chosen = options.findIndex((o) => o.value === value);

  // Daftar tampil di lapisan paling atas supaya tidak terpotong panel, lalu ditempel ke tombolnya.
  useLayoutEffect(() => {
    if (!open) return;
    const el = menu.current!, r = button.current!.getBoundingClientRect(), gap = 6, edge = 12;
    el.showPopover();
    const below = innerHeight - r.bottom - gap - edge, above = r.top - gap - edge;
    const up = below < Math.min(el.scrollHeight, 220) && above > below;
    el.style.maxHeight = `${Math.min(320, up ? above : below)}px`;
    el.style.minWidth = `${r.width}px`;
    el.style.left = `${Math.max(edge, Math.min(r.left, innerWidth - el.offsetWidth - edge))}px`;
    el.style.top = `${up ? r.top - gap - el.offsetHeight : r.bottom + gap}px`;
    const away = (e: Event) => { if (!el.contains(e.target as Node)) setOpen(false); };
    addEventListener("scroll", away, true);
    addEventListener("resize", away);
    return () => { removeEventListener("scroll", away, true); removeEventListener("resize", away); };
  }, [open]);
  useEffect(() => { if (open) menu.current?.children[on]?.scrollIntoView({ block: "nearest" }); }, [open, on]);

  const show = () => { setOn(Math.max(chosen, 0)); setOpen(true); };
  const pick = (i: number) => { setOpen(false); if (options[i] && i !== chosen) onChange(options[i].value); };

  function key(e: KeyboardEvent) {
    const last = options.length - 1;
    const to = { ArrowDown: Math.min(on + 1, last), ArrowUp: Math.max(on - 1, 0), Home: 0, End: last }[e.key];
    if (e.key.length === 1 && e.key !== " " && !e.ctrlKey && !e.metaKey && !e.altKey) {
      // Ketik huruf awal untuk melompat ke pilihannya.
      const t = typed.current;
      t.text = (e.timeStamp - t.at < 700 ? t.text : "") + e.key.toLowerCase();
      t.at = e.timeStamp;
      const i = options.findIndex((o) => o.label.toLowerCase().startsWith(t.text));
      if (!open) setOpen(true);
      setOn(i >= 0 ? i : open ? on : Math.max(chosen, 0));
    } else if (!open) {
      if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return; // Enter dan spasi lewat klik biasa
      show();
    } else if (to !== undefined) setOn(to);
    else if (e.key === "Enter" || e.key === " ") pick(on);
    else if (e.key === "Escape") setOpen(false);
    else { if (e.key === "Tab") pick(on); return; }
    e.preventDefault();
  }

  return (
    <>
      <button
        ref={button} id={id} type="button" role="combobox" className={`select ${className}`} aria-label={label}
        aria-haspopup="listbox" aria-expanded={open} aria-controls={open ? list : undefined} aria-activedescendant={open ? `${list}-${on}` : undefined}
        onClick={(e) => { e.currentTarget.focus(); if (open) setOpen(false); else show(); }} onKeyDown={key} onBlur={() => setOpen(false)}
      >
        <span>{options[chosen]?.label}</span><Icon name="chevronDown" size={16} />
      </button>
      {open && (
        <ul ref={menu} id={list} role="listbox" popover="manual" className="select-list" onMouseDown={(e) => e.preventDefault()}>
          {options.map((o, i) => (
            // preventDefault: tanpa ini, <label> pembungkus akan menekan tombolnya lagi.
            <li key={o.value} id={`${list}-${i}`} role="option" aria-selected={i === chosen} className={i === on ? "is-on" : ""}
              onPointerMove={() => setOn(i)} onClick={(e) => { e.preventDefault(); pick(i); }}>
              <span>{o.label}{o.note && <small>{o.note}</small>}</span>{i === chosen && <Icon name="check" size={16} />}
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
