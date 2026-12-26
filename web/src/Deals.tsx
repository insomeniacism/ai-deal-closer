import { useState } from "react";
import type { Act } from "./App";
import type { Demand, Sku, State } from "./api";
import { channelName, costParts, parse, paymentName, rupiah, statusName } from "./format";

const order: Demand["status"][] = ["reserved", "fulfilled", "needs_approval", "new", "waitlisted", "conflict", "rejected", "expired", "released"];

export function Deals({ state, sku, act }: { state: State; sku: Sku; act: Act }) {
  const demands = [...state.demands].sort(
    (a, b) => order.indexOf(a.status) - order.indexOf(b.status) || b.contribution - a.contribution,
  );
  // Skala bersama, supaya panjang batang antar-buyer bisa dibandingkan.
  const scale = Math.max(sku.min_contribution * 1.5, ...demands.map((d) => d.price - d.cogs));
  const compare = state.comparison;
  const preset = state.demands.filter((d) => d.conversation_id === null).length >= 4;

  return (
    <section aria-labelledby="deal" className="card p-4 sm:p-6">
      <h2 id="deal" className="font-display text-[28px] font-normal">Deal yang sedang berjalan</h2>
      {demands.length === 0 ? (
        <p className="mt-2 max-w-prose text-soft">
          Belum ada permintaan. Jalankan skenario demo untuk melihat agen menutup transaksi dengan {sku.physical_stock} unit yang tersedia, atau mulai chat sebagai buyer.
        </p>
      ) : (
        <>
          <p className="mt-1 max-w-prose text-soft">
            Harga jual setelah modal {rupiah(sku.cogs)}. <Key className="bg-keep" /> sisa untuk toko, <Key className="cost" /> habis untuk biaya.
            Garis tegak adalah batas minimum owner, {rupiah(sku.min_contribution)}.
          </p>
          <ul className="mt-3 divide-y divide-line">
            {demands.map((d) => (
              <Deal key={d.id} d={d} state={state} sku={sku} scale={scale} act={act} />
            ))}
          </ul>
          {preset && compare && (
            <p className="mt-3 max-w-prose rounded-2xl border border-line bg-panel px-4 py-3">
              Kalau dua unit ini diberikan ke harga tertinggi, sisanya {rupiah(compare.naive.contribution)}. Pilihan mesin menyisakan{" "}
              <strong className="text-keep">{rupiah(compare.engine.contribution)}</strong>, lebih sehat {rupiah(compare.engine.contribution - compare.naive.contribution)} walau
              omzetnya {rupiah(compare.naive.revenue - compare.engine.revenue)} lebih rendah.
            </p>
          )}
        </>
      )}
    </section>
  );
}

const Key = ({ className }: { className: string }) => (
  <span aria-hidden className={`mr-0.5 inline-block h-3 w-5 rounded-xs align-[-1px] ${className}`} />
);

function Deal({ d, state, sku, scale, act }: { d: Demand; state: State; sku: Sku; scale: number; act: Act }) {
  const [busy, setBusy] = useState(false);
  const costs = costParts.map(([k, label]) => [label, d[k] as number] as const).filter(([, n]) => n > 0);
  const short = d.contribution < sku.min_contribution;
  const pct = (n: number) => `${(Math.max(0, n) / scale) * 100}%`;
  const bill = state.orders.find((o) => o.demand_id === d.id);
  const offer = state.offers.find((o) => o.demand_id === d.id && o.status === "open");
  const terms = offer && parse<{ price: number; payment: Demand["payment"] } | null>(offer.terms, null);
  const waived = state.approvals.some((a) => a.demand_id === d.id && a.status === "approved" && a.price === d.price && a.payment === d.payment);
  const closed = ["rejected", "expired", "released", "conflict"].includes(d.status);

  const run = async (path: string) => {
    setBusy(true);
    await act(path);
    setBusy(false);
  };

  return (
    <li className={`grid gap-x-5 gap-y-2 py-4 sm:grid-cols-[180px_minmax(0,1fr)] ${closed ? "opacity-70" : ""}`}>
      <div>
        <h3 className="text-base leading-tight">{d.buyer}</h3>
        <p className="text-sm text-soft">
          {channelName(d.channel)}, {paymentName[d.payment]}
        </p>
        <p className="mt-0.5">
          {d.qty > 1 && `${d.qty} × `}
          {rupiah(d.price)}
        </p>
      </div>
      <div className="min-w-0">
        <div className="mb-1 flex flex-wrap items-baseline justify-between gap-x-4">
          <p>
            <strong className={`text-lg ${short ? "text-short" : "text-keep"}`}>{rupiah(d.contribution)}</strong> sisa
            {d.qty > 1 && " per unit"}
            {short && `, kurang ${rupiah(sku.min_contribution - d.contribution)}${waived ? ", disetujui owner" : ""}`}
          </p>
          <Status status={d.status} />
        </div>
        <div className="relative h-7">
          <div className="flex h-full overflow-hidden rounded-sm" aria-hidden>
            <span className={`grow ${short ? "bg-short" : "bg-keep"}`} style={{ width: pct(d.contribution), flex: "none" }} />
            <span className="cost grow" style={{ width: pct(d.price - d.cogs - Math.max(0, d.contribution)), flex: "none" }} />
          </div>
          <span aria-hidden className="absolute -inset-y-1 w-[3px] bg-ink" style={{ left: pct(sku.min_contribution) }} />
        </div>
        <details className="mt-1.5 text-sm text-soft">
          <summary className="w-fit cursor-pointer py-0.5 hover:text-ink">
            Biaya {rupiah(costs.reduce((n, [, c]) => n + c, 0))}
          </summary>
          <dl className="mt-1 grid w-fit grid-cols-[auto_auto] gap-x-6">
            {costs.map(([label, n]) => (
              <div key={label} className="contents">
                <dt>{label}</dt>
                <dd className="text-right">{rupiah(n)}</dd>
              </div>
            ))}
          </dl>
        </details>
        {d.status === "reserved" && bill?.status === "pending" && d.conversation_id === null && (
          <button
            className="btn-plain mt-2"
            disabled={busy}
            onClick={() => run(d.payment === "channel" ? `/api/simulator/orders/${bill.id}/pay` : `/pay/${bill.payment_token}`)}
          >
            Bayar {rupiah(bill.amount)} sebagai buyer
          </button>
        )}
        {bill?.status === "refund_due" && <p className="mt-2 text-short">Uang masuk setelah stok dilepas. Kembalikan {rupiah(bill.amount)} ke buyer.</p>}
        {d.status === "needs_approval" && terms && d.conversation_id === null && (
          <button className="btn-plain mt-2" disabled={busy} onClick={() => run(`/api/demands/${d.id}/accept-offer`)}>
            Sebagai buyer, terima {rupiah(terms.price)} dengan {paymentName[terms.payment]}
          </button>
        )}
      </div>
    </li>
  );
}

function Status({ status }: { status: Demand["status"] }) {
  const look =
    status === "reserved" || status === "fulfilled" ? "bg-brand text-white"
    : status === "needs_approval" ? "bg-wait"
    : status === "conflict" || status === "rejected" ? "bg-short text-white"
    : "bg-panel";
  return <span className={`rounded-sm px-2 py-0.5 text-sm font-semibold ${look}`}>{statusName[status]}</span>;
}
