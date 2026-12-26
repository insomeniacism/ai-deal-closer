// Membaca CSV produk di browser: memecah baris, menebak kolom, dan mengubah
// teks menjadi angka. Aturan produknya sendiri tetap diperiksa server.
import type { Kind, ProductInput } from "./api";

export type Table = { head: string[]; rows: { line: number; cells: string[] }[] };

/** Teks berkas. Excel lama di Windows tidak menyimpan UTF-8. */
export function decode(bytes: Uint8Array): string {
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
  } catch {
    return new TextDecoder("windows-1252").decode(bytes);
  }
}

/** Pemisahnya ditebak dari judul kolom: Excel berbahasa Indonesia memakai titik koma. */
function separator(text: string) {
  const first = text.replace(/"[^"]*"/g, "").split(/\r?\n/).find((l) => l.trim()) ?? "";
  return [",", ";", "\t"].reduce((best, s) => (first.split(s).length > first.split(best).length ? s : best));
}

export function parseCsv(input: string): Table {
  let text = input.replace(/^\uFEFF/, "");
  const hint = /^sep=(.)\r?\n/i.exec(text); // baris khusus Excel
  if (hint) text = text.slice(hint[0].length);
  const sep = hint?.[1] ?? separator(text);
  const records: { line: number; cells: string[] }[] = [];
  let cells: string[] = [], cell = "", quoted = false, line = 1;
  const end = () => {
    cells.push(cell.trim());
    // Nomor baris mengikuti baris di spreadsheet, termasuk yang kosong.
    if (cells.some(Boolean)) records.push({ line, cells });
    line++;
    cells = [];
    cell = "";
  };
  for (let i = 0; i < text.length; i++) {
    const c = text[i]!;
    if (quoted) {
      if (c !== '"') cell += c;
      else if (text[i + 1] === '"') { cell += '"'; i++; } else quoted = false;
    } else if (c === '"' && cell.trim() === "") { quoted = true; cell = ""; }
    else if (c === sep) { cells.push(cell.trim()); cell = ""; }
    else if (c === "\n") end();
    else if (c !== "\r" || text[i + 1] !== "\n") cell += c;
  }
  if (cell || cells.length) end();
  const [head, ...rows] = records;
  return { head: head?.cells ?? [], rows };
}

export type FieldKey = "code" | "name" | "kind" | "category" | "description" | "list_price" | "cogs" | "min_price" | "min_contribution" | "physical_stock" | "safety_stock" | "booking_fee";

export const fields: { key: FieldKey; label: string; need?: boolean; also: string[] }[] = [
  { key: "code", label: "Kode produk", need: true, also: ["kode", "sku", "kode sku", "code", "variant sku", "kode barang"] },
  { key: "name", label: "Nama produk", need: true, also: ["nama", "nama barang", "name", "title", "product name", "produk"] },
  { key: "list_price", label: "Harga normal", need: true, also: ["harga", "harga jual", "price", "variant price", "list price"] },
  { key: "cogs", label: "Modal", need: true, also: ["modal per unit", "harga modal", "hpp", "harga beli", "cost", "cost per item", "cogs"] },
  { key: "physical_stock", label: "Stok", also: ["stock", "stok di gudang", "jumlah", "qty", "quantity", "variant inventory qty"] },
  { key: "kind", label: "Jenis", also: ["jenis produk", "tipe", "kind"] },
  { key: "category", label: "Kategori", also: ["category", "product category", "type"] },
  { key: "description", label: "Deskripsi", also: ["description", "keterangan", "body html"] },
  { key: "min_price", label: "Harga terendah", also: ["harga minimum", "harga minimal", "min price"] },
  { key: "min_contribution", label: "Sisa bersih minimal", also: ["margin minimal"] },
  { key: "safety_stock", label: "Stok cadangan", also: ["safety stock"] },
  { key: "booking_fee", label: "Booking fee", also: ["uang muka", "tanda jadi", "dp"] },
];

const plain = (s: string) => s.toLowerCase().replace(/[^a-z0-9]+/g, " ").trim();

export type Mapping = Partial<Record<FieldKey, number>>; // nomor kolom

export function guess(head: string[]): Mapping {
  const names = head.map(plain);
  const map: Mapping = {};
  for (const f of fields) {
    const at = [f.label, ...f.also].map((n) => names.indexOf(plain(n))).find((i) => i >= 0 && !Object.values(map).includes(i));
    if (at !== undefined) map[f.key] = at;
  }
  return map;
}

/** "Rp350.000", "350000", "1.250.000,00", dan "19,5" menjadi angka; selain itu null. */
export function toNumber(text: string): number | null {
  let s = text.replace(/^\s*(rp|idr)\.?\s*/i, "").replace(/\s/g, "");
  if (/^\d{1,3}([.,])\d{3}(\1\d{3})*([.,]\d{1,2})?$/.test(s)) s = s.replace(/[.,](?=\d{3}(\D|$))/g, "");
  s = s.replace(",", ".");
  return /^\d+(\.\d+)?$/.test(s) ? Math.round(Number(s)) : null;
}

const kindNames: Record<Kind, string[]> = {
  goods: ["barang", "goods", "produk", "fisik"], single: ["unit tunggal", "unit", "tunggal", "single", "rumah", "mobil"], service: ["jasa", "service", "layanan"],
};

export type Draft = { line: number; name: string; input: ProductInput; error?: string };

/** Satu baris CSV menjadi satu produk. Sel kosong tidak disebut, jadi nilai lama tidak terhapus. */
export function toDrafts(t: Table, map: Mapping, extra: number[]): Draft[] {
  return t.rows.map(({ line, cells }) => {
    const input: ProductInput = {};
    let error: string | undefined;
    for (const f of fields) {
      const at = map[f.key];
      const text = at === undefined ? "" : (cells[at] ?? "");
      if (!text) continue;
      if (f.key === "code" || f.key === "name" || f.key === "category" || f.key === "description") input[f.key] = text;
      else if (f.key === "kind") {
        const kind = (Object.keys(kindNames) as Kind[]).find((k) => kindNames[k].includes(plain(text)));
        if (kind) input.kind = kind;
        else error ??= `Jenis “${text}” tidak dikenal. Pakai barang, unit tunggal, atau jasa`;
      } else {
        const n = toNumber(text);
        if (n === null) error ??= `${f.label} “${text}” bukan angka`;
        else input[f.key] = n;
      }
    }
    const attributes = extra.map((i) => ({ name: t.head[i] ?? "", value: cells[i] ?? "" })).filter((a) => a.name && a.value);
    if (attributes.length) input.attributes = attributes;
    return { line, name: input.name ?? input.code ?? "", input, error };
  });
}
