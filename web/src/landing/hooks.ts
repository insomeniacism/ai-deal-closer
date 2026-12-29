import { useEffect, useRef, useState, type RefObject } from "react";

/** true selama elemen terlihat di layar; dengan `once`, tetap true setelah pertama kali terlihat. */
export function useInView(ref: RefObject<Element | null>, { once = false, amount = 0 } = {}) {
    const [inView, setInView] = useState(false);
    useEffect(() => {
        const el = ref.current;
        if (!el) return;
        const io = new IntersectionObserver(
            ([entry]) => {
                setInView(entry.isIntersecting);
                if (entry.isIntersecting && once) io.disconnect();
            },
            { threshold: amount },
        );
        io.observe(el);
        return () => io.disconnect();
    }, [ref, once, amount]);
    return inView;
}

/** Indeks yang berganti otomatis. Hitungan diulang tiap kali indeks diubah manual. */
export function useCycle(length: number, ms: number, active: boolean, initial = 0) {
    const [index, setIndex] = useState(initial);
    useEffect(() => {
        if (!active || matchMedia("(prefers-reduced-motion: reduce)").matches) return;
        const id = setTimeout(() => setIndex((i) => (i + 1) % length), ms);
        return () => clearTimeout(id);
    }, [index, active, length, ms]);
    return [index, setIndex] as const;
}

/** Menulis kemajuan gulir (0 sampai 1) ke --p. `read` menghitungnya dari kotak elemen. */
export function useScrollVar<T extends HTMLElement>(read: (box: DOMRect) => number) {
    const ref = useRef<T>(null);
    const fn = useRef(read);
    useEffect(() => {
        if (matchMedia("(prefers-reduced-motion: reduce)").matches) return;
        let raf = 0;
        const update = () => {
            raf = 0;
            const el = ref.current;
            el?.style.setProperty("--p", String(Math.min(1, Math.max(0, fn.current(el.getBoundingClientRect())))));
        };
        const queue = () => { raf ||= requestAnimationFrame(update); };
        update();
        addEventListener("scroll", queue, { passive: true });
        addEventListener("resize", queue);
        return () => {
            cancelAnimationFrame(raf);
            removeEventListener("scroll", queue);
            removeEventListener("resize", queue);
        };
    }, []);
    return ref;
}
