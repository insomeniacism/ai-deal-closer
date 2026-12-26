// Dijalankan dengan `npm test` (node membaca TypeScript langsung).
import assert from "node:assert/strict";
import { test } from "node:test";
import { decode, guess, parseCsv, toDrafts, toNumber } from "./csv.ts";

test("koma, titik koma, tanda kutip, dan baris kosong", () => {
  const t = parseCsv('\uFEFFKode;Nama;Harga\r\nA-1;"Kaos ""polos""; hitam";Rp95.000\r\n\r\nB-2;"dua\nbaris";1.250.000,00\r\n');
  assert.deepEqual(t.head, ["Kode", "Nama", "Harga"]);
  assert.deepEqual(t.rows, [
    { line: 2, cells: ["A-1", 'Kaos "polos"; hitam', "Rp95.000"] },
    { line: 4, cells: ["B-2", "dua\nbaris", "1.250.000,00"] },
  ]);
  assert.deepEqual(parseCsv("sep=,\nkode,nama\na,b").rows, [{ line: 2, cells: ["a", "b"] }]);
  assert.deepEqual(parseCsv("").head, []);
});

test("angka", () => {
  for (const [text, want] of [
    ["350000", 350_000], ["Rp350.000", 350_000], ["Rp 1.250.000,00", 1_250_000], ["1,250,000", 1_250_000], ["350000.00", 350_000],
    ["725.000.000", 725_000_000], ["12", 12], ["0", 0], ["habis", null], ["-5", null], ["1.2.3", null], ["10rb", null],
  ] as const) assert.equal(toNumber(text), want, text);
});

test("kolom ditebak, termasuk judul Shopify", () => {
  assert.deepEqual(guess(["Title", "Variant SKU", "Variant Price", "Cost per item", "Warna"]), { name: 0, code: 1, list_price: 2, cogs: 3 });
});

test("sel kosong tidak disebut, kolom lain jadi keterangan", () => {
  const t = parseCsv("Kode,Nama,Harga,Stok,Jenis,Luas tanah\nR-1,Rumah,725.000.000,,rumah,72 m²\nX,,sepuluh,1,barang,");
  const [house, bad] = toDrafts(t, guess(t.head), [5]);
  assert.deepEqual(house!.input, { code: "R-1", name: "Rumah", list_price: 725_000_000, kind: "single", attributes: [{ name: "Luas tanah", value: "72 m²" }] });
  assert.match(bad!.error!, /Harga normal “sepuluh” bukan angka/);
});

test("berkas Excel lama", () => {
  assert.equal(decode(new Uint8Array([0x6d, 0xb2])), "m²");
});
