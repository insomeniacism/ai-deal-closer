import { useCallback, useState } from "react";
import { post, useLiveState, type Session } from "./api";
import { Approvals } from "./Approvals";
import { Chat } from "./Chat";
import { Deals } from "./Deals";
import { Shelf } from "./Shelf";
import { Traces } from "./Traces";

export type Act = (path: string, body?: unknown) => Promise<boolean>;

export function App({ session, onExit }: { session: Session; onExit: () => void }) {
  const { state, online, refresh } = useLiveState(onExit);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const act: Act = useCallback(
    async (path, body) => {
      setError("");
      try {
        await post(path, body);
        return true;
      } catch (e) {
        setError((e as Error).message);
        return false;
      } finally {
        await refresh();
      }
    },
    [refresh],
  );

  async function restart(path: string) {
    if (state?.conversations.length && !confirm("Semua chat dan deal di demo ini akan dihapus. Lanjutkan?")) return;
    setBusy(true);
    await act(path);
    setBusy(false);
  }

  async function leave() {
    if (session.guest && !confirm("Toko demo ini tidak bisa dibuka lagi setelah keluar. Lanjutkan?")) return;
    try {
      await post("/api/logout");
      onExit();
    } catch (e) {
      setError((e as Error).message);
    }
  }

  if (!state) {
    return (
      <p className="p-8" role="status">
        {online ? "Memuat data toko…" : "Server tidak terjangkau. Halaman ini mencoba lagi otomatis."}
      </p>
    );
  }
  const sku = state.skus.at(0);

  return (
    <div className="mx-auto max-w-[1560px] p-4 lg:p-6">
      <header className="mb-5 flex flex-wrap items-center gap-x-6 gap-y-3">
        <div className="mr-auto">
          <p className="eyebrow">Dashboard owner</p>
          <h1 className="mt-1 font-display text-4xl font-normal">AI Deal Closer</h1>
          <p className="text-soft">Menutup transaksi sampai terbayar, di dalam mandat Anda.</p>
        </div>
        <p className="text-soft">
          {session.guest ? "Toko demo Anda, tidak terlihat pengunjung lain." : session.store_name}{" "}
          <button className="font-semibold text-brand underline" onClick={leave}>Keluar</button>
        </p>
        {/* comparison hanya ada di mode simulasi, sama seperti kedua tombol ini. */}
        {state.comparison && (
          <>
            <button className="btn-plain" disabled={busy} onClick={() => restart("/api/demo/reset")}>
              Kosongkan
            </button>
            <button className="btn-main" disabled={busy} onClick={() => restart("/api/demo/run")}>
              {busy ? "Menjalankan…" : "Jalankan skenario demo"}
            </button>
          </>
        )}
      </header>

      <div aria-live="polite">
        {!online && <Notice>Koneksi ke server terputus. Data di layar mungkin sudah lama.</Notice>}
        {error && <Notice onClose={() => setError("")}>{error}</Notice>}
      </div>

      {!sku ? (
        <main>Toko ini belum punya produk. Pengelolaan produk belum tersedia di dashboard.</main>
      ) : (
      <main className="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_360px] 2xl:grid-cols-[360px_minmax(0,1fr)_340px]">
        <div className="grid min-w-0 gap-5 2xl:order-2">
          <Shelf state={state} sku={sku} />
          <Approvals state={state} sku={sku} act={act} />
          <Deals state={state} sku={sku} act={act} />
        </div>
        <div className="contents max-2xl:grid max-2xl:gap-5">
          <div className="min-w-0 2xl:order-1">
            <Chat state={state} act={act} refresh={refresh} />
          </div>
          <div className="min-w-0 2xl:order-3">
            <Traces state={state} />
          </div>
        </div>
      </main>
      )}
      {state.comparison && (
        <footer className="mt-6 text-sm text-soft">
          Kanal dan pembayaran di halaman ini adalah simulator. Biaya tiap deal adalah asumsi ilustratif.
        </footer>
      )}
    </div>
  );
}

function Notice({ children, onClose }: { children: React.ReactNode; onClose?: () => void }) {
  return (
    <div className="mb-4 flex items-center gap-3 rounded-2xl border border-line border-l-4 border-l-short bg-white px-4 py-3">
      <p className="mr-auto">{children}</p>
      {onClose && <button className="font-semibold text-brand underline" onClick={onClose}>Tutup</button>}
    </div>
  );
}
