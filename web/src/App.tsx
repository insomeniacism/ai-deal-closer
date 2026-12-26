import { useCallback, useEffect, useState, type ReactNode } from "react";
import { post, useLiveState, type Session, type State } from "./api";
import { Buyer } from "./Buyer";
import { Chats } from "./Chats";
import { DealPage } from "./DealPage";
import { Deals } from "./DealBoard";
import { chatDeals, dealsOf, stageName, type Stage } from "./deals";
import { Home } from "./Home";
import { Catalog } from "./Catalog";
import { ImportCsv } from "./ImportCsv";
import { Invoices } from "./Invoices";
import { Channels } from "./Channels";
import { Product } from "./Product";
import { Settings } from "./Settings";
import { Shell, type Page } from "./Shell";
import "./dashboard.css";

export type Act = (path: string, body?: unknown) => Promise<State | null>; // state terbaru, atau null bila gagal

const pages: Page[] = ["", "deal", "chat", "produk", "beli", "invoice", "kanal", "pengaturan"];

/** Alamat layar ada di hash, supaya tombol kembali di browser bekerja. */
function useRoute(): { page: Page; id: string } {
  const [hash, setHash] = useState(location.hash);
  useEffect(() => {
    const on = () => { setHash(location.hash); scrollTo({ top: 0, behavior: "instant" }); };
    addEventListener("hashchange", on);
    return () => removeEventListener("hashchange", on);
  }, []);
  const [, page = "", id = ""] = hash.split("/");
  return { page: pages.find((p) => p === page) ?? "", id };
}

export function App({ session, onSession, onExit }: { session: Session; onSession: (s: Session) => void; onExit: () => void }) {
  const { state, online, refresh } = useLiveState(onExit);
  const [error, setError] = useState("");
  const { page, id } = useRoute();

  const act: Act = useCallback(async (path, body) => {
    setError("");
    try {
      return await post(path, body);
    } catch (e) {
      setError((e as Error).message);
      return null;
    } finally {
      await refresh();
    }
  }, [refresh]);

  async function leave() {
    if (session.guest && !confirm("Toko demo ini tidak bisa dibuka lagi setelah keluar. Lanjutkan?")) return;
    try {
      await post("/api/logout");
      history.replaceState(null, "", "/");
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

  const deals = dealsOf(state);
  const stage = page === "deal" && Object.hasOwn(stageName, id) ? (id as Stage) : undefined;

  const screen = (): ReactNode => {
    switch (page) {
      case "produk": {
        if (!id) return <Catalog state={state} />;
        if (id === "impor") return <ImportCsv state={state} refresh={refresh} />;
        const [, copy, number] = /^(salin-)?(\d+)$/.exec(id) ?? [];
        const sku = state.skus.find((s) => s.id === Number(number));
        if (id === "baru" || (copy && sku)) return <Product key={id} state={state} from={copy ? sku : undefined} act={act} />;
        return sku ? <Product key={id} state={state} sku={sku} act={act} />
          : <main className="page"><p>Produk ini tidak ada. <a className="link" href="#/produk">Lihat semua produk</a></p></main>;
      }
      case "pengaturan": return <Settings session={session} state={state} act={act} onSession={onSession} onLeave={leave} />;
      case "invoice": return <Invoices state={state} deals={deals} publicUrl={session.public_url} />;
      case "kanal": return <Channels session={session} state={state} act={act} />;
      case "chat": return <Chats id={Number(id)} deals={deals} act={act} simulated={session.simulated} />;
      case "beli":
        if (state.skus.length > 0 && session.simulated) return <Buyer key={id} id={Number(id)} gateway={session.gateway} store={session.store_name} state={state} deals={deals} act={act} refresh={refresh} />;
        break;
      case "deal": {
        if (!id || stage) return <Deals deals={deals} stage={stage} />;
        // Alamat chat (c12) tetap berlaku setelah tawaran pertamanya tercatat sebagai deal.
        const deal = deals.find((d) => d.href === `#/deal/${id}`) ?? chatDeals(deals).find((d) => id === `c${d.chat!.id}`);
        return deal
          ? <DealPage key={id} deal={deal} state={state} act={act} simulated={session.simulated} />
          : <main className="page"><p>Deal ini tidak ada lagi. <a className="link" href="#/deal">Lihat semua deal</a></p></main>;
      }
    }
    return <Home deals={deals} state={state} session={session} />;
  };

  return (
    <Shell session={session} state={state} deals={deals} page={page} stage={stage} onLeave={leave}>
      <div className="notices" aria-live="polite">
        {!online && <Notice>Koneksi ke server terputus. Data di layar mungkin sudah lama.</Notice>}
        {error && <Notice onClose={() => setError("")}>{error}</Notice>}
      </div>
      {screen()}
    </Shell>
  );
}

function Notice({ children, onClose }: { children: ReactNode; onClose?: () => void }) {
  return (
    <div className="notice">
      <p>{children}</p>
      {onClose && <button onClick={onClose}>Tutup</button>}
    </div>
  );
}
