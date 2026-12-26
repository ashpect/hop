// The signed-in frame: the menu, then the room. On start the app asks the
// API who the owner is (contract 3.12); through the client that already
// works, and on its own a session that no longer works goes back to sign in
// (api/http.ts drops it on a 401). A proposal the owner waits for in a text box
// for Claude Code is noticed on every page.
import { Outlet } from "react-router-dom";
import { errorText } from "../api/http";
import { useArrivals } from "../lib/claudeBox";
import { useMe } from "../lib/queries";
import { Menu } from "./Menu";
import { Empty } from "./parts";

export function Shell() {
  const me = useMe();
  useArrivals();
  return (
    <>
      <Menu />
      {me.error ? (
        <main className="page">
          <Empty>{errorText(me.error)}</Empty>
        </main>
      ) : (
        <Outlet />
      )}
    </>
  );
}
