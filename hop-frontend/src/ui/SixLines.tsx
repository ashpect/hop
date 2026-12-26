// "hop in six lines" (design: OnbSix): over the first Home once, when setting up
// has just ended (Welcome.tsx goes there with six in the router's state). OK
// takes that out, so it never comes back. Someone who had hop before has no
// first Home, so they never see it.
import { useEffect, useRef } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { MainButton } from "./parts";

export function SixLines({ folder }: { folder: string }) {
  const asked = !!useLocation().state?.six;
  const navigate = useNavigate();
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    if (asked && !ref.current?.open) ref.current?.showModal();
  }, [asked]);
  if (!asked) return null;
  return (
    <dialog ref={ref} className="pop six" aria-labelledby="six-h" onClose={() => navigate("/", { replace: true })}>
      <h2 id="six-h">hop in six lines.</h2>
      <ol>
        <li><span>A <strong>resource</strong> is a thing you share: a file, a folder, your calendar.</span></li>
        <li><span>Each one has <strong>actions</strong>, such as <em>read</em>, <em>ask</em> or <em>write</em>.</span></li>
        <li><span>Anything in <strong>{folder}</strong> is a resource already.</span></li>
        <li><span>The people you connect to can request an action.</span></li>
        <li><span>Nothing is given until you allow it, or set a rule that does.</span></li>
        <li><span>Whatever your agent can do can be a resource, action pair.<br />Let your imagination run free.</span></li>
      </ol>
      <div><MainButton onClick={() => ref.current?.close()}>OK</MainButton></div>
    </dialog>
  );
}
