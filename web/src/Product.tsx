import { useState, type ChangeEvent, type FormEvent, type ReactNode } from "react";
import type { Act } from "./App";
import type { Kind, ProductInput, Sku, State } from "./api";
import { photoUrl } from "./Catalog";
import { floorPrice } from "./deals";
import { channelLabel, profitName, rupiah, simulatedStock } from "./format";
import { kinds, stockLabel } from "./kinds";
import { Head } from "./Shell";
import { ChannelIcon, Icon } from "./ui/Icon";
import { Info } from "./ui/Info";
import { MoneyInput } from "./ui/MoneyInput";
import { Button } from "./ui/ui";

type Form = Required<ProductInput>;

const blank: Form = {
  name: "", code: "", kind: "goods", category: "", description: "", attributes: [], physical_stock: 0, safety_stock: 0,
  cogs: 0, list_price: 0, min_price: 0, booking_fee: 0, hold_minutes: 120,
};

const formOf = (s: Sku): Form => ({
  name: s.name, code: s.code, kind: s.kind, category: s.category, description: s.description, attributes: s.attributes,
  physical_stock: s.physical_stock, safety_stock: s.safety_stock, cogs: s.cogs, list_price: s.list_price, min_price: s.min_price,
  booking_fee: s.booking_fee, hold_minutes: Math.round(s.reservation_ttl_ms / 60_000),
});

/** Unit yang ditahan untuk buyer, termasuk yang menjadi bagian pesanan beberapa produk. */
const heldOf = (state: State, id: number) => state.promises.filter((p) => p.status === "active").reduce((n, p) => {
  const items = state.demands.find((d) => d.id === p.demand_id)?.items ?? [];
  return n + (items.length ? (items.find((i) => i.sku_id === id)?.qty ?? 0) : p.sku_id === id ? p.qty : 0);
}, 0);

/** Satu produk: tambah, ubah, atau salin dari `from`. */
export function Product({ state, sku, from, act }: { state: State; sku?: Sku; from?: Sku; act: Act }) {
  const saved: Form = sku ? formOf(sku) : from ? { ...formOf(from), code: "", physical_stock: from.kind === "single" ? 1 : 0 } : { ...blank, hold_minutes: state.defaults.hold_minutes };
  const [draft, setDraft] = useState<Partial<Form>>({});
  const [photo, setPhoto] = useState<Picked | null>(); // undefined: tidak diganti, null: dihapus
  const [busy, setBusy] = useState(false);
  const f = { ...saved, ...draft };
  // Produk baru: harga terendah mengikuti diskon bawaan toko sampai diisi sendiri.
  const filled = !sku && !from && draft.min_price === undefined;
  if (filled) f.min_price = Math.min(f.list_price, Math.ceil((f.list_price * (100 - state.defaults.max_discount)) / 100_000) * 1000);
  const set = (patch: Partial<Form>) => setDraft((d) => ({ ...d, ...patch }));
  const dirty = photo !== undefined || Object.entries(draft).some(([k, v]) => JSON.stringify(v) !== JSON.stringify(saved[k as keyof Form]));
  const held = sku ? heldOf(state, sku.id) : 0;
  const floor = floorPrice(f);
  const categories = [...new Set(state.skus.map((s) => s.category).filter(Boolean))];

  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    const next = await act(sku ? `/api/products/${sku.id}` : "/api/products", f);
    const id = sku?.id ?? next?.skus.reduce((n, s) => Math.max(n, s.id), 0);
    // Foto menyusul setelah produknya punya nomor.
    if (next && (photo === undefined || (photo === null && !sku) || (await act(`/api/products/${id}/photo`, { data: photo?.data ?? "" })))) {
      setDraft({});
      setPhoto(undefined);
      if (!sku) location.hash = "#/produk";
    } else if (next && !sku) location.hash = `#/produk/${id}`; // produknya sudah ada; jangan dibuat dua kali
    setBusy(false);
  }
  const count = (key: "physical_stock" | "safety_stock" | "hold_minutes", min: number, max: number) => (
    <input type="number" required min={min} max={max} value={f[key]} onChange={(e) => set({ [key]: Number(e.target.value) })} />
  );
  const setAttr = (i: number, patch: Partial<Form["attributes"][number]>) => set({ attributes: f.attributes.map((a, n) => (n === i ? { ...a, ...patch } : a)) });

  return (
    <main className="page">
      <a className="link back" href="#/produk">Semua produk</a>
      <Head
        title={sku ? sku.name : from ? "Salin produk" : "Tambah produk"}
        text={sku?.archived ? "Diarsipkan. Agen tidak menawarkan produk ini." : from ? `Isi disalin dari ${from.name}. Ganti kode dan bagian yang berbeda, misalnya ukuran.` : undefined}
      >
        {sku && (
          <div className="btns">
            <Button tone="light" href={`#/produk/salin-${sku.id}`}>Salin</Button>
            <Button tone="light" disabled={busy} onClick={() => act(`/api/products/${sku.id}/archive`, { archived: !sku.archived })}>{sku.archived ? "Jual lagi" : "Arsipkan"}</Button>
          </div>
        )}
      </Head>
      <form className="panel product" onSubmit={save}>
        <div className="product-form">
          <fieldset>
            <legend className="t-lg">Yang dijual</legend>
            <div className="kinds" role="radiogroup" aria-label="Jenis produk">
              {(Object.keys(kinds) as Kind[]).map((k) => (
                <label key={k}>
                  <input type="radio" name="kind" checked={f.kind === k} onChange={() => set({ kind: k, ...(k === "single" ? { physical_stock: Math.min(1, f.physical_stock || 1), safety_stock: 0 } : {}) })} />
                  <Icon name={kinds[k].icon} size={18} /><b>{kinds[k].name}</b><small>{kinds[k].note}</small>
                </label>
              ))}
            </div>
            <PhotoField current={sku && photoUrl(sku)} picked={photo} onPick={setPhoto} />
            <Field label="Nama produk" wide><input required maxLength={120} value={f.name} onChange={(e) => set({ name: e.target.value })} /></Field>
            <Field label="Kode produk" hint="Unik, dipakai untuk mencocokkan impor"><input required maxLength={40} value={f.code} onChange={(e) => set({ code: e.target.value })} /></Field>
            <Field label="Kategori">
              <input maxLength={60} list="kategori" value={f.category} onChange={(e) => set({ category: e.target.value })} />
              <datalist id="kategori">{categories.map((c) => <option key={c} value={c} />)}</datalist>
            </Field>
            <Field label="Deskripsi" wide><textarea rows={3} maxLength={2000} value={f.description} onChange={(e) => set({ description: e.target.value })} /></Field>
            <div className="attrs">
              <p>Keterangan tambahan <small className="muted">Misalnya ukuran, warna, atau luas tanah</small></p>
              {f.attributes.map((a, i) => (
                <div key={i}>
                  <input aria-label={`Nama keterangan ${i + 1}`} placeholder="Ukuran" maxLength={40} value={a.name} onChange={(e) => setAttr(i, { name: e.target.value })} />
                  <input aria-label={`Isi keterangan ${i + 1}`} placeholder="42" maxLength={120} value={a.value} onChange={(e) => setAttr(i, { value: e.target.value })} />
                  <button type="button" aria-label={`Hapus keterangan ${i + 1}`} onClick={() => set({ attributes: f.attributes.filter((_, n) => n !== i) })}><Icon name="close" size={16} /></button>
                </div>
              ))}
              {f.attributes.length < 20 && <button type="button" className="link" onClick={() => set({ attributes: [...f.attributes, { name: "", value: "" }] })}>Tambah keterangan</button>}
            </div>
          </fieldset>
          <fieldset>
            <legend className="t-lg">Harga</legend>
            <p className="fieldset-note">Agen boleh menawar sendiri sampai harga terendah. Di bawah itu, atau di bawah modal, ia meminta izin Anda dulu.</p>
            <Field label="Harga jual" hint={`Harga yang disebut agen di awal${f.kind === "goods" ? ", belum termasuk ongkir" : ""}`}><MoneyInput value={f.list_price} onChange={(list_price) => set({ list_price })} /></Field>
            <Field label="Harga terendah" hint={f.list_price > 0 && f.min_price > 0 && f.min_price < f.list_price ? `${percent(f.list_price - f.min_price, f.list_price)} di bawah harga jual${filled ? ", dari isian awal di Pengaturan. Bisa diganti" : ""}` : "Harga paling murah yang boleh disepakati agen"}><MoneyInput value={f.min_price} onChange={(min_price) => set({ min_price })} /></Field>
            <Field label={f.kind === "goods" ? "Modal per unit" : "Modal"} hint="Sudah termasuk kemasan dan biaya lain. Buyer tidak melihatnya"><MoneyInput value={f.cogs} onChange={(cogs) => set({ cogs })} /></Field>
            {f.kind === "single" && <Field label="Booking fee" hint="Ditagih lewat invoice. Sisanya Anda urus dengan buyer. Kosongkan bila dibayar penuh"><MoneyInput optional value={f.booking_fee} onChange={(booking_fee) => set({ booking_fee })} /></Field>}
          </fieldset>
          <fieldset>
            <legend className="t-lg">{f.kind === "service" ? "Waktu bayar" : "Stok dan waktu bayar"}</legend>
            {f.kind === "goods" && (
              <>
                <Field label="Stok di gudang" hint={held > 0 ? `${held} unit sedang ditahan untuk buyer` : undefined}>{count("physical_stock", held, 100_000)}</Field>
                <Field label="Stok cadangan" hint={f.physical_stock > 0 && f.safety_stock >= f.physical_stock ? "Sama atau lebih besar dari stok di gudang, jadi agen menganggap produk ini habis" : "Disisakan di gudang, tidak dijual agen"}>{count("safety_stock", 0, 100_000)}</Field>
              </>
            )}
            <Field label="Waktu bayar (menit)" hint={f.kind === "service" ? "Dihitung sejak sepakat" : "Dihitung sejak sepakat. Lewat dari itu, stok dilepas"}>{count("hold_minutes", 5, 10_080)}</Field>
            {f.kind === "single" && (
              <label className="check">
                <input type="checkbox" checked={f.physical_stock > 0} disabled={held > 0} onChange={(e) => set({ physical_stock: e.target.checked ? 1 : 0 })} />
                {held > 0 ? "Sedang dipesan buyer" : "Masih tersedia"}
              </label>
            )}
          </fieldset>
          {f.list_price > 0 && f.cogs > f.list_price && (
            <div role="alert" className="price-alert">
              <b>Rugi {rupiah(f.cogs - f.list_price)} setiap terjual</b>
              <p>Harga jual lebih rendah dari modal. Agen tetap menjual di harga jual kepada buyer yang mau, jadi periksa lagi kedua angkanya.</p>
            </div>
          )}
          {f.list_price >= f.cogs && f.min_price > 0 && f.min_price < f.cogs && (
            <div role="alert" className="price-alert">
              <b>Harga terendah di bawah modal</b>
              <p>Agen berhenti menawar di {rupiah(floor)}, yaitu modal Anda. Lebih rendah dari itu ia meminta izin dulu.</p>
            </div>
          )}
          <div className="product-save">
            <Button type="submit" tone="mint" disabled={busy || (!dirty && !from)}>{busy ? "Menyimpan…" : sku ? "Simpan perubahan" : "Simpan produk"}</Button>
            {dirty && sku && <button type="button" className="link" onClick={() => { setDraft({}); setPhoto(undefined); }}>Batalkan</button>}
          </div>
        </div>
        <Effect f={f} state={state} sku={sku} />
      </form>
    </main>
  );
}

const percent = (part: number, whole: number) => `${((part / whole) * 100).toLocaleString("id-ID", { maximumFractionDigits: 1 })}%`;

type Picked = { data: string; url: string };

/** Foto dikecilkan di browser, jadi foto kamera beberapa MB tetap ringan di server. */
async function shrink(file: File): Promise<Picked> {
  const image = await createImageBitmap(file);
  const scale = Math.min(1, 900 / Math.max(image.width, image.height));
  const canvas = document.createElement("canvas");
  canvas.width = Math.max(1, Math.round(image.width * scale));
  canvas.height = Math.max(1, Math.round(image.height * scale));
  const g = canvas.getContext("2d")!;
  g.fillStyle = "#fff"; // JPG tidak punya transparansi
  g.fillRect(0, 0, canvas.width, canvas.height);
  g.drawImage(image, 0, 0, canvas.width, canvas.height);
  const url = canvas.toDataURL("image/jpeg", 0.82);
  return { url, data: url.slice(url.indexOf(",") + 1) };
}

function PhotoField({ current, picked, onPick }: { current?: string; picked?: Picked | null; onPick: (p: Picked | null) => void }) {
  const [error, setError] = useState("");
  const url = picked === null ? undefined : (picked?.url ?? current);
  async function pick(e: ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    e.target.value = "";
    if (!file) return;
    try {
      onPick(await shrink(file));
      setError("");
    } catch {
      setError("Berkas ini tidak bisa dibaca sebagai foto. Pakai JPG, PNG, atau WebP.");
    }
  }
  return (
    <div className="photo">
      <span className="photo-box">{url ? <img src={url} alt="Foto produk" /> : <span className="muted">Belum ada foto</span>}</span>
      <div>
        <label className="btn btn-light">{url ? "Ganti foto" : "Pilih foto"}<input type="file" accept="image/jpeg,image/png,image/webp" className="sr-only" onChange={pick} /></label>
        {url && <button type="button" className="link" onClick={() => onPick(null)}>Hapus foto</button>}
        {error && <p role="alert" className="is-short">{error}</p>}
      </div>
    </div>
  );
}

function Field({ label, hint, wide, children }: { label: string; hint?: string; wide?: boolean; children: ReactNode }) {
  return <label className={wide ? "field is-wide" : "field"}><span>{label}</span>{children}{hint && <small>{hint}</small>}</label>;
}

/** Akibat angka di formulir, dihitung selagi diketik. */
function Effect({ f, state, sku }: { f: Form; state: State; sku?: Sku }) {
  const low = floorPrice(f);
  const ready = f.list_price > 0 && f.min_price > 0;
  return (
    <aside className="effect">
      <h2 className="t-lg">{!ready ? "Ruang tawar agen" : low < f.list_price ? `Agen menawar ${rupiah(f.list_price)} sampai ${rupiah(low)}` : `Agen menjual di ${rupiah(f.list_price)}`}</h2>
      <p>
        {!ready ? "Isi harga jual dan harga terendah untuk melihat sampai mana agen boleh turun."
          : `Kalau buyer minta di bawah ${rupiah(low)}, agen menawar balik atau meminta keputusan Anda.`}
      </p>
      {ready && f.cogs > 0 && (
        <dl>
          <div><dt>{profitName(f.list_price - f.cogs)} di harga jual</dt><dd>{rupiah(Math.abs(f.list_price - f.cogs))}</dd></div>
          {low < f.list_price && <div><dt>{profitName(low - f.cogs)} di harga paling rendah</dt><dd>{rupiah(Math.abs(low - f.cogs))}</dd></div>}
        </dl>
      )}
      {sku?.kind === "goods" && f.kind === "goods" && !sku.archived && (
        <>
          <h3 className="has-info">Stok yang tampil di kanal<Info label="Penjelasan stok di kanal" text={simulatedStock} /></h3>
          <p>{stockLabel(sku)}{sku.physical_stock !== sku.available && ` dari ${sku.physical_stock} di gudang`}.</p>
          <ul>
            {state.channels.filter((c) => c.sku_id === sku.id).map((c) => (
              <li key={c.channel}><ChannelIcon channel={c.channel} size={14} />{channelLabel(c.channel)}<b>{c.synced_stock ?? "menunggu"}</b></li>
            ))}
          </ul>
        </>
      )}
    </aside>
  );
}
