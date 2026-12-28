// Time left and its pie, when things happened, and the [[moment]] token.
import { describe, expect, it } from "vitest";
import { ago, agoLong, dayAgo, dayMonth, iso, leftShort, momentWords, pie, plainText, remaining, timeLeft } from "./time";

const NOW = Date.parse("2026-12-10T11:43:00Z");
const at = (minutes: number) => iso(NOW + minutes * 60_000);

describe("time left (hop-design.md 3.2: N remaining)", () => {
  it("says minutes, hours, then days, to the nearest unit", () => {
    expect(remaining(at(47), NOW)).toBe("47m remaining");
    expect(remaining(iso(NOW + 3_599_000), NOW)).toBe("1h remaining"); // a 1 hour grant, a second after Allow
    expect(remaining(at(23 * 60 + 20), NOW)).toBe("23h remaining");
    expect(remaining(at(23 * 60 + 40), NOW)).toBe("1 day remaining");
    expect(remaining(at(6 * 24 * 60 + 17), NOW)).toBe("6 days remaining");
    expect(remaining(at(24 * 60 + 5), NOW)).toBe("1 day remaining");
    expect(leftShort(20_000)).toBe("1m");
  });
  it("says forever for a grant with no end (hop-design.md 11.1), and once for a grant of one run", () => {
    expect(remaining(null, NOW)).toBe("forever");
    expect(timeLeft({ period: "forever", ends_at: null }, NOW)).toBe("forever");
    expect(timeLeft({ period: "once", ends_at: null }, NOW)).toBe("once");
    expect(timeLeft({ period: "span", ends_at: at(47) }, NOW)).toBe("47m remaining");
  });
});

describe("the pie (4.4): the filled share is the time left", () => {
  it("is amber under an hour", () => {
    expect(pie(at(-157), at(47), NOW)).toBe("conic-gradient(#B07C1F 23%, #F2E7CC 0)");
  });
  it("is green otherwise", () => {
    expect(pie(at(-60), at(23 * 60), NOW)).toBe("conic-gradient(#3E7A52 96%, #D9E4D4 0)");
  });
  it("is empty once the time ran out, and absent for forever", () => {
    expect(pie(at(-60), at(-1), NOW)).toBe("conic-gradient(#B07C1F 0%, #F2E7CC 0)");
    expect(pie(at(-60), null, NOW)).toBeNull();
  });
});

describe("when something happened", () => {
  it("says it shortly", () => {
    expect(ago(at(0), NOW)).toBe("just now");
    expect(ago(at(-2), NOW)).toBe("2m ago");
    expect(ago(at(-8 * 60), NOW)).toBe("8h ago");
    expect(ago(at(-26 * 60), NOW)).toBe("yesterday");
    expect(ago(at(-3 * 24 * 60), NOW)).toBe("3 days ago");
    expect(ago(null, NOW)).toBe("");
  });
});

describe("a web agent's times", () => {
  it("agoLong writes minutes and hours out, and is ago() otherwise", () => {
    const said = [0, -1, -5, -60, -2 * 60, -26 * 60, -3 * 24 * 60].map((m) => agoLong(at(m), NOW));
    expect(said).toEqual(["just now", "1 minute ago", "5 minutes ago", "1 hour ago", "2 hours ago", "yesterday", "3 days ago"]);
  });
  it("dayAgo goes by the viewer's calendar days, not by 24 hours", () => {
    const noon = new Date(2026, 11, 10, 12).getTime();
    const day = (d: number, h: number) => dayAgo(new Date(2026, 11, d, h).toISOString(), noon);
    expect([day(10, 0), day(9, 23), day(7, 1)]).toEqual(["today", "yesterday", "3 days ago"]);
    expect(dayAgo(new Date(2026, 10, 2).toISOString(), noon)).toBe(dayMonth(new Date(2026, 10, 2).toISOString()));
  });
});

describe("moments in the server's sentences", () => {
  it("shows a real token in local words and leaves a wrong one alone", () => {
    const words = momentWords("2026-12-10T12:30:00Z", new Date(NOW));
    expect(words).toMatch(/today$/);
    expect(momentWords("2026-02-30T12:00:00Z")).toBeNull();
    expect(plainText("Ends at [[2026-02-30T12:00:00Z]].")).toBe("Ends at [[2026-02-30T12:00:00Z]].");
  });
  it("curls the apostrophes of a server sentence", () => {
    expect(plainText("Sana's requests will come to you again.")).toBe("Sana’s requests will come to you again.");
  });
});
