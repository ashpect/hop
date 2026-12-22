// The landing page: "/" on the website, signed out (router.tsx). What hop is,
// in the words of README.md and 00-overview.md, and the Mac app with the two
// ways README.md section 1 installs it. Hop is not signed with an Apple
// Developer ID yet, so the DMG way says how to open it the first time.
import { Link } from "react-router-dom";
import { toast } from "../components/Toast";
import { SecondButton } from "../ui/parts";

const DMG = "https://github.com/ashpect/hop/releases/latest/download/Hop.dmg";
const INSTALL = "curl -fsSL https://github.com/ashpect/hop/releases/latest/download/install.sh | sh";

export function Landing() {
  // as "Add a device" copies its line (rooms/Devices.tsx)
  const copy = () =>
    navigator.clipboard?.writeText(INSTALL).then(() => toast("Copied.", "ok"), () => toast("Copy it by hand: " + INSTALL, "warn")) ??
    toast("Copy it by hand: " + INSTALL, "warn");
  return (
    <div className="land">
      <header className="menu" style={{ borderBottom: 0 }}>
        <Link to="/" className="logo">hop<span>.</span></Link>
        <Link to="/signin" className="link">Sign in</Link>
      </header>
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
          <section className="card land-get" aria-labelledby="land-get">
            <h2 id="land-get">Install Hop.</h2>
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
                <SecondButton onClick={copy}>Copy</SecondButton>
              </div>
              <p className="note">macOS does not ask about a copy installed this way, so you are trusting hop’s repository and its releases. <a href="https://github.com/ashpect/hop/blob/main/install.sh">Read the script</a> first if you like.</p>
            </div>
            <p className="note">You also need <a href="https://claude.com/claude-code">Claude Code</a>, signed in. It sends your requests, and answers the ask and write requests of other people.</p>
          </section>
        </div>
      </main>
      <footer className="land-foot">
        <a href="/privacy.html">Privacy</a>
        <a href="https://github.com/ashpect/hop">GitHub</a>
        <Link to="/signin">Sign in</Link>
      </footer>
    </div>
  );
}
