import { useEffect, useRef, useState, type FormEvent } from "react";
import { post, type Session } from "./api";
import { Landing } from "./landing/Landing";
import { Icon } from "./ui/Icon";
import { PasswordInput } from "./ui/Password";
import { Button, Mark } from "./ui/ui";
import "./login.css";

type Mode = "masuk" | "daftar";
const MIN = 12; // sama dengan batas di server

/** Pintu masuk: halaman depan, demo tanpa akun, dan dialog masuk atau daftar. */
export function Login({ onEnter }: { onEnter: (s: Session) => void }) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [mode, setMode] = useState<Mode>();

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
  const show = (m?: Mode) => { setError(""); setMode(m); };

  // Tombol L membuka login, sesuai petunjuk di navigasi.
  useEffect(() => {
    if (mode) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() !== "l" || e.metaKey || e.ctrlKey || e.altKey) return;
      if (/INPUT|TEXTAREA|SELECT/.test((e.target as HTMLElement).tagName)) return;
      e.preventDefault(); // supaya huruf L tidak ikut terketik di kolom email
      show("masuk");
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [mode]);

  return (
    <>
      <Landing busy={busy} onDemo={demo} onLogin={() => show("masuk")} />
      {mode && (
        <AuthDialog
          mode={mode} busy={busy} error={error} onMode={show} onClose={() => show()} onDemo={demo}
          onSubmit={(body) => void enter(mode === "masuk" ? "/api/login" : "/api/register", body)}
        />
      )}
      {!mode && error && (
        <p role="alert" className="fixed right-4 bottom-4 z-60 max-w-sm rounded-2xl border border-line bg-white px-4 py-3 text-short shadow-lg">{error}</p>
      )}
    </>
  );
}

function AuthDialog({ mode, busy, error, onMode, onClose, onSubmit, onDemo }: {
  mode: Mode; busy: boolean; error: string; onMode: (m: Mode) => void; onClose: () => void;
  onSubmit: (body: { store_name?: string; email: string; password: string }) => void; onDemo: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const form = useRef<HTMLFormElement>(null);
  const [store, setStore] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [open, setOpen] = useState<boolean>(); // pendaftaran dibuka? undefined selama ditanyakan
  const joining = mode === "daftar";
  const closed = joining && open === false;
  const short = MIN - password.length;

  useEffect(() => {
    ref.current?.showModal();
    // Bila gagal ditanyakan, formulirnya tetap tampil dan server yang menjawab.
    fetch("/api/register").then((r) => r.json()).then((r: { open: boolean }) => setOpen(r.open)).catch(() => setOpen(true));
  }, []);
  // Kursor langsung ke kolom kosong pertama; setelah gagal masuk, passwordnya siap diketik ulang.
  useEffect(() => {
    const fields = [...form.current?.querySelectorAll("input") ?? []];
    (fields.find((f) => !f.value) ?? fields[0])?.focus();
  }, [mode, closed]);
  useEffect(() => {
    if (error && !joining) form.current?.querySelector<HTMLInputElement>("#sandi")?.select();
  }, [error, joining]);

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!busy) onSubmit({ ...(joining && { store_name: store.trim() }), email: email.trim(), password });
  }

  return (
    <dialog ref={ref} className="ui auth" aria-labelledby="auth-title" onClose={onClose} onMouseDown={(e) => e.target === ref.current && ref.current?.close()}>
      <div className="auth-body">
        <button type="button" className="auth-close" onClick={() => ref.current?.close()} aria-label="Tutup"><Icon name="close" size={18} /></button>
        <span className="auth-mark"><Mark size={26} /></span>
        <h2 id="auth-title" className="t-lg">{closed ? "Pendaftaran belum dibuka" : joining ? "Buat akun toko" : "Masuk ke toko Anda"}</h2>
        {closed ? (
          <>
            <p className="muted">Untuk sekarang, akun owner dibuat oleh pengelola Dealora. Anda tetap bisa mencoba agennya di toko demo, tanpa akun.</p>
            <Button tone="navy" className="auth-main" onClick={onDemo} disabled={busy}>{busy ? "Menyiapkan…" : "Coba demo"}</Button>
          </>
        ) : (
          <>
            <p className="muted">{joining ? "Tokonya mulai kosong. Produk dan batas harga Anda isi setelah ini." : "Untuk owner yang sudah punya akun."}</p>
            <form ref={form} onSubmit={submit}>
              {joining && (
                <div className="auth-field"><label htmlFor="toko">Nama toko</label>
                  <input id="toko" required maxLength={60} autoComplete="organization" placeholder="Contoh: Toko Sepatu Ani" value={store} onChange={(e) => setStore(e.target.value)} />
                  <small>Nama ini yang dilihat buyer</small>
                </div>
              )}
              <div className="auth-field"><label htmlFor="surel">Email</label>
                <input id="surel" type="email" inputMode="email" required autoComplete="username" placeholder="nama@email.com" value={email} onChange={(e) => setEmail(e.target.value)} />
              </div>
              <div className="auth-field"><label htmlFor="sandi">Password</label>
                <PasswordInput id="sandi" key={mode} required minLength={joining ? MIN : undefined} maxLength={200} autoComplete={joining ? "new-password" : "current-password"}
                  placeholder={joining ? `Minimal ${MIN} karakter` : "Password Anda"} aria-describedby={joining ? "sandi-info" : undefined} value={password} onChange={(e) => setPassword(e.target.value)} />
                {joining && password && <small id="sandi-info" className={short > 0 ? "" : "is-good"}>{short > 0 ? `Kurang ${short} karakter lagi` : <><Icon name="check" size={14} />Panjangnya sudah cukup</>}</small>}
              </div>
              {error && <p role="alert" className="auth-error">{error[0].toUpperCase() + error.slice(1)}</p>}
              <Button type="submit" tone="navy" className="auth-main" disabled={busy}>{busy ? (joining ? "Membuat akun…" : "Memeriksa…") : joining ? "Buat akun" : "Masuk"}</Button>
            </form>
          </>
        )}
        <p className="auth-switch">{joining ? "Sudah punya akun?" : "Belum punya akun?"} <button type="button" onClick={() => onMode(joining ? "masuk" : "daftar")}>{joining ? "Masuk" : "Daftar"}</button></p>
        {!closed && <p className="auth-demo"><button type="button" onClick={onDemo} disabled={busy}>Coba demo tanpa akun</button></p>}
      </div>
    </dialog>
  );
}
