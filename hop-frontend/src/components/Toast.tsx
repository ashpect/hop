// Toast: a tiny global toast system. `toast(msg, kind)` can be called from
// anywhere (event handlers, mutations); <Toaster/> renders the stack.
import { useSyncExternalStore } from "react";

export type ToastKind = "" | "ok" | "warn" | "err";
interface ToastItem {
  id: number;
  msg: string;
  kind: ToastKind;
}

let items: ToastItem[] = [];
const listeners = new Set<() => void>();
let seq = 1;

function emit() {
  // new array reference so useSyncExternalStore detects the change
  items = [...items];
  for (const l of listeners) l();
}

export function toast(msg: string, kind: ToastKind = ""): void {
  const id = seq++;
  items = [...items, { id, msg, kind }];
  for (const l of listeners) l();
  // time to read it: about 70 ms a character, at least 4.6 s, and at most 20 s
  // because a toast has no close button
  setTimeout(() => {
    items = items.filter((t) => t.id !== id);
    emit();
  }, Math.min(20_000, Math.max(4600, msg.length * 70)));
}

function subscribe(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}
const getSnapshot = () => items;

export function Toaster() {
  const list = useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
  return (
    <div className="toasts" aria-live="polite">
      {list.map((t) => (
        <div key={t.id} className={"toast " + t.kind}>
          {t.msg}
        </div>
      ))}
    </div>
  );
}
