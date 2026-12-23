import { useCallback, useEffect, useRef, useState } from "react";

export type DemandStatus =
  | "new" | "waitlisted" | "needs_approval" | "reserved" | "fulfilled"
  | "expired" | "released" | "rejected" | "conflict";
export type Payment = "transfer" | "cod" | "channel";

export type Demand = {
  id: number; channel: string; buyer: string; qty: number; price: number; payment: Payment;
  status: DemandStatus; conversation_id: number | null; cogs: number; contribution: number;
  channel_fee: number; payment_fee: number; shipping_subsidy: number; promo: number; packing: number; expected_loss: number;
};
export type Sku = {
  id: number; code: string; name: string; physical_stock: number; safety_stock: number; cogs: number;
  list_price: number; min_price: number; min_contribution: number; available: number;
};
export type Promise_ = { id: number; demand_id: number; qty: number; status: string; expires_at: number };
export type Approval = {
  id: number; demand_id: number; qty: number; price: number; payment: Payment; contribution: number;
  reason: string; status: string; note: string;
};
export type Order = { id: number; demand_id: number; amount: number; payment_token: string; status: "pending" | "paid" | "refund_due" };
export type Offer = { id: number; demand_id: number; terms: string; status: string };
export type Conversation = { id: number; channel: string; buyer: string; plan: string };
export type Message = { id: number; conversation_id: number; sender: "buyer" | "agent" | "system"; text: string; order_id: number | null; created_at: number };
export type Task = { id: number; role: string; approval_id: number | null; run_id: number | null; status: "running" | "done" | "failed"; model: string; result: string };
export type Run = { id: number; conversation_id: number; model: string; status: string; error: string };
export type Trace = { id: number; run_id: number | null; actor: string; tool: string; args: string; result: string; error: string; duration_us: number; created_at: number };
export type Channel = { channel: string; synced_stock: number | null };
export type Totals = { revenue: number; contribution: number };

export type State = {
  skus: Sku[]; demands: Demand[]; promises: Promise_[]; approvals: Approval[]; orders: Order[]; offers: Offer[];
  conversations: Conversation[]; messages: Message[]; tasks: Task[]; runs: Run[]; traces: Trace[]; channels: Channel[];
  restock: { qty: number; buyers: number; contribution: number };
  comparison: { naive: Totals; engine: Totals };
};

export async function post(path: string, body?: unknown): Promise<State> {
  let res: Response;
  try {
    res = await fetch(path, { method: "POST", body: body === undefined ? undefined : JSON.stringify(body) });
  } catch {
    throw new Error("Server tidak terjangkau. Periksa koneksi, lalu coba lagi.");
  }
  const data = await res.json().catch(() => null);
  if (!res.ok || !data) throw new Error(data?.error ?? `Server menjawab ${res.status}. Coba lagi.`);
  return data;
}

/** State terbaru dari server: dimuat ulang tiap ada jejak baru, dan tiap 4 detik sebagai cadangan. */
export function useLiveState() {
  const [state, setState] = useState<State | null>(null);
  const [online, setOnline] = useState(true);
  const seq = useRef({ sent: 0, shown: 0 });

  const refresh = useCallback(async () => {
    const mine = ++seq.current.sent;
    try {
      const res = await fetch("/api/state");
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
  }, []);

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
