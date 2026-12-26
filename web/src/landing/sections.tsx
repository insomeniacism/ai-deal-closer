import { useEffect, useRef, useState, type CSSProperties } from "react";
import { action, cases, channels, closing, connect, faq, features, footer, hero, position, roles, scenario, security, statement, stats, steps, timeline, type Shot } from "./content";
import { GradientCanvas } from "../ui/GradientCanvas";
import { useCycle, useInView } from "./hooks";
import { ChannelIcon, Icon } from "../ui/Icon";
import type { LandingProps } from "./Landing";
import { Brand, Button, Mark } from "../ui/ui";
import { ArrowLink, CheckList, Fold, Heading, IconDisc, Points, Reveal, Shimmer, Stat } from "./ui";

const Img = ({ image, className }: { image: Shot; className?: string }) => (
  <img src={image.src} width={image.width} height={image.height} alt={image.alt} className={className} loading="lazy" decoding="async" />
);

export function Hero({ busy, onDemo }: LandingProps) {
  return (
    <section className="hero">
      <div className="wrap hero-box rails">
        <GradientCanvas seed={0} />
        <div className="hero-content">
          <a href={hero.badge.href} className="badge t-sm rise">
            <Shimmer>{hero.badge.tag}</Shimmer>{hero.badge.text}<Icon name="chevronRight" size={14} stroke={3} />
          </a>
          <h1 className="t-xl rise" style={{ animationDelay: ".4s" }}>{hero.title}</h1>
          <p className="t-md hero-text rise" style={{ animationDelay: ".5s" }}>{hero.text}</p>
          <div className="btns rise" style={{ animationDelay: ".6s" }}>
            <Button tone="mint" onClick={onDemo} disabled={busy}>{busy ? action.busy : action.demo}</Button>
            <Button tone="light" href="#cara-kerja">{hero.more}</Button>
          </div>
          <p className="risk t-xsm rise" style={{ animationDelay: ".8s" }}><Icon name="card" size={13} stroke={2.5} />{hero.note}</p>
        </div>
      </div>
    </section>
  );
}

export function Channels() {
  const ref = useRef<HTMLElement>(null);
  const [turn] = useCycle(2, 3200, useInView(ref));
  return (
    <section className="wrap sec customers" ref={ref}>
      <p className="t-sm customers-text">{channels.text}</p>
      <div className="customers-logos">
        {channels.items.map((c, i) => (
          <div key={c.name} className="customers-cell">
            <span className={turn === 0 ? "is-on" : ""} style={{ transitionDelay: `${i * 0.1}s` }}><b className="channel"><ChannelIcon channel={c.icon} size={20} /><span className="channel-name">{c.name}</span></b></span>
            <span className={turn === 1 ? "is-on" : ""} style={{ transitionDelay: `${i * 0.1}s` }}><b className="t-sm muted">{c.role}</b></span>
          </div>
        ))}
      </div>
      <ArrowLink {...channels.link} className="customers-link" />
    </section>
  );
}

// Potongan antarmuka di atas tiap langkah. Isinya sama dengan mandat dan chat di demo.
const stepArt = [
  <dl key="mandat" className="art-rows">
    {[["Harga normal", "Rp500.000"], ["Harga minimum", "Rp450.000"], ["Sisa bersih minimum", "Rp70.000"], ["Tahan stok", "2 jam"]].map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}
  </dl>,
  <div key="chat" className="art-chat">
    <p className="me">Bisa 430rb? Bayar transfer</p>
    <p>Untuk syarat itu belum bisa, tapi kami bisa proses di Rp475.000 dengan pembayaran transfer. Setuju?</p>
    <p className="me">Oke, saya ambil</p>
  </div>,
  <div key="bayar" className="art-pay">
    <p><strong>Stok sudah direservasi</strong><span>Total Rp475.000</span></p>
    <span className="art-btn">Bayar Rp475.000</span>
    <ul>{channels.items.map((c) => <li key={c.name}><ChannelIcon channel={c.icon} size={13} />{c.name}<b>1</b></li>)}</ul>
  </div>,
];

export function Steps() {
  return (
    <>
      <section className="wrap sec steps-head" id="cara-kerja"><Heading className="center" eyebrow={steps.eyebrow} title={steps.title} text={steps.text} /></section>
      <section className="wrap sec steps">
        {steps.items.map((s, i) => (
          <article key={s.title} className="step">
            <div className="step-img" aria-hidden="true"><div className="art">{stepArt[i]}</div><span className="step-time t-xs">Langkah {i + 1}</span></div>
            <h3 className="step-title t-md"><Icon name={s.icon} size={16} />{s.title}</h3>
            <CheckList items={s.list} />
          </article>
        ))}
      </section>
    </>
  );
}

export function Statement() {
  const ref = useRef<HTMLHeadingElement>(null);
  const seen = useInView(ref, { once: true, amount: 0.5 });
  let n = 0;
  return (
    <section className="wrap sec inset">
      <div className="statement">
        <h2 ref={ref} className={`t-quote ${seen ? "is-in" : ""}`}>
          <span className="sr-only">{statement}</span>
          <span aria-hidden="true">
            {statement.split(" ").map((word, w) => (
              <span key={w}><span className="word">{Array.from(word).map((ch, i) => <i key={i} style={{ animationDelay: `${n++ * 6}ms` }}>{ch}</i>)}</span>{" "}</span>
            ))}
          </span>
        </h2>
      </div>
    </section>
  );
}

export const Stats = () => <section className="wrap sec stats" aria-label="Angka dari demo">{stats.map((s) => <Stat key={s.value} {...s} />)}</section>;

export function Features() {
  const ref = useRef<HTMLElement>(null);
  const seen = useInView(ref);
  const [active, setActive] = useCycle(features.items.length, 6000, seen);
  return (
    <section className="wrap sec features" id="fitur" ref={ref}>
      <div className="features-main">
        <Heading eyebrow={features.eyebrow} title={features.title} text={features.text} />
        <div>
          {features.items.map((f, i) => (
            <div key={f.title} className={`feature ${i === active ? "is-open" : ""}`}>
              {i === active && <span className={`progress ${seen ? "" : "is-paused"}`} />}
              <h3><button type="button" className="t-md" aria-expanded={i === active} aria-controls={`fitur-${i}`} onClick={() => setActive(i)}><Icon name={f.icon} size={16} stroke={2.5} /><span>{f.title}</span><span className="round"><Icon name="chevronDown" size={14} /></span></button></h3>
              <Fold open={i === active} id={`fitur-${i}`}><p className="t-sm muted">{f.text}</p></Fold>
            </div>
          ))}
        </div>
      </div>
      <div className="features-img">
        <GradientCanvas seed={0} />
        {features.items.map((f, i) => <Img key={f.title} image={f.image} className={i === active ? "is-on" : ""} />)}
      </div>
    </section>
  );
}

export function Connect() {
  return (
    <section className="wrap sec integrations" id="kanal">
      <Heading className="center" eyebrow={connect.eyebrow} title={connect.title} text={connect.text} />
      <div className="orbit-stage" aria-hidden="true">
        <div className="orbit-mask">
          <div className="orbit">
            {connect.orbit.map((o, i) => (
              <div key={o.icon} className="orbit-arm" style={{ rotate: `${i * 45}deg` }}>
                <div className="orbit-icon" style={{ "--start": `${i * -45}deg`, "--tint": o.color } as CSSProperties}><span><Icon name={o.icon} size={28} /></span></div>
              </div>
            ))}
          </div>
        </div>
        <div className="orbit-gate"><span className="orbit-core"><Mark size={28} /></span><i /><b /><em /></div>
      </div>
      <Points items={connect.points} />
    </section>
  );
}

export function Roles() {
  const ref = useRef<HTMLDivElement>(null);
  const seen = useInView(ref);
  const [active, setActive] = useCycle(roles.items.length, 6000, seen, roles.initial);
  return (
    <section className="wrap sec inset">
      <div className="platform">
        <Heading className="center" eyebrow={roles.eyebrow} title={roles.title} text={roles.text} />
        <div className="slides" ref={ref}>
          {roles.items.map((p, i) => (
            <article key={p.title} className={`slide ${i === active ? "is-on" : ""}`} onClick={() => setActive(i)}>
              <div className="slide-img"><div><GradientCanvas seed={i * 40} /><Img image={p.image} /></div></div>
              <div className="slide-line">{i === active && <span className={`progress ${seen ? "" : "is-paused"}`} />}</div>
              <h3 className="t-md"><button type="button" aria-pressed={i === active}>{p.title}</button></h3>
              <div className="slide-text"><p className="t-sm">{p.text}</p></div>
            </article>
          ))}
        </div>
      </div>
    </section>
  );
}

export function Changes({ busy, onDemo }: LandingProps) {
  return (
    <section className="wrap sec changelog" id="skenario">
      <Heading eyebrow={timeline.eyebrow} title={timeline.title} />
      <ol>
        {timeline.items.map((c) => (
          <li key={c.step}><p className="eyebrow">{c.step}</p><div className="t-sm"><h3>{c.title}</h3><p className="muted">{c.text}</p></div></li>
        ))}
      </ol>
      <button type="button" className="arrow-link t-sm" onClick={onDemo} disabled={busy}>{busy ? action.busy : timeline.action}<Icon name="arrowUpRight" size={14} stroke={3} /></button>
    </section>
  );
}

export const Security = () => (
  <section className="wrap sec inset" id="keamanan">
    <div className="security"><Heading className="center" eyebrow={security.eyebrow} title={security.title} text={security.text} /><Points items={security.points} /></div>
  </section>
);

export function Position({ busy, onDemo }: LandingProps) {
  return (
    <section className="wrap sec pricing" id="posisi">
      <Heading className="center" eyebrow={position.eyebrow} title={position.title} text={position.text} />
      <div className="plans">
        {position.plans.map((p) => (
          <article key={p.name} className={`plan ${p.ours ? "is-popular" : ""}`}>
            <div className="plan-card">
              <div className="plan-head"><div><h3 className="t-lg">{p.name}</h3>{p.ours && <span className="popular t-xs">Kami</span>}</div><p className="t-sm">{p.text}</p></div>
              <div className="plan-list"><p className="t-sm">{p.lead}</p><CheckList items={p.list} accent={p.ours} /></div>
            </div>
            {p.ours && <div className="plan-btn"><Button tone="mint" onClick={onDemo} disabled={busy}>{busy ? action.busy : action.demo}</Button></div>}
          </article>
        ))}
      </div>
    </section>
  );
}

export function More({ busy, onDemo, onLogin }: LandingProps) {
  return (
    <section className="wrap sec inset">
      <div className="compare">
        <h2 className="t-lg">{position.more.title}</h2>
        <div className="btns"><Button tone="light" onClick={onDemo} disabled={busy}>{busy ? action.busy : action.demo}</Button><button type="button" className="arrow-link t-sm" onClick={onLogin}>{action.owner}<Icon name="arrowUpRight" size={14} stroke={3} /></button></div>
      </div>
    </section>
  );
}

export function Scenario({ busy, onDemo }: LandingProps) {
  const { board } = scenario;
  return (
    <section className="wrap sec case">
      <div className="case-main">
        <div className="case-head"><p className="eyebrow">{scenario.eyebrow}</p><h2 className="t-lg">{scenario.title}</h2></div>
        <dl className="t-xsm">{scenario.rows.map(([k, v]) => <div key={k}><dt>{k}</dt><dd className="muted">{v}</dd></div>)}</dl>
        <div className="case-btn"><Button tone="navy" onClick={onDemo} disabled={busy}>{busy ? action.busy : scenario.action}</Button></div>
        <div className="case-stats">{scenario.stats.map((s) => <Stat key={s.value} {...s} />)}</div>
        <p className="case-note t-xs muted">{scenario.note}</p>
      </div>
      <div className="case-img">
        <GradientCanvas seed={12} />
        <div className="board">
          <h3 className="t-md">{board.title}</h3>
          <ol>
            {board.rows.map((r) => (
              <li key={r.buyer} className={r.won ? "is-won" : ""}>
                <p className="t-sm"><b>{r.buyer}</b><span className="muted">{r.price}</span></p>
                <p className="t-sm"><strong className="t-lg">{r.left}</strong><span>{r.status}</span></p>
              </li>
            ))}
          </ol>
        </div>
      </div>
    </section>
  );
}

export function Cases() {
  const ref = useRef<HTMLDivElement>(null);
  const seen = useInView(ref);
  const [active] = useCycle(cases.rules.length, 5000, seen);
  return (
    <section className="wrap sec inset" id="situasi">
      <div className="testimonials" ref={ref}>
        <div className="testimonials-main">
          <Heading eyebrow={cases.eyebrow} title={cases.title} />
          <div className="quotes">
            {cases.rules.map((q, i) => (
              <div key={q.title} className={`quote ${i === active ? "is-on" : ""}`} aria-hidden={i !== active}>
                <h3 className="t-md"><Icon name={q.icon} size={18} />{q.title}</h3>
                <div className="quote-line">{i === active && <span className={`progress ${seen ? "" : "is-paused"}`} />}</div>
                <p className="t-sm">{q.text}</p>
              </div>
            ))}
          </div>
        </div>
        {cases.columns.map((col, c) => (
          <div key={c} className="marquee">
            <div className={seen ? "" : "is-paused"}>
              {[0, 1].map((copy) => (
                <ul key={copy} aria-hidden={copy === 1}>
                  {col.map((t) => <li key={t.ask}><p className="t-md">“{t.ask}”</p><div className="person"><IconDisc name={t.icon} /><p><span className="t-xsm">{t.result}</span><span className="t-xs">{t.why}</span></p></div></li>)}
                </ul>
              ))}
            </div>
          </div>
        ))}
      </div>
    </section>
  );
}

export function Faq() {
  const [cat, setCat] = useState(0);
  const [open, setOpen] = useState(0);
  const pick = (i: number) => { setCat(i); setOpen(0); };
  return (
    <section className="wrap sec faq" id="faq">
      <div className="faq-side">
        <div className="faq-head"><h2 className="t-lg">{faq.title}</h2><p className="t-sm muted">{faq.text}</p></div>
        <div className="faq-tabs">{faq.categories.map((c, i) => <button key={c.name} type="button" aria-pressed={i === cat} className="t-md" onClick={() => pick(i)}><span>{c.name}</span></button>)}</div>
        <div className="faq-select t-md">
          <select aria-label="Kategori pertanyaan" value={cat} onChange={(e) => pick(Number(e.target.value))}>{faq.categories.map((c, i) => <option key={c.name} value={i}>{c.name}</option>)}</select>
          <Icon name="chevronDown" size={16} />
        </div>
      </div>
      <div className="faq-list" key={cat}>
        {faq.categories[cat].items.map((it, i) => (
          <div key={it.q} className={`faq-item ${i === open ? "is-open" : ""}`}>
            <h3><button type="button" className="t-md" aria-expanded={i === open} aria-controls={`faq-${i}`} onClick={() => setOpen(i === open ? -1 : i)}><span>{it.q}</span><span className="round"><Icon name="close" size={14} /></span></button></h3>
            <Fold open={i === open} id={`faq-${i}`}><p className="t-md muted">{it.a}</p></Fold>
          </div>
        ))}
      </div>
    </section>
  );
}

/** Penutup dan footer berbagi satu latar gradien. */
export function Closing({ busy, onDemo, onLogin }: LandingProps) {
  const stage = useRef<HTMLDivElement>(null);

  // Dashboard tegak perlahan mengikuti gulir halaman (--p dari 0 ke 1).
  useEffect(() => {
    const el = stage.current!;
    let raf = 0;
    const update = () => {
      raf = 0;
      const p = (innerHeight * 0.883 - el.getBoundingClientRect().top) / (innerHeight * 0.747);
      el.style.setProperty("--p", String(Math.min(1, Math.max(0, p))));
    };
    const onScroll = () => { raf ||= requestAnimationFrame(update); };
    update();
    addEventListener("scroll", onScroll, { passive: true });
    addEventListener("resize", onScroll);
    return () => {
      cancelAnimationFrame(raf);
      removeEventListener("scroll", onScroll);
      removeEventListener("resize", onScroll);
    };
  }, []);

  return (
    <div className="closing">
      <GradientCanvas seed={842} />
      <section className="closing-cta">
        <Mark size={30} />
        <Reveal><h2 className="t-xl">{closing.title}</h2></Reveal>
        <div className="btns"><Button tone="mint" onClick={onDemo} disabled={busy}>{busy ? action.busy : action.demo}</Button><Button tone="light" onClick={onLogin}>{action.owner}</Button></div>
        <p className="risk t-xsm"><Icon name="card" size={13} stroke={2.5} />{closing.note}</p>
        <div className="dash" ref={stage}><div><Img image={closing.image} /></div></div>
      </section>
      <footer>
        <div className="foot-top"><a href="#top"><Brand /></a><p>{footer.slogan}</p></div>
        <div className="foot-mid t-xsm">
          <p className="foot-about">{footer.about}</p>
          <div className="foot-cols">
            {footer.columns.map((c) => <div key={c.title}><p>{c.title}</p><ul>{c.links.map((l) => <li key={l.label}><a href={l.href}>{l.label}</a></li>)}</ul></div>)}
          </div>
        </div>
        <p className="legal t-xs">{footer.legal}</p>
      </footer>
    </div>
  );
}
