import { useEffect, useState } from "react";
import type { Sku, State } from "./api";
import { channelName, rupiah } from "./format";

const maxBoxes = 12;

/** Rak stok: satu kotak per unit fisik, dan siapa yang memegang janjinya. */
export function Shelf({ state, sku }: { state: State; sku: Sku }) {
  const held = state.promises
    .filter((p) => p.status === "active")
    .flatMap((p) => {
      const d = state.demands.find((d) => d.id === p.demand_id);
      return Array.from({ length: p.qty }, () => ({ buyer: d?.buyer ?? "Buyer", channel: d?.channel ?? "", until: p.expires_at }));
    });
  const boxes = Array.from({ length: Math.min(sku.physical_stock, maxBoxes) }, (_, i) => held[i]);
  const sold = state.demands.filter((d) => d.status === "fulfilled").reduce((n, d) => n + d.qty, 0);

  return (
    <section aria-labelledby="rak">
      <div className="flex flex-wrap items-baseline gap-x-4">
        <h2 id="rak" className="font-display text-[28px] font-normal">{sku.name}</h2>
        <p className="text-soft">
          {sku.physical_stock} di gudang, {sku.available} bebas dijual{sold > 0 && `, ${sold} terjual`}. Harga normal {rupiah(sku.list_price)}.
        </p>
      </div>
      <ul className="mt-3 grid grid-cols-[repeat(auto-fit,minmax(150px,1fr))] gap-2">
        {boxes.map((h, i) => (
          <li key={i} className={`relative min-h-24 rounded-[16px] border border-line px-4 pt-5 pb-3 ${h ? "bg-brand text-white" : "bg-white"}`}>
            <span className={`absolute inset-x-0 top-0 h-2.5 rounded-t-[16px] ${h ? "bg-mint/70" : "bg-panel"}`} aria-hidden />
            {h ? (
              <>
                <p className="text-lg leading-tight font-semibold">{h.buyer}</p>
                <p className="text-white/85">{channelName(h.channel)}, <Countdown until={h.until} /></p>
              </>
            ) : i >= sku.physical_stock - sku.safety_stock ? (
              <p className="text-soft">Stok pengaman</p>
            ) : (
              <p className="text-soft">Belum dijanjikan</p>
            )}
          </li>
        ))}
        {sku.physical_stock === 0 && <li className="py-5 text-soft">Rak kosong. Semua unit sudah terjual.</li>}
        {sku.physical_stock > maxBoxes && <li className="self-center px-4 text-soft">dan {sku.physical_stock - maxBoxes} unit lagi</li>}
      </ul>
      <p className="mt-2 text-sm text-soft">
        Stok yang tampil di kanal:{" "}
        {state.channels.map((c) => `${channelName(c.channel)} ${c.synced_stock ?? "belum sinkron"}`).join(", ")}.
        {state.restock.qty > 0 &&
          ` Usulan restock ${state.restock.qty} unit untuk ${state.restock.buyers} buyer di daftar tunggu, potensi sisa ${rupiah(state.restock.contribution)}.`}
      </p>
    </section>
  );
}

function Countdown({ until }: { until: number }) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const s = Math.max(0, Math.round((until - now) / 1000));
  return <>{s > 0 ? `bayar dalam ${Math.floor(s / 60)}.${String(s % 60).padStart(2, "0")}` : "waktu bayar habis"}</>;
}
