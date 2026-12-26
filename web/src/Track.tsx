import type { CSSProperties } from "react";
import { stageName, stages, type Deal } from "./deals";

const ROW = 34; // tinggi satu tahap, sama dengan --row di dashboard.css
const TOP = 10; // jarak dari ikon Deal ke atas daftar
const X = 21;   // garis tengah ikon menu
const BEND = 7; // sejauh ini jalurnya berbelok ke tahap yang butuh owner

/**
 * Jalur dari ikon Deal menembus tiap tahap. Jalurnya lurus selama agen bekerja
 * sendiri, dan berbelok ke "Menunggu Anda" begitu ada deal yang butuh owner.
 */
export function Track({ deals, current, narrow }: { deals: Deal[]; current?: string; narrow: boolean }) {
  const stops = stages.map((s) => {
    const n = deals.filter((d) => d.stage === s).length;
    return { s, n, x: s === "owner" && n > 0 ? X + BEND : X };
  });
  let [x, y] = [X, 0];
  let d = `M${x} ${y}`;
  stops.forEach((stop, i) => {
    const to = TOP + ROW * (i + 0.5);
    const mid = (y + to) / 2;
    d += ` C${x} ${mid} ${stop.x} ${mid} ${stop.x} ${to}`;
    [x, y] = [stop.x, to];
  });
  const path = { d: `path("${d}")` } as CSSProperties; // lewat CSS supaya belokannya bisa dianimasikan
  const at = stops.findIndex((stop) => stop.s === current) + 1;

  return (
    <div className="track" style={{ "--at": at } as CSSProperties}>
      <svg width={40} height={TOP + ROW * stops.length} aria-hidden="true"><path d={d} style={path} /></svg>
      <svg width={40} height={TOP + ROW * stops.length} aria-hidden="true" className="track-lit"><path d={d} style={path} /></svg>
      <ul aria-label="Deal menurut tahap">
        {stops.map(({ s, n, x }) => (
          <li key={s} className={`is-${s}${n ? "" : " is-empty"}`}>
            <a href={`#/deal/${s}`} title={narrow ? `${stageName[s]}: ${n}` : undefined} aria-current={current === s ? "page" : undefined}>
              <span className="node" style={{ left: x }} aria-hidden="true" />
              <span className="track-name">{stageName[s]}</span><span key={n} className="count">{n}</span>
            </a>
          </li>
        ))}
      </ul>
    </div>
  );
}
