import { useEffect, useRef, useState, type FormEvent } from "react";
import { post, type Session } from "./api";
import { Landing } from "./landing/Landing";

/** Pintu masuk: halaman depan, demo tanpa akun, dan dialog login owner. */
export function Login({ onEnter }: { onEnter: (s: Session) => void }) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState(false);

  async function enter(path: string, body?: unknown) {
    setError("");
    setBusy(true);
    try {
      const session = await post<Session>(path, body);
      scrollTo({ top: 0, behavior: "instant" });
      onEnter(session);
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }
  const demo = () => void enter("/api/demo/session");
  const login = () => { setError(""); setOpen(true); };

  // Tombol L membuka login, sesuai petunjuk di navigasi.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() !== "l" || e.metaKey || e.ctrlKey || e.altKey) return;
      if (/INPUT|TEXTAREA|SELECT/.test((e.target as HTMLElement).tagName)) return;
      e.preventDefault(); // supaya huruf L tidak ikut terketik di kolom email
      login();
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, []);

  return (
    <>
      <Landing busy={busy} onDemo={demo} onLogin={login} />
      {open && (
        <LoginDialog
          busy={busy} error={error} onClose={() => setOpen(false)} onDemo={demo}
          onSubmit={(email, password) => void enter("/api/login", { email, password })}
        />
      )}
      {!open && error && (
        <p role="alert" className="fixed right-4 bottom-4 z-60 max-w-sm rounded-2xl border border-line bg-white px-4 py-3 text-short shadow-lg">{error}</p>
      )}
    </>
  );
}

function LoginDialog({ busy, error, onClose, onSubmit, onDemo }: {
  busy: boolean; error: string; onClose: () => void; onSubmit: (email: string, password: string) => void; onDemo: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => ref.current?.showModal(), []);
  const field = "mt-1.5 w-full rounded-xl border border-line bg-white px-4 py-2.5 outline-none focus:border-keep";

  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    onSubmit(String(form.get("email") ?? ""), String(form.get("password") ?? ""));
  }

  return (
    <dialog
      ref={ref} aria-labelledby="login-title" onClose={onClose} onClick={(e) => e.target === ref.current && ref.current?.close()}
      className="m-auto w-[min(420px,calc(100vw-32px))] rounded-2xl bg-page p-0 text-ink backdrop:bg-navy/60 backdrop:backdrop-blur-sm"
    >
      <form className="p-7" onSubmit={submit}>
        <div className="flex items-start justify-between gap-4">
          <h2 id="login-title" className="font-display text-[32px] leading-tight font-normal">Masuk sebagai owner</h2>
          <button type="button" onClick={() => ref.current?.close()} aria-label="Tutup" className="grid size-10 flex-none place-items-center rounded-full bg-panel text-lg">×</button>
        </div>
        <label className="mt-6 block font-medium">Email<input className={field} name="email" type="email" autoComplete="username" required autoFocus /></label>
        <label className="mt-4 block font-medium">Password<input className={field} name="password" type="password" autoComplete="current-password" required /></label>
        {error && <p role="alert" className="mt-4 text-short">{error}</p>}
        <button className="btn-main mt-6 w-full" disabled={busy}>{busy ? "Memeriksa…" : "Masuk"}</button>
        <button type="button" onClick={onDemo} disabled={busy} className="btn-plain mt-3 w-full">Coba demo tanpa akun</button>
        <p className="mt-4 text-center text-sm text-soft">Demo memberi Anda toko sendiri selama 7 hari. Kanal dan pembayarannya simulasi.</p>
      </form>
    </dialog>
  );
}
