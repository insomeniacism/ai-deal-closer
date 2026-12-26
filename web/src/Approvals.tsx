import { useState } from "react";
import type { Act } from "./App";
import type { Approval, Sku, State, Task } from "./api";
import { channelName, modelName, parse, paymentName, rupiah } from "./format";

export function Approvals({ state, sku, act }: { state: State; sku: Sku; act: Act }) {
  const pending = state.approvals.filter((a) => a.status === "pending");
  return pending.map((a) => <Card key={a.id} a={a} state={state} sku={sku} act={act} />);
}

const advice: Record<string, string> = { approve: "Setujui", reject: "Tolak", counter: "Tawar balik" };

function Card({ a, state, sku, act }: { a: Approval; state: State; sku: Sku; act: Act }) {
  const [busy, setBusy] = useState(false);
  const d = state.demands.find((d) => d.id === a.demand_id);
  const gap = sku.min_contribution - a.contribution;
  const fits = sku.available >= a.qty;
  const decide = async (approve: boolean) => {
    setBusy(true);
    await act(`/api/approvals/${a.id}`, { approve });
    setBusy(false);
  };

  return (
    <section aria-label={`Persetujuan untuk ${d?.buyer ?? "buyer"}`} className="rounded-[20px] border border-keep/40 bg-mint/10 p-5 sm:p-6">
      <h2>
        {d?.buyer ?? "Buyer"} minta {rupiah(a.price)} dengan {paymentName[a.payment]}
      </h2>
      <p className="mt-1 max-w-prose">
        {a.qty} unit lewat {channelName(d?.channel ?? "")}. Sisa untuk toko {rupiah(a.contribution)}
        {gap > 0 ? <strong className="text-short">, kurang {rupiah(gap)} dari batas Anda</strong> : ", masih di atas batas sisa Anda"}.
      </p>
      <p className="mt-1 max-w-prose text-soft">Alasan pengajuan: {a.reason}</p>

      <div className="mt-4 grid gap-4 sm:grid-cols-2">
        <Finding title="Analis harga" task={state.tasks.find((t) => t.approval_id === a.id && t.role === "analis_harga")} />
        <Finding title="Analis stok" task={state.tasks.find((t) => t.approval_id === a.id && t.role === "analis_stok")} />
      </div>

      <div className="mt-4 flex flex-wrap items-center gap-3 border-t border-line pt-4">
        <button className="btn-main" disabled={busy} onClick={() => decide(true)}>Setujui</button>
        <button className="btn-plain" disabled={busy} onClick={() => decide(false)}>Tolak</button>
        <p className="min-w-52 flex-1 text-sm text-soft">
          {fits
            ? "Bila disetujui, stok bisa dijanjikan ke buyer ini. Bila ditolak, stok tetap bebas untuk deal lain."
            : "Stok sudah habis dijanjikan. Bila disetujui, buyer ini masuk daftar tunggu."}
        </p>
      </div>
    </section>
  );
}

function Finding({ title, task }: { title: string; task?: Task }) {
  const f = parse<{ recommendation?: string; summary?: string; points?: string[] }>(task?.result ?? "{}", {});
  return (
    <div>
      <h3>
        {title}
        {f.recommendation && <>: {advice[f.recommendation]?.toLowerCase() ?? f.recommendation}</>}
      </h3>
      {!task || task.status === "running" ? (
        <p className="text-soft">Sedang menilai…</p>
      ) : task.status === "failed" ? (
        <p className="text-soft">Analisis gagal. Anda tetap bisa memutuskan dari angka di atas.</p>
      ) : (
        <>
          <p>{f.summary}</p>
          {!!f.points?.length && (
            <ul className="mt-1 list-disc pl-5 text-soft">{f.points.map((p, i) => <li key={i}>{p}</li>)}</ul>
          )}
          <p className="mt-1 text-sm text-soft">Oleh {modelName(task.model)}</p>
        </>
      )}
    </div>
  );
}
