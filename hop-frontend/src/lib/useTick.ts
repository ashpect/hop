import { useEffect, useState } from "react";

// useTick re-renders every `ms`, so countdowns and "time left" stay live
// between refetches.
export function useTick(ms = 1000): number {
  const [n, setN] = useState(0);
  useEffect(() => {
    const id = setInterval(() => setN((x) => x + 1), ms);
    return () => clearInterval(id);
  }, [ms]);
  return n;
}

/** the clock, read again every half minute: pies drain and "2m ago" moves on */
export function useNow(ms = 30_000): number {
  useTick(ms);
  return Date.now();
}
