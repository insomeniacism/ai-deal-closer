import type { Kind, Sku } from "./api";
import type { IconName } from "./ui/Icon";

export const kinds: Record<Kind, { name: string; note: string; icon: IconName }> = {
  goods: { name: "Barang", note: "Punya stok, bisa dibeli lebih dari satu", icon: "package" },
  single: { name: "Unit tunggal", note: "Hanya ada satu, seperti rumah atau mobil", icon: "house" },
  service: { name: "Jasa", note: "Tidak memakai stok", icon: "wrench" },
};

export function stockLabel(s: Sku) {
  if (s.kind === "service") return "Tanpa stok";
  if (s.kind === "single") return s.physical_stock === 0 ? "Terjual" : s.available ? "Tersedia" : "Sedang dipesan";
  if (s.available) return `${s.available} bebas`;
  return s.physical_stock ? "Tidak ada yang bebas" : "Habis";
}

export const isEmpty = (s: Sku) => !s.archived && s.available === 0;
