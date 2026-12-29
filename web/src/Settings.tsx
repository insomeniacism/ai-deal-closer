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
        <NewProduct state={state} act={act} />
        <Cod state={state} act={act} />
        <Section title="Kanal dan pembayaran" text={session.gateway
          ? "Pembayaran lewat DOKU mode uji, jadi tidak ada uang sungguhan. Shopify, Shopee, serta Tokopedia & TikTok Shop segera hadir."
          : "Pembayaran masih simulasi. Shopify, Shopee, serta Tokopedia & TikTok Shop segera hadir."}>
          <div className="btns">
            <Button tone="light" href="#/kanal">{state.accounts.length ? "Atur kanal" : "Sambungkan Telegram atau WhatsApp"}</Button>
            {session.simulated && <span className="only-small"><Button tone="light" href="#/beli">Tes agen</Button></span>}
          </div>
        </Section>
        {session.guest ? (
          <Section title="Data contoh" text="Mulai lagi dari deal dan riwayat penjualan contoh. Perubahan Anda di toko demo ini hilang.">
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

type Defaults = State["defaults"];

/** Satu bagian aturan toko. Yang dikirim selalu lengkap; bagian lain tetap seperti tersimpan. */
function useDefaults(state: State, act: Act) {
  const [patch, setPatch] = useState<Partial<Defaults>>({});
  const f = { ...state.defaults, ...patch };
  const [busy, setBusy] = useState(false);
  const dirty = JSON.stringify(f) !== JSON.stringify(state.defaults);
  const submit = async (e: FormEvent) => { e.preventDefault(); setBusy(true); await act("/api/settings/limits", f); setBusy(false); };
  return { f, set: (p: Partial<Defaults>) => setPatch({ ...patch, ...p }), off: busy || !dirty, submit };
}

/** Hanya mengisi formulir produk baru. Yang dipakai agen adalah angka di produknya. */
function NewProduct({ state, act }: { state: State; act: Act }) {
  const { f, set, off, submit } = useDefaults(state, act);
  return (
    <Section title="Isian awal produk baru" text="Mengisi harga terendah dan waktu bayar saat Anda menambah produk. Agen memakai angka di tiap produk, jadi produk yang sudah ada tidak berubah.">
      <form onSubmit={submit}>
        <div className="fields">
          <label className="field"><span>Diskon awal (%)</span>
            <input type="number" required min={0} max={90} value={f.max_discount} onChange={(e) => set({ max_discount: Number(e.target.value) })} />
            <small>Produk baru seharga Rp100.000 diberi harga terendah {rupiah(Math.ceil((100_000 * (100 - f.max_discount)) / 100_000) * 1000)}</small>
          </label>
          <label className="field"><span>Waktu bayar awal (menit)</span>
            <input type="number" required min={5} max={10080} value={f.hold_minutes} onChange={(e) => set({ hold_minutes: Number(e.target.value) })} />
            <small>Dihitung sejak sepakat. Lewat dari itu, stok dilepas</small>
          </label>
        </div>
        <p className="save"><Button type="submit" tone="navy" disabled={off}>Simpan isian awal</Button></p>
      </form>
    </Section>
  );
}

function Cod({ state, act }: { state: State; act: Act }) {
  const { f, set, off, submit } = useDefaults(state, act);
  return (
    <Section title="Bayar di tempat (COD)" text="Langsung berlaku untuk semua barang di toko, termasuk yang sudah ada.">
      <form onSubmit={submit}>
        <label className="check">
          <input type="checkbox" checked={f.accept_cod} onChange={(e) => set({ accept_cod: e.target.checked })} />
          <span>Terima COD<small>{f.accept_cod ? "Setiap pesanan COD menunggu persetujuan Anda dulu" : "Agen hanya menawarkan transfer"}</small></span>
        </label>
        <p className="save"><Button type="submit" tone="navy" disabled={off}>Simpan</Button></p>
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
