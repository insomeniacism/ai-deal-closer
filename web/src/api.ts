import { useCallback, useEffect, useRef, useState } from "react";
import type { components } from "./schema";

// Bentuk data berasal dari openapi/openapi.yaml; jalankan `npm run types` setelah mengubahnya.
type Schemas = components["schemas"];
export type Payment = Schemas["Payment"];
export type Demand = Schemas["Demand"];
export type DemandStatus = Demand["status"];
export type Sku = Schemas["Sku"];
export type Kind = Schemas["Kind"];
export type ProductInput = Schemas["ProductInput"];
export type ImportResult = Schemas["ImportResult"];
export type Approval = Schemas["Approval"];
export type Order = Schemas["Order"];
export type Offer = Schemas["Offer"];
export type Conversation = Schemas["Conversation"];
export type Message = Schemas["Message"];
export type Task = Schemas["Task"];
export type Run = Schemas["Run"];
export type Trace = Schemas["Trace"];
export type State = Schemas["State"];
export type FollowUp = Schemas["FollowUp"];
export type SalesReport = Schemas["SalesReport"];
export type SalesTotal = Schemas["SalesTotal"];
export type Session = Schemas["Session"];
export type Invoice = Schemas["Invoice"];
export type ChannelAccount = Schemas["ChannelAccount"];

export async function post<T = State>(path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, { method: "POST", body: body === undefined ? undefined : JSON.stringify(body) });
  } catch {
    throw new Error("Server tidak terjangkau. Periksa koneksi, lalu coba lagi.");
  }
  const data = await res.json().catch(() => null);
  if (!res.ok || !data) {
    const message: string = data?.message ?? `Server menjawab ${res.status}. Coba lagi.`;
    throw new Error(message.replace(/^input tidak valid: ./, (m) => m.at(-1)!.toUpperCase()));
  }
  return data;
}

/** Sesi di browser ini: undefined selama dicek, null bila perlu masuk. */
export async function currentSession(): Promise<Session | null> {
  const res = await fetch("/api/session");
  if (res.status === 401) return null;
  if (!res.ok) throw new Error();
  return res.json();
}

/** State terbaru dari server: dimuat ulang tiap ada jejak baru, dan tiap 4 detik sebagai cadangan. */
export function useLiveState(onExpired: () => void) {
  const [state, setState] = useState<State | null>(null);
  const [online, setOnline] = useState(true);
  const seq = useRef({ sent: 0, shown: 0 });

  const refresh = useCallback(async () => {
    const mine = ++seq.current.sent;
    try {
      const res = await fetch("/api/state");
      if (res.status === 401) return onExpired();
      if (!res.ok) throw new Error();
      const data: State = await res.json();
      // Jawaban lama yang datang terlambat tidak boleh menimpa yang baru.
      if (mine > seq.current.shown) {
        seq.current.shown = mine;
        setState(data);
      }
      setOnline(true);
    } catch {
      setOnline(false);
    }
  }, [onExpired]);

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const soon = () => {
      timer ??= setTimeout(() => {
        timer = undefined;
        void refresh();
      }, 250);
    };
    void refresh();
    const events = new EventSource("/api/events");
    events.addEventListener("trace", soon);
    const poll = setInterval(() => document.hidden || void refresh(), 4000);
    return () => {
      events.close();
      clearInterval(poll);
      clearTimeout(timer);
    };
  }, [refresh]);

  return { state, online, refresh };
}
