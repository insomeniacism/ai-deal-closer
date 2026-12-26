import { useEffect, useState, type RefObject } from "react";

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
