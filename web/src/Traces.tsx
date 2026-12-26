import type { State, Trace } from "./api";
import { actorName, duration, modelName, toolName } from "./format";

export function Traces({ state }: { state: State }) {
  return (
    <section aria-labelledby="jejak" className="card overflow-hidden">
      <div className="border-b border-line p-4">
        <h2 id="jejak" className="font-display text-[26px] font-normal">Yang dikerjakan agen</h2>
        <p className="text-sm text-soft">Setiap langkah tercatat, terbaru di atas. Buka untuk melihat datanya.</p>
      </div>
      {state.traces.length === 0 ? (
        <p className="p-4 text-soft">Belum ada langkah. Jalankan demo atau kirim chat.</p>
      ) : (
        <ol className="max-h-[560px] divide-y divide-line overflow-y-auto" tabIndex={0} aria-label="Daftar langkah">
          {state.traces.map((t) => <Row key={t.id} t={t} />)}
        </ol>
      )}
    </section>
  );
}

function Row({ t }: { t: Trace }) {
  const human = t.actor !== "agent" && t.actor !== "model" && !t.actor.startsWith("anal") && t.actor !== "pemeriksa";
  return (
    <li>
      <details className="group px-4 py-2.5">
        <summary className="grid cursor-pointer grid-cols-[minmax(0,1fr)_auto] gap-x-3">
          <span className="font-semibold">{toolName(t)}</span>
          <span className="text-sm text-soft">{duration(t.duration_us)}</span>
          <span className={`text-sm ${human ? "text-brand" : "text-soft"}`}>
            {actorName(t)}
            {t.tool.startsWith("llm:") && t.tool !== "llm:aturan-tetap" && `, ${modelName(t.tool.slice(4))}`}
          </span>
          {t.error && <span className="col-span-2 text-sm break-words text-short">Ditahan: {t.error}</span>}
        </summary>
        <Json label="Masukan" text={t.args} />
        <Json label="Hasil" text={t.result} />
      </details>
    </li>
  );
}

function Json({ label, text }: { label: string; text: string }) {
  if (!text || text === "null" || text === "{}") return null;
  let pretty = text;
  try {
    pretty = JSON.stringify(JSON.parse(text), null, 1);
  } catch { /* tampilkan apa adanya */ }
  return (
    <div className="mt-2 text-sm">
      <p className="text-soft">{label}</p>
      <pre className="max-h-48 overflow-auto rounded-xl bg-navy p-3 font-mono text-[12.5px] break-words whitespace-pre-wrap text-mint">{pretty}</pre>
    </div>
  );
}
