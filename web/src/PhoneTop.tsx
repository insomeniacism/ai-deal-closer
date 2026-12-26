import { useEffect, useRef, useState, type PointerEvent } from "react";
import type { Message } from "./api";
import { clock } from "./Talk";
import { Icon, type IconName } from "./ui/Icon";
import { Mark } from "./ui/ui";

export type Phone = { plane: boolean; fast: boolean; lamp: boolean; dark: boolean; light: number };
export const phone: Phone = { plane: false, fast: true, lamp: false, dark: false, light: 100 };

const day = new Intl.DateTimeFormat("id-ID", { weekday: "long", day: "numeric", month: "long" });
const switches: { key: "plane" | "fast" | "lamp" | "dark"; icon: IconName; name: string }[] = [
  { key: "fast", icon: "zap", name: "5G" }, { key: "plane", icon: "plane", name: "Pesawat" },
  { key: "lamp", icon: "flashlight", name: "Senter" }, { key: "dark", icon: "moon", name: "Mode gelap" },
];

/** Bilah status HP. Kejutan kecil: bisa ditarik ke bawah, dan semua tombol di baliknya berfungsi. */
export function PhoneTop({ hp, onChange, last, store }: { hp: Phone; onChange: (hp: Phone) => void; last?: Message; store: string }) {
  const [now, setNow] = useState(Date.now);
  const [open, setOpen] = useState(false);
  const [pull, setPull] = useState<number | null>(null); // 0 tertutup, 1 terbuka penuh, null tidak sedang ditarik
  const drag = useRef({ y: 0, moved: false, speed: 0, at: 0, last: 0 });
  const shade = useRef<HTMLDivElement>(null);
  const bar = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 10_000);
    return () => clearInterval(timer);
  }, []);
  const set = (to: boolean) => { setOpen(to); if (!to && shade.current?.contains(document.activeElement)) bar.current?.focus(); };

  const hold = {
    onPointerDown(e: PointerEvent<HTMLElement>) {
      if (e.button !== 0 || (e.currentTarget === shade.current && (e.target as Element).closest("button, input"))) return;
      e.currentTarget.setPointerCapture(e.pointerId);
      drag.current = { y: e.clientY, moved: false, speed: 0, at: e.timeStamp, last: e.clientY };
      setPull(open ? 1 : 0);
    },
    onPointerMove(e: PointerEvent<HTMLElement>) {
      const d = drag.current;
      if (pull === null) return;
      if (Math.abs(e.clientY - d.y) > 5) d.moved = true;
      d.speed = (e.clientY - d.last) / Math.max(1, e.timeStamp - d.at);
      d.last = e.clientY; d.at = e.timeStamp;
      setPull(Math.min(1, Math.max(0, (open ? 1 : 0) + (e.clientY - d.y) / shade.current!.offsetHeight)));
    },
    onPointerUp() {
      const d = drag.current;
      if (pull === null) return;
      setPull(null);
      // Sentakan cepat ikut arahnya; tarikan pelan ikut posisi terakhir. Ketukan membalik keadaan.
      set(!d.moved ? !open : Math.abs(d.speed) > 0.4 ? d.speed > 0 : pull > (open ? 0.75 : 0.25));
    },
    onPointerCancel() { setPull(null); },
  };

  return (
    <>
      <button ref={bar} type="button" className="phone-bar" aria-label="Panel HP" aria-expanded={open} {...hold} onClick={(e) => { if (e.detail === 0) set(!open); }}>
        <span>{clock.format(now)}</span>
        <span className="phone-net">{hp.plane ? <Icon name="plane" size={15} /> : <><i /><i /><i /><i /><b>{hp.fast ? "5G" : "H+"}</b></>}<em>67</em></span>
      </button>
      <div ref={shade} className={`phone-shade ${open ? "is-open" : ""} ${pull !== null ? "is-held" : ""}`} style={pull === null ? undefined : { translate: `0 ${(pull - 1) * 100}%` }}
        inert={!open} {...hold} onKeyDown={(e) => { if (e.key === "Escape") set(false); }}>
        <p className="shade-clock">{clock.format(now)}<small>{day.format(now)}</small></p>
        <div className="shade-switches">
          {switches.map(({ key, icon, name }) => (
            <button key={key} type="button" aria-pressed={hp[key]} onClick={() => onChange({ ...hp, [key]: !hp[key] })}><Icon name={icon} size={20} />{name}</button>
          ))}
        </div>
        <label className="shade-light"><Icon name="sun" size={20} /><span className="sr-only">Kecerahan layar</span>
          <input type="range" min={30} max={100} value={hp.light} style={{ backgroundSize: `${((hp.light - 30) / 70) * 100}% 100%` }} onChange={(e) => onChange({ ...hp, light: Number(e.target.value) })} />
        </label>
        <p className="shade-card"><b>Baterai 67%</b>Masih banyak, lanjut saja menawarnya.</p>
        {last && (
          <button type="button" className="shade-card" onClick={() => set(false)}>
            <span className="phone-shop"><Mark size={18} still /></span>
            <span><b>{store}</b><span className="shade-text">{last.text}</span></span>
          </button>
        )}
        <i className="shade-grip" />
      </div>
    </>
  );
}
