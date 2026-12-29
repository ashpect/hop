// Allow (design: AllowAgent): a web agent, such as Claude, wants to ask as the
// owner. The server sends the browser here with the request (/oauth/authorize);
// the owner, signed in as on /device, says yes or no, and the browser goes back
// to the agent with the answer. No rooms menu: the page is a step of the
// agent's own sign in. Through the client's door it is not used: the server
// takes the answer only from a session of its own website.
import { useState } from "react";
import { Navigate, useSearchParams } from "react-router-dom";
import { useMutation, useQuery } from "@tanstack/react-query";
import { api } from "../api";
import { errorText } from "../api/http";
import { StepCard } from "../components/AuthLayout";
import { useMode } from "../lib/mode";
import { useMe } from "../lib/queries";
import { useFocusKept } from "../lib/useFocusKept";
import { noQuestion } from "../lib/webAgents";
import { firstOf, nameOf } from "../lib/words";
import { Avatar } from "../ui/marks";
import { MainButton, StopButton } from "../ui/parts";
import { SignIn } from "./SignIn";

export function Allow() {
  const door = useMode().kind === "client";
  const id = useSearchParams()[0].get("request") ?? "";
  const [other, setOther] = useState<{ agent: string; me: string } | null>(null);
  const ref = useFocusKept<HTMLDivElement>(!!other);
  if (door) return <Navigate to="/" replace />;
  return (
    // it holds the focus between two cards: no ring around the whole page
    <div ref={ref} tabIndex={-1} style={{ outline: "none" }}>
      {other
        ? <SignIn instead={{ line: `Then you choose if ${other.agent} may ask as you.`, of: other.me, back: () => setOther(null) }} />
        : <Question id={id} onOther={(agent, me) => setOther({ agent, me })} />}
    </div>
  );
}

function Question({ id, onOther }: { id: string; onOther: (agent: string, me: string) => void }) {
  const me = useMe();
  const [said, setSaid] = useState<"Allowed." | "Denied." | null>(null);
  const q = useQuery({ queryKey: ["oauth-request", id], queryFn: () => api.oauthRequest(id), enabled: !!id && !said, refetchInterval: false });
  const decide = useMutation({
    mutationFn: (yes: boolean) => (yes ? api.oauthAllow(id) : api.oauthDeny(id)),
    onSuccess: ({ redirect }, yes) => {
      setSaid(yes ? "Allowed." : "Denied.");
      window.location.assign(redirect);
    },
  });
  const says = noQuestion(id, q, me, decide.error);
  if (says) return <StepCard {...says}>{null}</StepCard>;
  if (!q.data || !me.data) return null;

  const { name, host, local } = q.data;
  const back = local ? "an app on your computer" : host;
  return (
    <StepCard title={`Let ${name} ask as you?`}>
      <div className="allow-who">
        <div><Avatar p={me.data} /><span><span>Signed in as</span><strong>{nameOf(me.data)}</strong></span></div>
        <button data-focus type="button" className="btn-quiet" style={{ visibility: said ? "hidden" : undefined }} onClick={() => onOther(name, firstOf(me.data))}>Not you? Sign in as someone else</button>
      </div>
      <dl className="allow-can">
        <div><dt>It can</dt><dd>Use your own resources, and send requests to your connections as you.</dd></div>
        <div><dt>It cannot</dt><dd>Allow or deny requests, or change your rules and settings.</dd></div>
      </dl>
      <p className="allow-next">You can disconnect it in Devices. Next, you go back to <strong>{back}</strong>.</p>
      {decide.error && <div className="say-red" role="alert">{errorText(decide.error)}</div>}
      <div className="step-acts allow-acts">
        {said ? (
          <span role="status"><strong className={said === "Denied." ? "no" : ""}>{said}</strong> Taking you back to {back}…</span>
        ) : (
          <>
            <MainButton disabled={decide.isPending} onClick={() => decide.mutate(true)}>Allow</MainButton>
            <StopButton disabled={decide.isPending} onClick={() => decide.mutate(false)}>Deny</StopButton>
          </>
        )}
      </div>
    </StepCard>
  );
}
