// Buttons, links and the frame of a room (hop-design.md 5.3, 4.3, 5.8, 5.12).
// No filled dark buttons, no underlined links.
import type { ComponentProps, ReactNode } from "react";
import { Link } from "react-router-dom";
import { errorText } from "../api/http";
import { folderName, homeWords } from "../lib/server";
import { Icon } from "./marks";

type B = ComponentProps<"button">; // with ref, which React 19 passes on as a prop

/** Allow, Approve, Accept, Send, Connect: a white pill with an ink outline */
export const MainButton = ({ className, ...p }: B) => <button type="button" className={`btn btn-main ${className ?? ""}`} {...p} />;
/** Review, Edit, Disconnect, Rename: a white pill with a light outline */
export const SecondButton = ({ className, ...p }: B) => <button type="button" className={`btn btn-second ${className ?? ""}`} {...p} />;
/** Deny, Revoke, Remove: red words, no box */
export const StopButton = ({ small, className, ...p }: B & { small?: boolean }) => (
  <button type="button" className={`btn-stop${small ? " small" : ""} ${className ?? ""}`} {...p} />
);
/** a link that does something on this page: "Show all", "Look in All" */
export const LinkButton = ({ className, ...p }: B) => <button type="button" className={`link ${className ?? ""}`} {...p} />;

/** "Allow | 1 hour": the word, a hairline, then what it gives */
export const AllowButton = ({ words, ...p }: B & { words: string }) => (
  <MainButton {...p}>
    Allow<span aria-hidden="true" className="btn-sep" />
    <span className="btn-time">{words}</span>
  </MainButton>
);

/** a room's one serif heading and at most one line under it */
export function Heading({ title, children, size }: { title: string; children?: ReactNode; size?: "room-h" }) {
  return (
    <div className="head">
      <h1 className={`h1 ${size ?? ""}`}>{title}</h1>
      {children && <p className="lede">{children}</p>}
    </div>
  );
}

/** a section label, with its count, and one link at the right */
export function SectionHead({ label, to, link }: { label: string; to?: string; link?: string }) {
  return (
    <div className="section-head">
      <h2 className="label">{label}</h2>
      {to && link && <Link className="head-link" to={to}>{link}</Link>}
    </div>
  );
}

export const Empty = ({ children }: { children: ReactNode }) => <p className="empty">{children}</p>;

/** a room whose main read failed: the server's own words, in place of the room */
export const Failed = ({ error }: { error: unknown }) => (
  <main className="page">
    <Empty>{errorText(error)}</Empty>
  </main>
);

export const BackLink = ({ to, children }: { to: string; children: ReactNode }) => (
  <Link className="back" to={to}>
    {Icon.back()}
    {children}
  </Link>
);

/** the switch (5.9): on in ink, off in warm grey. Only on detail pages. */
export function Switch({ on, label, onFlip, disabled }: { on: boolean; label: string; onFlip: () => void; disabled?: boolean }) {
  return (
    <button type="button" role="switch" aria-checked={on} aria-label={label} className="switch" onClick={onFlip} disabled={disabled}>
      <span aria-hidden="true" className="track">
        <span className="knob" />
      </span>
    </button>
  );
}

/** the hop folder: its tile, its name and where it is, then any buttons.
    With pick it is itself a button, which chooses another folder. */
export function FolderLine({ path, boxed, pick, disabled, children }: { path: string; boxed?: boolean; pick?: () => void; disabled?: boolean; children?: ReactNode }) {
  const className = "folder" + (boxed ? " boxed" : "");
  const inner = (
    <>
      <span aria-hidden="true" className="folder-tile">{Icon.folder(22)}</span>
      <span className="folder-text">
        <span className="folder-name">{folderName(path)}</span>
        <span className="folder-path">{homeWords(path)}</span>
      </span>
      {children}
    </>
  );
  return pick ? (
    <button type="button" className={className} aria-label={`Choose another folder: ${folderName(path)}`} disabled={disabled} onClick={pick}>{inner}</button>
  ) : (
    <div className={className}>{inner}</div>
  );
}
