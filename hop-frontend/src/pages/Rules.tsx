// Rules — the conversation that writes a rule on the left, your rules on the
// right (impl/14-screens-and-endpoints.md "The Rules screen"). The owner types
// in plain English; Hop asks back, or shows a card in fixed wording, and only
// Accept on the card now showing saves it. The list shows each rule in the
// card's wording, newest first, with Revoke, and the revoked ones in History.
import { useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  acceptRuleCard,
  closeRuleConversation,
  editRuleCard,
  getRuleConversation,
  getRules,
  sendRuleMessage,
} from "../api/rules";
import { ApiError, apiErrorMessage } from "../lib/api";
import { getSession } from "../lib/auth";
import { POLL_MS } from "../lib/config";
import { useTick } from "../lib/useTick";
import { RuleRow, Sentence } from "../components/RuleRow";
import { LoadError, Pill, Section } from "../components/ui";
import type { RuleCard, RuleMessage } from "../types";

// Not under "rules": every Revoke invalidates that prefix, and the GET answers
// only an open conversation, so a refetch would wipe a "Done" message.
const CONV = ["rule-conversation"];

type Act = { kind: "message"; text: string } | { kind: "accept" | "edit"; cardId: string } | { kind: "close" };

const call = (a: Act) =>
  a.kind === "message"
    ? sendRuleMessage(a.text)
    : a.kind === "close"
      ? closeRuleConversation()
      : (a.kind === "accept" ? acceptRuleCard : editRuleCard)(a.cardId);

/* ---- the card: the combiner's fixed sentences; Accept and Edit only on the card now showing ---- */
function CardView({ card, busy, onAct }: { card: RuleCard; busy: boolean; onAct: (a: Act) => void }) {
  return (
    <div className="card" style={{ padding: "22px 24px", animation: "arrive 0.5s ease-out both" }}>
      {card.sentences.map((s, i) => (
        <div
          key={i}
          className="serif"
          style={{ fontStyle: "italic", fontSize: 19, color: "var(--ink)", wordBreak: "break-word", marginTop: i ? 8 : 0 }}
        >
          <Sentence text={s} />
        </div>
      ))}
      {card.showing && (
        // one Accept for the whole card: two sentences are saved both or neither
        <div style={{ display: "flex", gap: 10, marginTop: 14 }}>
          <Pill variant="dark" disabled={busy} onClick={() => onAct({ kind: "accept", cardId: card.id })}>
            Accept
          </Pill>
          <Pill variant="outline" disabled={busy} onClick={() => onAct({ kind: "edit", cardId: card.id })}>
            Edit
          </Pill>
        </div>
      )}
    </div>
  );
}

/* ---- the chat: the owner's words and Hop's as plain text; the card and "Done" through <Sentence> ---- */
function MessageList({
  messages,
  working,
  busy,
  onAct,
}: {
  messages: RuleMessage[];
  working: boolean;
  busy: boolean;
  onAct: (a: Act) => void;
}) {
  if (!messages.length && !working) return null;
  const text = { whiteSpace: "pre-wrap", wordBreak: "break-word" } as const;
  return (
    <div role="log" aria-live="polite" style={{ display: "flex", flexDirection: "column", gap: 14, marginBottom: 14 }}>
      {messages.map((m) =>
        m.role === "owner" ? (
          <div
            key={m.id}
            className="card-band"
            style={{ ...text, alignSelf: "flex-end", maxWidth: "85%", padding: "10px 16px", borderRadius: 14, fontSize: 15, color: "var(--ink)" }}
          >
            {m.text}
          </div>
        ) : m.kind === "card" && m.card ? (
          <CardView key={m.id} card={m.card} busy={busy} onAct={onAct} />
        ) : (
          <div key={m.id} style={{ ...text, fontSize: 15.5, color: "var(--ink-body)" }}>
            {m.kind === "done" ? <Sentence text={m.text ?? ""} /> : m.text}
          </div>
        ),
      )}
      {working && (
        <div className="serif" style={{ fontStyle: "italic", color: "var(--ink-muted)" }}>
          Hop is answering…
        </div>
      )}
    </div>
  );
}

export function Rules() {
  useTick(1000); // a span that passes its end turns into "ended …"
  const qc = useQueryClient();
  // Polls once loaded: a refetch with no data yet resets the query to pending,
  // which would blank "Rules are off." on every poll.
  const q = useQuery({
    queryKey: ["rules"],
    queryFn: getRules,
    refetchInterval: (query) => (query.state.data ? POLL_MS : false),
  });
  // a turn this tab did not start (a reload, a second tab) shows as "running": poll until it ends.
  // A failed refetch that kept data (a network blip, a server restart) polls too, so the
  // conversation and its box come back by themselves. A first load that failed does not
  // poll (rules off would ask forever): it shows Try again.
  const convQ = useQuery({
    queryKey: CONV,
    queryFn: getRuleConversation,
    refetchInterval: (query) =>
      query.state.data && (query.state.status === "error" || query.state.data.conversation?.state === "running")
        ? POLL_MS
        : false,
  });
  const [draft, setDraft] = useState("");
  const [error, setError] = useState("");
  const composerRef = useRef<HTMLTextAreaElement>(null);

  // Every action answers the whole conversation, which replaces the cached one.
  const act = useMutation({
    mutationKey: CONV,
    mutationFn: call,
    onMutate: async () => {
      setError("");
      await qc.cancelQueries({ queryKey: CONV }); // an older GET must not land over this reply
      return getSession()?.id; // whose conversation the reply is
    },
    onSuccess: (r, _a, who) => {
      // A turn can take ~100 s and still lands after sign-out (clear() cancels no
      // mutation): the next person in this tab must not get this one's conversation.
      if (who !== getSession()?.id) return;
      qc.setQueryData(CONV, r);
      if (r.conversation?.state === "saved") qc.invalidateQueries({ queryKey: ["rules"] });
      composerRef.current?.focus(); // the clicked button may be gone
    },
    onError: (e, a) => {
      const s = e instanceof ApiError ? e.status : 0;
      // a stale card, a turn already running, rules off, or no answer: show what the server holds
      if ([0, 409, 502, 503, 504].includes(s)) qc.invalidateQueries({ queryKey: CONV });
      else setError(apiErrorMessage(e)); // a bad body, the daily limit, a server error
      if (a.kind === "message") setDraft((d) => d || a.text);
    },
  });
  // one action at a time; isMutating is set at once, so a fast double click sends one
  const run = (a: Act) => {
    if (!qc.isMutating({ mutationKey: CONV })) act.mutate(a);
  };

  const conv = convQ.data?.conversation ?? null;
  const busy = act.isPending;
  const v = act.variables;
  const locked = busy || conv?.state === "running";
  // the owner's text shows at once, until the reply (which holds it) replaces the conversation
  const pending: RuleMessage[] = busy && v?.kind === "message" ? [{ id: -1, role: "owner", kind: "text", text: v.text }] : [];
  const messages = [...(conv?.messages ?? []), ...pending];

  const submit = () => {
    const text = draft.trim();
    if (!text || locked) return;
    setDraft("");
    run({ kind: "message", text });
  };

  const off = [q, convQ].some((x) => x.error instanceof ApiError && x.error.status === 503);
  const all = q.data?.rules ?? []; // newest first, from the server
  const active = all.filter((r) => r.status === "active");
  const history = all.filter((r) => r.status === "revoked");

  return (
    <div>
      <div className="h-room">Your rules</div>
      <div className="sub-room">
        Your answers given in advance. When a connection asks and holds no grant, the newest rule
        that covers the moment answers for you.
      </div>
      {off ? (
        <div className="empty-note" style={{ marginTop: 28 }}>
          Rules are off.
        </div>
      ) : (
        <div className="rules-layout" style={{ marginTop: 28 }}>
          <div>
            {convQ.isError ? (
              <LoadError q={convQ} />
            ) : (
              convQ.isSuccess && (
                <>
                  <MessageList
                    messages={messages}
                    working={(busy && v?.kind !== "close") || conv?.state === "running"}
                    busy={locked}
                    onAct={run}
                  />
                  <div className="card" style={{ padding: "18px 20px" }}>
                    <textarea
                      ref={composerRef}
                      className="input"
                      rows={2}
                      maxLength={1000}
                      value={draft}
                      readOnly={locked}
                      onChange={(e) => setDraft(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                          e.preventDefault();
                          submit();
                        }
                      }}
                      placeholder={
                        conv?.state === "waiting_for_decision"
                          ? "Or say what to change"
                          : "Don't let Sara see my calendar until 6pm"
                      }
                      aria-label="Your rule, in plain English"
                      style={{
                        border: "none",
                        background: "transparent",
                        padding: 0,
                        borderRadius: 0,
                        caretColor: "var(--terra)",
                        boxShadow: "none",
                      }}
                    />
                    {error && (
                      <div role="alert" style={{ fontSize: 13.5, color: "var(--red)", marginTop: 8 }}>
                        {error}
                      </div>
                    )}
                    <div style={{ display: "flex", alignItems: "center", gap: 10, marginTop: 12 }}>
                      {conv && (
                        // off while Hop answers: the server refuses to close a running turn (409)
                        <Pill variant="ghost" size="sm" disabled={locked} onClick={() => run({ kind: "close" })}>
                          New rule
                        </Pill>
                      )}
                      <Pill
                        variant="dark"
                        style={{ marginLeft: "auto" }}
                        disabled={locked || !draft.trim()}
                        onClick={submit}
                      >
                        Send
                      </Pill>
                    </div>
                  </div>
                </>
              )
            )}
          </div>
          <div>
            {q.isError && <LoadError q={q} />}
            {q.isSuccess && (
              <div style={{ display: "flex", flexDirection: "column", gap: 28 }}>
                {active.length === 0 ? (
                  <div className="empty-note">{all.length === 0 ? "No rules yet." : "No active rules."}</div>
                ) : (
                  <div className="card rows">
                    {active.map((r) => (
                      <RuleRow key={r.id} r={r} />
                    ))}
                  </div>
                )}
                {history.length > 0 && (
                  <Section label="History">
                    <div className="card rows">
                      {history.map((r) => (
                        <RuleRow key={r.id} r={r} />
                      ))}
                    </div>
                  </Section>
                )}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
