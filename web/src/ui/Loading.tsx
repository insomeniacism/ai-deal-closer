import { useEffect, useState, type CSSProperties } from "react";
import { Mark } from "./ui";

// Memuat sesi lalu memuat toko memakai dua layar berurutan. Gerak logonya diteruskan, tidak diulang dari awal.
let begun = 0, left = -Infinity, shown = false;

/** Layar tunggu dengan logo. `offline` menggantikan teksnya dan menghentikan gerak logo. */
export function Loading({ text, offline = false }: { text: string; offline?: boolean }) {
  const [passed] = useState(() => {
    const now = performance.now();
    if (!shown && now - left > 300) begun = now;
    return now - begun;
  });
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    shown = true;
    const timer = setTimeout(() => setSlow(true), 7000);
    return () => { clearTimeout(timer); shown = false; left = performance.now(); };
  }, []);
  return (
    <main className={`ui loading ${offline ? "is-offline" : ""}`} style={{ "--passed": `${-passed}ms` } as CSSProperties}>
      <Mark size={64} still />
      <p role="status">{offline ? "Server tidak terjangkau. Halaman ini mencoba lagi otomatis." : slow ? "Masih memuat. Koneksinya sepertinya lambat." : text}</p>
    </main>
  );
}
