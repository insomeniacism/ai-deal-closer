import { useEffect, useRef, useState } from "react";
import { Button } from "./ui";

type Question = { title: string; text: string; yes: string };
let open: ((q: Question, answer: (ok: boolean) => void) => void) | null = null;

/** Pengganti confirm() bawaan browser. Selesai dengan true hanya bila tombol `yes` ditekan. */
export const ask = (q: Question) => new Promise<boolean>((answer) => (open ? open(q, answer) : answer(false)));

/** Dipasang sekali di kerangka aplikasi. Esc, klik di luar, dan "Tidak jadi" berarti batal. */
export function Confirm() {
  const box = useRef<HTMLDialogElement>(null);
  const answer = useRef<((ok: boolean) => void) | null>(null);
  const [q, setQ] = useState<Question | null>(null);
  const settle = (ok: boolean) => {
    answer.current?.(ok);
    answer.current = null;
    box.current?.close();
  };
  useEffect(() => {
    open = (next, reply) => {
      answer.current?.(false);
      answer.current = reply;
      setQ(next);
      if (!box.current!.open) box.current!.showModal();
    };
    return () => { open = null; answer.current?.(false); };
  }, []);
  return (
    <dialog ref={box} className="confirm" aria-labelledby="tanya" aria-describedby="tanya-isi"
      onClose={() => settle(false)} onClick={(e) => { if (e.target === e.currentTarget) settle(false); }}>
      <div>
        <h2 id="tanya" className="t-lg">{q?.title}</h2>
        <p id="tanya-isi">{q?.text}</p>
        {/* "Tidak jadi" lebih dulu, supaya itu yang terfokus saat dialog terbuka. */}
        <div className="confirm-btns">
          <Button tone="light" onClick={() => settle(false)}>Tidak jadi</Button>
          <Button tone="navy" className="btn-danger" onClick={() => settle(true)}>{q?.yes ?? ""}</Button>
        </div>
      </div>
    </dialog>
  );
}
