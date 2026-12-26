// The end of setting up: "Open hop" tells the client it is done, then goes
// home and asks for "hop in six lines" there, the only place that does.
import type { ReactElement, ReactNode } from "react";
import { afterEach, expect, it, vi } from "vitest";
import { api } from "../api";
import { makeWorld } from "../api/fixtures";
import { renderPage } from "../lib/testPage";
import { ReadyStep } from "./Welcome";

const pressed = vi.hoisted(() => ({ on: new Map<string, () => unknown>(), went: [] as unknown[] }));
vi.mock("../ui/parts", async (orig) => {
  const parts = await orig<typeof import("../ui/parts")>();
  const keep = <P extends { children?: ReactNode; onClick?: (e: never) => unknown }>(Button: (p: P) => ReactElement) => (p: P) => {
    pressed.on.set(String(p.children), () => p.onClick?.(undefined as never));
    return Button(p);
  };
  return { ...parts, MainButton: keep(parts.MainButton) };
});
vi.mock("react-router-dom", async (orig) => ({ ...(await orig<typeof import("react-router-dom")>()), useNavigate: () => (...to: unknown[]) => pressed.went.push(to) }));
afterEach(() => vi.restoreAllMocks());

it("Open hop goes home with hop in six lines asked for", async () => {
  const local = await makeWorld().api.localStatus();
  const done = vi.spyOn(api, "welcomeDone").mockResolvedValue(local);
  renderPage(<ReadyStep local={local} />, { kind: "client", status: local });
  pressed.on.get("Open hop")!();
  await vi.waitFor(() => expect(pressed.went).toEqual([["/", { state: { six: true } }]]));
  expect(done).toHaveBeenCalledOnce();
});
