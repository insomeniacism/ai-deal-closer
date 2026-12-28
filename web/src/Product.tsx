import { useState, type ChangeEvent, type FormEvent, type ReactNode } from "react";
import type { Act } from "./App";
import type { Kind, ProductInput, Sku, State } from "./api";
import { photoUrl } from "./Catalog";
import { floorPrice, priceCheck, ratesFor, totalCost } from "./deals";
import { channelName, paymentName, rupiah } from "./format";
import { kinds, stockLabel } from "./kinds";
import { Head } from "./Shell";
import { ChannelIcon, Icon } from "./ui/Icon";
import { MoneyInput } from "./ui/MoneyInput";
import { Button } from "./ui/ui";

type Form = Required<ProductInput>;

const blank: Form = {
  name: "", code: "", kind: "goods", category: "", description: "", attributes: [], physical_stock: 0, safety_stock: 0,
  cogs: 0, list_price: 0, min_price: 0, min_contribution: 0, booking_fee: 0, hold_minutes: 120, cod_needs_approval: true,
};

const formOf = (s: Sku): Form => ({
  name: s.name, code: s.code, kind: s.kind, category: s.category, description: s.description, attributes: s.attributes,
  physical_stock: s.physical_stock, safety_stock: s.safety_stock, cogs: s.cogs, list_price: s.list_price, min_price: s.min_price,
  min_contribution: s.min_contribution, booking_fee: s.booking_fee, hold_minutes: Math.round(s.reservation_ttl_ms / 60_000), cod_needs_approval: s.cod_needs_approval,
});

const bounds = ({ min_contribution, hold_minutes, cod_needs_approval }: State["defaults"]) => ({ min_contribution, hold_minutes, cod_needs_approval });

/** Satu produk: tambah, ubah, atau salin dari `from`. */
/** Unit yang ditahan untuk buyer, termasuk yang menjadi bagian pesanan beberapa produk. */
const heldOf = (state: State, id: number) => state.promises.filter((p) => p.status === "active").reduce((n, p) => {
  const items = state.demands.find((d) => d.id === p.demand_id)?.items ?? [];
  return n + (items.length ? (items.find((i) => i.sku_id === id)?.qty ?? 0) : p.sku_id === id ? p.qty : 0);
}, 0);

export function Product({ state, sku, from, act }: { state: State; sku?: Sku; from?: Sku; act: Act }) {
  const saved: Form = sku ? formOf(sku) : from ? { ...formOf(from), code: "", physical_stock: from.kind === "single" ? 1 : 0 } : { ...blank, ...bounds(state.defaults) };
  const [draft, setDraft] = useState<Partial<Form>>({});
  const [photo, setPhoto] = useState<Picked | null>(); // undefined: tidak diganti, null: dihapus
  const [busy, setBusy] = useState(false);
  const f = { ...saved, ...draft };
  // Produk baru: harga terendah mengikuti diskon bawaan toko sampai diisi sendiri.
  if (!sku && !from && draft.min_price === undefined) f.min_price = Math.min(f.list_price, Math.ceil((f.list_price * (100 - state.defaults.max_discount)) / 100_000) * 1000);
  const set = (patch: Partial<Form>) => setDraft((d) => ({ ...d, ...patch }));
  const dirty = photo !== undefined || Object.entries(draft).some(([k, v]) => JSON.stringify(v) !== JSON.stringify(saved[k as keyof Form]));
  const held = sku ? heldOf(state, sku.id) : 0;
  const price = priceCheck(state, f);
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
            <legend className="t-lg">{f.kind === "service" ? "Harga" : "Harga dan stok"}</legend>
            <Field label="Harga normal" hint="Harga yang disebut agen di awal, sebelum ada tawar-menawar"><MoneyInput value={f.list_price} onChange={(list_price) => set({ list_price })} /></Field>
            <Field label={f.kind === "goods" ? "Modal per unit" : "Modal"} hint={`Biaya toko untuk ${f.kind === "goods" ? "membeli atau membuat 1 unit" : "menyediakannya"}. Buyer tidak melihatnya`}><MoneyInput value={f.cogs} onChange={(cogs) => set({ cogs })} /></Field>
            {f.kind === "goods" && (
              <>
                <Field label="Stok di gudang" hint={held > 0 ? `${held} unit sedang ditahan untuk buyer` : undefined}>{count("physical_stock", held, 100_000)}</Field>
                <Field label="Stok cadangan" hint={f.physical_stock > 0 && f.safety_stock >= f.physical_stock ? "Sama atau lebih besar dari stok di gudang, jadi agen menganggap produk ini habis" : "Disisakan di gudang, tidak dijual agen"}>{count("safety_stock", 0, 100_000)}</Field>
              </>
            )}
            {f.kind === "single" && <Field label="Booking fee" hint="Ditagih lewat invoice. Sisanya Anda urus dengan buyer. Kosongkan bila dibayar penuh"><MoneyInput optional value={f.booking_fee} onChange={(booking_fee) => set({ booking_fee })} /></Field>}
            {f.kind === "single" && (
              <label className="check">
                <input type="checkbox" checked={f.physical_stock > 0} disabled={held > 0} onChange={(e) => set({ physical_stock: e.target.checked ? 1 : 0 })} />
                {held > 0 ? "Sedang dipesan buyer" : "Masih tersedia"}
              </label>
            )}
          </fieldset>
          <fieldset>
            <legend className="t-lg">Batas agen</legend>
            <p className="fieldset-note">Selama kedua batas ini terpenuhi, agen boleh sepakat sendiri. Kalau salah satunya terlewati, agen menawar balik atau meminta izin Anda.</p>
            <Field label="Harga terendah" hint={`Harga jual paling murah${f.list_price > 0 && f.min_price > 0 && f.min_price < f.list_price ? `, ${percent(f.list_price - f.min_price, f.list_price)} di bawah harga normal` : ""}`}><MoneyInput value={f.min_price} onChange={(min_price) => set({ min_price })} /></Field>
            <Field label="Sisa bersih minimal" hint={`Uang yang harus tersisa ${f.kind === "goods" ? "dari 1 unit " : ""}setelah modal dan semua biaya${f.list_price > 0 && f.min_contribution > 0 ? `, ${percent(f.min_contribution, f.list_price)} dari harga normal` : ""}`}><MoneyInput optional value={f.min_contribution} onChange={(min_contribution) => set({ min_contribution })} /></Field>
            <Field label="Waktu bayar (menit)" hint={f.kind === "service" ? "Dihitung sejak sepakat" : "Dihitung sejak sepakat. Lewat dari itu, stok dilepas"}>{count("hold_minutes", 5, 10_080)}</Field>
            <label className="check">
              <input type="checkbox" checked={f.cod_needs_approval} onChange={(e) => set({ cod_needs_approval: e.target.checked })} />
              Semua pesanan COD harus lewat persetujuan saya
            </label>
          </fieldset>
          {price.thin && (
            <div role="alert" className="price-alert">
              <b>{price.loss ? `Rugi ${rupiah(-price.left)} setiap terjual di harga normal` : `Sisa bersih di harga normal hanya ${rupiah(price.left)}`}</b>
              <p>{price.loss ? "Harga normal belum menutup modal dan biaya jual lewat transfer." : `Batas Anda ${rupiah(f.min_contribution)}.`} Agen tetap menjual di harga normal kepada buyer yang mau. Supaya batas Anda terpenuhi, harga normalnya paling sedikit {rupiah(price.enough)}.</p>
              <button type="button" className="link" onClick={() => set({ list_price: price.enough })}>Pakai {rupiah(price.enough)}</button>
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
  // Rumah dan jasa hanya dijual lewat chat, tidak lewat marketplace.
  const costs = ratesFor(state, f.kind);
  const chat = costs.filter((c) => c.payment !== "channel");
  const transfer = chat.find((c) => c.payment === "transfer");
  const low = floorPrice(f, transfer ? totalCost(transfer, f.kind, f.list_price) : 0);
  const need = f.cogs + (transfer ? totalCost(transfer, f.kind, f.list_price) : 0) + f.min_contribution;
  const ready = f.list_price > 0 && f.min_price > 0;
  return (
    <aside className="effect">
      <h2 className="t-lg">{ready && low > f.list_price ? "Harga normal terlalu rendah" : ready ? `Agen menawar ${rupiah(f.list_price)} sampai ${rupiah(low)}` : "Ruang tawar agen"}</h2>
      <p>
        {!ready ? "Isi harga normal dan harga terendah untuk melihat sampai mana agen boleh turun."
          : low > f.list_price ? "Harga normal belum menutup modal, biaya, dan sisa bersih minimal. Agen menjual di harga normal tanpa bisa menurunkannya. Permintaan di bawah itu diteruskan ke Anda."
          : `Untuk pembayaran transfer. Di bawah ${rupiah(low)}, agen berhenti dan meminta keputusan Anda.`}
      </p>
      {ready && transfer && (
        <dl>
          <div><dt>Modal</dt><dd>{rupiah(f.cogs)}</dd></div>
          <div><dt>Biaya jual lewat transfer</dt><dd>{rupiah(totalCost(transfer, f.kind, f.list_price))}</dd></div>
          <div><dt>Sisa bersih minimal</dt><dd>{rupiah(f.min_contribution)}</dd></div>
          <div className="is-total"><dt>Harga agar sisanya cukup</dt><dd>{rupiah(need)}</dd></div>
          <div><dt>Harga terendah dari Anda</dt><dd>{rupiah(f.min_price)}</dd></div>
          <p>{need === f.min_price ? "Keduanya sama, jadi itu batas agen." : `Agen memakai yang lebih tinggi, yaitu ${rupiah(low)}.`}</p>
        </dl>
      )}
      {ready && costs.length > 0 && (
        <table>
          <caption className="sr-only">Biaya dan sisa bersih tiap cara jual</caption>
          <thead><tr><th>Cara jual</th><th>Biaya</th><th>Sisa bersih di harga normal</th></tr></thead>
          <tbody>
            {costs.map((c) => {
              const left = f.list_price - f.cogs - totalCost(c, f.kind, f.list_price);
              return (
                <tr key={c.channel + c.payment}>
                  <td><span className="sell-way"><ChannelIcon channel={c.channel} size={14} /><span>{channelName(c.channel)}{c.payment !== "channel" && `, ${paymentName[c.payment]}`}</span></span></td>
                  <td>{rupiah(totalCost(c, f.kind, f.list_price))}</td>
                  <td className={left < f.min_contribution ? "is-short" : ""}>{rupiah(left)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
      {sku?.kind === "goods" && f.kind === "goods" && !sku.archived && (
        <>
          <h3>Stok yang tampil di kanal</h3>
          <p>{stockLabel(sku)}{sku.physical_stock !== sku.available && ` dari ${sku.physical_stock} di gudang`}.</p>
          <ul>
            {state.channels.filter((c) => c.sku_id === sku.id).map((c) => (
              <li key={c.channel}><ChannelIcon channel={c.channel} size={14} />{channelName(c.channel)}<b>{c.synced_stock ?? "menunggu"}</b></li>
            ))}
          </ul>
        </>
      )}
    </aside>
  );
}
