// The exchange page's access line (hop-design.md 6.6): the access the
// exchange ran under, with its time left and Revoke, while it lasts. Once
// that grant ended, a newer live grant of the same person on the same action
// is the access they hold now, so the line shows that one. "Can no longer"
// only when they hold none.
import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ActivityItem, Grant, GrantRef } from "../api/types";
import { renderPage } from "../lib/testPage";
import css from "../ui/hop.css?raw";
import { ExchangePage } from "./Exchange";

const dev = { username: "dev", name: "Dev Mehta" };
const atlas = { id: "res-atlas", name: "project-atlas" };
const at = (min: number) => new Date(Date.now() + min * 60_000).toISOString();

/** Dev's read of project-atlas an hour ago, that ran under grant */
const read = (grant: GrantRef | null): ActivityItem => ({
  id: "q-first", side: "in", person: dev, agent: "", resource: atlas, action: "read", act_phrase: "read",
  inputs: {}, period: "span", period_seconds: 3600, time_words: "for 1 hour", state: "ran", reason: null, basis: "owner",
  rule: null, grant, device: { id: "home", name: "Home server" }, question_no: null, budget: 10,
  result: { kind: "file", name: "project-atlas.zip" }, told: null,
  line: { text: "You allowed Dev Mehta to read project-atlas", parts: [{ t: "You allowed Dev Mehta to read project-atlas" }] },
  created_at: at(-60), decided_at: at(-60), done_at: at(-60),
});
const ref = (id: number, live: boolean, ends: number): GrantRef => ({ id, period: "span", made_by: "owner", ends_at: at(ends), live });
/** a live grant of Dev's on project-atlas, as GET /api/v1/grants gives it */
const grant = (id: number, action: string, ends: number): Grant => ({
  id, person: dev, resource: atlas, action, act_phrase: action, period: "span", created_at: at(-5), ends_at: at(ends),
  made_by: "owner", rule: null, line: { text: `Dev Mehta can ${action} your project-atlas`, parts: [] },
});

/** the page's access line as plain words, buttons included */
function accessLine(i: ActivityItem, grants: Grant[]): string {
  const qc = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, retry: false } } });
  qc.setQueryData(["activity", { side: "all", id: i.id }], { items: [i] });
  qc.setQueryData(["activity", { resource: atlas.id, person: dev.username, limit: 50 }], { items: [i] });
  qc.setQueryData(["grants", { person: dev.username, resource: atlas.id }], { grants });
  const html = renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[`/activity/${i.id}`]}>
        <Routes>
          <Route path="/activity/:id" element={<ExchangePage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  const line = html.match(/<div class="x-access">.*?<\/div>/s)?.[0] ?? "";
  return line.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim();
}

describe("the exchange page's access line", () => {
  it("shows the grant it ran under while that is live", () => {
    expect(accessLine(read(ref(1, true, 20)), [grant(1, "read", 20)])).toBe("Dev Mehta can read your project-atlas 20m remaining Revoke Set a rule");
  });
  it("shows a newer live grant on the same action once its own grant ended (RA1)", () => {
    // Dev's grant 1 was revoked; then Maya allowed his next read for 30 minutes: grant 2
    expect(accessLine(read(ref(1, false, 30)), [grant(2, "read", 30), grant(3, "ask", 50)]))
      .toBe("Dev Mehta can read your project-atlas 30m remaining Revoke Set a rule");
  });
  it("says can no longer only when the person holds no live grant for that action", () => {
    expect(accessLine(read(ref(1, false, 30)), [grant(3, "ask", 50)])).toBe("Dev Mehta can no longer read your project-atlas Ended Set a rule");
    expect(accessLine(read(ref(1, false, 30)), [])).toBe("Dev Mehta can no longer read your project-atlas Ended Set a rule");
  });
  it("offers no rule about something the owner does not have", () => {
    const text = "Dev Mehta's agent asked for something you do not share";
    expect(accessLine({ ...read(null), resource: { id: null, name: "something you do not share" }, action: "request", act_phrase: "request",
      state: "denied", reason: "action_off", basis: null, result: null, told: "Denied by the owner.", line: { text, parts: [{ t: text }] } }, []))
      .toBe("Dev Mehta’s agent asked for something you do not share");
  });
});

it("an answer of several lines keeps its lines", () => {
  expect(css).toMatch(/\.x-back \{ white-space: pre-line;/);
});

describe("the exchange page's heading", () => {
  const heading = (i: ActivityItem) =>
    renderPage(<ExchangePage />, { kind: "standalone" }, [[["activity", { side: "all", id: i.id }], { items: [i] }]], `/activity/${i.id}`, "/activity/:id").html.match(/<h1[^>]*>(.*?)<\/h1>/)![1];
  it("calls it by what came with it, so an ask of a custom resource is a question", () => {
    expect(heading({ ...read(null), action: "ask about a file", inputs: { question: "When is it due?" } })).toBe("Dev Mehta’s question.");
    expect(heading({ ...read(null), action: "write", inputs: { instruction: "Add March." } })).toBe("Dev Mehta’s instruction.");
    expect(heading(read(null))).toBe("Dev Mehta’s request.");
  });
});
