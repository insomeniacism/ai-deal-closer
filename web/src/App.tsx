import { useCallback, useState } from "react";
import { post, useLiveState } from "./api";
import { Approvals } from "./Approvals";
import { Chat } from "./Chat";
import { Deals } from "./Deals";
import { Shelf } from "./Shelf";
import { Traces } from "./Traces";

export type Act = (path: string, body?: unknown) => Promise<boolean>;

export function App() {
  const { state, online, refresh } = useLiveState();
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

  if (!state) {
    return (
      <p className="p-8" role="status">
        {online ? "Memuat data toko…" : "Server tidak terjangkau. Halaman ini mencoba lagi otomatis."}
      </p>
    );
  }
  const sku = state.skus[0];

  return (
    <div className="mx-auto max-w-[1560px] p-4 lg:p-6">
      <header className="mb-5 flex flex-wrap items-center gap-x-6 gap-y-3">
        <div className="mr-auto">
          <h1 className="text-2xl">AI Deal Closer</h1>
          <p className="text-soft">Stok terakhir untuk deal yang paling sehat, bukan yang harganya paling tinggi.</p>
        </div>
        <button className="btn-plain" disabled={busy} onClick={() => restart("/api/demo/reset")}>
          Kosongkan
        </button>
        <button className="btn-main" disabled={busy} onClick={() => restart("/api/demo/run")}>
          {busy ? "Menjalankan…" : "Jalankan skenario demo"}
        </button>
      </header>

      <div aria-live="polite">
        {!online && <Notice>Koneksi ke server terputus. Data di layar mungkin sudah lama.</Notice>}
        {error && <Notice onClose={() => setError("")}>{error}</Notice>}
      </div>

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
      <footer className="mt-6 text-sm text-soft">
        Kanal dan pembayaran di halaman ini adalah simulator. Biaya tiap deal adalah asumsi ilustratif.
      </footer>
    </div>
  );
}

function Notice({ children, onClose }: { children: React.ReactNode; onClose?: () => void }) {
  return (
    <div className="mb-4 flex items-center gap-3 rounded-md border-l-4 border-short bg-white px-4 py-3">
      <p className="mr-auto">{children}</p>
      {onClose && <button className="font-semibold text-brand underline" onClick={onClose}>Tutup</button>}
    </div>
  );
}
