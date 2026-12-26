import { useLayoutEffect, useRef } from "react";

/**
 * Kartu yang pindah tempat bergeser ke posisi barunya, jadi deal yang naik tahap
 * terlihat berjalan antarkolom. Anak yang ikut harus punya atribut data-flip.
 */
export function useFlip<T extends HTMLElement>() {
  const box = useRef<T>(null);
  const before = useRef<{ width: number; at: Map<string, [number, number]> }>(undefined);
  useLayoutEffect(() => {
    if (!box.current) return;
    const width = box.current.offsetWidth;
    const at = new Map<string, [number, number]>();
    const old = before.current;
    const still = old?.width !== width || matchMedia("(prefers-reduced-motion: reduce)").matches;
    for (const el of box.current.querySelectorAll<HTMLElement>("[data-flip]")) {
      const key = el.dataset.flip!;
      const now: [number, number] = [el.offsetLeft, el.offsetTop]; // tidak terpengaruh gulir dan animasi
      at.set(key, now);
      if (still) continue;
      const from = old.at.get(key);
      if (!from) el.animate([{ opacity: 0, transform: "translateY(-8px)" }, {}], { duration: 300, easing: "ease-out" });
      else if (from[0] !== now[0] || from[1] !== now[1]) {
        el.animate([{ transform: `translate(${from[0] - now[0]}px, ${from[1] - now[1]}px)` }, {}], { duration: 550, easing: "cubic-bezier(.22, 1, .36, 1)" });
      }
    }
    before.current = { width, at };
  });
  return box;
}
