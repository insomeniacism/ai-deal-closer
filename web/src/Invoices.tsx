import { useState } from "react";
import type { Invoice, State } from "./api";
import { InvoiceStage } from "./DealPage";
import { invoiceStatus, type Deal } from "./deals";
import { ago, invoiceName, rupiah, when } from "./format";
import { Head } from "./Shell";
import { ChannelIcon } from "./ui/Icon";

const filters: Invoice["status"][] = ["pending", "paid", "expired", "canceled", "refund_due"];

/** Semua invoice toko. Pesanan marketplace dibayar di sana, jadi tidak punya invoice di sini. */
export function Invoices({ state, deals, publicUrl }: { state: State; deals: Deal[]; publicUrl: string }) {
  const [only, setOnly] = useState<Invoice["status"]>();
  const [copied, setCopied] = useState(0);
  const all = deals.filter((d) => d.order && d.demand!.payment !== "channel")
    .map((deal) => ({ deal, o: deal.order!, status: invoiceStatus(state, deal.order!) })).sort((a, b) => b.o.created_at - a.o.created_at);
  const shown = only ? all.filter((i) => i.status === only) : all;
  const copy = async (id: number, token: string) => {
    await navigator.clipboard.writeText(`${publicUrl}/i/${token}`);
    setCopied(id);
  };
  return (
    <main className="page">
      <Head title="Invoice" text="Dibuat otomatis saat deal terkunci, lalu tautannya dikirim ke chat buyer." />
      {all.length === 0 ? <section className="panel blank"><p>Belum ada invoice. Invoice pertama muncul setelah buyer dan agen sepakat.</p></section> : (
        <>
          <div className="chips is-always" role="group" aria-label="Saring menurut status">
            <button aria-pressed={!only} onClick={() => setOnly(undefined)}>Semua <span>{all.length}</span></button>
            {filters.map((f) => ({ f, n: all.filter((i) => i.status === f).length })).filter(({ n }) => n > 0)
              .map(({ f, n }) => <button key={f} aria-pressed={only === f} onClick={() => setOnly(f)}>{invoiceName[f]} <span>{n}</span></button>)}
          </div>
          <ul className="panel invoices">
            {shown.map(({ deal, o, status }) => (
              <li key={o.id}>
                <div>
                  <a className="rows-who" href={deal.href}><b>{deal.buyer}</b><ChannelIcon channel={deal.channel} size={13} /></a>
                  <small className="muted">{deal.sku?.name}</small>
                </div>
                <div className="invoice-sum">
                  <b>{rupiah(o.amount)}</b>
                  {o.amount < o.total && <small className="muted">Booking fee dari {rupiah(o.total)}</small>}
                </div>
                <div className="invoice-state">
                  <InvoiceStage status={status} />
                  <small className="muted">{status === "paid" ? `Dibayar ${ago(o.paid_at!)}` : status === "pending" ? due(state, deal) : `Dibuat ${ago(o.created_at)}`}</small>
                </div>
                <div className="invoice-links">
                  <a className="link" href={`/i/${o.payment_token}`} target="_blank">{o.invoice_number}</a>
                  {status === "pending" && <button className="link" onClick={() => copy(o.id, o.payment_token)}>{copied === o.id ? "Tersalin" : "Salin tautan"}</button>}
                </div>
              </li>
            ))}
          </ul>
        </>
      )}
    </main>
  );
}

function due(state: State, d: Deal) {
  if (d.demand!.payment === "cod") return "COD, dibayar ke kurir";
  const p = state.promises.find((p) => p.id === d.order!.promise_id);
  return p ? `Sampai ${when(p.expires_at)}` : "";
}
