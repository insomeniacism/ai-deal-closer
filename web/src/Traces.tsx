import type { Trace } from "./api";
import { actorName, duration, modelName, toolName, when } from "./format";
import { Icon } from "./ui/Icon";

const thinking = (t: Trace) => t.tool.startsWith("llm:");

const analyst = (t: Trace) => t.actor.startsWith("analis_");

/** Langkah berurutan dari pelaku yang sama dibaca sebagai satu kegiatan. Dua analis bekerja bersamaan, jadi langkahnya boleh berselang. */
function group(traces: Trace[]) {
  const groups: Trace[][] = [];
  for (const t of traces) {
    const near = analyst(t) ? groups.slice(groups.findLastIndex((g) => !analyst(g[0])) + 1) : groups.slice(-1);
    const same = near.findLast((g) => actorName(g[0]) === actorName(t) && g[0].run_id === t.run_id);
    if (same) same.push(t);
    else groups.push([t]);
  }
  return groups;
}

/** Bukti kerja agen untuk satu deal, tertutup sampai diminta. */
export function Traces({ traces }: { traces: Trace[] }) {
  return (
    <details className="log">
      <summary className="t-lg">Langkah agen<Icon name="chevronDown" size={18} /></summary>
      {/* Kunci memakai langkah tertua, supaya rincian yang dibuka tidak tertutup saat langkah baru masuk. */}
      <ol>{group(traces).map((g) => <Activity key={g.at(-1)!.id} steps={g} />)}</ol>
    </details>
  );
}

function Activity({ steps }: { steps: Trace[] }) {
  const oldestFirst = [...steps].reverse();
  const acts = oldestFirst.filter((t) => !thinking(t));
  const names = [...new Set((acts.length ? acts : oldestFirst).map(toolName))];
  const model = steps.find((t) => thinking(t) && t.tool !== "llm:aturan-tetap");
  const errors = steps.filter((t) => t.error);
  return (
    <li className={errors.length ? "is-short" : ""}>
      <details>
        <summary>
          <span className="log-who">{actorName(steps[0])}{model && <small>{modelName(model.tool.slice(4))}</small>}</span>
          <time>{when(oldestFirst[0].created_at)}</time>
          <span className="log-what">{names.map((n, i) => (i ? n[0].toLowerCase() + n.slice(1) : n)).join(", ")}</span>
          <Icon name="chevronDown" size={14} />
          {errors.map((t) => <span key={t.id} className="log-error">Ditahan: {t.error}</span>)}
        </summary>
        <ol>
          {oldestFirst.map((t) => (
            <li key={t.id}>
              <p>{toolName(t)}<span>{duration(t.duration_us)}</span></p>
              <Json label="Masukan" text={t.args} />
              <Json label="Hasil" text={t.result} />
            </li>
          ))}
        </ol>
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
  return <><p className="muted">{label}</p><pre tabIndex={0}>{pretty}</pre></>;
}
