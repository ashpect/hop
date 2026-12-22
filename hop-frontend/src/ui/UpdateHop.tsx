// Update Hop (docs/client.md, "Updates"): a small box at the lower right of
// the Hop app's window when a newer Hop is out. On every page of the window,
// sign in and the first run's cards too; never in the menu bar popover
// (/menu) or on the website, and never for a Hop outside an Applications
// folder (a build run from its build folder), which cannot update itself.
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useLocation } from "react-router-dom";
import { api } from "../api";
import { hasShell } from "../lib/mode";
import { useLoginItem } from "../lib/queries";
import { newer, startUpdate, updateLine } from "../lib/update";
import { MainButton } from "./parts";

export function UpdateHop() {
  const popover = useLocation().pathname === "/menu";
  return hasShell() && !popover ? <Update /> : null;
}

function Update() {
  // The client learns the newest Hop 30 seconds after it starts: read again each minute.
  const latest = useQuery({ queryKey: ["latest"], queryFn: api.localStatus, refetchInterval: 60_000 }).data?.latest;
  const app = useLoginItem().data;
  const [said, setSaid] = useState<string | null>(null); // null: not asked; "": the update started
  if (!app?.can || !latest || !newer(latest, app.version)) return null;
  return (
    <aside className="update" aria-label="A newer Hop">
      <span role="status">{updateLine(latest, said)}</span>
      <MainButton
        className="small-btn"
        disabled={said === ""}
        onClick={() => {
          setSaid("");
          void startUpdate().then(setSaid);
        }}
      >
        Update Hop
      </MainButton>
    </aside>
  );
}
