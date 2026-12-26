import { photoUrl } from "./Catalog";
import { countLabel, paidOf, stageName, stages, sumOf, valueOf, type Deal, type Stage } from "./deals";
import { ago, channelName, rupiah } from "./format";
import { Head } from "./Shell";
import { ChannelIcon } from "./ui/Icon";
import { Button } from "./ui/ui";
import { useFlip } from "./useFlip";

const empty: Record<Stage, string> = {
  nego: "Tidak ada tawar-menawar yang berjalan.", owner: "Tidak ada yang menunggu Anda.", pay: "Tidak ada tagihan terbuka.",
  paid: "Belum ada yang terbayar.", lost: "Tidak ada deal yang batal.",
};

/** Semua deal: papan per tahap, atau daftar satu tahap. */
export function Deals({ deals, stage }: { deals: Deal[]; stage?: Stage }) {
  const by = (s: Stage) => deals.filter((d) => d.stage === s);
  const list = stage ? by(stage) : by("lost");
  return (
    <main className="page">
      <Head title={stage ? stageName[stage] : "Deal"} text={stage ? summary(stage, list) : undefined}>
        <span className="only-small"><Button tone="light" href="#/invoice">Invoice</Button></span>
      </Head>
      <nav className="chips" aria-label="Saring menurut tahap">
        <a href="#/deal" aria-current={stage ? undefined : "page"}>Semua</a>
        {([...stages, "lost"] as Stage[]).map((s) => (
          <a key={s} href={`#/deal/${s}`} aria-current={stage === s ? "page" : undefined}>{stageName[s]} <span>{by(s).length}</span></a>
        ))}
      </nav>
      {stage ? list.length > 0 && <section className="panel" aria-label={stageName[stage]}><Rows deals={list} plain /></section> : (
        <>
          <Board by={by} />
          {list.length > 0 && <section aria-labelledby="tidak-jadi" className="panel"><h2 id="tidak-jadi">{stageName.lost}</h2><Rows deals={list} plain /></section>}
        </>
      )}
    </main>
  );
}

const LIMIT = 8; // kolom Terbayar terus bertambah, jadi yang lama dibuka dari daftarnya

/** Papan kanban. Tahapnya mengikuti kejadian, jadi kartu pindah sendiri dan tidak diseret. */
function Board({ by }: { by: (s: Stage) => Deal[] }) {
  const box = useFlip<HTMLElement>();
  return (
    <section ref={box} aria-label="Semua deal menurut tahap" className="kanban">
      {stages.map((s) => {
        const all = by(s);
        const total = sumOf(all, s === "paid" ? paidOf : valueOf);
        return (
          <div key={s} className={`lane is-${s}`}>
            <h2>{stageName[s]}<span>{all.length}</span></h2>
            {all.length > 0 && <p className="lane-sum">{total ? rupiah(total) : "Belum ada tawaran"}</p>}
            {all.length ? <ul>{all.slice(0, LIMIT).map((d) => <Card key={d.key} d={d} />)}</ul> : <p className="lane-empty">{empty[s]}</p>}
            {all.length > LIMIT && <a className="link" href={`#/deal/${s}`}>Lihat semua {all.length}</a>}
          </div>
        );
      })}
    </section>
  );
}

function summary(stage: Stage, list: Deal[]) {
  if (list.length === 0) return empty[stage];
  const total = sumOf(list, stage === "paid" ? paidOf : valueOf);
  return `${countLabel(list)}${total ? `, ${rupiah(total)}` : ""}`;
}

/** Daftar deal. `plain` tanpa kolom tahap, untuk daftar yang tahapnya sama semua. */
export function Rows({ deals, plain }: { deals: Deal[]; plain?: boolean }) {
  return (
    <ul className={plain ? "rows is-plain" : "rows"}>
      {deals.map((d) => (
        <li key={d.key}>
          <a href={d.href}>
            <span className="rows-first"><Who d={d} /><small className="muted">{d.sku?.name ?? "Belum memilih produk"}</small></span>
            <span className="rows-price">{d.demand ? <>{d.demand.qty > 1 && `${d.demand.qty} × `}{rupiah(d.demand.price)}</> : "Belum menawar"}</span>
            {!plain && <span><span className={`stage is-${d.stage}`}>{stageName[d.stage]}</span></span>}
            <span className={d.problem ? "rows-now is-short" : "rows-now muted"}>{d.now}</span>
            <time className="muted">{ago(d.at)}</time>
          </a>
        </li>
      ))}
    </ul>
  );
}

function Card({ d }: { d: Deal }) {
  const photo = d.sku && photoUrl(d.sku);
  return (
    <li data-flip={d.key}>
      <a href={d.href}>
        <span className="card-top"><Who d={d} /><time className="muted">{ago(d.at)}</time></span>
        {d.demand && <span className="card-price">{d.demand.qty > 1 && `${d.demand.qty} × `}{rupiah(d.demand.price)}</span>}
        <span className="card-sku">{photo && <img src={photo} alt="" loading="lazy" />}{d.sku?.name ?? "Belum memilih produk"}</span>
        <span className={d.problem ? "card-now is-short" : "card-now"}>{d.now}</span>
      </a>
    </li>
  );
}

export function Who({ d }: { d: Deal }) {
  return <span className="rows-who"><b>{d.buyer}</b><ChannelIcon channel={d.channel} size={13} /><span className="sr-only">{channelName(d.channel)}</span></span>;
}
