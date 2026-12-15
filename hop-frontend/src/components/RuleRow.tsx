// RuleRow — one rule in the card's wording, a line when its end has passed or
// it was revoked, and Revoke (impl/14-screens-and-endpoints.md "The Rules
// screen"). A revoked rule is greyed.
import { Link } from "react-router-dom";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { revokeRule } from "../api/rules";
import { localTime, momentWords, ruleEnded, sentenceParts, sentenceText } from "../lib/format";
import { Pill } from "./ui";
import { toast } from "./Toast";
import type { Rule } from "../types";

/* ---- a server sentence, each [[moment]] in the viewer's own time; the full date on hover ---- */
export function Sentence({ text }: { text: string }) {
  return (
    <>
      {sentenceParts(text).map((p, i) => {
        if (i % 2 === 0) return p;
        const words = momentWords(p);
        return words ? (
          <time key={i} dateTime={p} title={localTime(p)}>
            {words}
          </time>
        ) : (
          `[[${p}]]`
        );
      })}
    </>
  );
}

/* ---- Revoke for one rule: the rules list, the Person page and the rule page ---- */
export function RevokeRule({ id, size }: { id: number; size?: "sm" }) {
  const qc = useQueryClient();
  const revoke = useMutation({
    mutationFn: () => revokeRule({ id }),
    onSuccess: (res) => {
      // the grants this rule made are revoked with it (00-overview.md decision 14)
      for (const key of ["rules", "rule", "grants"]) qc.invalidateQueries({ queryKey: [key] });
      // Hop's sentence about what it will answer from now on (01-policy-addition.md, "After Accept")
      toast(sentenceText(res.sentence), "ok");
    },
    onError: (e: Error) => toast(e.message || "Something went wrong.", "err"),
  });
  return (
    <Pill variant="danger" size={size} disabled={revoke.isPending} onClick={() => revoke.mutate()}>
      {revoke.isPending ? "Revoking…" : "Revoke"}
    </Pill>
  );
}

export function RuleRow({ r }: { r: Rule }) {
  const active = r.status === "active";
  const note = active ? ruleEnded(r) : `revoked ${localTime(r.revoked_at)}`;
  return (
    <div style={{ padding: "16px 22px", display: "flex", alignItems: "center", gap: 14, opacity: active ? 1 : 0.55 }}>
      <div style={{ flex: 1, minWidth: 0 }}>
        <Link
          to={`/rules/${r.id}`}
          className="serif"
          style={{ fontStyle: "italic", fontSize: 16, color: "var(--ink)", wordBreak: "break-word" }}
        >
          <Sentence text={r.card_sentence} />
        </Link>
        {note && <div style={{ fontSize: 12.5, color: "var(--ink-muted)", marginTop: 5 }}>{note}</div>}
      </div>
      {active && <RevokeRule id={r.id} size="sm" />}
    </div>
  );
}
