// Update Hop's logic (docs/client.md, "Updates"): which version is newer,
// the box's line, and the ask to the Hop app's shell.
import type { UpdateStart } from "../api/types";
import { askShell } from "./mode";

/** whether version a is higher than b, number by number ("1.0.210" is
    higher than "1.0.99"); false when either is not three numbers */
export function newer(a?: string, b?: string): boolean {
  const parts = (v?: string) => (v && /^\d{1,9}\.\d{1,9}\.\d{1,9}$/.test(v) ? v.split(".").map(Number) : null);
  const x = parts(a), y = parts(b);
  if (!x || !y) return false;
  for (let i = 0; i < 3; i++) if (x[i] !== y[i]) return x[i] > y[i];
  return false;
}

/** how often the box reads the client's status, in milliseconds: every 5
    seconds until the client has said a newest Hop (it learns one a few seconds
    after it starts, so a page loaded before that must not wait a minute),
    then each minute */
export const latestEvery = (latest?: string): number => (latest ? 60_000 : 5_000);

export const couldNotUpdate = "Hop could not start the update.";

/** the box's line: the version that is out; once asked (said ""), that
    Hop updates; or why it could not start */
export function updateLine(latest: string, said: string | null): string {
  if (said === null) return `Version ${latest} is out.`;
  return said === "" ? "Updating… Hop will open again by itself." : said;
}

/** asks the Hop app's shell to update Hop: "" once it started (Hop quits by
    itself), else why it could not, in one sentence */
export async function startUpdate(): Promise<string> {
  try {
    const r = await askShell<UpdateStart>({ update: true });
    return r?.started ? "" : r?.message || couldNotUpdate;
  } catch {
    return couldNotUpdate;
  }
}
