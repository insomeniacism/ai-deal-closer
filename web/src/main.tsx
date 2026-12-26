import { useCallback, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { currentSession, type Session } from "./api";
import { App } from "./App";
import { InvoicePage } from "./InvoicePage";
import { Login } from "./Login";
import { Loading } from "./ui/Loading";
import "./style.css";

function Root() {
  // undefined: masih dicek. null: perlu masuk.
  const [session, setSession] = useState<Session | null>();
  const [offline, setOffline] = useState(false);
  const exit = useCallback(() => setSession(null), []);

  useEffect(() => {
    if (session !== undefined) return;
    let timer: ReturnType<typeof setTimeout>;
    const check = () =>
      currentSession().then(setSession, () => {
        setOffline(true);
        timer = setTimeout(check, 4000);
      });
    void check();
    return () => clearTimeout(timer);
  }, [session]);

  if (session === undefined) return <Loading text="Memuat…" offline={offline} />;
  return session ? <App key={session.store_id} session={session} onSession={setSession} onExit={exit} /> : <Login onEnter={setSession} />;
}

createRoot(document.getElementById("root")!).render(
  location.pathname.startsWith("/i/") ? <InvoicePage token={location.pathname.slice(3)} /> : <Root />,
);
