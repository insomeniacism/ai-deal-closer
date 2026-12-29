import { useEffect, useRef, useState, type CSSProperties } from "react";
import { action, cases, channels, closing, connect, faq, features, footer, hero, limits, position, roles, scenario, security, statement, steps, timeline, type Shot } from "./content";
import { GradientCanvas } from "../ui/GradientCanvas";
import { useCycle, useInView, useScrollVar } from "./hooks";
import { useStretchHero } from "./stretch";
import { Icon } from "../ui/Icon";
import type { LandingProps } from "./Landing";
import { Brand, Button, Mark } from "../ui/ui";
import { CheckList, Fold, Heading, IconDisc, Points, Reveal, Stat } from "./ui";
import { Select } from "../ui/Select";

const Img = ({ image, className }: { image: Shot; className?: string }) => (
  <img src={image.src} width={image.width} height={image.height} alt={image.alt} className={className} loading="lazy" decoding="async" />
);

export function Hero({ busy, onDemo }: LandingProps) {
  const { chat } = hero;
  const wait = (s: number) => ({ animationDelay: `${s}s` });
  const box = useStretchHero();
  return (
    <section className="hero">
      <div className="hero-box" ref={box}>
        <GradientCanvas seed={0} liquid />
        <div className="hero-content">
          <h1 className="t-xl rise" style={wait(0.2)}>{hero.title}</h1>
          <p className="t-md hero-text rise" style={wait(0.3)}>{hero.text}</p>
          <div className="btns rise" style={wait(0.4)}>
            <Button tone="mint" onClick={onDemo} disabled={busy}>{busy ? action.busy : action.demo}</Button>
            <Button tone="light" href="#cara-kerja">{hero.more}</Button>
          </div>
          <p className="hero-note t-xsm rise" style={wait(0.5)}>{hero.note}</p>
        </div>
        <div className="talk t-md">
          <p className="rise" style={wait(0.8)}>{chat.ask}</p>
          <p className="is-agent rise" style={wait(1.6)}>{chat.answer}</p>
          <p className="rise" style={wait(2.5)}>{chat.agree}</p>
          <div className="is-agent rise" style={wait(3.2)}><span className="t-xsm">{chat.invoice.title}</span><b className="t-lg">{chat.invoice.total}</b><span className="paid t-xsm">{chat.invoice.status}</span></div>
        </div>
      </div>
    </section>
  );
}

export function Channels() {
  const ref = useRef<HTMLElement>(null);
  const [turn] = useCycle(2, 3200, useInView(ref)); // nama kanal bergantian dengan kegunaannya
  return (
    <section className="wrap sec strip" ref={ref} aria-label="Kanal">
      {channels.map((g) => (
        <div key={g.label} className={g.ready ? "" : "is-soon"}>
          <p className="t-xsm">{g.label}</p>
          {g.items.map((c, i) => (
            <div key={c.name} className="strip-cell">
              <span className={turn === 0 ? "is-on" : ""} style={{ transitionDelay: `${i * 0.1}s` }}><b className="channel"><Icon name={c.icon} size={20} />{c.name}</b></span>
              <span className={turn === 1 ? "is-on" : ""} style={{ transitionDelay: `${i * 0.1}s` }}><b className="t-sm">{c.role}</b></span>
            </div>
          ))}
        </div>
      ))}
    </section>
  );
}

export function Statement() {
  return (
    <section className="wrap sec why">
      <Reveal><h2>{statement.ask}</h2></Reveal>
      <Reveal delay={0.2}><p>{statement.text}</p></Reveal>
    </section>
  );
}

export function Steps() {
  return (
    <section className="wrap sec how" id="cara-kerja">
      <Heading eyebrow={steps.eyebrow} title={steps.title} text={steps.text} />
      <ol>
        {steps.items.map((s, i) => (
          <li key={s.title}>
            <div className="how-text"><span className="how-no t-lg">{i + 1}</span><h3 className="t-lg">{s.title}</h3><CheckList items={s.list} /></div>
            <div className="how-img"><Img image={s.image} /></div>
          </li>
        ))}
      </ol>
    </section>
  );
}

/** Penggaris dari modal ke harga jual, dibelah di harga terendah. */
export function Limits() {
  const ref = useRef<HTMLDivElement>(null);
  const seen = useInView(ref, { once: true, amount: 0.6 });
  return (
    <section className="wrap sec limits" aria-label={limits.title}>
      <div><h3 className="t-lg">{limits.title}</h3><p className="t-sm muted">{limits.text}</p><p className="t-sm muted">{limits.hold}</p></div>
      <div className={`ruler ${seen ? "is-in" : ""}`} ref={ref} style={{ "--split": `${limits.marks[1].at}%` } as CSSProperties}>
        <p className="ruler-bar t-sm"><span>{limits.ask}</span><span>{limits.free}</span></p>
        <ul>{limits.marks.map((m) => <li key={m.label} style={{ left: `${m.at}%` }}><b className="t-lg">{m.price}</b><span className="t-sm muted">{m.label}</span></li>)}</ul>
      </div>
    </section>
  );
}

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
      <div className="connect-top">
        <Heading eyebrow={connect.eyebrow} title={connect.title} text={connect.text} />
        <div className="orbit-stage" aria-hidden="true">
          <div className="orbit-gate"><i /><em /></div>
          <div className="orbit">
            {connect.orbit.map((o, i) => (
              <div key={o.icon} className="orbit-arm" style={{ rotate: `${i * 45}deg` }}>
                <div className="orbit-icon" style={{ "--start": `${i * -45}deg`, "--tint": o.color } as CSSProperties}><span><Icon name={o.icon} size={28} /></span></div>
              </div>
            ))}
          </div>
          <span className="orbit-core"><Mark size={36} /></span>
        </div>
      </div>
      <Points items={connect.points} />
    </section>
  );
}

export function Roles() {
  const ref = useRef<HTMLDivElement>(null);
  const seen = useInView(ref);
  const [held, setHeld] = useState(false); // kursor di atas panel: jangan berganti sendiri
  const [active, setActive] = useCycle(roles.items.length, 6000, seen && !held, roles.initial);
  const wait = useRef(0);
  useEffect(() => () => clearTimeout(wait.current), []);
  // Jeda singkat supaya panel tidak ikut terbuka saat kursor hanya lewat.
  const enter = (i: number) => { clearTimeout(wait.current); wait.current = window.setTimeout(() => setActive(i), 90); };
  return (
    <section className="wrap sec inset">
      <div className="platform">
        <div className="split-head"><Heading eyebrow={roles.eyebrow} title={roles.title} /><p className="t-md muted">{roles.text}</p></div>
        <div className="slides" ref={ref}
          onPointerEnter={(e) => e.pointerType === "mouse" && setHeld(true)}
          onPointerLeave={() => { clearTimeout(wait.current); setHeld(false); }}>
          {roles.items.map((p, i) => (
            <article key={p.title} className={`slide ${i === active ? "is-on" : ""}`} onClick={() => setActive(i)}
              onPointerEnter={(e) => e.pointerType === "mouse" && enter(i)}>
              <div className="slide-img"><div><GradientCanvas seed={i * 40} /><Img image={p.image} /></div></div>
              <div className="slide-line">{i === active && <span className={`progress ${held ? "is-held" : seen ? "" : "is-paused"}`} />}</div>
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
    <section className="wrap sec changelog" id="demo">
      <Heading eyebrow={timeline.eyebrow} title={timeline.title} />
      <Img image={timeline.image} className="board-shot" />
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
    <div className="security"><Heading eyebrow={security.eyebrow} title={security.title} text={security.text} /><Points items={security.points} /></div>
  </section>
);

export function Position({ busy, onDemo }: LandingProps) {
  return (
    <section className="wrap sec pricing" id="posisi">
      <div className="plans">
        <Heading eyebrow={position.eyebrow} title={position.title} />
        <p className="plans-text t-md muted">{position.text}</p>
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

export function Scenario({ busy, onDemo }: LandingProps) {
  const { board } = scenario;
  return (
    <section className="wrap sec case" id="contoh">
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
      <div className="faq-tabs">{faq.categories.map((c, i) => <button key={c.name} type="button" aria-pressed={i === cat} className="t-md" onClick={() => pick(i)}>{c.name}</button>)}</div>
      <div className="faq-head"><h2 className="t-xl">{faq.title}</h2><p className="t-md muted">{faq.text}</p></div>
      <div className="faq-select t-md">
        <Select label="Kategori pertanyaan" value={cat} onChange={pick} options={faq.categories.map((c, value) => ({ value, label: c.name }))} />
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

/** Dashboard naik dari samping mengikuti gulir, lalu footer terang menutup kakinya. */
export function Closing({ busy, onDemo, onLogin }: LandingProps) {
  const stage = useScrollVar<HTMLDivElement>((r) => (innerHeight * 0.95 - r.top) / (innerHeight * 0.75));
  const { invoice } = hero.chat;
  return (
    <div className="closing">
      <GradientCanvas seed={842} />
      <section className="closing-cta">
        <div>
          <Reveal><h2 className="t-xl">{closing.title}</h2></Reveal>
          <div className="btns"><Button tone="mint" onClick={onDemo} disabled={busy}>{busy ? action.busy : action.demo}</Button><Button tone="light" onClick={onLogin}>{action.owner}</Button></div>
          <p className="t-xsm">{closing.note}</p>
        </div>
        <div className="dash" ref={stage}>
          <div className="dash-app"><Img image={closing.image} /></div>
          <div className="dash-paid" aria-hidden="true"><span className="t-xsm">{invoice.title}</span><b className="t-lg">{invoice.total}</b><span className="paid t-xsm">{invoice.status}</span></div>
        </div>
      </section>
      <footer>
        <div className="wrap foot-grid t-xsm">
          <div><a href="#top"><Brand /></a><p className="t-md">{footer.slogan}</p><p className="muted">{footer.about}</p></div>
          {footer.columns.map((c) => <div key={c.title}><p className="muted">{c.title}</p><ul>{c.links.map((l) => <li key={l.label}><a href={l.href}>{l.label}</a></li>)}</ul></div>)}
          <p className="legal t-xs muted">{footer.legal}</p>
        </div>
      </footer>
    </div>
  );
}
