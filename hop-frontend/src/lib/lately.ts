// The short lines of "Lately" (hop-design.md 5.6): who did what, with no agent
// and no device; the whole story is in Activity. "Priya Nair got ride status
// on your Uber", "You read Ashish Gupta's launch-plan.md". Only a request that
// ran reads as done; any other reads "tried to". What the owner or a rule
// answered keeps the server's sentence: "You allowed ...". A device that joined
// has a line too, on Home and in the menu bar's popover.
import type { ActivityItem, DevicesResponse, JoinedDevice, Sentence } from "../api/types";
import { join, joiner, nameOf } from "./words";

/** verbs whose past is not just -ed */
const PAST = new Map((
  "ban:banned begin:began bring:brought broadcast:broadcast build:built buy:bought catch:caught chat:chatted choose:chose crop:cropped cut:cut dim:dimmed do:did draw:drew drive:drove drop:dropped " +
  "eat:ate feed:fed find:found flag:flagged forget:forgot format:formatted get:got give:gave go:went hear:heard hide:hid hold:held keep:kept know:knew leave:left lend:lent let:let log:logged lose:lost " +
  "make:made map:mapped meet:met pay:paid pin:pinned plan:planned put:put read:read redo:redid resend:resent reset:reset rewrite:rewrote ring:rang run:ran say:said scan:scanned see:saw sell:sold send:sent set:set ship:shipped show:showed " +
  "shut:shut skip:skipped speak:spoke spend:spent stop:stopped submit:submitted swap:swapped tag:tagged take:took tap:tapped teach:taught tell:told think:thought transfer:transferred trim:trimmed undo:undid wake:woke withdraw:withdrew wrap:wrapped write:wrote zip:zipped"
).split(" ").map((p) => p.split(":") as [string, string]));

/** verbs that take -ed, by the ends below */
const REGULAR = new Set((
  "accept activate add adjust allow analyze answer append apply approve archive arrange ask assign attach block book browse calculate call cancel categorize change charge check classify clean clear close collect comment compare complete " +
  "compose compute confirm connect convert copy count create deactivate decline delete deliver deploy describe detect disable disconnect discover dismiss display download draft duplicate edit email enable end enter " +
  "estimate explain export extract fetch file fill filter fix follow forward generate group help identify import increase inspect insert install invite join label launch like link list listen load locate lock look lower mail manage mark " +
  "measure merge message mix monitor move mute name note notify open order organize pack park paste pause perform pick ping place play post predict prepare present print process propose publish pull purchase push query " +
  "queue raise rate react rebook receive recommend record redeem refresh register reject release reload remind remove rename renew rent reorder repeat replace reply report request reschedule reserve resize resolve restart restore resume retrieve " +
  "retry return review revoke rotate save schedule scroll search select share show sign snooze solve sort start store subscribe suggest summarise summarize switch sync test text toggle total track transcribe " +
  "translate trigger turn unblock unfollow unlock unmute unsubscribe update upgrade upload use validate verify view visit vote wait walk warn wash watch weigh work"
).split(" "));

const past = (verb: string): string | null =>
  PAST.get(verb) ?? (!REGULAR.has(verb) ? null : verb.endsWith("e") ? `${verb}d` : /[^aeiou]y$/.test(verb) ? `${verb.slice(0, -1)}ied` : `${verb}ed`);

/** an action as something done: "read", "got ride status", "found and booked a slot";
    null when its first word is no verb known here.
    ponytail: a name that starts with a noun which is also a verb ("order status")
    reads as done to it; hop-device asks the agent for a verb first (mcp.go) */
export function done(action: string): string | null {
  const w = action.split(" ");
  const first = past(w[0]);
  if (!first) return null;
  w[0] = first;
  const second = (w[1] === "and" || w[1] === "or") && w[2] ? past(w[2]) : null;
  if (second) w[2] = second;
  return w.join(" ");
}

/** the line of one thing that happened; me is the owner's username */
export function latelyLine(i: ActivityItem, me: string): Sentence {
  if (i.basis === "owner" || i.basis === "rule") return i.line;
  // it named nothing the owner has: the asker's words are not repeated
  if (i.side === "in" && !i.resource.id) return join({ t: nameOf(i.person), m: "who" }, { t: " tried to use something you do not share" });
  const mine = i.side === "in" || i.person.username === me; // the owner's own agent may ask for the owner's own
  // a file nobody was handed was not read: taken back, not picked up, or not fetched yet
  const ran = i.state === "ran" && (i.action !== "read" || (i.result !== null && !i.reason));
  const did = ran ? done(i.action) : null;
  const how = did ? "" : ran ? "used " : "tried to ";
  const on = joiner(i.action) ? ` ${joiner(i.action)} ` : " ";
  return join(
    ...(i.side === "in" ? [{ t: nameOf(i.person), m: "who" as const }, { t: ` ${how}` }] : [{ t: `You ${how}` }]),
    { t: did ?? i.action, m: "act" },
    ...(mine ? [{ t: `${on}your ` }] : [{ t: on }, { t: nameOf(i.person), m: "who" as const }, { t: "'s " }]),
    { t: i.resource.name, m: "res" },
  );
}

/** the devices that joined in the last 24 hours, newest first. An older server
    sends no joined: then the ones that are still there, which it lists oldest first */
export const joinedLately = (r: DevicesResponse | undefined, now: number): JoinedDevice[] =>
  r?.joined ?? (r?.devices ?? []).filter((d) => now - Date.parse(d.created_at) < 24 * 60 * 60_000).reverse().map((d) => ({ ...d, removed: false }));

/** "Studio joined your devices" */
export const joinedLine = (d: JoinedDevice): Sentence => join({ t: d.name, m: "who" }, { t: " joined your devices" });

/** where its line opens: a removed device has no page */
export const joinedPath = (d: JoinedDevice): string => d.removed ? "/devices" : `/devices/${d.id}`;
