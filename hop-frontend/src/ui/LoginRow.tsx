// Open Hop when you log in (design: OnbReady, Settings), through the Hop
// app's shell (hopAsk). Not there outside the shell. Off and greyed out when
// Hop is not in an Applications folder, where macOS does not open it at login.
import { useQueryClient } from "@tanstack/react-query";
import type { LoginItem } from "../api/types";
import { askShell } from "../lib/mode";
import { useChange, useLoginItem } from "../lib/queries";
import { Switch } from "./parts";

export function LoginRow({ settings, className }: { settings?: boolean; className?: string }) {
  const qc = useQueryClient();
  const l = useLoginItem().data;
  const flip = useChange((on: boolean) => askShell<LoginItem>({ login: on })!, (r) => qc.setQueryData(["login"], r));
  if (!l) return null;
  const on = l.can && l.on;
  const say = !l.can ? "Move Hop to your Applications folder first." : on ? "So your things can be reached." : "Nobody can reach your things until you open it.";
  return (
    <div className={"dswitch " + (className ?? "")}>
      <Switch on={on} label="Open Hop when you log in" disabled={!l.can || flip.isPending} onFlip={() => flip.mutate(!on)} />
      <span>
        <strong>Open Hop when you log in</strong>
        <span>{settings && l.can ? (on ? "On. " : "Off. ") + say : say}</span>
      </span>
    </div>
  );
}
