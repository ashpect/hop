// A control that is pressed and swapped for another one takes the focus with
// it. This gives it back: to the new one marked data-focus, else to the
// element itself (give it tabIndex -1), which hands it on at the next swap. It
// never takes a focus that was elsewhere.
import { useLayoutEffect, useRef } from "react";

/** swap: changes with each swap. whole: only the element itself takes it, for a
    list whose cards come and go */
export function useFocusKept<E extends HTMLElement>(swap: unknown, whole = false) {
  const ref = useRef<E>(null);
  const had = !!ref.current?.contains(document.activeElement); // read before the swap is on the page
  useLayoutEffect(() => {
    const el = ref.current;
    const at = document.activeElement;
    if (had && el && (at === el || !el.contains(at))) ((!whole && el.querySelector<HTMLElement>("[data-focus]")) || el).focus({ preventScroll: true });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [swap]);
  return ref;
}
