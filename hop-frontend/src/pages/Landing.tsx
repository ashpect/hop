// The landing page: "/" on the website, signed out (router.tsx). What hop is,
// in the words of README.md and 00-overview.md, and the Mac app with the two
// ways README.md section 1 installs it. Hop is not signed with an Apple
// Developer ID yet, so the DMG way says how to open it the first time. The
// install card is also a page of its own, /download, for a device that is
// being added (rooms/DeviceAdd.tsx): anyone opens it, signed in or not.
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { useSession } from "../lib/auth";
import { useMode } from "../lib/mode";
import { CopyButton } from "../ui/CopyButton";

const DMG = "https://github.com/ashpect/hop/releases/latest/download/Hop.dmg";
export const INSTALL = "curl -fsSL https://github.com/ashpect/hop/releases/latest/download/install.sh | sh";

/** the public pages' frame. Sign in shows only to who is signed out */
function Frame({ children }: { children: ReactNode }) {
  const session = useSession();
  const out = useMode().kind === "standalone" && !session;
  return (
    <div className="land">
      <header className="menu" style={{ borderBottom: 0 }}>
        <Link to="/" className="logo">hop<span>.</span></Link>
        {out && <Link to="/signin" className="link">Sign in</Link>}
      </header>
      {children}
      <footer className="land-foot">
        <a href="/privacy.html">Privacy</a>
        <a href="https://github.com/ashpect/hop">GitHub</a>
        {out && <Link to="/signin">Sign in</Link>}
      </footer>
    </div>
  );
}

export const Download = () => <Frame><main className="page land-only"><InstallCard H="h1" /></main></Frame>;

export function Landing() {
  return (
    <Frame>
      <main className="page">
        <div className="cols">
          <div className="col-main land-say">
            <h1 className="h1 land-h">Hop lets other people’s agents use what you share, only as far as you allow.</h1>
            <ul className="land-points">
              <li><strong>You share resources.</strong> A file or a folder in the hop folder of your Mac. It has three actions, read, ask and write, and each starts switched on, so your connections can request it.</li>
              <li><strong>Your connections’ agents send requests.</strong> Only a connection can send one, and it sees only what is switched on.</li>
              <li><strong>Only a grant lets a request through.</strong> Your rule answers for you, or you are asked: Allow makes a grant for the time asked, Deny refuses.</li>
              <li><strong>Your device runs it.</strong> An allowed request runs on the device that holds the resource. Ask sends back only the answer.</li>
            </ul>
          </div>
          <InstallCard H="h2" />
        </div>
      </main>
    </Frame>
  );
}

function InstallCard({ H }: { H: "h1" | "h2" }) {
  return (
    <section className="card land-get" aria-labelledby="land-get">
      <H id="land-get">Install Hop.</H>
      <div className="land-dl">
        <a className="btn btn-main" href={DMG}>Download for Mac</a>
        <span>macOS 14 or newer</span>
      </div>
      <ol className="land-steps">
        <li><span aria-hidden="true" className="step-no">1</span><span>Open Hop.dmg and drag Hop to Applications.</span></li>
        <li><span aria-hidden="true" className="step-no">2</span><span>Open Hop. The first time, macOS will not open it, because Hop is not signed with an Apple Developer ID yet. Click “Done”, not “Move to Trash”.</span></li>
        <li><span aria-hidden="true" className="step-no">3</span><span>Within the hour, open System Settings, Privacy &amp; Security, scroll down to Security, and click “Open Anyway”. Confirm it, and type your Mac’s password if it asks.</span></li>
      </ol>
      <div className="land-or">
        <p>Or in Terminal:</p>
        <div className="land-cmd">
          <code className="cmd">{INSTALL}</code>
          <CopyButton text={INSTALL}>Copy</CopyButton>
        </div>
        <p className="note">macOS does not ask about a copy installed this way, so you are trusting hop’s repository and its releases. <a href="https://github.com/ashpect/hop/blob/main/install.sh">Read the script</a> first if you like.</p>
      </div>
      <p className="note">You also need <a href="https://claude.com/claude-code">Claude Code</a>, signed in. It sends your requests, and answers the ask and write requests of other people.</p>
    </section>
  );
}
