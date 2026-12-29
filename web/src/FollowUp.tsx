import { useState } from "react";
import type { Act } from "./App";
import type { FollowUp } from "./api";
import type { Deal } from "./deals";
import { ago, when } from "./format";
import { Button } from "./ui/ui";

const why = (f: FollowUp) => (f.kind === "unpaid" ? `Belum membayar, batasnya ${when(f.due_at!)}` : `Belum membalas sejak ${ago(f.since)}`);

const SHOWN = 3;

/** Buyer yang berhenti di tengah jalan, dengan pesan yang tinggal dikirim. */
export function FollowUps({ deals, act }: { deals: Deal[]; act: Act }) {
  const [all, setAll] = useState(false);
  const waiting = deals.filter((d) => d.followUp).sort((a, b) => a.followUp!.since - b.followUp!.since);
  if (waiting.length === 0) return null;
  return (
    <section aria-labelledby="follow-up" className="panel follow-ups">
      <h2 id="follow-up">Perlu follow-up</h2>
      <p className="muted">Pesannya sudah disiapkan. Buyer baru menerimanya setelah Anda menekan Kirim, lalu agen melanjutkan bila ia membalas.</p>
      <ul>
        {waiting.slice(0, all ? undefined : SHOWN).map((d) => (
          <li key={d.key + d.followUp!.kind}>
            <p className="follow-who"><a href={d.href}>{d.buyer}</a><small>{why(d.followUp!)}</small></p>
            <Draft deal={d} f={d.followUp!} act={act} />
          </li>
        ))}
      </ul>
      {!all && waiting.length > SHOWN && <button className="link" onClick={() => setAll(true)}>Tampilkan {waiting.length - SHOWN} lainnya</button>}
    </section>
  );
}

/** Kartu yang sama di bawah isi chatnya. */
export function FollowUpCard({ deal, f, act }: { deal: Deal; f: FollowUp; act: Act }) {
  return <Draft deal={deal} f={f} act={act} head />;
}

function Draft({ deal, f, act, head }: { deal: Deal; f: FollowUp; act: Act; head?: boolean }) {
  const [text, setText] = useState<string>(); // terisi selama diubah
  const [busy, setBusy] = useState(false);
  const run = async (path: string, body?: unknown) => {
    setBusy(true);
    await act(`/api/conversations/${f.conversation_id}/follow-up${path}`, body);
    setBusy(false);
  };
  const editing = text !== undefined;
  return (
    <form className="follow-card" onSubmit={(e) => { e.preventDefault(); void run("", { text: (text ?? f.text).trim() }); }}>
      {head && <p className="follow-why"><b>Perlu follow-up</b><small className="muted">{why(f)}. Pesan ini belum terkirim.</small></p>}
      {editing
        ? <label><span className="sr-only">Pesan untuk {deal.buyer}</span><textarea autoFocus required maxLength={500} value={text} onChange={(e) => setText(e.target.value)} /></label>
        : <blockquote>{f.text}</blockquote>}
      <div className="follow-btns">
        <Button type="submit" tone="navy" disabled={busy || (editing && !text.trim())}>Kirim</Button>
        {editing
          ? <Button tone="light" disabled={busy} onClick={() => setText(undefined)}>Batal ubah</Button>
          : <Button tone="light" disabled={busy} onClick={() => setText(f.text)}>Ubah</Button>}
        {!editing && <Button tone="light" disabled={busy} onClick={() => run("/skip")}>Lewati</Button>}
      </div>
    </form>
  );
}
