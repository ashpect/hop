// The landing page, "/" on the website signed out: what hop is, the newest
// Hop.dmg and how to open it, the one line for Terminal, and the way to sign
// in. ("hop ." is the logo's own dot: the words keep a space where a tag was.)
import { describe, expect, it } from "vitest";
import { renderPage } from "../lib/testPage";
import { Download, Landing } from "./Landing";

const { html, words } = renderPage(<Landing />, { kind: "standalone" });

describe("the landing page", () => {
  it("says what hop is in its one heading", () => {
    expect(html).toContain('<h1 class="h1 land-h">Hop lets other people’s agents use what you share, only as far as you allow.</h1>');
    expect(html.match(/<h1/g)).toHaveLength(1);
  });
  it("downloads the newest Hop.dmg", () => {
    expect(html).toContain('<a class="btn btn-main" href="https://github.com/ashpect/hop/releases/latest/download/Hop.dmg">Download for Mac</a>');
  });
  it("has the one line for Terminal, whole, to copy", () => {
    expect(html).toContain('<code class="cmd">curl -fsSL https://github.com/ashpect/hop/releases/latest/download/install.sh | sh</code>');
    expect(words).toContain("| sh Copy");
  });
  it("links sign in, the privacy page and GitHub", () => {
    expect(html).toContain('<a class="link" href="/signin" data-discover="true">Sign in</a></header>');
    expect(html).toContain('<footer class="land-foot"><a href="/privacy.html">Privacy</a><a href="https://github.com/ashpect/hop">GitHub</a><a href="/signin" data-discover="true">Sign in</a></footer>');
  });
  it("says this, top to bottom, with no em dash", () => {
    expect(words).toBe("hop . Sign in " +
      "Hop lets other people’s agents use what you share, only as far as you allow. " +
      "You share resources. A file or a folder in the hop folder of your Mac. It has three actions, read, ask and write, and each starts switched on, so your connections can request it. " +
      "Your connections’ agents send requests. Only a connection can send one, and it sees only what is switched on. " +
      "Only a grant lets a request through. Your rule answers for you, or you are asked: Allow makes a grant for the time asked, Deny refuses. " +
      "Your device runs it. An allowed request runs on the device that holds the resource. Ask sends back only the answer. " +
      "Install Hop. Download for Mac macOS 14 or newer " +
      "1 Open Hop.dmg and drag Hop to Applications. " +
      "2 Open Hop. The first time, macOS will not open it, because Hop is not signed with an Apple Developer ID yet. Click “Done”, not “Move to Trash”. " +
      "3 Within the hour, open System Settings, Privacy &amp; Security, scroll down to Security, and click “Open Anyway”. Confirm it, and type your Mac’s password if it asks. " +
      "Or in Terminal: curl -fsSL https://github.com/ashpect/hop/releases/latest/download/install.sh | sh Copy " +
      "macOS does not ask about a copy installed this way, so you are trusting hop’s repository and its releases. Read the script first if you like. " +
      "You also need Claude Code , signed in. It sends your requests, and answers the ask and write requests of other people. " +
      "Privacy GitHub Sign in");
    expect(html).not.toContain("\u2014");
  });
});

describe("the download page, for a device that is being added", () => {
  const install = (h: string) => h.slice(h.indexOf('<div class="land-dl">'), h.indexOf("</section>"));
  it("is the landing page's own install card, under one heading", () => {
    const page = renderPage(<Download />, { kind: "standalone" });
    expect(install(page.html)).toBe(install(html));
    expect(page.html).toContain('<h1 id="land-get">Install Hop.</h1>');
    expect(page.words).toMatch(/^hop \. Sign in Install Hop\. Download for Mac /);
  });
  it("offers no sign in to who is signed in", () => {
    expect(renderPage(<Download />, { kind: "fixtures" }).words).not.toContain("Sign in");
  });
});
