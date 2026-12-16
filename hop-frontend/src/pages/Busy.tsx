// The Hop app while another hop runs on this Mac (hop run in a terminal):
// the app waits for it and goes on by itself once it stops. The page asks the
// door every 2 seconds and loads again when the answer is no longer "busy".
import { useEffect } from "react";
import { detectMode } from "../lib/mode";
import { AuthWaiting } from "../components/AuthLayout";

export function Busy() {
  useEffect(() => {
    const t = setInterval(() => {
      void detectMode(false).then((m) => m.kind !== "busy" && window.location.reload());
    }, 2000);
    return () => clearInterval(t);
  }, []);
  return (
    <AuthWaiting
      title="hop is already running on this Mac."
      line="Most likely in a terminal, as hop run. Stop it there with Ctrl+C, and hop goes on here by itself."
    />
  );
}
