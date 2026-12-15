import { useEffect, useState } from "react";

// useTick — forces a re-render every `ms` so relative-time / countdown labels
// stay live between query refetches.
export function useTick(ms = 1000): number {
  const [n, setN] = useState(0);
  useEffect(() => {
    const id = setInterval(() => setN((x) => x + 1), ms);
    return () => clearInterval(id);
  }, [ms]);
  return n;
}
