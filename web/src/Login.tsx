import { useState, type FormEvent } from "react";
import { post, type Session } from "./api";

export function Login({ onEnter }: { onEnter: (s: Session) => void }) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function enter(path: string, body?: unknown) {
    setError("");
    setBusy(true);
    try {
      onEnter(await post<Session>(path, body));
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }

  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    void enter("/api/login", { email: form.get("email"), password: form.get("password") });
  }

  const field = "mt-1 w-full rounded-md border border-line bg-white px-3 py-2";
  return (
    <main className="mx-auto grid min-h-dvh max-w-5xl content-center gap-8 p-5 md:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)] md:gap-12">
      <section className="self-center">
        <h1 className="max-w-[16ch] text-4xl leading-[1.05] sm:text-5xl">Dua pasang sepatu, empat buyer. Siapa yang dapat?</h1>
        <p className="mt-4 max-w-[52ch] text-base text-soft">
          Agen ini menghitung sisa bersih tiap tawaran, menawar balik di chat, dan meminta izin Anda sebelum melewati batas harga.
        </p>
        <button className="btn-main mt-6 text-base" disabled={busy} onClick={() => enter("/api/demo/session")}>
          Coba demo tanpa akun
        </button>
        <p className="mt-3 max-w-[52ch] text-soft">
          Anda mendapat toko sendiri selama 7 hari. Kanal dan pembayarannya simulasi.
        </p>
      </section>
      <form className="self-center rounded-lg bg-white p-5" onSubmit={submit}>
        <h2>Masuk sebagai owner</h2>
        <label className="mt-4 block font-semibold">
          Email
          <input className={field} name="email" type="email" autoComplete="username" required />
        </label>
        <label className="mt-3 block font-semibold">
          Password
          <input className={field} name="password" type="password" autoComplete="current-password" required />
        </label>
        <button className="btn-plain mt-4 w-full" disabled={busy}>Masuk</button>
      </form>
      <p role="alert" className="text-short md:col-start-2">{error}</p>
    </main>
  );
}
