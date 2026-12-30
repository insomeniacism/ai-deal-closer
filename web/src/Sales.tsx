import { useEffect, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";
import type { SalesReport, SalesTotal, State } from "./api";
import { channelLabel, isSimulated, rupiah } from "./format";
import { Head } from "./Shell";
import { ChannelIcon } from "./ui/Icon";
import { Info } from "./ui/Info";
import { Button } from "./ui/ui";

type Days = 7 | 30;

/** Perkembangan penjualan yang sudah dibayar. Semua angkanya dihitung server. */
export function Sales({ state, onExpired }: { state: State; onExpired: () => void }) {
  const [days, setDays] = useState<Days>(7);
  const [report, setReport] = useState<SalesReport>();
  const [failed, setFailed] = useState(false);
  const [again, setAgain] = useState(0);
  // Dimuat ulang hanya bila ada chat, tawaran, invoice, atau pembayaran baru.
  const seen = [state.sales.orders, state.sales.revenue, state.conversations[0]?.id, state.demands[0]?.id, state.orders[0]?.id].join();

  useEffect(() => {
    const stop = new AbortController();
    fetch(`/api/sales?days=${days}`, { signal: stop.signal })
      .then(async (res) => {
        if (res.status === 401) return onExpired();
        if (!res.ok) throw new Error();
        setReport(await res.json());
        setFailed(false);
      })
      .catch(() => stop.signal.aborted || setFailed(true));
    return () => stop.abort();
  }, [days, seen, again, onExpired]);

  return (
    <main className="page">
      <Head title="Penjualan">
        <div className="chips is-always" role="group" aria-label="Periode">
          {([7, 30] as const).map((n) => <button key={n} aria-pressed={days === n} onClick={() => setDays(n)}>{n} hari terakhir</button>)}
        </div>
      </Head>
      {failed && (
        <section className="panel blank"><p>Laporan gagal dimuat.</p><Button tone="light" onClick={() => setAgain(again + 1)}>Coba lagi</Button></section>
      )}
      {report && !failed && <Report r={report} old={report.days !== days} />}
      {!report && !failed && <p className="muted" role="status">Menghitung penjualan…</p>}
    </main>
  );
}

function Report({ r, old }: { r: SalesReport; old: boolean }) {
  const { total: t, previous: p, funnel: f } = r;
  const top = r.products.slice(0, 5);
  const step = (label: string, n: number, note: string) => ({ key: label, label, value: String(n), part: f.chats ? n / f.chats : 0, note });
  const share = (n: number) => `${Math.round((n / f.chats) * 100)}% dari chat masuk`;
  return (
    <div className={old ? "sales is-old" : "sales"} aria-busy={old}>
      <section aria-label="Total" className="panel totals is-wide">
        <dl>
          <Total label="Omzet" value={rupiah(t.revenue)} now={t.revenue} before={p.revenue} was={rupiah(p.revenue)} r={r} />
          <Total label="Untung" value={rupiah(t.profit)} now={t.profit} before={p.profit} was={rupiah(p.profit)} r={r} />
          <Total label="Pesanan terbayar" value={String(t.orders)} now={t.orders} before={p.orders} was={`${p.orders} pesanan`} r={r} />
        </dl>
        {r.booking > 0 && <p className="muted">Omzet ini termasuk booking fee {rupiah(r.booking)}. Untung dari deal itu belum dihitung, karena sisa harganya belum dibayar lewat aplikasi.</p>}
      </section>

      <section aria-labelledby="harian" className="panel is-wide">
        <h2 id="harian">Omzet per hari</h2>
        {t.orders ? <Daily days={r.daily} /> : <p className="muted">Belum ada pembayaran di periode ini.</p>}
      </section>

      <section aria-labelledby="produk-laris" className="panel">
        <h2 id="produk-laris">Produk terlaris{r.products.length > top.length && <small className="muted">{top.length} dari {r.products.length} produk</small>}</h2>
        {top.length ? (
          <Bars rows={top.map((s) => ({ key: String(s.sku_id), label: <a href={`#/produk/${s.sku_id}`}>{s.name}</a>, value: rupiah(s.revenue), part: s.revenue / top[0].revenue, note: `${s.qty} terjual` }))} />
        ) : <p className="muted">Belum ada produk yang terjual di periode ini.</p>}
      </section>

      <section aria-labelledby="per-kanal" className="panel">
        <h2 id="per-kanal" className="has-info">Per kanal{r.channels.some((c) => isSimulated(c.channel)) && <Info label="Penjelasan penjualan per kanal" text="Penjualan dari Shopify, Shopee, serta Tokopedia & TikTok Shop adalah data contoh dari simulator, karena marketplace belum tersambung sungguhan." />}</h2>
        {r.channels.length ? (
          <Bars rows={r.channels.map((c) => ({ key: c.channel, label: <><ChannelIcon channel={c.channel} size={14} />{channelLabel(c.channel)}</>, value: rupiah(c.revenue), part: c.revenue / r.channels[0].revenue, note: `${c.orders} pesanan` }))} />
        ) : <p className="muted">Belum ada pesanan terbayar di periode ini.</p>}
      </section>

      <section aria-labelledby="hasil-chat" className="panel is-wide">
        <h2 id="hasil-chat">Dari chat sampai dibayar</h2>
        {f.chats ? (
          <>
            <p className="muted">Chat yang dimulai di periode ini. Pesanan marketplace tidak dihitung di sini, karena datang sudah dibayar.</p>
            <Bars rows={[step("Chat masuk", f.chats, "Semua buyer yang memulai chat"), step("Menawar", f.bids, share(f.bids)), step("Dapat invoice", f.invoiced, share(f.invoiced)), step("Terbayar", f.paid, share(f.paid))]} />
          </>
        ) : <p className="muted">Belum ada chat baru di periode ini.</p>}
      </section>
    </div>
  );
}

function Total({ label, value, now, before, was, r }: { label: string; value: string; now: number; before: number; was: string; r: SalesReport }) {
  const change = before > 0 ? Math.round(((now - before) / before) * 100) : 0;
  return (
    <div>
      <dt>{label}</dt>
      <dd>{value}</dd>
      <dd className="delta">
        {r.previous.orders === 0 ? `Belum ada pembanding dari ${r.days} hari sebelumnya`
          : <>{before > 0 && change !== 0 && <b className={change < 0 ? "is-short" : ""}>{change > 0 ? "Naik" : "Turun"} {Math.abs(change)}% </b>}{before > 0 && change !== 0 ? "dari" : "Sebelumnya"} {was}</>}
      </dd>
    </div>
  );
}

function Bars({ rows }: { rows: { key: string; label: ReactNode; value: string; part: number; note: string }[] }) {
  return (
    <ul className="bars">
      {rows.map((r) => (
        <li key={r.key}><span>{r.label}</span><b>{r.value}</b><i aria-hidden="true" style={{ "--w": `${r.part * 100}%` } as CSSProperties} /><small>{r.note}</small></li>
      ))}
    </ul>
  );
}

/* ---------- Grafik harian ---------- */

const zone = { timeZone: "Asia/Jakarta" } as const; // server membagi harinya menurut WIB
const long = new Intl.DateTimeFormat("id-ID", { weekday: "long", day: "numeric", month: "long", ...zone });
const short = new Intl.DateTimeFormat("id-ID", { day: "numeric", month: "short", ...zone });
const week = new Intl.DateTimeFormat("id-ID", { weekday: "short", day: "numeric", ...zone });
const at = (date: string) => new Date(`${date}T00:00:00+07:00`);
const brief = new Intl.NumberFormat("id-ID", { notation: "compact", maximumFractionDigits: 1 });

/** Jarak garis bantu yang bulat: 1, 2, 2,5, atau 5 kali pangkat sepuluh. */
function spacing(max: number) {
  const raw = max / 4, power = 10 ** Math.floor(Math.log10(raw));
  return [1, 2, 2.5, 5, 10].map((n) => n * power).find((n) => n >= raw)!;
}

function Daily({ days }: { days: ({ date: string } & SalesTotal)[] }) {
  const [picked, setPicked] = useState<number>();
  const gap = spacing(Math.max(...days.map((d) => d.revenue)));
  const lines = Math.ceil(Math.max(...days.map((d) => d.revenue)) / gap);
  const top = gap * lines;
  const isWeek = days.length <= 7;
  const day = picked === undefined ? undefined : days[picked];
  const move = (e: KeyboardEvent) => {
    const to = { ArrowLeft: (picked ?? days.length) - 1, ArrowRight: (picked ?? -1) + 1, Home: 0, End: days.length - 1 }[e.key];
    if (e.key === "Escape") setPicked(undefined);
    if (to === undefined) return;
    e.preventDefault();
    setPicked(Math.min(Math.max(to, 0), days.length - 1));
  };
  return (
    <>
      <div className="plot" tabIndex={0} role="group" aria-label="Grafik omzet per hari. Tekan panah kiri atau kanan untuk membaca tiap hari." onKeyDown={move} onBlur={() => setPicked(undefined)} onPointerLeave={() => setPicked(undefined)}>
        <div className="plot-area">
          {Array.from({ length: lines + 1 }, (_, i) => <div key={i} className={i ? "plot-line" : "plot-line is-base"} style={{ bottom: `${(i / lines) * 100}%` }}><span>{i ? brief.format(i * gap) : "0"}</span></div>)}
          <ol className={day ? "plot-bars is-picking" : "plot-bars"} aria-hidden="true">
            {days.map((d, i) => (
              <li key={d.date} className={i === picked ? "is-at" : ""} onPointerEnter={() => setPicked(i)} onPointerDown={() => setPicked(i)}><i style={{ height: `${(d.revenue / top) * 100}%` }} /></li>
            ))}
          </ol>
          {day && (
            <p className="tip" role="status" style={{ left: `clamp(102px, ${((picked! + 0.5) / days.length) * 100}%, calc(100% - 102px))` }}>
              <b>{rupiah(day.revenue)}</b>{long.format(at(day.date))}<br />{day.orders ? `${day.orders} pesanan, untung ${rupiah(day.profit)}` : "Tidak ada pembayaran"}
            </p>
          )}
        </div>
        <ol className={isWeek ? "plot-days is-week" : "plot-days"} aria-hidden="true">
          {days.map((d, i) => <li key={d.date}>{isWeek ? week.format(at(d.date)) : (days.length - 1 - i) % 7 === 0 ? short.format(at(d.date)) : ""}</li>)}
        </ol>
      </div>
      <details className="as-table">
        <summary className="link">Lihat sebagai tabel</summary>
        <div>
          <table>
            <thead><tr><th scope="col">Tanggal</th><th scope="col">Omzet</th><th scope="col">Untung</th><th scope="col">Pesanan</th></tr></thead>
            <tbody>{days.toReversed().map((d) => <tr key={d.date}><td>{short.format(at(d.date))}</td><td>{rupiah(d.revenue)}</td><td>{rupiah(d.profit)}</td><td>{d.orders}</td></tr>)}</tbody>
          </table>
        </div>
      </details>
    </>
  );
}
