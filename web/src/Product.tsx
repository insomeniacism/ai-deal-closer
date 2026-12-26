import { useState, type FormEvent, type ReactNode } from "react";
import type { Act } from "./App";
import type { Sku, State } from "./api";
import { floorPrice, totalCost } from "./deals";
import { channelName, paymentName, rupiah } from "./format";
import { Head } from "./Shell";
import { ChannelIcon } from "./ui/Icon";
import { MoneyInput } from "./ui/MoneyInput";
import { Button } from "./ui/ui";

const blank = {
  name: "", code: "", physical_stock: 0, safety_stock: 0, cogs: 0, list_price: 0, min_price: 0, min_contribution: 0,
  hold_minutes: 120, cod_needs_approval: true,
};

const pick = ({ min_contribution, hold_minutes, cod_needs_approval }: State["defaults"]) => ({ min_contribution, hold_minutes, cod_needs_approval });

/** Produk yang dijual dan batas agen. Untuk toko baru, layar ini langkah pertamanya. */
export function Product({ state, sku, act }: { state: State; sku?: Sku; act: Act }) {
  const saved = sku ? {
    name: sku.name, code: sku.code, physical_stock: sku.physical_stock, safety_stock: sku.safety_stock, cogs: sku.cogs,
    list_price: sku.list_price, min_price: sku.min_price, min_contribution: sku.min_contribution,
    hold_minutes: Math.round(sku.reservation_ttl_ms / 60_000), cod_needs_approval: sku.cod_needs_approval,
  } : { ...blank, ...pick(state.defaults) };
  const [draft, setDraft] = useState<Partial<typeof blank>>({});
  const [busy, setBusy] = useState(false);
  const f = { ...saved, ...draft };
  // Produk baru: harga terendah mengikuti diskon bawaan toko sampai diisi sendiri.
  if (!sku && draft.min_price === undefined) f.min_price = Math.min(f.list_price, Math.ceil((f.list_price * (100 - state.defaults.max_discount)) / 100_000) * 1000);
  const set = (patch: Partial<typeof blank>) => setDraft((d) => ({ ...d, ...patch }));
  const dirty = Object.entries(draft).some(([k, v]) => v !== saved[k as keyof typeof blank]);
  const held = sku ? state.promises.filter((p) => p.status === "active").reduce((n, p) => n + p.qty, 0) : 0;

  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    if (await act("/api/product", f)) {
      setDraft({});
      if (!sku) location.hash = "#/";
    }
    setBusy(false);
  }
  const count = (key: "physical_stock" | "safety_stock" | "hold_minutes", min: number, max: number) => (
    <input type="number" required min={min} max={max} value={f[key]} onChange={(e) => set({ [key]: Number(e.target.value) })} />
  );

  return (
    <main className="page">
      <Head
        title={sku ? "Produk" : "Tambah produk"}
        text={sku ? "Agen memakai angka ini di setiap tawaran. Yang di luar batas dibawa ke Anda." : "Setelah disimpan, agen siap menerima buyer."}
      />
      <form className="panel product" onSubmit={save}>
        <div className="product-form">
          <fieldset>
            <legend className="t-lg">Yang dijual</legend>
            <Field label="Nama produk" wide><input required maxLength={120} value={f.name} onChange={(e) => set({ name: e.target.value })} /></Field>
            <Field label="Kode produk"><input required maxLength={40} value={f.code} onChange={(e) => set({ code: e.target.value })} /></Field>
            <Field label="Modal per unit"><MoneyInput value={f.cogs} onChange={(cogs) => set({ cogs })} /></Field>
            <Field label="Stok di gudang" hint={held > 0 ? `${held} unit sedang ditahan untuk buyer` : undefined}>{count("physical_stock", held, 100_000)}</Field>
            <Field label="Stok cadangan" hint="Tidak pernah dijanjikan agen">{count("safety_stock", 0, 100_000)}</Field>
          </fieldset>
          <fieldset>
            <legend className="t-lg">Batas agen</legend>
            <Field label="Harga normal" hint="Titik awal tawar-menawar"><MoneyInput value={f.list_price} onChange={(list_price) => set({ list_price })} /></Field>
            <Field label="Harga terendah" hint="Di bawah ini agen bertanya dulu"><MoneyInput value={f.min_price} onChange={(min_price) => set({ min_price })} /></Field>
            <Field label="Sisa bersih minimal" hint="Per unit, setelah modal dan semua biaya"><MoneyInput optional value={f.min_contribution} onChange={(min_contribution) => set({ min_contribution })} /></Field>
            <Field label="Stok ditahan (menit)" hint="Waktu buyer untuk membayar">{count("hold_minutes", 5, 10_080)}</Field>
            <label className="check">
              <input type="checkbox" checked={f.cod_needs_approval} onChange={(e) => set({ cod_needs_approval: e.target.checked })} />
              Semua pesanan COD harus lewat persetujuan saya
            </label>
          </fieldset>
          <div className="product-save">
            <Button type="submit" tone="mint" disabled={busy || !dirty}>{busy ? "Menyimpan…" : sku ? "Simpan perubahan" : "Simpan dan mulai"}</Button>
            {dirty && sku && <button type="button" className="link" onClick={() => setDraft({})}>Batalkan</button>}
          </div>
        </div>
        <Effect f={f} state={state} sku={sku} />
      </form>
    </main>
  );
}

function Field({ label, hint, wide, children }: { label: string; hint?: string; wide?: boolean; children: ReactNode }) {
  return <label className={wide ? "field is-wide" : "field"}><span>{label}</span>{children}{hint && <small>{hint}</small>}</label>;
}

/** Akibat angka di formulir, dihitung selagi diketik. */
function Effect({ f, state, sku }: { f: typeof blank; state: State; sku?: Sku }) {
  const chat = state.costs.filter((c) => c.payment !== "channel");
  const transfer = chat.find((c) => c.payment === "transfer");
  const low = floorPrice(f, transfer ? totalCost(transfer) : 0);
  const ready = f.list_price > 0 && f.min_price > 0;
  return (
    <aside className="effect">
      <h2 className="t-lg">{ready ? `Agen menawar ${rupiah(f.list_price)} sampai ${rupiah(low)}` : "Ruang tawar agen"}</h2>
      <p>
        {!ready ? "Isi harga normal dan harga terendah untuk melihat sampai mana agen boleh turun."
          : low > f.list_price ? "Batas ini lebih tinggi dari harga normal, jadi semua tawaran akan dibawa ke Anda."
          : `Untuk pembayaran transfer. Di bawah ${rupiah(low)}, agen berhenti dan meminta keputusan Anda.`}
      </p>
      {ready && state.costs.length > 0 && (
        <table>
          <caption className="sr-only">Biaya dan sisa bersih tiap cara jual</caption>
          <thead><tr><th>Cara jual</th><th>Biaya</th><th>Sisa di harga normal</th></tr></thead>
          <tbody>
            {state.costs.map((c) => {
              const left = f.list_price - f.cogs - totalCost(c);
              return (
                <tr key={c.channel + c.payment}>
                  <td><span className="sell-way"><ChannelIcon channel={c.channel} size={14} /><span>{channelName(c.channel)}{c.payment !== "channel" && `, ${paymentName[c.payment]}`}</span></span></td>
                  <td>{rupiah(totalCost(c))}</td>
                  <td className={left < f.min_contribution ? "is-short" : ""}>{rupiah(left)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
      {sku && (
        <>
          <h3>Stok yang tampil di kanal</h3>
          <p>{sku.available} unit bebas dijual{sku.physical_stock !== sku.available && ` dari ${sku.physical_stock} di gudang`}.</p>
          {state.channels.length === 0 ? <p>Belum ada kanal yang terhubung.</p> : (
            <ul>
              {state.channels.map((c) => (
                <li key={c.channel}><ChannelIcon channel={c.channel} size={14} />{channelName(c.channel)}<b>{c.synced_stock ?? "menunggu"}</b></li>
              ))}
            </ul>
          )}
        </>
      )}
    </aside>
  );
}
