import { useState, type FormEvent, type ReactNode } from "react";
import type { Act } from "./App";
import type { ChannelAccount, Session, State } from "./api";
import { ago, channelName } from "./format";
import { Head } from "./Shell";
import { ChannelIcon } from "./ui/Icon";
import { Button } from "./ui/ui";
import { ask } from "./ui/Confirm";

type Props = { account?: ChannelAccount; session: Session; act: Act };

/** Kanal sungguhan: sambungkan, lihat keadaannya, putuskan. */
export function Channels({ session, state, act }: { session: Session; state: State; act: Act }) {
  const of = (c: string) => state.accounts.find((a) => a.channel === c);
  return (
    <main className="page">
      <Head title="Kanal" text="Pesan buyer di kanal yang tersambung dijawab agen, dengan produk dan batas yang sama." />
      {!session.live && (
        <p className="channel-note">{session.guest
          ? "Toko demo tidak bisa disambungkan ke kanal sungguhan, karena datanya dihapus otomatis. Masuk dengan akun toko untuk memakainya."
          : "Server belum punya SECRET_KEY, jadi token kanal belum bisa disimpan. Isi di berkas .env, lalu jalankan ulang server."}</p>
      )}
      <div className="panel settings channels">
        <Telegram account={of("telegram")} session={session} act={act} />
        <WhatsApp account={of("whatsapp")} session={session} act={act} />
        <section aria-label="Marketplace">
          <div><h2>Marketplace</h2><p className="muted">{session.guest ? "Belum bisa disambungkan. Pesanan marketplace di toko demo ini hanya contoh." : "Belum bisa disambungkan. Nanti stoknya disamakan dengan deal di chat, supaya tidak terjual dua kali."}</p></div>
          <ul className="channel-sims">
            {["shopify", "shopee", "tokopedia"].map((c) => <li key={c}><ChannelIcon channel={c} size={16} /><b>{channelName(c)}</b><span className="muted">Segera hadir</span></li>)}
          </ul>
        </section>
      </div>
    </main>
  );
}

function Telegram({ account, session, act }: Props) {
  const [token, setToken] = useState("");
  return (
    <Channel channel="telegram" account={account} act={act} text="Buyer mengobrol dengan bot toko Anda. Tidak butuh alamat publik, jadi bisa langsung dicoba.">
      {account && <p>Buka <a className="link" href={`https://t.me/${account.name.slice(1)}`} target="_blank" rel="noreferrer">t.me/{account.name.slice(1)}</a> dari akun Telegram mana pun, lalu tulis pesan sebagai buyer.</p>}
      <Connect channel="telegram" account={account} live={session.live} act={act} body={{ token }} onDone={() => setToken("")}>
        <ol className="steps">
          <li>Buka <a className="link" href="https://t.me/BotFather" target="_blank" rel="noreferrer">@BotFather</a> di Telegram dan kirim <code>/newbot</code>.</li>
          <li>Ikuti pertanyaannya sampai mendapat token, lalu tempel di sini.</li>
        </ol>
        <Secret label="Token bot" value={token} onChange={setToken} />
      </Connect>
    </Channel>
  );
}

function WhatsApp({ account, session, act }: Props) {
  const [f, setF] = useState({ phone_number_id: "", token: "", app_secret: "" });
  const reachable = session.public_url.startsWith("https://");
  return (
    <Channel channel="whatsapp" account={account} act={act} text="Memakai WhatsApp Cloud API resmi dari Meta. Nomor ujinya gratis dan bisa mengirim ke beberapa nomor yang Anda daftarkan.">
      {account && (
        <div className="hook">
          <p>Tempel keduanya di Meta, bagian <b>WhatsApp, Configuration, Webhook</b>, lalu langganan (subscribe) ke <code>messages</code>.</p>
          <Copy label="Callback URL" value={session.public_url + account.webhook_path} />
          <Copy label="Verify token" value={account.verify_token} />
          {!reachable && <p className="is-short">Alamat ini belum bisa dibuka Meta. Jalankan server dengan <code>scripts/publik.sh</code> supaya punya alamat https.</p>}
        </div>
      )}
      <Connect channel="whatsapp" account={account} live={session.live} act={act} body={f} onDone={() => setF({ phone_number_id: "", token: "", app_secret: "" })}>
        <ol className="steps">
          <li>Buat aplikasi di <a className="link" href="https://developers.facebook.com/apps" target="_blank" rel="noreferrer">Meta for Developers</a>, lalu tambahkan WhatsApp.</li>
          <li>Salin phone number ID dan access token dari halaman API Setup, dan app secret dari App settings, Basic.</li>
        </ol>
        <label className="field"><span>Phone number ID</span><input required inputMode="numeric" autoComplete="off" value={f.phone_number_id} onChange={(e) => setF({ ...f, phone_number_id: e.target.value })} /><small>Deretan angka di bawah nomor uji, bukan nomor teleponnya</small></label>
        <Secret label="Access token" value={f.token} onChange={(token) => setF({ ...f, token })} />
        <Secret label="App secret" value={f.app_secret} onChange={(app_secret) => setF({ ...f, app_secret })} />
      </Connect>
    </Channel>
  );
}

function Channel({ channel, account, text, act, children }: { channel: "telegram" | "whatsapp"; account?: ChannelAccount; text: string; act: Act; children: ReactNode }) {
  const name = channelName(channel);
  return (
    <section aria-label={name}>
      <div>
        <h2><ChannelIcon channel={channel} size={18} />{name}</h2>
        <p className="muted">{text}</p>
      </div>
      <div className="channel">
        {account && (
          <header>
            <p><b>{account.name}</b> <span className={`stage is-${account.error ? "error" : "paid"}`}>{account.error ? "Bermasalah" : "Tersambung"}</span></p>
            <small className="muted">{account.last_in_at ? `Pesan terakhir ${ago(account.last_in_at)}` : "Belum ada pesan masuk"}</small>
            {account.error && <p className="is-short">{account.error}</p>}
          </header>
        )}
        {children}
        {account && <button className="link" onClick={async () => {
          if (await ask({ title: `Putuskan ${name}?`, text: "Tokennya dihapus dan agen berhenti menjawab di sana. Chat yang sudah ada tetap tersimpan.", yes: "Putuskan" })) void act(`/api/channels/${channel}/disconnect`);
        }}>Putuskan {name}</button>}
      </div>
    </section>
  );
}

/** Formulir penyambungan; setelah tersambung dilipat, dipakai lagi untuk mengganti token. */
function Connect({ channel, account, live, act, body, onDone, children }: {
  channel: string; account?: ChannelAccount; live: boolean; act: Act; body: Record<string, string>; onDone: () => void; children: ReactNode;
}) {
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    if (await act(`/api/channels/${channel}/connect`, body)) {
      onDone();
      setOpen(false);
    }
    setBusy(false);
  }
  if (account && !open) return <button className="link" onClick={() => setOpen(true)}>Ganti token</button>;
  return (
    <form onSubmit={submit}>
      <fieldset disabled={!live || busy}>
        {children}
        <p className="save">
          <Button type="submit" tone="navy" disabled={!live || busy}>{busy ? "Memeriksa…" : account ? "Simpan token baru" : `Sambungkan ${channelName(channel)}`}</Button>
          {account && <button type="button" className="link" onClick={() => setOpen(false)}>Batal</button>}
        </p>
      </fieldset>
    </form>
  );
}

function Secret({ label, value, onChange }: { label: string; value: string; onChange: (v: string) => void }) {
  return <label className="field"><span>{label}</span><input type="password" required autoComplete="off" spellCheck={false} value={value} onChange={(e) => onChange(e.target.value)} /></label>;
}

function Copy({ label, value }: { label: string; value: string }) {
  const [done, setDone] = useState(false);
  return (
    <div className="copy">
      <label className="field"><span>{label}</span><input readOnly value={value} onFocus={(e) => e.target.select()} /></label>
      <Button tone="light" onClick={() => void navigator.clipboard.writeText(value).then(() => setDone(true))}>{done ? "Tersalin" : "Salin"}</Button>
    </div>
  );
}
