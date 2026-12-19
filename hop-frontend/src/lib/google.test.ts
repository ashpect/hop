// Google sign in, run by the server: what the page reads from the address it
// comes back to, the Hop app's browser way that goes on to Google by itself,
// and which server addresses the Hop app's card asks.
import { afterEach, describe, expect, it, vi } from "vitest";
import { readFragment, startByItself, swapHandover, takeFragment, wholeServer } from "./google";

afterEach(() => vi.unstubAllGlobals());

const kept = (path: string | null) => vi.stubGlobal("sessionStorage", { getItem: () => path, setItem() {}, removeItem() {} });

describe("the address after Google", () => {
  it("gives the hand-over, or one of hop's own sentences, and nothing of its own text", () => {
    expect(readFragment("#google=abc")).toEqual({ handover: "abc" });
    expect(readFragment("#google_error=again")).toEqual({ say: "Google sign in did not finish. Try again." });
    expect(readFragment("#google_error=unverified")).toEqual({ say: "Google says the email of this Google account is not verified, so hop cannot use it." });
    for (const hash of ["#google_error=<b>x</b>", "#google_error=%3Cb%3Ex%3C%2Fb%3E", "#google_error=denied", "#google=<b>x</b>", "#google=", "#other=1", "#", ""])
      expect(readFragment(hash)).toEqual({});
  });
  it("leaves the address at once, with no new history entry, and is read once per page load", () => {
    const replaceState = vi.fn();
    vi.stubGlobal("window", { location: { hash: "#google=abc", pathname: "/signin", search: "" }, history: { state: { idx: 3 }, replaceState } });
    expect(takeFragment()).toEqual({ handover: "abc" });
    expect(replaceState).toHaveBeenCalledWith({ idx: 3 }, "", "/signin");
    expect(takeFragment()).toEqual({});
    expect(replaceState).toHaveBeenCalledTimes(1);
  });
});

describe("the swap of the hand-over", () => {
  let sent: unknown[] = [];
  const answers = (...list: [number, string][]) => {
    sent = [];
    vi.stubGlobal("fetch", async (_url: string, init: RequestInit) => {
      sent.push(JSON.parse(init.body as string));
      const [status, body] = list.shift()!;
      return new Response(body, { status });
    });
  };
  const maya = { id: "u1", username: "maya", name: "Maya Iyer", email: "maya@gmail.com", token: "jwt" };
  it("gives a session, or the step the server asks for", async () => {
    answers([200, JSON.stringify(maya)], [200, '{"step":"username","email":"gina@gmail.com","suggestion":"gina"}'],
      [200, '{"step":"password","email":"maya@gmail.com","username":"maya"}']);
    expect(await swapHandover("abc", {}, true)).toEqual({ session: maya });
    expect(await swapHandover("abc", {}, true)).toEqual({ step: { step: "username", email: "gina@gmail.com", suggestion: "gina" } });
    expect(await swapHandover("abc", { password: "x" })).toEqual({ step: { step: "password", email: "maya@gmail.com", username: "maya" } });
    expect(sent).toEqual([{ handover: "abc" }, { handover: "abc" }, { handover: "abc", password: "x" }]);
  });
  it("shows the card again with the server's line for an ended sign in, or any refusal of the first post", async () => {
    const ended = "That Google sign in has ended. Start again with Google.";
    const taken = "The hop account with this email cannot be linked to this Google account.";
    answers([410, ended], [409, taken], [410, ended]);
    expect(await swapHandover("abc", {}, true)).toEqual({ card: ended });
    expect(await swapHandover("abc", {}, true)).toEqual({ card: taken });
    expect(await swapHandover("abc", { username: "gina" })).toEqual({ card: ended });
  });
  it("leaves any other refusal to its step", async () => {
    answers([401, "Invalid password"], [409, "This username is already taken"]);
    await expect(swapHandover("abc", { password: "x" })).rejects.toMatchObject({ status: 401, message: "Invalid password" });
    await expect(swapHandover("abc", { username: "maya" })).rejects.toMatchObject({ status: 409, message: "This username is already taken" });
  });
});

describe("the Hop app's browser way", () => {
  it("goes on to Google by itself only with with=google kept, Google on, and a page loaded with no #; once", () => {
    const replace = vi.fn();
    vi.stubGlobal("window", { location: { replace } });
    kept("/device?code=HOP-7F3KQZ&with=google");
    expect(startByItself(true, "#google=abc")).toBe(false); // came back from Google
    expect(startByItself(false)).toBe(false); // Google is off
    kept("/device?code=HOP-7F3KQZ");
    expect(startByItself(true)).toBe(false); // hop init's own page
    kept(null);
    expect(startByItself(true)).toBe(false);
    expect(replace).not.toHaveBeenCalled();
    kept("/device?code=HOP-7F3KQZ&with=google");
    expect(startByItself(true)).toBe(true);
    expect(replace).toHaveBeenCalledWith("/api/v1/auth/google/start");
    expect(startByItself(true)).toBe(false);
    expect(replace).toHaveBeenCalledTimes(1);
  });
});

describe("the server the Hop app's card asks", () => {
  it("is a whole http or https address, or none", () => {
    expect(wholeServer(" https://hop.ashpect.me/ ")).toBe("https://hop.ashpect.me");
    expect(wholeServer("http://192.168.1.20:3931")).toBe("http://192.168.1.20:3931");
    for (const s of ["", "hop.ashpect.me", "https://", "ftp://hop.example", "javascript:alert(1)", "https://hop.example/?x=1", "https://hop.example/#x", "https://u:p@hop.example"])
      expect(wholeServer(s)).toBe("");
  });
});
