import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import type { Act } from "./App";
import { post, type Session, type State } from "./api";
import { rupiah } from "./format";
import { Head } from "./Shell";
import { PasswordInput } from "./ui/Password";
import { Button } from "./ui/ui";

export function Settings({ session, state, at, act, onSession, onRefill, onLeave }: {
  session: Session; state: State; at: string; act: Act; onSession: (s: Session) => void; onRefill: () => void; onLeave: () => void;
}) {
  // #/pengaturan/akun langsung menuju bagian akun.
  useEffect(() => { if (at) document.getElementById(at)?.scrollIntoView({ block: "center" }); }, [at]);
  return (
    <main className="page">
      <Head title="Pengaturan" />
      <div className="panel settings">
        <Store session={session} onSession={onSession} />
        <Limits key={JSON.stringify(state.defaults)} state={state} act={act} />
        <Section title="Kanal dan pembayaran" text={session.gateway
          ? "Pembayaran lewat DOKU mode uji, jadi tidak ada uang sungguhan. Shopify, Shopee, serta Tokopedia & TikTok Shop segera hadir."
          : "Pembayaran masih simulasi. Shopify, Shopee, serta Tokopedia & TikTok Shop segera hadir."}>
          <div className="btns">
            <Button tone="light" href="#/kanal">{state.accounts.length ? "Atur kanal" : "Sambungkan Telegram atau WhatsApp"}</Button>
            {session.simulated && <span className="only-small"><Button tone="light" href="#/beli">Tes agen</Button></span>}
          </div>
        </Section>
        {session.guest ? (
          <Section title="Data contoh" text="Mulai lagi dari delapan deal contoh. Perubahan Anda di toko demo ini hilang.">
            <Button tone="light" onClick={onRefill}>Kembalikan data contoh</Button>
          </Section>
        ) : <Password email={session.email} />}
        <Section title="Keluar" text={session.guest ? "Toko demo ini tidak bisa dibuka lagi setelah keluar." : "Untuk masuk lagi, pakai email dan password yang sama."}>
          <Button tone="light" onClick={onLeave}>Keluar</Button>
        </Section>
      </div>
    </main>
  );
}

function Section({ id, title, text, children }: { id?: string; title: string; text: string; children: ReactNode }) {
  return <section id={id} aria-label={title}><div><h2>{title}</h2><p className="muted">{text}</p></div><div>{children}</div></section>;
}

/** Kirim formulir, lalu tunjukkan hasilnya di sebelah tombolnya sendiri. */
function useSave() {
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{ ok: boolean; text: string }>();
  const save = (f: () => Promise<unknown>, done: string) => async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setResult(undefined);
    try {
      await f();
      setResult({ ok: true, text: done });
    } catch (err) {
      setResult({ ok: false, text: (err as Error).message });
    }
    setBusy(false);
  };
  const note = <span role="status" className={result?.ok === false ? "is-short" : "muted"}>{result?.text}</span>;
  return { busy, save, note };
}

function Store({ session, onSession }: { session: Session; onSession: (s: Session) => void }) {
  const [name, setName] = useState(session.store_name);
  const { busy, save, note } = useSave();
  return (
    <Section title="Profil toko" text="Nama ini yang dilihat buyer di chat.">
      <form onSubmit={save(async () => onSession(await post<Session>("/api/settings/store", { name })), "Tersimpan")}>
        <label className="field"><span>Nama toko</span><input required maxLength={60} value={name} onChange={(e) => setName(e.target.value)} /></label>
        <p className="save"><Button type="submit" tone="navy" disabled={busy || !name.trim() || name.trim() === session.store_name}>Simpan nama</Button>{note}</p>
      </form>
    </Section>
  );
}

function Limits({ state, act }: { state: State; act: Act }) {
  const [f, setF] = useState(state.defaults);
  const [busy, setBusy] = useState(false);
  const set = (patch: Partial<typeof f>) => setF({ ...f, ...patch });
  const dirty = JSON.stringify(f) !== JSON.stringify(state.defaults);
  return (
    <Section title="Aturan agen" text="Diskon dan waktu bayar terisi otomatis saat Anda menambah produk, dan masih bisa diganti di tiap produk. Terima COD berlaku untuk semua produk.">
      <form onSubmit={async (e) => { e.preventDefault(); setBusy(true); await act("/api/settings/limits", f); setBusy(false); }}>
        <div className="fields">
          <label className="field"><span>Diskon paling besar (%)</span>
            <input type="number" required min={0} max={90} value={f.max_discount} onChange={(e) => set({ max_discount: Number(e.target.value) })} />
            <small>Dari harga jual. Produk Rp100.000 paling murah dijual {rupiah(Math.ceil((100_000 * (100 - f.max_discount)) / 100_000) * 1000)}</small>
          </label>
          <label className="field"><span>Waktu bayar (menit)</span>
            <input type="number" required min={5} max={10080} value={f.hold_minutes} onChange={(e) => set({ hold_minutes: Number(e.target.value) })} />
            <small>Dihitung sejak sepakat. Lewat dari itu, stok dilepas</small>
          </label>
        </div>
        <label className="check">
          <input type="checkbox" checked={f.accept_cod} onChange={(e) => set({ accept_cod: e.target.checked })} />
          <span>Terima COD<small>{f.accept_cod ? "Setiap pesanan COD menunggu persetujuan Anda dulu" : "Agen hanya menawarkan transfer lewat DOKU"}</small></span>
        </label>
        <p className="save"><Button type="submit" tone="navy" disabled={busy || !dirty}>Simpan aturan</Button></p>
      </form>
    </Section>
  );
}

function Password({ email }: { email: string }) {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const { busy, save, note } = useSave();
  const change = async () => {
    await post("/api/settings/password", { current, next });
    setCurrent("");
    setNext("");
  };
  return (
    <Section id="akun" title="Akun dan password" text={`Anda masuk sebagai ${email}. Setelah password diganti, perangkat lain akan dikeluarkan.`}>
      <form onSubmit={save(change, "Password diganti")}>
        <input type="hidden" name="username" autoComplete="username" value={email} readOnly />
        <div className="fields">
          <div className="field"><label htmlFor="sandi-sekarang">Password sekarang</label><PasswordInput id="sandi-sekarang" placeholder="Password lama" required autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} /></div>
          <div className="field"><label htmlFor="sandi-baru">Password baru</label><PasswordInput id="sandi-baru" placeholder="Minimal 12 karakter" required minLength={12} maxLength={200} autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} /></div>
        </div>
        <p className="save"><Button type="submit" tone="navy" disabled={busy}>Ganti password</Button>{note}</p>
      </form>
    </Section>
  );
}
