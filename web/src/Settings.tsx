import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import type { Act } from "./App";
import { post, type Session, type State } from "./api";
import type { Rate } from "./deals";
import { channelName, paymentName, rupiah } from "./format";
import { Head } from "./Shell";
import { ChannelIcon, Icon } from "./ui/Icon";
import { MoneyInput } from "./ui/MoneyInput";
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
        {state.costs.length > 0 && <Costs key={JSON.stringify(state.costs)} state={state} act={act} />}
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
    <Section title="Batas awal produk baru" text="Angka ini terisi otomatis saat Anda menambah produk, dan masih bisa diganti di tiap produk. Produk yang sudah ada tidak berubah.">
      <form onSubmit={async (e) => { e.preventDefault(); setBusy(true); await act("/api/settings/limits", f); setBusy(false); }}>
        <div className="fields">
          <label className="field"><span>Diskon paling besar (%)</span>
            <input type="number" required min={0} max={90} value={f.max_discount} onChange={(e) => set({ max_discount: Number(e.target.value) })} />
            <small>Dari harga normal. Produk Rp100.000 paling murah dijual {rupiah(Math.ceil((100_000 * (100 - f.max_discount)) / 100_000) * 1000)}</small>
          </label>
          <label className="field"><span>Waktu bayar (menit)</span>
            <input type="number" required min={5} max={10080} value={f.hold_minutes} onChange={(e) => set({ hold_minutes: Number(e.target.value) })} />
            <small>Dihitung sejak sepakat. Lewat dari itu, stok dilepas</small>
          </label>
          <label className="field"><span>Sisa bersih minimal per unit</span>
            <MoneyInput optional value={f.min_contribution} onChange={(min_contribution) => set({ min_contribution })} />
            <small>{f.min_contribution > 0 ? "Uang yang harus tersisa dari 1 unit setelah modal dan semua biaya" : "Rp0 berarti agen boleh menjual tanpa untung, tetapi tidak boleh rugi"}</small>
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

const costFields: { key: "payment_fee" | "shipping_subsidy" | "packing" | "promo" | "expected_loss"; label: string; note?: string }[] = [
  { key: "payment_fee", label: "Biaya pembayaran" }, { key: "shipping_subsidy", label: "Ongkir yang ditanggung toko" },
  { key: "packing", label: "Kemasan" }, { key: "promo", label: "Promo" }, { key: "expected_loss", label: "Risiko paket kembali" },
];

function Costs({ state, act }: { state: State; act: Act }) {
  const [rates, setRates] = useState(state.costs);
  const [busy, setBusy] = useState(false);
  const dirty = JSON.stringify(rates) !== JSON.stringify(state.costs);
  const set = (i: number, patch: Partial<Rate>) => setRates(rates.map((r, n) => (n === i ? { ...r, ...patch } : r)));
  return (
    <Section title="Biaya dan cara bayar" text="Dipotong dari harga saat agen menghitung sisa bersih. Isi per unit. Angka awalnya perkiraan, jadi ganti dengan biaya toko Anda. Rumah dan jasa hanya kena biaya pembayaran dan promo.">
      <form onSubmit={async (e) => { e.preventDefault(); setBusy(true); await act("/api/settings/costs", { costs: rates }); setBusy(false); }}>
        <div className="rates">
          {rates.map((r, i) => (
            <details key={r.channel + r.payment}>
              <summary>
                <span className="sell-way"><ChannelIcon channel={r.channel} size={16} /><b>{channelName(r.channel)}{r.payment !== "channel" && `, ${paymentName[r.payment]}`}</b></span>
                <span className="muted">{r.active ? rateLabel(r) : "Tidak dipakai"}</span>
                <Icon name="chevronDown" size={16} />
              </summary>
              {r.payment === "cod" && (
                <label className="check"><input type="checkbox" checked={r.active} onChange={(e) => set(i, { active: e.target.checked })} />Terima COD</label>
              )}
              {r.active && (
                <div className="fields">
                  {r.payment === "channel" && (
                    <label className="field"><span>Potongan kanal (%)</span>
                      <input type="number" required min={0} max={50} step={0.01} value={r.channel_fee_bps / 100} onChange={(e) => set(i, { channel_fee_bps: Math.round(Number(e.target.value) * 100) })} />
                    </label>
                  )}
                  {costFields.filter((f) => f.key !== "expected_loss" || r.payment === "cod").map((f) => (
                    <label key={f.key} className="field"><span>{f.label}</span><MoneyInput optional value={r[f.key]} onChange={(v) => set(i, { [f.key]: v })} /></label>
                  ))}
                </div>
              )}
            </details>
          ))}
        </div>
        <p className="save"><Button type="submit" tone="navy" disabled={busy || !dirty}>Simpan biaya</Button></p>
      </form>
    </Section>
  );
}

function rateLabel(r: Rate) {
  const flat = r.payment_fee + r.shipping_subsidy + r.promo + r.packing + r.expected_loss;
  const fee = r.channel_fee_bps ? `${(r.channel_fee_bps / 100).toLocaleString("id-ID")}% + ` : "";
  return fee + rupiah(flat);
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
