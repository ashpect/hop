// /menu, the menu bar popover (hop-design.md 5.11, 6.9): a row for each
// request with Allow (its clock) and Deny, the question of an ask, a row for
// each person who asks to connect, one row for the agents' own requests with
// Review (custom resources contract 7.9), a quiet row for a device that joined,
// and one quiet line when nothing waits.
// The shell's bridge (Open hop, the height) is in lib/mode.test.ts.
import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { makeWorld } from "../api/fixtures";
import type { Device, JoinedDevice, WaitingResponse } from "../api/types";
import { ModeContext, type Mode } from "../lib/mode";
import css from "../ui/hop.css?raw";
import { MenuBar } from "./MenuBar";

const client: Mode = { kind: "fixtures" };

function popover(waiting: WaitingResponse | null, mode: Mode = client, devices: Device[] = [], joined?: JoinedDevice[]) {
  const qc = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, retry: false } } });
  if (waiting) qc.setQueryData(["requests"], waiting);
  qc.setQueryData(["devices"], { devices, joined });
  const html = renderToStaticMarkup(
    <ModeContext.Provider value={mode}>
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={["/menu"]}>
          <MenuBar />
        </MemoryRouter>
      </QueryClientProvider>
    </ModeContext.Provider>,
  );
  return { html, words: html.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim() };
}

describe("the menu bar popover", () => {
  it("lists each request with its facts, Allow with its clock, and Deny", async () => {
    const w = await makeWorld().api.waiting();
    w.connections = [{ username: "nora", name: "Nora Sen", created_at: "2026-12-16T10:00:00Z" }];
    const { html, words } = popover(w);
    const n = w.requests.length + 1 + w.proposals!.length;
    expect(words.startsWith(`${n} waiting Open hop`)).toBe(true);
    expect(html).toContain('<a class="link small" href="/">Open hop</a>'); // Home
    expect(html.match(/class="mrow"/g)).toHaveLength(w.requests.length + 2); // the agents' requests are one row
    for (const r of w.requests) {
      expect(words).toContain(`${r.action} · ${r.resource.name} · ${r.allow_words} · @${r.person.username}`);
      expect(html).toContain(`aria-label="Allow, ${r.allow_words}"`);
      expect(html).toContain(`class="clock ${r.period}"`);
    }
    expect(words.match(/Deny/g)).toHaveLength(w.requests.length);
    expect(words).toContain("Nora Sen wants to connect · @nora Accept Decline");
  });
  it("counts the agents' requests, in one row after the people's, with Review", async () => {
    const w = await makeWorld().api.waiting();
    const { html, words } = popover({ requests: [], connections: [], proposals: w.proposals!.slice(0, 1) });
    expect(words).toBe("1 waiting Open hop 1 from your agents Review");
    expect(html).toContain('<a class="link small" href="/?waiting=agents">Review</a>'); // Home, its agents' tab
    expect(popover(w).words).toMatch(/Decline 3 from your agents Review$/);
    expect(popover({ requests: [], connections: [], proposals: [] }).words).toBe("Nothing waits on you. Open hop");
  });
  it("shows what an ask asks on one line, the whole of it a click away", async () => {
    const w = await makeWorld().api.waiting();
    const ask = w.requests.find((r) => r.inputs.question);
    expect(ask).toBeTruthy();
    const { html } = popover({ requests: [ask!], connections: [] });
    expect(html).toContain('class="mask" aria-expanded="false"');
    expect(html).toContain(`title="${ask!.inputs.question!.replace(/'/g, "&#x27;").replace(/"/g, "&quot;")}"`);
  });
  it("never clips the action, the resource, the time and the username", () => {
    expect(css).toMatch(/\.mmeta \{[^}]*overflow-wrap: anywhere; \}/);
    expect(css).not.toMatch(/\.mmeta \{[^}]*(nowrap|ellipsis)/);
  });
  it("says one quiet line when nothing waits", () => {
    const { html, words } = popover({ requests: [], connections: [] });
    expect(words).toBe("Nothing waits on you. Open hop");
    expect(html).not.toContain("mrow");
  });
  it("says for 24 hours that a device joined, in a quiet last row that does not count as waiting", async () => {
    const { api } = makeWorld();
    const w = await api.waiting();
    const [mac] = (await api.devices()).devices; // joined days ago
    const studio = (min: number): Device => ({ ...mac, id: "d2", name: "Studio", created_at: new Date(Date.now() - min * 60_000).toISOString() });
    const none = { requests: [], connections: [], proposals: [] };
    const { html, words } = popover(none, client, [mac, studio(2)]);
    expect(words).toMatch(/^Nothing waits on you\. Open hop Studio joined your devices \S.* Open$/);
    expect(html).toContain('<a class="link small" href="/devices/d2" aria-label="Open Studio">Open</a>');
    expect(html).not.toContain("<button");
    expect(popover(none, client, [mac, studio(25 * 60)]).words).toBe("Nothing waits on you. Open hop");
    const n = w.requests.length + w.connections.length + w.proposals!.length;
    expect(popover(w, client, [mac, studio(2)]).words).toMatch(new RegExp(`^${n} waiting Open hop .* from your agents Review Studio joined your devices`));
  });
  it("says it of a device that was removed since too, and its Open opens Devices", () => {
    const created_at = new Date(Date.now() - 2 * 60_000).toISOString();
    const { html, words } = popover({ requests: [], connections: [] }, client, [], [{ id: "d2", name: "Studio", created_at, removed: true }]);
    expect(words).toMatch(/^Nothing waits on you\. Open hop Studio joined your devices \S.* Open$/);
    expect(html).toContain('<a class="link small" href="/devices" aria-label="Open Studio">Open</a>');
  });
  it("says why there is nothing before this Mac is set up, or while another hop runs", () => {
    const setup: Mode = { kind: "setup", status: { app: true, setup: true, server: "https://hop.ashpect.me", username: "", message: "" } };
    expect(popover(null, setup).words).toBe("hop is not set up on this Mac yet. Open hop");
    expect(popover(null, setup).html).toContain('<a class="link small" href="/">Open hop</a>');
    expect(popover(null, { kind: "busy" }).words).toBe("hop is already running on this Mac. Open hop");
  });
});
