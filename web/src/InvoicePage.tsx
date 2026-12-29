import { useEffect, useState } from "react";
import { post, type Invoice } from "./api";
import { invoiceName, rupiah } from "./format";
import { Button } from "./ui/ui";
import { Loading } from "./ui/Loading";
import "./invoice.css";

const date = new Intl.DateTimeFormat("id-ID", { dateStyle: "long", timeStyle: "short" });

/** Halaman yang dibuka buyer dari tautan di chat. Tanpa login; token di alamatnya adalah kuncinya. */
export function InvoicePage({ token }: { token: string }) {
  const [v, setV] = useState<Invoice | null>(); // undefined: dimuat, null: tidak ada
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const settled = v === null || (v && v.status !== "pending");

  // Selama belum lunas, status dicek berkala supaya berubah sendiri setelah buyer membayar.
  useEffect(() => {
    if (settled) return;
    const load = () => fetch(`/api/invoices/${token}`).then(async (r) => {
      if (r.status === 404) setV(null);
      else if (r.ok) setV(await r.json());
    }, () => {});
    void load();
    const timer = setInterval(() => document.hidden || void load(), 4000);
    return () => clearInterval(timer);
  }, [token, settled]);
  useEffect(() => { if (v) document.title = `Invoice ${v.invoice_number}, ${v.store}`; }, [v]);

  async function pay() {
    setBusy(true);
    setError("");
    try {
      const { url } = await post<{ url: string }>(`/api/invoices/${token}/pay`);
      if (url) return location.assign(url);
      setV(await (await fetch(`/api/invoices/${token}`)).json());
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy(false);
  }

  if (v === undefined) return <Loading text="Memuat invoice…" />;
  if (v === null) return <main className="ui invoice"><article><h1 className="t-xl">Invoice tidak ditemukan</h1><p>Buka lagi tautannya dari chat dengan toko, dan pastikan tersalin utuh.</p></article></main>;

  const booking = v.amount < v.total;
  const cod = v.payment === "cod";
  const normal = v.items.reduce((n, i) => n + i.price * i.qty, 0); // 0 untuk satu produk
  return (
    <main className="ui invoice">
      <article>
        <header>
          <b>{v.store}</b>
          <span className={`invoice-tag is-${v.status}`}>{invoiceName[v.status]}</span>
        </header>
        <p className="muted">{v.status === "paid" ? "Sudah dibayar" : cod ? "Dibayar ke kurir" : booking ? "Booking fee" : "Total tagihan"}</p>
        <h1 className="t-xl">{rupiah(v.amount)}</h1>
        {v.shipping && <p className="muted">Belum termasuk ongkir</p>}
        <p className="invoice-when">{message(v)}</p>

        {v.pay_with && (
          <div className="invoice-pay">
            <Button tone="mint" disabled={busy} onClick={pay}>{busy ? "Membuka…" : v.pay_with === "doku" ? "Bayar lewat DOKU" : "Bayar (simulasi)"}</Button>
            <small className="muted">{v.pay_with === "doku" ? "Mode uji DOKU, tidak ada uang sungguhan yang berpindah." : "Pembayaran di sini simulasi. Tidak ada uang yang berpindah."}</small>
            {v.pay_with === "doku" && (
              <details className="invoice-try">
                <summary>Cara membayar di mode uji</summary>
                <ol>
                  <li>Di halaman DOKU, pilih Bank Transfer, lalu Virtual Account BCA.</li>
                  <li>Salin nomor virtual account yang muncul.</li>
                  <li>Buka <a className="link" href="https://sandbox.doku.com/integration/simulator/bca/inquiry" target="_blank" rel="noreferrer">simulator BCA</a>, tempel nomornya, tekan INQUIRY, lalu PAY NOW.</li>
                  <li>Kembali ke halaman ini. Statusnya berubah sendiri setelah pembayaran tercatat.</li>
                </ol>
              </details>
            )}
          </div>
        )}
        {error && <p role="alert" className="invoice-error">{error}</p>}

        <dl>
          <div><dt>Untuk</dt><dd>{v.buyer}</dd></div>
          {v.items.length > 0
            ? v.items.map((i) => <div key={i.name}><dt>{i.name}</dt><dd>{i.qty > 1 ? `${i.qty} × ${rupiah(i.price)}` : rupiah(i.price)}</dd></div>)
            : <div><dt>{v.product}</dt><dd>{v.qty > 1 ? `${v.qty} × ${rupiah(v.price)}` : rupiah(v.price)}</dd></div>}
          {normal > v.total && <div><dt>Potongan harga</dt><dd>-{rupiah(normal - v.total)}</dd></div>}
          {(v.qty > 1 || v.items.length > 0) && <div><dt>Total</dt><dd>{rupiah(v.total)}</dd></div>}
          {booking && <div><dt>Sisa, dibayar sesuai kesepakatan dengan toko</dt><dd>{rupiah(v.total - v.amount)}</dd></div>}
          <div><dt>Nomor invoice</dt><dd>{v.invoice_number}</dd></div>
          <div><dt>Dibuat</dt><dd>{date.format(v.created_at)}</dd></div>
        </dl>
      </article>
    </main>
  );
}

function message(v: Invoice) {
  switch (v.status) {
    case "paid": return `Diterima ${date.format(v.paid_at!)}. Terima kasih.`;
    case "refund_due": return "Pembayaran masuk setelah stoknya dilepas. Toko akan menghubungi Anda untuk pengembalian dana.";
    case "expired": return "Batas waktu bayar sudah lewat dan stoknya dilepas. Hubungi toko lewat chat bila masih berminat.";
    case "canceled": return "Pesanan ini sudah dibatalkan. Hubungi toko lewat chat bila masih berminat.";
  }
  return v.payment === "cod" ? "Siapkan uangnya saat barang tiba." : `Bayar sebelum ${date.format(v.expires_at)}.`;
}
