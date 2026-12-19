// The page kept for after sign in (the route guard parks a /device address)
// is always a page of this site: nobody can use hop to send a person elsewhere.
import { afterEach, describe, expect, it, vi } from "vitest";
import { peekNext, rememberNext } from "./next";

afterEach(() => vi.unstubAllGlobals());

function storage(): Map<string, string> {
  const m = new Map<string, string>();
  vi.stubGlobal("sessionStorage", { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => m.set(k, v), removeItem: (k: string) => m.delete(k) });
  return m;
}

describe("after sign in, the kept page", () => {
  it("is a page of the app, with its query", () => {
    storage();
    rememberNext("/device?code=HOP-7F3KQZ");
    expect(peekNext()).toBe("/device?code=HOP-7F3KQZ");
    rememberNext("/device?code=HOP-7F3KQZ&with=google");
    expect(peekNext()).toBe("/device?code=HOP-7F3KQZ&with=google");
  });
  it("is never another site, nor the sign in page", () => {
    for (const path of ["//evil.example", "https://evil.example", "/\\evil.example", "/signin", "/signin#google=abc"]) {
      const m = storage();
      rememberNext(path);
      expect(m.size).toBe(0);
      expect(peekNext()).toBe("/");
    }
  });
});
