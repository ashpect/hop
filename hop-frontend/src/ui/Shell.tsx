// The signed-in frame: the menu, then the room. On start the app asks the
// API who the owner is (contract 3.12); through the client that already
// works, and on its own a session that no longer works goes back to sign in
// (api/http.ts drops it on a 401).
import { Outlet } from "react-router-dom";
import { errorText } from "../api/http";
import { useMe } from "../lib/queries";
import { Menu } from "./Menu";
import { Empty } from "./parts";

export function Shell() {
  const me = useMe();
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

/** a room of step 2 of the build, not there yet */
export function Later({ title }: { title: string }) {
  return (
    <main className="page">
      <div className="head">
        <h1 className="h1">{title}</h1>
      </div>
      <Empty>This room comes in the next part of the build.</Empty>
    </main>
  );
}
