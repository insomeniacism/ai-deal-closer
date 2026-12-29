import { useEffect, useLayoutEffect, useRef } from "react";

/** Mengejar target secepat mungkin tanpa kelewat, jadi geraknya halus dan tidak memantul. */
class Follow {
    v = 0;
    constructor(public x: number, private speed: number) {}
    step(target: number, dt: number) {
        const gap = this.x - target, push = this.v + this.speed * gap, fade = Math.exp(-this.speed * dt);
        this.x = target + (gap + push * dt) * fade;
        this.v = (this.v - this.speed * push * dt) * fade;
    }
    calm(target: number) {
        if (Math.abs(target - this.x) > 0.0008 || Math.abs(this.v) > 0.008) return false;
        this.x = target;
        this.v = 0;
        return true;
    }
}

const clamp = (x: number, lo = 0, hi = 1) => Math.min(hi, Math.max(lo, x));
const n = (x: number) => x.toFixed(1);

/** Gerak dengan pojok yang tertinggal: `body` mengejar tujuan, `corner` mengejar `body`. */
function useStretch(el: React.RefObject<HTMLElement | null>, goal: () => number, paint: (body: number, hold: number, w: number, h: number) => void) {
    const wake = useRef(() => {});
    const latest = useRef({ goal, paint });
    useLayoutEffect(() => { latest.current = { goal, paint }; });
    useLayoutEffect(() => {
        const node = el.current!, still = matchMedia("(prefers-reduced-motion: reduce)").matches;
        const body = new Follow(latest.current.goal(), 13), corner = new Follow(body.x, 11);
        // Ukuran dibaca hanya saat berubah supaya tiap frame tidak memaksa tata letak dihitung ulang.
        let w = node.offsetWidth, h = node.offsetHeight, raf = 0, last = 0;
        const draw = () => latest.current.paint(body.x, clamp(body.x - corner.x), w, h);
        const tick = (now: number) => {
            const dt = last ? clamp((now - last) / 1000, 0.001, 0.1) : 1 / 60, to = latest.current.goal();
            last = now;
            if (still) body.x = corner.x = to;
            else { body.step(to, dt); corner.step(body.x, dt); }
            const done = body.calm(to) && corner.calm(to);
            draw();
            raf = done ? 0 : requestAnimationFrame(tick);
            if (done) last = 0;
        };
        const start = () => { if (!raf) raf = requestAnimationFrame(tick); };
        const ro = new ResizeObserver(() => {
            if (w === node.offsetWidth && h === node.offsetHeight) return;
            w = node.offsetWidth;
            h = node.offsetHeight;
            draw();
        });
        draw();
        ro.observe(node);
        addEventListener("scroll", start, { passive: true });
        wake.current = start;
        return () => { cancelAnimationFrame(raf); ro.disconnect(); removeEventListener("scroll", start); };
    }, [el]);
    return wake;
}

/**
 * Satu pojok, dari sisi tegak ke sisi datar. Tanpa tarikan bentuknya busur biasa;
 * saat tertahan, ujungnya memanjang ke (dx, dy) dengan lekuk halus di kedua sisinya.
 * spread dan rise: panjang lekuk di sisi datar dan sisi tegak.
 * sx, sy: arah pojok (-1 kiri atau atas, 1 kanan atau bawah).
 */
function corner(x: number, y: number, sx: number, sy: number, rad: number, dx: number, dy: number, spread: number, rise: number) {
    const tip = [x - sx * rad * 0.293 + dx, y - sy * rad * 0.293 + dy];
    const grip = rad * 0.265, a = [x, y - sy * (rad + rise)], b = [x - sx * (rad + spread), y];
    return {
        a, b,
        // Dari sisi tegak ke sisi datar.
        out: `C${n(x)} ${n(a[1] + sy * (grip + rise * 0.6))} ${n(tip[0] + sx * grip * 0.707)} ${n(tip[1] - sy * grip * 0.707)} ${n(tip[0])} ${n(tip[1])}`
            + `C${n(tip[0] - sx * grip * 0.707)} ${n(tip[1] + sy * grip * 0.707)} ${n(b[0] + sx * (grip + spread * 0.6))} ${n(y)} ${n(b[0])} ${n(y)}`,
        // Dari sisi datar ke sisi tegak.
        in: `C${n(b[0] + sx * (grip + spread * 0.6))} ${n(y)} ${n(tip[0] - sx * grip * 0.707)} ${n(tip[1] + sy * grip * 0.707)} ${n(tip[0])} ${n(tip[1])}`
            + `C${n(tip[0] + sx * grip * 0.707)} ${n(tip[1] - sy * grip * 0.707)} ${n(x)} ${n(a[1] + sy * (grip + rise * 0.6))} ${n(x)} ${n(a[1])}`,
    };
}

const gutter = (w: number) => (w < 810 ? 8 : w < 1200 ? 16 : 32);
/** Sejauh apa pojok boleh tertarik, supaya di layar lebar tidak jadi terlalu panjang. */
const PULL = 34;

/** Navbar selebar layar yang melepaskan diri jadi pil; pojok atasnya sempat tertahan di pojok layar. */
export function useStretchNav(open: boolean) {
    const nav = useRef<HTMLElement>(null);
    const skin = useRef<SVGPathElement>(null);
    const wake = useStretch(nav, () => +(scrollY > 24 || open), (q, hold, w) => {
        const gap = Math.max(gutter(w) + 8, (w - 1320) / 2), top = w < 1200 ? 12 : 16;
        const l = gap * q, r = w - l, t = top * q, b = 64 + (top - 8) * q, rad = Math.min(28 * clamp(q * 1.4), (b - t) / 2);
        const dx = Math.min(gap, PULL) * hold, dy = top * 0.6 * hold, spread = 190 * hold;
        const rise = Math.min(b - t - rad * 2, 16 * hold);
        const tl = corner(l, t, -1, -1, rad, -dx, -dy, spread, rise), tr = corner(r, t, 1, -1, rad, dx, -dy, spread, rise);
        const br = corner(r, b, 1, 1, rad, 0, 0, 0, 0), bl = corner(l, b, -1, 1, rad, 0, 0, 0, 0);
        skin.current!.setAttribute("d", `M${n(tl.b[0])} ${n(t)}H${n(tr.b[0])}${tr.in}V${n(br.a[1])}${br.out}H${n(bl.b[0])}${bl.in}V${n(tl.a[1])}${tl.out}Z`);
        nav.current!.style.setProperty("--q", q.toFixed(4));
    });
    useEffect(() => wake.current(), [open, wake]);
    return { nav, skin };
}

/** Hero selebar layar yang menyusut jadi kartu; pojok bawahnya sempat tertahan di tepi layar. */
export function useStretchHero() {
    const ref = useRef<HTMLDivElement>(null);
    useStretch(ref, () => clamp(scrollY / 320), (p, hold, w, h) => {
        const gap = Math.max(gutter(w), w / 2 - 668) + 8;
        const l = gap * p, r = w - l, b = h - 8 * p, rad = 16 * p;
        const dx = Math.min(gap, PULL) * hold, dy = 8 * hold, spread = 300 * hold;
        const tl = corner(l, 0, -1, -1, rad, 0, 0, 0, 0), tr = corner(r, 0, 1, -1, rad, 0, 0, 0, 0);
        const br = corner(r, b, 1, 1, rad, dx, dy, spread, spread), bl = corner(l, b, -1, 1, rad, -dx, dy, spread, spread);
        ref.current!.style.clipPath = `path("M${n(tl.b[0])} 0H${n(tr.b[0])}${tr.in}V${n(br.a[1])}${br.out}H${n(bl.b[0])}${bl.in}V${n(tl.a[1])}${tl.out}Z")`;
    });
    return ref;
}
