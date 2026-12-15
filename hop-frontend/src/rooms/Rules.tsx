// Rules (hop-design.md 6.5, 01-policy-addition.md): one room in three states.
// At rest: one line to say a rule, then Active (five, then Show all) and
// Ended (folded). In a conversation: the line grows into the exchange; hop
// asks only what is missing, and the card "This is what will be saved" holds
// the sentence the code wrote, with Accept and Edit. Nothing is saved before
// Accept. After Accept the new rule sits on top with "Added just now." and
// what hop will now do. No Undo in Version 1: Revoke is the way back.
// "Set a rule" and Edit elsewhere arrive here with a sentence in the chat box
// (location state `say`); Edit on a saved rule also names it (`replaces`),
// sent with that sentence, so the card that follows replaces it (04 open
// point 5). "Your rule" arrives with ?rule=<id>.
import { useEffect, useRef, useState, type FormEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { api } from "../api";
import type { Card, Conversation, ConversationResponse, Message, Rule } from "../api/types";
import { toast } from "../components/Toast";
import { useActivity, useChange, useConversation, useRules } from "../lib/queries";
import { doneText, endedFirst, endsSoon, isActive, newRuleIds, ruleDid, ruleEnded, ruleLeft, showingCard } from "../lib/rules";
import { appTime, dayMonth, momentWords, pie, plainText, when } from "../lib/time";
import { useNow } from "../lib/useTick";
import { nameOf } from "../lib/words";
import { Icon, Pie, RuleMark } from "../ui/marks";
import { Failed, Heading, LinkButton, MainButton, SecondButton, StopButton } from "../ui/parts";
import { Sentence, Words } from "../ui/Sentence";

const CAP = 5;
const Hop = ({ top }: { top?: boolean }) => <span className={"hop-mark" + (top ? " top" : "")}>hop<span>.</span></span>;

function Said({ m, onAccept, onEdit, busy }: { m: Message; onAccept: (c: Card) => void; onEdit: (c: Card) => void; busy: boolean }) {
  if (m.role === "owner")
    return (
      <div className="me">
        <div><span className="sr-only">You: </span><Words text={m.text ?? ""} /></div>
      </div>
    );
  const card = m.card;
  if (!card)
    return (
      <div className="hop-says">
        <Hop />
        <p><Words text={m.text ?? ""} /></p>
      </div>
    );
  return (
    <div className="hop-says">
      <Hop top />
      <div className={"rcard" + (card.showing ? "" : " old")}>
        <span className="rcard-head">{card.kind === "remove" ? "This is what will be revoked" : "This is what will be saved"}</span>
        {card.sentences.map((s, k) => (
          <span key={k} className="rcard-text">“<Sentence s={s} cannot />”</span>
        ))}
        {card.notes.map((n, k) => (
          <span key={k} className="rcard-note"><Words text={n} /></span>
        ))}
        {card.showing && (
          <div className="req-row">
            {card.kind === "remove" ? (
              <StopButton disabled={busy} onClick={() => onAccept(card)}>Revoke</StopButton>
            ) : (
              <MainButton style={{ padding: "0 26px" }} disabled={busy} onClick={() => onAccept(card)}>Accept</MainButton>
            )}
            <SecondButton style={{ padding: "0 22px" }} disabled={busy} onClick={() => onEdit(card)}>Edit</SecondButton>
          </div>
        )}
      </div>
    </div>
  );
}

function RuleCard({ r, now, aimed, fresh, gone, onRevoke }: { r: Rule; now: number; aimed: boolean; fresh?: string; gone?: string; onRevoke: () => void }) {
  const dim = gone !== undefined;
  return (
    <article id={`rule-${r.id}`} className={"rule" + (fresh !== undefined ? " new" : "") + (aimed ? " aim" : "") + (dim ? " dim" : "")}>
      <div className="rule-top">
        <RuleMark allow={r.access === "allow"} dim={dim} />
        <span className="rule-text"><Sentence s={r.sentence} /></span>
      </div>
      <div className="rule-meta">
        <span className="rule-did">{ruleDid(r)}{aimed && ` · made ${momentWords(r.created_at) ?? dayMonth(r.created_at)}`}</span>
        <span className="with-pie">
          {!dim && <Pie background={r.ends_at && Date.parse(r.starts_at) <= now ? pie(r.starts_at, r.ends_at, now) : null} />}
          {dim ? "revoked just now" : ruleLeft(r, now)}
        </span>
        <span className="rule-end">
          {!dim && <StopButton style={{ fontSize: 14 }} aria-label={`Revoke the rule about ${nameOf(r.person)}`} onClick={onRevoke}>Revoke</StopButton>}
        </span>
      </div>
      {fresh !== undefined && (
        <div role="status" className="rule-strip new"><strong>Added just now.</strong> <Words text={fresh} /></div>
      )}
      {dim && (
        <div role="status" className="rule-strip gone"><strong>Revoked.</strong> <Words text={gone} /></div>
      )}
    </article>
  );
}

export function Rules() {
  const now = useNow();
  const location = useLocation();
  const [params] = useSearchParams();
  const qc = useQueryClient();
  const rulesQ = useRules();
  const convQ = useConversation();
  const lately = useActivity({ basis: "rule", limit: 5 }).data?.items ?? [];
  const [draft, setDraft] = useState("");
  const [replaces, setReplaces] = useState<number | undefined>();
  const [aim, setAim] = useState(false);
  const [gaveUp, setGaveUp] = useState<Conversation | null>(null);
  const [added, setAdded] = useState<{ before: number[]; text: string } | null>(null);
  const [revoked, setRevoked] = useState<Record<number, string>>({});
  const [more, setMore] = useState(false);
  const [openEnded, setOpenEnded] = useState(false);
  const [endMore, setEndMore] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const before = useRef<number[]>([]);
  const target = Number(params.get("rule")) || null;
  const loaded = !!rulesQ.data;

  // "Set a rule" and Edit: their sentence goes into the chat box, and nothing is sent
  useEffect(() => {
    const st = location.state as { say?: string; replaces?: number } | null;
    if (st?.say) {
      setDraft(st.say);
      setReplaces(st.replaces);
      input.current?.focus();
    }
  }, [location.key, location.state]);

  // "Your rule": open the list it is in, and bring it into view, once the
  // list is there and again for another rule (not on every poll)
  useEffect(() => {
    const rules = rulesQ.data?.rules;
    const r = rules?.find((x) => x.id === target);
    if (!rules || !r) return;
    if (isActive(r)) {
      if (rules.filter(isActive).indexOf(r) >= CAP) setMore(true);
    } else {
      setOpenEnded(true);
      if (endedFirst(rules).indexOf(r) >= CAP) setEndMore(true);
    }
    setTimeout(() => document.getElementById(`rule-${r.id}`)?.scrollIntoView({ block: "center" }), 0);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [target, loaded]);

  // A reply shows at once. A saved or given-up conversation is not open any
  // more, so the server answers null for it after this (contract 3.10).
  function reply(r: ConversationResponse, card?: Card) {
    const c = r.conversation;
    if (c?.state === "saved") {
      if (card?.kind === "remove") toast(plainText(doneText(c)), "ok");
      else setAdded({ before: before.current, text: doneText(c) });
      qc.setQueryData(["conversation"], { conversation: null });
    } else if (c?.state === "given_up") {
      setGaveUp(c);
      qc.setQueryData(["conversation"], { conversation: null });
    } else qc.setQueryData(["conversation"], r);
  }
  const send = useChange((v: { text: string; replaces?: number }) => api.say(v.text, appTime(), v.replaces), (r) => {
    setReplaces(undefined);
    reply(r);
  });
  const accept = useChange((card: Card) => api.acceptCard(card.id), (r, card) => reply(r, card));
  const edit = useChange((card: Card) => api.editCard(card.id), (r) => {
    reply(r);
    setAim(true);
    input.current?.focus();
  });
  const close = useChange(() => api.closeConversation(), () => {
    setGaveUp(null);
    qc.setQueryData(["conversation"], { conversation: null });
  });
  const revoke = useChange((r: Rule) => api.revokeRule(r.id), (res, r) => setRevoked((x) => ({ ...x, [r.id]: res.sentence })));

  if (rulesQ.error) return <Failed error={rulesQ.error} />;
  if (!rulesQ.data) return null;

  const rules = rulesQ.data.rules;
  const open = convQ.data?.conversation;
  const conv = open && open.state !== "saved" && open.state !== "closed" ? open : gaveUp;
  const card = showingCard(conv);
  // a turn may also be running from another device of the owner
  const thinking = conv?.state === "running" || send.isPending || edit.isPending;
  const working = thinking || accept.isPending || close.isPending;
  const pending = send.isPending ? send.variables.text : null;
  const talking = !!conv || !!pending;
  const ph = card ? "Say what to change" : talking ? "Your answer" : "Say it the way you’d say it";

  const fresh = added ? newRuleIds(added.before, rules) : [];
  const active = rules.filter((r) => isActive(r) || r.id in revoked);
  const ordered = [...active.filter((r) => fresh.includes(r.id)), ...active.filter((r) => !fresh.includes(r.id))];
  const ended = endedFirst(rules).filter((r) => !(r.id in revoked));
  const cap = talking ? 3 : CAP;
  const soon = endsSoon(rules.filter((r) => !(r.id in revoked)), now);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!draft.trim() || working) return;
    setGaveUp(null);
    setAim(false);
    const text = draft.trim();
    // the box is empty and focused at once, so the next answer can be typed
    // while hop thinks; a send that failed puts its text back
    setDraft("");
    send.mutate({ text, replaces }, { onError: () => setDraft((d) => d || text) });
    input.current?.focus();
  };

  return (
    <main className="page wide">
      <Heading title="Your rules." size="room-h" />
      <div className="rules-cols">
        <div className="rules-main">
          <section aria-label="A new rule" className={"composer" + (aim && card ? " aim" : "")}>
            {talking && (
              <div role="log" aria-label="Conversation with hop" tabIndex={0} className="chat">
                <div className="chat-in">
                  {conv?.messages.map((m) => (
                    <Said key={m.id} m={m} busy={working} onEdit={(c) => edit.mutate(c)} onAccept={(c) => {
                      before.current = rules.map((x) => x.id);
                      accept.mutate(c);
                    }} />
                  ))}
                  {pending && conv?.messages.at(-1)?.text !== pending && (
                    <div className="me"><div><span className="sr-only">You: </span>{pending}</div></div>
                  )}
                  {thinking && (
                    <div className="hop-says"><Hop /><p className="thinking">Thinking.</p></div>
                  )}
                  {conv?.state === "given_up" && (
                    <div><MainButton onClick={() => close.mutate(undefined)}>Start a new rule</MainButton></div>
                  )}
                </div>
              </div>
            )}
            <form className="compose" onSubmit={submit}>
              <input ref={input} type="text" aria-label={ph} placeholder={ph} autoComplete="off" value={draft} onChange={(e) => setDraft(e.target.value)} />
              {conv && conv.state !== "given_up" && !working && (
                <LinkButton className="small" onClick={() => close.mutate(undefined)}>Start over</LinkButton>
              )}
              <button type="submit" className={"btn " + (card ? "btn-second" : "btn-main")} style={{ padding: "0 24px" }} disabled={working || !draft.trim()}>
                Send
              </button>
            </form>
          </section>

          <section aria-label="Active rules" className="section rules-list">
            <h2 className="label">Active · {active.length - Object.keys(revoked).length}</h2>
            {(more ? ordered : ordered.slice(0, cap)).map((r) => (
              <RuleCard
                key={r.id} r={r} now={now} aimed={r.id === target}
                fresh={fresh.includes(r.id) ? added!.text : undefined} gone={revoked[r.id]}
                onRevoke={() => revoke.mutate(r)}
              />
            ))}
            {!active.length && <p className="empty">No rules yet. Say one above, the way you would say it.</p>}
            {ordered.length > cap && (
              <LinkButton className="small" style={{ alignSelf: "flex-start" }} aria-expanded={more} onClick={() => setMore(!more)}>
                {more ? "Show fewer" : "Show all"}
              </LinkButton>
            )}
          </section>

          {ended.length > 0 && (
            <section aria-label="Ended rules" className="section ended">
              <h2 className="ended-h">
                <button type="button" aria-expanded={openEnded} onClick={() => setOpenEnded(!openEnded)}>
                  <span className="label">Ended · {ended.length}</span>
                  {openEnded ? Icon.up("#55493A") : Icon.down("#55493A", 16)}
                </button>
              </h2>
              {openEnded && (
                <>
                  <ul className="ended-list">
                    {(endMore ? ended : ended.slice(0, CAP)).map((r) => (
                      <li key={r.id} id={`rule-${r.id}`} className={r.id === target ? "aim" : undefined}>
                        <RuleMark allow={r.access === "allow"} dim small />
                        <span className="ended-text"><Sentence s={r.sentence} className="dim" /></span>
                        <span className="ended-when">{ruleEnded(r)}</span>
                      </li>
                    ))}
                  </ul>
                  {ended.length > CAP && (
                    <LinkButton className="small" style={{ alignSelf: "flex-start" }} aria-expanded={endMore} onClick={() => setEndMore(!endMore)}>
                      {endMore ? "Show fewer" : "Show all"}
                    </LinkButton>
                  )}
                </>
              )}
            </section>
          )}
        </div>

        <aside aria-label="What your rules did" className="rules-side">
          {lately.length > 0 && (
            <section aria-label="Lately" className="section tight">
              <h2 className="label">Lately</h2>
              <ul className="lines">
                {lately.map((i) => (
                  <li key={i.id}>
                    <span className="line-text"><Sentence s={i.line} quiet ruleId={i.rule?.id} /></span>
                    <span className="line-meta">{when(i.decided_at ?? i.created_at, now)}</span>
                  </li>
                ))}
              </ul>
            </section>
          )}
          {soon.length > 0 && (
            <section aria-label="Ends soon" className="section tight">
              <h2 className="label">Ends soon</h2>
              <ul className="lines">
                {soon.map((r) => (
                  <li key={r.id}>
                    <Link className="line-text soon" to={`/rules?rule=${r.id}`}><Sentence s={r.sentence} quiet /></Link>
                    <span className="line-meta with-pie"><Pie background={pie(r.starts_at, r.ends_at, now)} />{ruleLeft(r, now)}</span>
                  </li>
                ))}
              </ul>
            </section>
          )}
        </aside>
      </div>
    </main>
  );
}
