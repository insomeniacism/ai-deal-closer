import { useEffect, useMemo, useState, type DragEvent } from "react";
import { post, type ImportResult, type State } from "./api";
import { decode, fields, guess, parseCsv, toDrafts, type Draft, type FieldKey, type Mapping, type Table } from "./csv";
import { rupiah } from "./format";
import { kinds } from "./kinds";
import { Head } from "./Shell";
import { Icon } from "./ui/Icon";
import { Button } from "./ui/ui";

const MAX_ROWS = 1000;
type Line = Draft & { action: "create" | "update" | "error"; message: string };
const actionName = { create: "Baru", update: "Diperbarui", error: "Dilewati" };

/** Impor produk: pilih berkas, cocokkan kolom, periksa, baru simpan. */
export function ImportCsv({ state, refresh }: { state: State; refresh: () => Promise<void> }) {
  const [file, setFile] = useState<{ name: string; table: Table }>();
  const [error, setError] = useState("");

  async function open(f?: File) {
    if (!f) return;
    setFile(undefined);
    const bytes = new Uint8Array(await f.arrayBuffer());
    const table = parseCsv(decode(bytes));
    if (/\.xlsx?$/i.test(f.name) || (bytes[0] === 0x50 && bytes[1] === 0x4b)) setError("Ini berkas Excel. Di Excel atau Google Sheets, simpan dulu sebagai CSV.");
    else if (table.head.length < 2 || table.rows.length === 0) setError("Berkas ini tidak berisi tabel. Baris pertama harus judul kolom, lalu satu produk per baris.");
    else if (table.rows.length > MAX_ROWS) setError(`Berkas ini berisi ${table.rows.length.toLocaleString("id-ID")} baris. Bagi menjadi paling banyak 1.000 baris per berkas.`);
    else {
      setError("");
      setFile({ name: f.name, table });
    }
  }

  return (
    <main className="page">
      <a className="link back" href="#/produk">Semua produk</a>
      <Head title="Impor produk" text="Produk dengan kode yang sama diperbarui, bukan digandakan." />
      {file ? <Check key={file.name + file.table.rows.length} name={file.name} table={file.table} state={state} refresh={refresh} onBack={() => setFile(undefined)} /> : <Pick onFile={open} error={error} />}
    </main>
  );
}

function Pick({ onFile, error }: { onFile: (f?: File) => void; error: string }) {
  const [over, setOver] = useState(false);
  const drag = (on: boolean) => (e: DragEvent) => { e.preventDefault(); setOver(on); };
  return (
    <section className="panel pick">
      <label className={over ? "drop is-over" : "drop"} onDragOver={drag(true)} onDragLeave={drag(false)} onDrop={(e) => { drag(false)(e); onFile(e.dataTransfer.files[0]); }}>
        <Icon name="upload" size={24} />
        <b>Pilih berkas CSV</b>
        <span className="muted">atau seret ke sini, paling banyak 1.000 produk</span>
        <input type="file" accept=".csv,text/csv,text/plain" className="sr-only" onChange={(e) => { onFile(e.target.files?.[0]); e.target.value = ""; }} />
      </label>
      {error && <p role="alert" className="is-short">{error}</p>}
      <div className="pick-help">
        <p>Yang wajib ada: kode, nama, harga normal, dan modal. Harga terendah yang kosong dihitung dari batas bawaan toko. Kolom lain seperti ukuran atau luas tanah ikut disimpan sebagai keterangan.</p>
        <a className="link" href="/contoh-produk.csv" download>Unduh contoh CSV</a>
      </div>
    </section>
  );
}

function Check({ name, table, state, refresh, onBack }: { name: string; table: Table; state: State; refresh: () => Promise<void>; onBack: () => void }) {
  const [map, setMap] = useState<Mapping>(() => guess(table.head));
  const [skip, setSkip] = useState<number[]>([]); // kolom sisa yang tidak ikut disimpan
  const [lines, setLines] = useState<Line[]>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState<ImportResult>();

  const rest = table.head.map((_, i) => i).filter((i) => table.head[i] && !Object.values(map).includes(i));
  const missing = fields.filter((f) => f.need && map[f.key] === undefined);
  const drafts = useMemo(() => toDrafts(table, map, rest.filter((i) => !skip.includes(i))), [table, map, skip]);
  const good = drafts.filter((d) => !d.error);
  const send = (dry_run: boolean) => post<ImportResult>("/api/products/import", { dry_run, rows: good.map((d) => d.input) });

  // Diperiksa server dengan aturan yang sama seperti saat disimpan, tanpa menyimpan apa pun.
  useEffect(() => {
    if (done) return;
    let stale = false;
    setLines(undefined);
    setError("");
    const timer = setTimeout(async () => {
      try {
        const res = good.length && map.code !== undefined ? await send(true) : undefined;
        if (stale) return;
        const checked = new Map(good.map((d, i) => [d, res?.rows[i]]));
        setLines(drafts.map((d) => {
          const r = checked.get(d);
          return { ...d, name: d.name || (r?.name ?? ""), action: d.error ? "error" : (r?.action ?? "error"), message: d.error ?? r?.message ?? "Kode produk belum dicocokkan" };
        }));
      } catch (e) {
        if (!stale) setError((e as Error).message);
      }
    }, 250);
    return () => { stale = true; clearTimeout(timer); };
  }, [drafts, done]);

  async function save() {
    setBusy(true);
    setError("");
    try {
      const res = await send(false);
      await refresh();
      setDone(res);
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy(false);
  }

  const n = (a: Line["action"]) => lines?.filter((l) => l.action === a).length ?? 0;
  const bad = lines?.filter((l) => l.action === "error") ?? [];
  const ready = n("create") + n("update");

  if (done) {
    const skipped = done.failed + drafts.length - good.length;
    return (
      <section className="panel blank">
        <h2 className="t-lg">{done.created + done.updated} produk tersimpan</h2>
        <p className="muted">{[done.created && `${done.created} baru`, done.updated && `${done.updated} diperbarui`, skipped && `${skipped} baris dilewati`].filter(Boolean).join(", ")}. Foto bisa ditambah di halaman tiap produk.</p>
        <p className="btns"><Button tone="mint" href="#/produk">Lihat katalog</Button><Button tone="light" onClick={onBack}>Impor berkas lain</Button></p>
        {bad.length > 0 && <Problems lines={bad} />}
      </section>
    );
  }
  return (
    <div className="import">
      <section aria-labelledby="kolom" className="panel columns">
        <h2 id="kolom">Cocokkan kolom</h2>
        <p className="muted">{name}, {table.rows.length} baris. <button className="link" onClick={onBack}>Ganti berkas</button></p>
        <ul>
          {fields.map((f) => (
            <li key={f.key}>
              <label htmlFor={`kolom-${f.key}`}>{f.label}{f.need && <small className="muted"> wajib</small>}</label>
              <select
                id={`kolom-${f.key}`} value={map[f.key] ?? ""}
                onChange={(e) => {
                  const at = e.target.value === "" ? undefined : Number(e.target.value);
                  // Satu kolom hanya untuk satu isian.
                  const next = Object.fromEntries(Object.entries(map).filter(([k, v]) => k !== f.key && v !== at)) as Mapping;
                  setMap(at === undefined ? next : { ...next, [f.key as FieldKey]: at });
                }}
              >
                <option value="">Tidak ada</option>
                {table.head.map((h, i) => h && <option key={i} value={i}>{h}</option>)}
              </select>
            </li>
          ))}
        </ul>
        {rest.length > 0 && (
          <fieldset className="rest">
            <legend>Simpan juga sebagai keterangan</legend>
            {rest.map((i) => (
              <label key={i} className="check">
                <input type="checkbox" checked={!skip.includes(i)} onChange={() => setSkip(skip.includes(i) ? skip.filter((s) => s !== i) : [...skip, i])} />{table.head[i]}
              </label>
            ))}
          </fieldset>
        )}
      </section>

      <section aria-labelledby="periksa" className="panel preview">
        <header>
          <div>
            <h2 id="periksa">Periksa sebelum disimpan</h2>
            <p className="muted" aria-live="polite">
              {error ? <span className="is-short">{error}</span> : missing.length ? <span className="is-short">Pilih dulu kolom untuk {missing.map((f) => f.label.toLowerCase()).join(", ")}.</span>
                : !lines ? "Memeriksa…" : `${n("create")} baru, ${n("update")} diperbarui, ${bad.length} dilewati`}
            </p>
          </div>
          <Button tone="mint" disabled={busy || !lines || ready === 0} onClick={save}>{busy ? "Menyimpan…" : ready ? `Simpan ${ready} produk` : "Simpan produk"}</Button>
        </header>
        {bad.length > 0 && missing.length === 0 && <Problems lines={bad} />}
        <div className="preview-scroll" tabIndex={0} role="region" aria-label="Pratinjau produk">
          <table>
            <thead><tr><th>Baris</th><th>Produk</th><th>Jenis</th><th>Harga normal</th><th>Modal</th><th>Stok</th><th>Hasil</th></tr></thead>
            <tbody>
              {(lines ?? []).slice(0, 100).map((l) => <Row key={l.line} l={l} old={state.skus.find((s) => s.code.toLowerCase() === l.input.code?.toLowerCase())} />)}
            </tbody>
          </table>
        </div>
        {(lines?.length ?? 0) > 100 && <p className="more muted">Menampilkan 100 baris pertama dari {lines!.length}.</p>}
      </section>
    </div>
  );
}

function Problems({ lines }: { lines: Line[] }) {
  return (
    <div className="problems">
      <h3>{lines.length} baris tidak ikut disimpan</h3>
      <ul>{lines.slice(0, 20).map((l) => <li key={l.line}><b>Baris {l.line}</b><span>{l.name && `${l.name}: `}{l.message}</span></li>)}</ul>
      {lines.length > 20 && <p>Dan {lines.length - 20} baris lain.</p>}
    </div>
  );
}

function Row({ l, old }: { l: Line; old?: State["skus"][number] }) {
  const { input: d } = l;
  const kind = d.kind ?? old?.kind ?? "goods";
  // Angka lama ditampilkan pudar bila berkas tidak menyebutnya.
  const cell = (v: number | undefined, was: number | undefined, show: (n: number) => string) =>
    v !== undefined ? show(v) : was !== undefined ? <span className="muted" title="Tidak berubah">{show(was)}</span> : <span className="muted">Kosong</span>;
  return (
    <tr className={l.action === "error" ? "is-off" : ""}>
      <td>{l.line}</td>
      <td><b>{d.name ?? old?.name ?? "Tanpa nama"}</b><small className="muted">{d.code}</small></td>
      <td>{kinds[kind].name}</td>
      <td>{cell(d.list_price, old?.list_price, rupiah)}</td>
      <td>{cell(d.cogs, old?.cogs, rupiah)}</td>
      <td>{kind === "service" ? <span className="muted">Tanpa stok</span> : cell(d.physical_stock, old?.physical_stock ?? (kind === "single" ? 1 : 0), String)}</td>
      <td><span className={`stage is-${l.action}`}>{actionName[l.action]}</span></td>
    </tr>
  );
}
