import { useState, type FormEvent, type ReactNode } from "react";
import type { Act } from "./App";
import { post, type Session, type State } from "./api";
import { Head } from "./Shell";
import { MoneyInput } from "./ui/MoneyInput";
import { Button } from "./ui/ui";

export function Settings({ session, state, act, onSession, onLeave }: {
  session: Session; state: State; act: Act; onSession: (s: Session) => void; onLeave: () => void;
}) {
  async function refill() {
    if (!confirm("Semua chat, deal, produk, dan batas di toko demo ini diganti data contoh awal. Lanjutkan?")) return;
    if (await act("/api/demo/reset")) location.hash = "#/";
  }
  return (
    <main className="page">
      <Head title="Pengaturan" />
      <div className="panel settings">
        <Store session={session} onSession={onSession} />
        <Limits key={JSON.stringify(state.defaults)} state={state} act={act} />
        {session.simulated && (
          <Section title="Kanal" text="WhatsApp, Shopify, Shopee, serta Tokopedia & TikTok Shop di sini masih tiruan. Pembayarannya juga, dan biaya tiap kanal adalah asumsi ilustratif.">
            <span className="only-small"><Button tone="light" href="#/beli">Tes agen</Button></span>
          </Section>
        )}
        {session.guest ? (
          <Section title="Data contoh" text="Mulai lagi dari delapan deal contoh. Perubahan Anda di toko demo ini hilang.">
            <Button tone="light" onClick={refill}>Kembalikan data contoh</Button>
          </Section>
        ) : <Password email={session.email} />}
        <Section title="Keluar" text={session.guest ? "Toko demo ini tidak bisa dibuka lagi setelah keluar." : `Anda masuk sebagai ${session.email}.`}>
          <Button tone="light" onClick={onLeave}>Keluar</Button>
        </Section>
      </div>
    </main>
  );
}

function Section({ title, text, children }: { title: string; text: string; children: ReactNode }) {
  return <section aria-label={title}><div><h2>{title}</h2><p className="muted">{text}</p></div><div>{children}</div></section>;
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
    <Section title="Batas agen bawaan" text="Mengisi formulir saat Anda menambah produk. Produk yang sudah ada tidak ikut berubah.">
      <form onSubmit={async (e) => { e.preventDefault(); setBusy(true); await act("/api/settings/limits", f); setBusy(false); }}>
        <div className="fields">
          <label className="field"><span>Diskon paling besar (%)</span>
            <input type="number" required min={0} max={90} value={f.max_discount} onChange={(e) => set({ max_discount: Number(e.target.value) })} />
          </label>
          <label className="field"><span>Stok ditahan (menit)</span>
            <input type="number" required min={5} max={10080} value={f.hold_minutes} onChange={(e) => set({ hold_minutes: Number(e.target.value) })} />
          </label>
          <label className="field"><span>Sisa bersih minimal per unit</span>
            <MoneyInput optional value={f.min_contribution} onChange={(min_contribution) => set({ min_contribution })} />
          </label>
        </div>
        <label className="check">
          <input type="checkbox" checked={f.cod_needs_approval} onChange={(e) => set({ cod_needs_approval: e.target.checked })} />
          Semua pesanan COD harus lewat persetujuan saya
        </label>
        <p className="save"><Button type="submit" tone="navy" disabled={busy || !dirty}>Simpan batas</Button></p>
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
    <Section title="Password" text="Setelah diganti, perangkat lain yang masih masuk akan dikeluarkan.">
      <form onSubmit={save(change, "Password diganti")}>
        <input type="hidden" name="username" autoComplete="username" value={email} readOnly />
        <div className="fields">
          <label className="field"><span>Password sekarang</span><input type="password" required autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} /></label>
          <label className="field"><span>Password baru</span><input type="password" required minLength={12} maxLength={200} autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} /><small>Minimal 12 karakter</small></label>
        </div>
        <p className="save"><Button type="submit" tone="navy" disabled={busy}>Ganti password</Button>{note}</p>
      </form>
    </Section>
  );
}
