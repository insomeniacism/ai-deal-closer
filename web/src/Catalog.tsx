import { useState } from "react";
import type { Sku, State } from "./api";
import { priceCheck } from "./deals";
import { rupiah } from "./format";
import { isEmpty, kinds, stockLabel } from "./kinds";
import { Head } from "./Shell";
import { Icon } from "./ui/Icon";
import { Button } from "./ui/ui";
import { Select } from "./ui/Select";

const views = { sell: "Dijual", empty: "Habis", price: "Harga perlu dicek", archived: "Arsip" };
type View = keyof typeof views;
const PAGE = 60;

// Saringan diingat selama aplikasi terbuka, supaya kembali dari satu produk tidak mengulang dari awal.
let last = { view: "sell" as View, query: "", category: "" };

/** Katalog: semua produk toko, bisa dicari dan disaring. */
export function Catalog({ state }: { state: State }) {
  const [f, setF] = useState(last);
  const [shown, setShown] = useState(PAGE);
  const set = (patch: Partial<typeof f>) => { last = { ...f, ...patch }; setF(last); setShown(PAGE); };

  const by: Record<View, Sku[]> = {
    sell: state.skus.filter((s) => !s.archived), empty: state.skus.filter(isEmpty), price: state.skus.filter((s) => !s.archived && priceCheck(state, s).thin), archived: state.skus.filter((s) => s.archived),
  };
  const categories = [...new Set(state.skus.map((s) => s.category).filter(Boolean))].sort((a, b) => a.localeCompare(b));
  const words = f.query.toLowerCase().split(/\s+/).filter(Boolean);
  const list = by[f.view].filter((s) => {
    const text = [s.name, s.code, s.category, ...s.attributes.map((a) => a.value)].join(" ").toLowerCase();
    return (!f.category || s.category === f.category) && words.every((w) => text.includes(w));
  });

  if (state.skus.length === 0) {
    return (
      <main className="page">
        <Head title="Produk" />
        <section className="panel blank">
          <p>Belum ada produk. Agen mulai bisa menawar setelah produk pertama disimpan.</p>
          <p className="btns"><Button tone="mint" href="#/produk/baru">Tambah produk</Button><Button tone="light" href="#/produk/impor">Impor CSV</Button></p>
        </section>
      </main>
    );
  }
  return (
    <main className="page">
      <Head title="Produk">
        <div className="btns"><Button tone="light" href="#/produk/impor">Impor CSV</Button><Button tone="navy" href="#/produk/baru">Tambah produk</Button></div>
      </Head>
      <div className="tools">
        <div className="chips is-always" role="group" aria-label="Status produk">
          {(Object.keys(views) as View[]).filter((v) => v !== "price" || by.price.length > 0 || f.view === v).map((v) => (
            <button key={v} aria-pressed={f.view === v} onClick={() => set({ view: v })}>{views[v]} <span>{by[v].length}</span></button>
          ))}
        </div>
        <label className="search"><Icon name="search" size={16} /><span className="sr-only">Cari produk</span>
          <input type="search" placeholder="Cari nama atau kode" value={f.query} onChange={(e) => set({ query: e.target.value })} />
        </label>
        {categories.length > 1 && (
          <Select label="Kategori" value={f.category} onChange={(category) => set({ category })}
            options={[{ value: "", label: "Semua kategori" }, ...categories.map((c) => ({ value: c, label: c }))]} />
        )}
      </div>
      <section className="panel" aria-label={views[f.view]}>
        {list.length === 0 ? (
          <p className="none muted">
            {words.length || f.category ? "Tidak ada produk yang cocok." : f.view === "empty" ? "Tidak ada produk yang habis." : f.view === "price" ? "Semua harga normal sudah menutup modal dan biaya." : f.view === "archived" ? "Belum ada produk yang diarsipkan." : "Semua produk sedang diarsipkan."}
            {(words.length > 0 || f.category) && <> <button className="link" onClick={() => set({ query: "", category: "" })}>Hapus pencarian</button></>}
          </p>
        ) : (
          <ul className="goods">
            {list.slice(0, shown).map((s) => (
              <li key={s.id}>
                <a href={`#/produk/${s.id}`}>
                  <Photo sku={s} />
                  <span className="goods-name"><b>{s.name}</b><small className="muted">{s.code}</small></span>
                  <span className="goods-kind muted">{s.category || kinds[s.kind].name}</span>
                  <span className="goods-price">{rupiah(s.list_price)}<PriceNote state={state} sku={s} /></span>
                  <span className={isEmpty(s) ? "goods-stock is-short" : "goods-stock"}>{s.archived ? "Diarsipkan" : stockLabel(s)}</span>
                </a>
              </li>
            ))}
          </ul>
        )}
        {list.length > shown && <p className="more"><button className="link" onClick={() => setShown(shown + PAGE)}>Tampilkan {Math.min(PAGE, list.length - shown)} lagi dari {list.length}</button></p>}
      </section>
    </main>
  );
}

function PriceNote({ state, sku }: { state: State; sku: Sku }) {
  const p = priceCheck(state, sku);
  if (sku.archived || !p.thin) return <small className="muted">terendah {rupiah(sku.min_price)}</small>;
  return <small className="is-short">{p.loss ? `rugi ${rupiah(-p.left)}` : `sisa ${rupiah(p.left)}`}</small>;
}

export const photoUrl = (s: Sku) => (s.photo_version ? `/api/products/${s.id}/photo?v=${s.photo_version}` : undefined);

function Photo({ sku }: { sku: Sku }) {
  const url = photoUrl(sku);
  return <span className="thumb">{url ? <img src={url} alt="" loading="lazy" /> : <Icon name={kinds[sku.kind].icon} size={18} />}</span>;
}
