import { countLabel, paidOf, stageName, stages, sumOf, valueOf, type Deal, type Stage } from "./deals";
import { ago, channelName, rupiah } from "./format";
import { Head } from "./Shell";
import { ChannelIcon } from "./ui/Icon";
import { Button } from "./ui/ui";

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
          <section aria-label="Semua deal menurut tahap" className="panel flow">
            {stages.map((s) => (
              <div key={s} className="flow-col">
                <h2>{stageName[s]}</h2>
                <p className="flow-sum">{summary(s, by(s))}</p>
                <ul>{by(s).map((d) => <Card key={d.key} d={d} />)}</ul>
              </div>
            ))}
          </section>
          {list.length > 0 && <section aria-labelledby="tidak-jadi" className="panel"><h2 id="tidak-jadi">{stageName.lost}</h2><Rows deals={list} plain /></section>}
        </>
      )}
    </main>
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
  return (
    <li>
      <a href={d.href}>
        <Who d={d} />
        <small className="muted">{d.sku?.name ?? "Belum memilih produk"}</small>
        {d.demand && <p className="card-price">{d.demand.qty > 1 && `${d.demand.qty} × `}{rupiah(d.demand.price)}</p>}
        <p className="muted">{d.now}</p>
        <time className="muted">{ago(d.at)}</time>
      </a>
    </li>
  );
}

export function Who({ d }: { d: Deal }) {
  return <span className="rows-who"><b>{d.buyer}</b><ChannelIcon channel={d.channel} size={13} /><span className="sr-only">{channelName(d.channel)}</span></span>;
}
