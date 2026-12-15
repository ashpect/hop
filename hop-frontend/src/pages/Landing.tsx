// Landing — hop's public landing page, transcribed faithfully from the final
// design canvas (design/hop-final.dc.html · section "1a · LANDING"). The words
// are Version 1's (impl/17-landing-draft.md), not the canvas's.
// One scroll: the magic, then the machinery, then the invitation.
import type { CSSProperties, ReactNode } from "react";
import { Link } from "react-router-dom";
import { Badge } from "../components/ui";

/* ---- shared inline styles (the canvas is inline-styled; fidelity first) ---- */

const kickerStyle: CSSProperties = {
  fontSize: 12,
  fontWeight: 700,
  letterSpacing: "0.12em",
  textTransform: "uppercase",
  color: "var(--ink-muted)",
};

const beatCardStyle: CSSProperties = {
  background: "var(--card)",
  border: "1px solid var(--line)",
  borderRadius: 16,
  padding: 28,
  display: "flex",
  flexDirection: "column",
  gap: 18,
};

const quoteStyle: CSSProperties = {
  fontFamily: "var(--serif)",
  fontStyle: "italic",
  fontSize: 23,
  lineHeight: 1.4,
  color: "var(--ink)",
};

const noteStyle: CSSProperties = {
  fontSize: 14.5,
  lineHeight: 1.55,
  color: "var(--ink-muted)",
  marginTop: "auto",
};

const statusLabelStyle: CSSProperties = {
  fontSize: 12,
  fontWeight: 700,
  letterSpacing: "0.1em",
  textTransform: "uppercase",
};

const barTrackStyle: CSSProperties = {
  height: 4,
  borderRadius: 999,
  background: "var(--line-strong)",
  overflow: "hidden",
};

const barLabelsStyle: CSSProperties = {
  display: "flex",
  justifyContent: "space-between",
  fontSize: 13,
  color: "var(--ink-muted)",
  marginBottom: 6,
};

/* ---- tiny local pieces ---- */

function Kicker({ time, children }: { time: string; children: ReactNode }) {
  return (
    <div style={kickerStyle}>
      <span style={{ color: "var(--terra)" }}>{time}</span> · {children}
    </div>
  );
}

function Arrow() {
  return (
    <div className="lp-arrow" aria-hidden="true">
      →
    </div>
  );
}

function HandDivider({ children }: { children: ReactNode }) {
  return (
    <div style={{ display: "flex", alignItems: "center", gap: 18, margin: "36px 0" }}>
      <div style={{ flex: 1, height: 1, background: "#E0D6C2" }} />
      <div
        style={{
          fontFamily: "var(--hand)",
          fontSize: 21,
          color: "var(--ink-muted)",
          transform: "rotate(-1deg)",
        }}
      >
        {children}
      </div>
      <div style={{ flex: 1, height: 1, background: "#E0D6C2" }} />
    </div>
  );
}

/* ---- the trust-machine gates ---- */

const GATES: { title: string; body: ReactNode }[] = [
  {
    title: "Your grant is the only yes",
    body: (
      <>
        No live grant from you?
        <br />
        Nothing happens. The ask lands in your world and waits for your decision.
      </>
    ),
  },
  {
    title: "Your rules answer for you",
    body: "“Let Maya read my calendar until 6.” A rule is your answer, given ahead of time: a yes or a no, for one person, one kind of thing, for a set time. The newest rule wins.",
  },
  {
    title: "Only people you connected with can ask",
    body: "A stranger’s agent cannot even knock. You connect first, the way you would add a contact.",
  },
  {
    title: "Take it back any time",
    body: "Revoke a grant and that access ends at once. If a rule of yours still says yes, revoke the rule too, and the grants it made end with it. Remove a connection and everything between you two is cleared.",
  },
];

/* ---- the landing ---- */

export function Landing() {
  return (
    <div className="lp">
      <style>{`
        @keyframes drain47 { from { width: 65%; } to { width: 0%; } }
        @keyframes drain59 { from { width: 82%; } to { width: 0%; } }
        .lp { max-width: 1440px; margin: 0 auto; background: var(--paper); }
        .lp-nav { display: flex; align-items: center; justify-content: space-between; padding: 26px 64px; gap: 18px; }
        .lp-navlinks { display: flex; align-items: center; gap: 32px; font-size: 15px; color: #5C5346; }
        .lp-hero { padding: 92px 64px 84px; display: flex; flex-direction: column; align-items: center; text-align: center; }
        .lp-hero-sub { white-space: nowrap; }
        .lp-band { padding: 84px 64px; }
        .lp-rules { padding: 96px 64px; }
        .lp-bandhead { display: flex; align-items: baseline; justify-content: space-between; gap: 24px; margin-bottom: 44px; }
        .lp-bandaside { font-size: 15px; color: var(--ink-muted); text-align: right; }
        .lp-beats { display: grid; grid-template-columns: 1fr 40px 1fr 40px 1fr; gap: 18px; align-items: stretch; }
        .lp-arrow { display: flex; align-items: center; justify-content: center; font-family: var(--serif); font-size: 30px; color: var(--terra); }
        .lp-verdict { display: flex; align-items: center; gap: 14px; background: var(--card); border: 1px solid var(--line); border-radius: 14px; padding: 20px 24px; }
        .lp-trust { padding: 100px 64px; display: grid; grid-template-columns: 480px 1fr; gap: 96px; }
        .lp-quote { background: var(--dark); padding: 110px 64px; display: flex; flex-direction: column; align-items: center; text-align: center; }
        .lp-lifespans { padding: 100px 64px; display: grid; grid-template-columns: 1fr 520px; gap: 96px; align-items: center; }
        .lp-cta { padding: 110px 64px 60px; display: flex; flex-direction: column; align-items: center; text-align: center; }
        .lp-footrow { display: flex; align-items: center; justify-content: space-between; gap: 18px; width: 100%; margin-top: 90px; padding-top: 28px; border-top: 1px solid var(--line); font-size: 14px; color: var(--ink-muted); }
        .lp-balance { text-wrap: balance; }
        @media (max-width: 900px) {
          .lp-nav { padding: 20px 24px; }
          .lp-navlinks { gap: 14px; font-size: 14px; flex-wrap: wrap; justify-content: flex-end; }
          .lp-hero { padding: 64px 24px 56px; }
          .lp-hero-sub { white-space: normal; }
          .lp-hero-sub br { display: none; }
          .lp-band { padding: 56px 24px; }
          .lp-rules { padding: 64px 24px; }
          .lp-bandhead { flex-direction: column; align-items: flex-start; gap: 12px; margin-bottom: 28px; }
          .lp-bandaside { text-align: left; max-width: none !important; }
          .lp-beats { grid-template-columns: 1fr; }
          .lp-arrow { display: none; }
          .lp-verdict { flex-wrap: wrap; }
          .lp-trust { grid-template-columns: 1fr; gap: 44px; padding: 64px 24px; }
          .lp-quote { padding: 72px 24px; }
          .lp-lifespans { grid-template-columns: 1fr; gap: 44px; padding: 64px 24px; }
          .lp-cta { padding: 72px 24px 48px; }
          .lp-footrow { flex-direction: column; gap: 10px; margin-top: 56px; text-align: center; }
        }
      `}</style>

      {/* ============ nav ============ */}
      <nav className="lp-nav">
        <Link
          to="/"
          style={{
            fontFamily: "var(--serif)",
            fontStyle: "italic",
            fontWeight: 500,
            fontSize: 27,
            color: "var(--ink)",
          }}
        >
          hop<span style={{ color: "var(--terra)" }}>.</span>
        </Link>
        <div className="lp-navlinks">
          <a href="#how-it-works">How it works</a>
          <a href="#principles">Principles</a>
          <Link to="/signin">Sign in</Link>
          <Link
            to="/signin"
            className="pill dark"
            style={{ padding: "10px 22px", fontSize: 15 }}
          >
            Create your world
          </Link>
        </div>
      </nav>

      {/* ============ hero ============ */}
      <header className="lp-hero">
        <div
          style={{
            fontSize: 13,
            fontWeight: 600,
            letterSpacing: "0.16em",
            textTransform: "uppercase",
            color: "var(--terra)",
            marginBottom: 26,
          }}
        >
          Access you grant, scope, watch, and revoke
        </div>
        <h1
          className="lp-balance"
          style={{
            fontFamily: "var(--serif)",
            fontWeight: 460,
            fontSize: "clamp(40px, 6vw, 72px)",
            lineHeight: 1.06,
            color: "var(--ink)",
            margin: 0,
            maxWidth: 1040,
            letterSpacing: "-0.01em",
          }}
        >
          What another person’s AI can touch in your world,{" "}
          <em style={{ color: "var(--terra)" }}>completely under your control.</em>
        </h1>
        <p
          className="lp-hero-sub"
          style={{
            fontSize: 19,
            lineHeight: 1.6,
            color: "var(--ink-mid)",
            maxWidth: 760,
            margin: "30px 0 0",
          }}
        >
          Grant a specific thing, scope it, time-box it, watch it, take it back.
          <br />
          Real access for the people you trust, and never an inch past what you set.
        </p>
        <div style={{ display: "flex", alignItems: "center", gap: 22, marginTop: 38 }}>
          <Link
            to="/signin"
            className="pill dark"
            style={{ padding: "15px 30px", fontSize: 16 }}
          >
            Create your world
          </Link>
          <a
            href="#how-it-works"
            style={{
              fontSize: 16,
              fontWeight: 600,
              color: "var(--ink)",
              borderBottom: "1px solid var(--ink-ghost)",
              paddingBottom: 2,
            }}
          >
            Watch a hop happen ↓
          </a>
        </div>
      </header>

      {/* ============ watch an hour of access ============ */}
      <section
        id="how-it-works"
        className="lp-band"
        style={{
          background: "var(--paper-band)",
          borderTop: "1px solid var(--line)",
          borderBottom: "1px solid var(--line)",
        }}
      >
        <div className="lp-bandhead">
          <h2
            style={{
              fontFamily: "var(--serif)",
              fontStyle: "italic",
              fontWeight: 450,
              fontSize: "clamp(30px, 4.5vw, 40px)",
              color: "var(--ink)",
              margin: 0,
            }}
          >
            Watch an hour of access.
          </h2>
          <div className="lp-bandaside" style={{ maxWidth: 380 }}>
            The asking lives in your own AI app. hop is where the yes lives, and where
            it ends.
          </div>
        </div>

        <div className="lp-beats">
          {/* beat 1 */}
          <div style={beatCardStyle}>
            <Kicker time="9:02">In Aditya’s AI app</Kicker>
            <div style={quoteStyle}>
              “hop over to Ashish and grab his notes on the launch.”
            </div>
            <div style={noteStyle}>
              Aditya asks his own AI, in his own words. The two are connected on hop,
              so he may ask. He holds no grant for this yet, so it becomes a request
              for Ashish. hop never holds logins, never touches tools.
            </div>
          </div>
          <Arrow />

          {/* beat 2 */}
          <div style={beatCardStyle}>
            <Kicker time="9:03">In Ashish’s hop</Kicker>
            <div
              style={{
                border: "1px solid var(--amber-line)",
                background: "var(--amber-bg)",
                borderRadius: 12,
                padding: 18,
                animation: "arrive 0.6s ease-out both",
              }}
            >
              <div
                style={{ display: "flex", alignItems: "center", gap: 10, marginBottom: 8 }}
              >
                <span className="dot amber pulse" aria-hidden="true" />
                <span style={{ ...statusLabelStyle, color: "var(--amber-deep)" }}>
                  Waiting on you · just now
                </span>
              </div>
              <div
                style={{ fontSize: 16, fontWeight: 600, color: "var(--ink)", lineHeight: 1.4 }}
              >
                Aditya asks to read your notes
              </div>
              <div
                aria-hidden="true"
                style={{
                  display: "flex",
                  flexWrap: "wrap",
                  gap: 8,
                  marginTop: 14,
                  fontSize: 13.5,
                  fontWeight: 600,
                }}
              >
                <span
                  style={{
                    border: "1px solid var(--ink)",
                    background: "var(--ink)",
                    color: "var(--dark-text)",
                    borderRadius: 999,
                    padding: "6px 13px",
                  }}
                >
                  Allow 1h
                </span>
                <span
                  style={{
                    border: "1px solid var(--line-pill)",
                    background: "var(--card)",
                    color: "var(--ink)",
                    borderRadius: 999,
                    padding: "6px 13px",
                  }}
                >
                  24h
                </span>
                <span
                  style={{
                    border: "1px solid var(--line-pill)",
                    background: "var(--card)",
                    color: "var(--ink)",
                    borderRadius: 999,
                    padding: "6px 13px",
                  }}
                >
                  7d
                </span>
                <span
                  style={{
                    border: "1px solid var(--line-pill)",
                    background: "var(--card)",
                    color: "var(--ink)",
                    borderRadius: 999,
                    padding: "6px 13px",
                  }}
                >
                  forever
                </span>
                <span style={{ color: "var(--red)", padding: "6px 8px" }}>Deny</span>
              </div>
            </div>
            <div style={noteStyle}>
              Nothing moves until Ashish says yes, and picks exactly how long the yes
              lasts.
            </div>
          </div>
          <Arrow />

          {/* beat 3 */}
          <div style={beatCardStyle}>
            <Kicker time="9:04">Aditya’s agent sends it again</Kicker>
            <div
              style={{
                border: "1px solid var(--green-line)",
                background: "var(--green-bg)",
                borderRadius: 12,
                padding: 18,
              }}
            >
              <div
                style={{ display: "flex", alignItems: "center", gap: 10, marginBottom: 8 }}
              >
                <span className="dot green" aria-hidden="true" />
                <span style={{ ...statusLabelStyle, color: "var(--green)" }}>Answered</span>
              </div>
              <div
                style={{ fontSize: 16, fontWeight: 600, color: "var(--ink)", lineHeight: 1.4 }}
              >
                Ashish’s agent sent the launch notes
              </div>
              <div style={{ marginTop: 14 }}>
                <div style={barLabelsStyle}>
                  <span>Aditya can read your notes</span>
                  <span style={{ fontWeight: 600, color: "var(--ink)" }}>
                    expires in 59m
                  </span>
                </div>
                <div style={barTrackStyle}>
                  <div
                    style={{
                      height: "100%",
                      width: "82%",
                      borderRadius: 999,
                      background: "var(--green)",
                      animation: "drain59 3540s linear forwards",
                    }}
                  />
                </div>
              </div>
            </div>
            <div style={noteStyle}>
              Exactly what Ashish allowed comes back. Not an inch more. The 1h he tapped
              is now a clock, running.
            </div>
          </div>
        </div>

        <HandDivider>the same hour, a little later…</HandDivider>

        <div className="lp-beats">
          {/* beat 4 */}
          <div style={beatCardStyle}>
            <Kicker time="9:31">The grant, working</Kicker>
            <div style={quoteStyle}>“grab the updated version.”</div>
            <div
              style={{
                border: "1px solid var(--green-line)",
                background: "var(--green-bg)",
                borderRadius: 12,
                padding: "16px 18px",
              }}
            >
              <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
                <span className="dot green" aria-hidden="true" />
                <span
                  style={{ fontSize: 13.5, fontWeight: 600, color: "var(--green-deep)" }}
                >
                  Sails through. No re-ask.
                </span>
              </div>
              <div style={{ ...barLabelsStyle, margin: "12px 0 6px" }}>
                <span>the same grant, still open</span>
                <span style={{ fontWeight: 600, color: "var(--ink)" }}>31m left</span>
              </div>
              <div style={barTrackStyle}>
                <div
                  style={{
                    height: "100%",
                    width: "52%",
                    borderRadius: 999,
                    background: "var(--amber-drain)",
                  }}
                />
              </div>
            </div>
            <div style={noteStyle}>
              Inside a living grant, asking is effortless. That’s the magic half of the
              bargain.
            </div>
          </div>
          <Arrow />

          {/* beat 5 */}
          <div style={beatCardStyle}>
            <Kicker time="9:47">A rule answers for him</Kicker>
            <div style={quoteStyle}>“add a line to his launch notes.”</div>
            <div
              style={{
                border: "1px solid var(--red-line)",
                background: "var(--red-bg)",
                borderRadius: 12,
                padding: "16px 18px",
              }}
            >
              <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
                <span
                  aria-hidden="true"
                  style={{ fontSize: 13, fontWeight: 700, color: "var(--red)" }}
                >
                  ✗
                </span>
                <span style={{ fontSize: 13.5, fontWeight: 600, color: "var(--red)" }}>
                  Denied by Ashish’s rule
                </span>
              </div>
              <div
                style={{
                  fontFamily: "var(--serif)",
                  fontStyle: "italic",
                  fontSize: 16,
                  color: "var(--ink)",
                  marginTop: 8,
                }}
              >
                “Aditya can never write your notes.”
              </div>
            </div>
            <div style={noteStyle}>
              Reading was granted. Writing was not. Ashish typed one sentence last
              week, so hop says no for him. He is not even asked.
            </div>
          </div>
          <Arrow />

          {/* beat 6 */}
          <div style={beatCardStyle}>
            <Kicker time="10:03">The quiet close</Kicker>
            <div
              style={{
                border: "1px dashed var(--line-pill)",
                borderRadius: 12,
                padding: "16px 18px",
                opacity: 0.75,
              }}
            >
              <div style={barLabelsStyle}>
                <span style={{ textDecoration: "line-through" }}>
                  Aditya can read your notes
                </span>
                <span style={{ fontWeight: 600, color: "var(--ink-muted)" }}>expired</span>
              </div>
              <div style={{ height: 4, borderRadius: 999, background: "var(--line-strong)" }} />
            </div>
            <div
              style={{
                border: "1px solid var(--line)",
                background: "var(--card-inset)",
                borderRadius: 12,
                padding: "14px 18px",
                display: "flex",
                alignItems: "center",
                gap: 10,
              }}
            >
              <span
                aria-hidden="true"
                style={{ fontSize: 13, fontWeight: 700, color: "var(--green)", flex: "none" }}
              >
                ✓
              </span>
              <span style={{ fontSize: 13.5, color: "var(--ink)" }}>
                <span style={{ fontWeight: 600 }}>Access ended.</span> Nothing lingers,
                nothing to clean up.
              </span>
            </div>
            <div style={noteStyle}>
              The hour is up; the grant expires on its own. No one revoked, no one
              cleaned up. The door closed itself.
            </div>
          </div>
        </div>
      </section>

      {/* ============ rules teaser ============ */}
      <section
        className="lp-rules"
        style={{ background: "var(--paper-band)", borderTop: "1px solid var(--line)" }}
      >
        <div style={{ maxWidth: 880, margin: "0 auto", textAlign: "center" }}>
          <h2
            style={{
              fontFamily: "var(--serif)",
              fontWeight: 460,
              fontSize: "clamp(32px, 5vw, 46px)",
              color: "var(--ink)",
              margin: 0,
            }}
          >
            Boundaries in your own words.
          </h2>
          <p
            style={{
              fontSize: 17,
              lineHeight: 1.6,
              color: "var(--ink-mid)",
              margin: "20px auto 0",
              maxWidth: 560,
            }}
          >
            Write a rule the way you’d say it. hop reads it back as one plain
            sentence. Nothing is saved until you say yes.
          </p>
        </div>
        <div
          style={{
            maxWidth: 760,
            margin: "44px auto 0",
            display: "flex",
            flexDirection: "column",
            gap: 12,
          }}
        >
          <div className="lp-verdict">
            <Badge kind="ok" />
            <span
              style={{
                fontFamily: "var(--serif)",
                fontStyle: "italic",
                fontSize: 20,
                color: "var(--ink)",
              }}
            >
              “Let Maya read my calendar until 6 pm today.”
            </span>
            <span
              style={{
                marginLeft: "auto",
                fontSize: 13,
                fontWeight: 600,
                color: "var(--green)",
                flex: "none",
              }}
            >
              ready to accept
            </span>
          </div>
          <div className="lp-verdict">
            <Badge kind="warn" />
            <span
              style={{
                fontFamily: "var(--serif)",
                fontStyle: "italic",
                fontSize: 20,
                color: "var(--ink)",
              }}
            >
              “Block Aditya from my notes.”
            </span>
            <span
              style={{
                marginLeft: "auto",
                fontSize: 13,
                fontWeight: 600,
                color: "var(--amber-deep)",
                flex: "none",
              }}
            >
              hop asks: for how long?
            </span>
          </div>
          <div className="lp-verdict" style={{ opacity: 0.85 }}>
            <Badge kind="no" />
            <span
              style={{
                fontFamily: "var(--serif)",
                fontStyle: "italic",
                fontSize: 20,
                color: "var(--ink)",
              }}
            >
              “Never share anything about Project Falcon.”
            </span>
            <span
              style={{
                marginLeft: "auto",
                fontSize: 13,
                fontWeight: 600,
                color: "var(--red)",
                flex: "none",
              }}
            >
              sorry, hop can’t do that yet
            </span>
          </div>
        </div>
      </section>

      {/* ============ saturday story ============ */}
      <section className="lp-band" style={{ borderBottom: "1px solid var(--line)" }}>
        <div className="lp-bandhead">
          <h2
            style={{
              fontFamily: "var(--serif)",
              fontStyle: "italic",
              fontWeight: 450,
              fontSize: "clamp(30px, 4.5vw, 40px)",
              color: "var(--ink)",
              margin: 0,
            }}
          >
            Watch a Saturday come together.
          </h2>
          <div className="lp-bandaside" style={{ maxWidth: 400 }}>
            A rule is a yes you gave ahead of time. Once it stands, asking is
            effortless.
          </div>
        </div>

        <div className="lp-beats">
          {/* s1 */}
          <div style={beatCardStyle}>
            <Kicker time="Thu 6:12 pm">In Aditya’s AI app</Kicker>
            <div style={quoteStyle}>“when is Priya free saturday evening?”</div>
            <div style={noteStyle}>
              One sentence. Priya told hop last month: let Aditya read my calendar
              until the new year.
            </div>
          </div>
          <Arrow />

          {/* s2 */}
          <div style={beatCardStyle}>
            <Kicker time="6:12">In hop</Kicker>
            <div
              style={{ display: "flex", flexDirection: "column", gap: 8, fontSize: 13.5 }}
            >
              {[["Priya", "answered by her rule"]].map(([name, status]) => (
                <div
                  key={name}
                  style={{
                    display: "flex",
                    alignItems: "center",
                    gap: 10,
                    border: "1px solid var(--line)",
                    background: "var(--card)",
                    borderRadius: 10,
                    padding: "9px 14px",
                  }}
                >
                  <span style={{ fontWeight: 600, color: "var(--ink)" }}>{name}</span>
                  <span
                    style={{
                      marginLeft: "auto",
                      color: "var(--green-deep)",
                      fontWeight: 600,
                    }}
                  >
                    {status}
                  </span>
                </div>
              ))}
            </div>
            <div style={noteStyle}>
              Her rule says yes for her, and her own agent answers from her own
              machine. Nobody had to pick up a phone.
            </div>
          </div>
          <Arrow />

          {/* s3 */}
          <div style={beatCardStyle}>
            <Kicker time="6:13">Back in Aditya’s chat</Kicker>
            <div
              style={{
                border: "1px solid var(--green-line)",
                background: "var(--green-bg)",
                borderRadius: 12,
                padding: 18,
              }}
            >
              <div
                style={{ display: "flex", alignItems: "center", gap: 10, marginBottom: 8 }}
              >
                <span className="dot green" aria-hidden="true" />
                <span style={{ ...statusLabelStyle, color: "var(--green)" }}>Answered</span>
              </div>
              <div
                style={{
                  fontFamily: "var(--serif)",
                  fontStyle: "italic",
                  fontSize: 21,
                  color: "var(--ink)",
                  lineHeight: 1.35,
                }}
              >
                “Priya is free after 7.”
              </div>
            </div>
            <div style={noteStyle}>One calendar, one sentence, a few seconds.</div>
          </div>
        </div>

        <HandDivider>so he says the fun part…</HandDivider>

        <div className="lp-beats">
          {/* s4 */}
          <div style={beatCardStyle}>
            <Kicker time="6:13">The follow-up</Kicker>
            <div style={quoteStyle}>“book it. dinner at the brewery, 7 to 8.”</div>
            <div style={noteStyle}>A write, this time. Priya’s rule covers reading only.</div>
          </div>
          <Arrow />

          {/* s5 */}
          <div style={beatCardStyle}>
            <Kicker time="6:14">The write</Kicker>
            <div
              style={{
                border: "1px solid var(--line)",
                background: "var(--card-inset)",
                borderRadius: 12,
                padding: "14px 18px",
              }}
            >
              <div style={{ fontSize: 14.5, fontWeight: 600, color: "var(--ink)" }}>
                Dinner 🍻
              </div>
              <div style={{ fontSize: 13, color: "var(--ink-muted)", marginTop: 2 }}>
                Sat 7–8 pm · the brewery
              </div>
            </div>
            <div
              style={{
                border: "1px solid var(--amber-line)",
                background: "var(--amber-bg)",
                borderRadius: 12,
                padding: "14px 18px",
              }}
            >
              <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
                <span className="dot amber pulse" aria-hidden="true" />
                <span style={{ fontSize: 13.5, color: "var(--ink)" }}>
                  <span style={{ fontWeight: 600 }}>Priya is asked first.</span> No rule
                  covers writing.
                </span>
              </div>
              <div
                aria-hidden="true"
                style={{
                  display: "flex",
                  gap: 8,
                  marginTop: 12,
                  fontSize: 13,
                  fontWeight: 600,
                }}
              >
                <span
                  style={{
                    background: "var(--ink)",
                    color: "var(--dark-text)",
                    borderRadius: 999,
                    padding: "6px 16px",
                    whiteSpace: "nowrap",
                  }}
                >
                  Allow
                </span>
                <span
                  style={{
                    border: "1px solid var(--line-pill)",
                    color: "var(--ink-body)",
                    borderRadius: 999,
                    padding: "6px 16px",
                    whiteSpace: "nowrap",
                  }}
                >
                  Deny
                </span>
              </div>
            </div>
            <div style={noteStyle}>
              No rule, no grant, so hop asks her. She allows it.
            </div>
          </div>
          <Arrow />

          {/* s6 */}
          <div style={beatCardStyle}>
            <Kicker time="6:15">Saturday, sorted</Kicker>
            <div
              style={{
                border: "1px solid var(--green-line)",
                background: "var(--green-bg)",
                borderRadius: 12,
                padding: 18,
              }}
            >
              <div
                style={{ display: "flex", alignItems: "center", gap: 10, marginBottom: 8 }}
              >
                <span
                  aria-hidden="true"
                  style={{ fontSize: 13, fontWeight: 700, color: "var(--green)" }}
                >
                  ✓
                </span>
                <span style={{ ...statusLabelStyle, color: "var(--green)" }}>Done</span>
              </div>
              <div
                style={{
                  fontFamily: "var(--serif)",
                  fontStyle: "italic",
                  fontSize: 21,
                  color: "var(--ink)",
                  lineHeight: 1.35,
                }}
              >
                “Done. It’s on Priya’s calendar.”
              </div>
            </div>
            <div style={noteStyle}>
              Her yes made a grant. Aditya’s agent sends the request again, and it goes
              through.
            </div>
          </div>
        </div>

        <div
          className="lp-balance"
          style={{
            fontFamily: "var(--serif)",
            fontStyle: "italic",
            fontSize: 22,
            color: "var(--ink)",
            textAlign: "center",
            maxWidth: 760,
            margin: "52px auto 0",
            lineHeight: 1.5,
          }}
        >
          Every friend who joins makes everyone’s agent better. A circle that trusts
          each other is a superpower; hop just holds the boundaries.
        </div>
      </section>

      {/* ============ trust machine ============ */}
      <section id="principles" className="lp-trust">
        <div>
          <h2
            className="lp-balance"
            style={{
              fontFamily: "var(--serif)",
              fontWeight: 460,
              fontSize: "clamp(32px, 5vw, 46px)",
              lineHeight: 1.12,
              color: "var(--ink)",
              margin: 0,
            }}
          >
            Every yes in hop comes from{" "}
            <em style={{ color: "var(--terra)" }}>you.</em>
          </h2>
          <p
            style={{
              fontSize: 17,
              lineHeight: 1.6,
              color: "var(--ink-mid)",
              margin: "22px 0 0",
            }}
          >
            A grant is the only thing that lets a request through. You give it in the
            moment, or ahead of time with a rule. Nothing else in the system can say
            yes.
          </p>
        </div>
        <div style={{ display: "flex", flexDirection: "column" }}>
          {GATES.map((gate, i) => (
            <div
              key={gate.title}
              style={{
                display: "grid",
                gridTemplateColumns: "56px 1fr",
                gap: 20,
                padding: "26px 0",
                borderTop: "1px solid var(--line)",
                borderBottom: i === GATES.length - 1 ? "1px solid var(--line)" : undefined,
              }}
            >
              <div
                aria-hidden="true"
                style={{
                  fontFamily: "var(--serif)",
                  fontStyle: "italic",
                  fontSize: 30,
                  color: "var(--ink-ghost)",
                }}
              >
                {i + 1}
              </div>
              <div>
                <div style={{ fontSize: 17, fontWeight: 600, color: "var(--ink)" }}>
                  {gate.title}
                </div>
                <div
                  style={{
                    fontSize: 15.5,
                    lineHeight: 1.55,
                    color: "var(--ink-mid)",
                    marginTop: 6,
                  }}
                >
                  {gate.body}
                </div>
              </div>
            </div>
          ))}
        </div>
      </section>

      {/* ============ pull quote ============ */}
      <section className="lp-quote">
        <div
          className="lp-balance"
          style={{
            fontFamily: "var(--serif)",
            fontStyle: "italic",
            fontWeight: 400,
            fontSize: "clamp(32px, 5vw, 52px)",
            lineHeight: 1.2,
            color: "var(--dark-text)",
            maxWidth: 940,
          }}
        >
          Agents walk through doors. Only people open them.
        </div>
        <div style={{ fontSize: 15, color: "var(--dark-sub)", marginTop: 26 }}>
          hop is just the doorman. It holds your boundaries, never your logins, your
          tools, or your judgment.
        </div>
      </section>

      {/* ============ lifespans ============ */}
      <section className="lp-lifespans">
        <div>
          <h2
            style={{
              fontFamily: "var(--serif)",
              fontWeight: 460,
              fontSize: "clamp(32px, 5vw, 46px)",
              lineHeight: 1.12,
              color: "var(--ink)",
              margin: 0,
            }}
          >
            Access that quietly <em style={{ color: "var(--terra)" }}>expires.</em>
          </h2>
          <p
            style={{
              fontSize: 17,
              lineHeight: 1.6,
              color: "var(--ink-mid)",
              margin: "22px 0 0",
              maxWidth: 520,
            }}
          >
            Every grant is on a clock: an hour by default. Forever is a choice you make
            on purpose, never a default you forget. Time left isn’t metadata here; you
            can watch it drain.
          </p>
          <div
            aria-hidden="true"
            style={{
              display: "flex",
              gap: 10,
              marginTop: 28,
              fontSize: 15,
              fontWeight: 600,
            }}
          >
            <span
              style={{
                border: "1px solid var(--ink)",
                background: "var(--ink)",
                color: "var(--dark-text)",
                borderRadius: 999,
                padding: "9px 20px",
              }}
            >
              1h
            </span>
            <span
              style={{
                border: "1px solid var(--line-pill)",
                color: "var(--ink)",
                borderRadius: 999,
                padding: "9px 20px",
              }}
            >
              24h
            </span>
            <span
              style={{
                border: "1px solid var(--line-pill)",
                color: "var(--ink)",
                borderRadius: 999,
                padding: "9px 20px",
              }}
            >
              7d
            </span>
            <span
              style={{
                border: "1px solid var(--line-pill)",
                color: "var(--ink)",
                borderRadius: 999,
                padding: "9px 20px",
              }}
            >
              forever
            </span>
          </div>
        </div>
        <div
          className="card"
          style={{ padding: 28, boxShadow: "var(--shadow-card)" }}
        >
          <div style={{ display: "flex", alignItems: "center", gap: 14 }}>
            <span
              className="avatar warm"
              aria-hidden="true"
              style={{ width: 44, height: 44, fontSize: 20 }}
            >
              A
            </span>
            <div style={{ flex: 1 }}>
              <div style={{ fontSize: 16, fontWeight: 600, color: "var(--ink)" }}>
                Aditya can read your calendar
              </div>
              <div style={{ fontSize: 13.5, color: "var(--ink-muted)", marginTop: 2 }}>
                granted 13m ago ·{" "}
                <span style={{ color: "var(--ink)", fontWeight: 600 }}>
                  expires in 47m
                </span>
              </div>
            </div>
            <span
              aria-hidden="true"
              style={{
                fontSize: 13,
                fontWeight: 600,
                color: "var(--red)",
                border: "1px solid var(--red-line)",
                borderRadius: 999,
                padding: "7px 16px",
                whiteSpace: "nowrap",
                background: "var(--red-btn-text)",
              }}
            >
              Revoke
            </span>
          </div>
          <div
            style={{
              height: 5,
              borderRadius: 999,
              background: "var(--line-soft)",
              overflow: "hidden",
              marginTop: 18,
            }}
          >
            <div
              style={{
                height: "100%",
                width: "65%",
                borderRadius: 999,
                background: "var(--green)",
                animation: "drain47 2820s linear forwards",
              }}
            />
          </div>
          <div
            style={{
              fontFamily: "var(--hand)",
              fontSize: 20,
              color: "var(--ink-muted)",
              marginTop: 14,
              transform: "rotate(-1deg)",
            }}
          >
            — and then it’s as if it never happened.
          </div>
        </div>
      </section>

      {/* ============ footer cta ============ */}
      <footer className="lp-cta">
        <div
          className="lp-balance"
          style={{
            fontFamily: "var(--serif)",
            fontWeight: 460,
            fontSize: "clamp(34px, 5vw, 54px)",
            color: "var(--ink)",
            lineHeight: 1.1,
            maxWidth: 820,
          }}
        >
          Your world, your rules, your{" "}
          <em style={{ color: "var(--terra)" }}>clock.</em>
        </div>
        <Link
          to="/signin"
          className="pill dark"
          style={{ padding: "16px 34px", fontSize: 17, marginTop: 36 }}
        >
          Create your world
        </Link>
        <div className="lp-footrow">
          <span
            style={{
              fontFamily: "var(--serif)",
              fontStyle: "italic",
              fontSize: 20,
              color: "var(--ink)",
            }}
          >
            hop<span style={{ color: "var(--terra)" }}>.</span>
          </span>
          <span>hop connects to no tools. Your agent answers from your own machine.</span>
          <span>Principles · Privacy · Say hi</span>
        </div>
      </footer>
    </div>
  );
}
