// The page that approves a device's sign in: it warns, above the buttons, about
// one that was started on another network, and still lets the owner approve it.
import { describe, expect, it } from "vitest";
import { renderPage } from "../lib/testPage";
import { Device } from "./Device";

const page = (elsewhere?: boolean) =>
  renderPage(<Device />, { kind: "standalone" }, [
    [["me"], { id: "u-maya", username: "maya", name: "Maya Iyer", email: "", timezone: "" }],
    [["device-info", "HOP-7F3KQZ"], { hostname: "studio.local", expires_at: "2099-01-01T00:00:00Z", elsewhere }],
  ], "/device?code=HOP-7F3KQZ");
const WARNING = "This sign in was started on another network than the one you are on now. If you did not just start it yourself, click Deny.";

describe("Device", () => {
  it("warns about a sign in started on another network, and can still approve it", () => {
    const { words, html } = page(true);
    expect(words).toContain(`${WARNING} Approve this device Deny`);
    expect(html).not.toContain("disabled");
  });
  it("says nothing of it for any other sign in", () => {
    const { words } = page();
    expect(words).toContain("studio.local");
    expect(words).not.toContain("another network");
  });
});
