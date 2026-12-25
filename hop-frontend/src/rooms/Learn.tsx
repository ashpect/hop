// The three learn pages (design: ShareLearn, HopLearn, CustomLearn): how hop
// works, told with still pictures of the app's own parts. Nothing on them
// sends anything; the switches flip on the page only, and the pictures of
// buttons are hidden from assistive tech, since each step's title says it.
// The owner is the owner (useMe); the others are Dev Mehta and Ashish, or
// Priya when the owner is an Ashish.
import { useState, type ReactNode } from "react";
import { Link, useLocation } from "react-router-dom";
import type { Me, Sentence as S } from "../api/types";
import { hasDoor, useMode } from "../lib/mode";
import { useLocal, useMe } from "../lib/queries";
import { folderName } from "../lib/server";
import { firstOf, openSentence, requestSentence, upperFirst } from "../lib/words";
import { AgentMark, Avatar, Icon, Pie } from "../ui/marks";
import { BackLink, Heading, Switch } from "../ui/parts";
import { Sentence } from "../ui/Sentence";

const PAGES: [string, string][] = [["/learn/sharing", "Resource sharing"], ["/learn/hop", "How a hop works"], ["/learn/custom", "Custom resources"]];
const DEV = { username: "dev", name: "Dev Mehta" };

/** one of the three pages. They stand on one line at the top, in the order to
    read them, and each ends with the way back and the next one; the last ends
    with what to do (children of `end`). */
function LearnPage({ title, line, children, end }: { title: string; line: string; children: ReactNode; end?: ReactNode }) {
  const { pathname } = useLocation();
  const at = PAGES.findIndex(([to]) => to === pathname);
  const back = PAGES[at - 1], next = PAGES[at + 1];
  return (
    <main className="page learn-page">
      <div className="learn-top">
        <BackLink to="/">Home</BackLink>
        <nav aria-label="Learn, in this order" className="learn-nav">
          <ol>
            {PAGES.map(([to, name], i) => (
              <li key={to}>
                {/* the arrow is part of a link that leads away from this page: the next name's, or before this page the one it leaves */}
                <Link to={to} aria-current={i === at ? "page" : undefined}>
                  {i > at && Icon.arrow()}<span>{name}</span>{i < at && Icon.arrow()}
                </Link>
              </li>
            ))}
          </ol>
        </nav>
      </div>
      <Heading title={title}>{line}</Heading>
      {children}
      <div className="step-acts">
        {back && <BackLink to={back[0]}>{back[1]}</BackLink>}
        {next && <Link to={next[0]} className="btn btn-main learn-next">Next: {next[1]}{Icon.arrow(16)}</Link>}
        {end}
      </div>
    </main>
  );
}

/** a numbered step: its title on the left, its picture on the right */
const Step = ({ n, title, children }: { n: number; title: string; children: ReactNode }) => (
  <li className="lstep">
    <div className="lstep-head"><span aria-hidden="true" className="step-no">{n}</span><span>{title}</span></div>
    <div className="lstep-pic">{children}</div>
  </li>
);

/** a resource's tile and two lines */
const Tile = ({ icon, name, about, end }: { icon: ReactNode; name: string; about: string; end?: string }) => (
  <div className="pic row">
    <span aria-hidden="true" className="pic-tile">{icon}</span>
    <span className="pic-name"><strong>{name}</strong><span>{about}</span></span>
    {end && <span className="pic-end">{end}</span>}
  </div>
);

/** someone, and what they say */
const Said = ({ mark, who, words }: { mark: ReactNode; who: string; words: string }) => (
  <div className="pic row">
    {mark}
    <span><span className="pic-who">{who}</span><span className="pic-q">“{words}”</span></span>
  </div>
);

/** a request card as a picture: the sentence, the question, Allow and Deny */
const RequestPic = ({ s, q, allow, children }: { s: S; q?: string; allow?: string; children?: ReactNode }) => (
  <div className={"pic col" + (children ? "" : " amber")}>
    <div className="sentence"><Sentence s={s} /></div>
    {q && <div className="pic-q">“{q}”</div>}
    {allow && (
      <div aria-hidden="true" className="req-row">
        <span className="btn btn-main pic-btn">Allow<span className="btn-sep" /><span className="btn-time">{allow}</span></span>
        <span className="pic-stop">Deny</span>
      </div>
    )}
    {children}
  </div>
);

/** switches that flip on this page only */
function useFlips(init: Record<string, boolean>) {
  const [on, setOn] = useState(init);
  return (k: string) => <Switch on={on[k]} label={upperFirst(k)} onFlip={() => setOn({ ...on, [k]: !on[k] })} />;
}

/** the owner's hop folder by its name, hop-shared until there is one */
function useFolder(): string {
  const mode = useMode();
  const local = useLocal(hasDoor(mode)).data;
  return local ? folderName(local.hop_folder) : "hop-shared";
}

const READ_ASK_WRITE: [string, string][] = [
  ["read", "hands over a copy of the file, to keep"],
  ["ask", "your agent answers a question, the file stays with you"],
  ["write", "your agent saves a new version, yours is never touched"],
];

export function LearnSharing() {
  const folder = useFolder();
  const flip = useFlips({ read: true, ask: true, write: true });
  return (
    <LearnPage title="The concept of resource sharing." line="You share it, and others request it. You’re always in control.">
      <ol className="lsteps">
        <Step n={1} title="A resource is something you can share.">
          <div className="pic-three">
            <Tile icon={Icon.file(18)} name="client-notes.md" about={`a file in ${folder}`} />
            <Tile icon={Icon.folder(18)} name="project-atlas" about={`a folder in ${folder}`} />
            <Tile icon={Icon.calendar()} name="Calendar" about="a custom resource" />
          </div>
        </Step>
        <Step n={2} title="Others can see and request what is on.">
          <div className="pic">
            <div className="pic-row">
              <span aria-hidden="true" className="pic-tile">{Icon.file(18)}</span>
              <span className="pic-name"><strong>client-notes.md</strong><span>every switch starts on</span></span>
            </div>
            {READ_ASK_WRITE.map(([k, about]) => (
              <div key={k} className="pic-switch">{flip(k)}<strong>{upperFirst(k)}</strong><span>{about}</span></div>
            ))}
          </div>
        </Step>
        <Step n={3} title="A request comes, and you decide.">
          <RequestPic s={requestSentence(DEV, "ask", "client-notes.md", "span", 3600)} q="When does client A launch?" allow="1 hour" />
        </Step>
        <Step n={4} title="You can end it any time.">
          <div className="pic row wrap">
            <span className="sentence pic-grow"><Sentence s={openSentence(DEV, "ask", "client-notes.md")} /></span>
            <span className="with-pie"><Pie background="conic-gradient(#3E7A52 78%, #D9E4D4 0)" />47m remaining</span>
            <span aria-hidden="true" className="pic-stop">Revoke</span>
          </div>
        </Step>
      </ol>
    </LearnPage>
  );
}

/** the person the owner hops out to: Ashish, or Priya when the owner is an Ashish */
const otherOf = (me?: Me) =>
  me && firstOf(me).toLowerCase() === "ashish" ? { first: "Priya", his: "her", His: "Her" } : { first: "Ashish", his: "his", His: "His" };

export function LearnHop() {
  const me = useMe().data;
  if (!me) return null;
  const o = otherOf(me);
  const n = (i: number, title: string) => (
    <div className="hl-step"><span aria-hidden="true" className="step-no">{i}</span><span>{title}</span></div>
  );
  return (
    <LearnPage title="How a hop works." line="Request the action and get an answer back. That’s a hop.">
      <div className="hl-grid">
        <section aria-label="Hop in" className="hl-card">
          <div className="hl-head"><h2>Hop in{Icon.hopIn()}</h2><p>Others request something of yours.</p></div>
          <ol>
            <li>{n(1, "Dev tells their agent.")}<Said mark={<Avatar p={DEV} size={36} />} who="Dev Mehta" words={`When does client A launch? Ask ${firstOf(me)}.`} /></li>
            <li>{n(2, "Their agent requests it, and hop brings it to you.")}<RequestPic s={requestSentence(DEV, "ask", "client-notes.md", "once", null)} q="When does client A launch?" allow="once" /></li>
            <li>{n(3, "You allow it, and your agent finds the answer.")}<Tile icon={Icon.file(18)} name="client-notes.md" about="Dev never gets the file" end="opened by Claude Code" /></li>
            <li>{n(4, "Only the answer goes back.")}<Said mark={<Avatar p={DEV} size={36} />} who="Dev’s agent gets" words="On 14 March." /></li>
          </ol>
        </section>
        <section aria-label="Hop out" className="hl-card">
          <div className="hl-head"><h2>Hop out{Icon.hopOut()}</h2><p>You request something of theirs.</p></div>
          <ol>
            <li>{n(1, "You tell your agent to hop.")}<Said mark={<Avatar p={me} size={36} />} who="You, in Claude Code" words={`Hey, hop over to ${o.first} and get a free slot from ${o.his} calendar.`} /></li>
            <li>
              {n(2, `Your agent requests it, and hop brings it to ${o.first}.`)}
              <RequestPic s={requestSentence(me, "find a free slot", "Calendar", "once", null)}>
                <div className="pic-ok">{Icon.check()}Allowed by {o.first}</div>
              </RequestPic>
            </li>
            <li>{n(3, `${o.His} agent finds a free slot.`)}<Tile icon={Icon.calendar()} name="Calendar" about="You never see the calendar" end={`opened by ${o.his} agent`} /></li>
            <li>{n(4, "Only the free slot comes back.")}<Said mark={<AgentMark name="Claude Code" size={36} />} who="Claude Code tells you" words={`${o.first} is free on Thursday at 2 PM.`} /></li>
          </ol>
        </section>
      </div>
    </LearnPage>
  );
}

export function LearnCustom() {
  const me = useMe().data;
  const flip = useFlips({ "find a free slot": true, "read event titles": false });
  if (!me) return null;
  return (
    <LearnPage title="Custom resources." line="Anything your agent can use, such as your calendar. You share one action, not your account."
      end={<Link to="/resources?add=custom" className="btn btn-main">Add a custom resource</Link>}>
      <ol className="lsteps">
        <Step n={1} title="Tell your agent what to share.">
          <Said mark={<Avatar p={me} size={36} />} who="You, in Claude Code" words="Share my calendar through hop." />
        </Step>
        <Step n={2} title="It proposes what others can do.">
          <div className="pic">
            <div className="pic-row">
              <span aria-hidden="true" className="pic-tile">{Icon.calendar()}</span>
              <span className="pic-name"><strong>Calendar</strong><span>set up by Claude Code</span></span>
            </div>
            <div className="pic-line"><strong>Find a free slot</strong><span>gives back free times only</span></div>
            <div className="pic-line"><strong>Read event titles</strong><span>gives back titles and times</span></div>
          </div>
        </Step>
        <Step n={3} title="You approve it, and switch off what you do not want.">
          <div className="pic pic-flips">
            <span>{flip("find a free slot")}<strong>Find a free slot</strong></span>
            <span>{flip("read event titles")}<strong>Read event titles</strong></span>
          </div>
        </Step>
        <Step n={4} title="People request it, like a file.">
          <div className="pic-stack">
            <div className="pic amber sentence"><Sentence s={requestSentence(DEV, "find a free slot", "Calendar", "span", 3600)} /></div>
            <p>You allow it, and Claude Code answers: <strong>Thursday 2 PM, Friday 11 AM.</strong> You’re always in control.</p>
          </div>
        </Step>
      </ol>
    </LearnPage>
  );
}
