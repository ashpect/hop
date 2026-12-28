// Copy: the button reads "Copied" for a moment. A page on plain http has no
// clipboard: then the text is said, to copy by hand.
import { useEffect, useState, type ComponentProps } from "react";
import { toast } from "../components/Toast";
import { MainButton, SecondButton } from "./parts";

export function CopyButton({ text, main, onCopy, children, ...p }: ComponentProps<"button"> & { text: string; main?: boolean; onCopy?: () => void }) {
  const [copied, setCopied] = useState(0); // counts the clicks, so that each has its whole moment
  useEffect(() => {
    if (!copied) return;
    const t = setTimeout(() => setCopied(0), 1600);
    return () => clearTimeout(t);
  }, [copied]);
  const copy = () => {
    const byHand = () => toast("Copy it by hand: " + text, "warn");
    if (navigator.clipboard) navigator.clipboard.writeText(text).then(() => setCopied((n) => n + 1), byHand);
    else byHand();
    onCopy?.();
  };
  const Button = main ? MainButton : SecondButton;
  return <Button {...p} onClick={copy}><span aria-live="polite">{copied ? "Copied" : children}</span></Button>;
}
