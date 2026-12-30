import { shortName } from "./names";
import { shortTime } from "./time";
import { LastContact, Waiting, WaitingItem } from "./types";

// What an agent has not answered (docs/api.md, "Waiting on"), worded as the web page words it.

// The badge of a row: "2 waiting", or "1 stale" when only requests older than a day are left;
// empty for an agent that waits on nothing.
export function waitingBadgeText(waiting: Waiting | undefined): string {
  if (!waiting) return "";
  if (waiting.count) return `${waiting.count} waiting`;
  return waiting.stale ? `${waiting.stale} stale` : "";
}

// The longer words for a tooltip: "2 waiting for an answer, the oldest 6h, 1 on it; 1 older than a day".
export function waitingSummary(waiting: Waiting, now: Date): string {
  const parts: string[] = [];
  if (waiting.count) {
    const oldest = waiting.oldest ? `, the oldest ${shortTime(waiting.oldest, now, true)}` : "";
    parts.push(`${waiting.count} waiting for an answer${oldest}${waiting.acked ? `, ${waiting.acked} on it` : ""}`);
  }
  if (waiting.stale) parts.push(`${waiting.stale} older than a day`);
  return parts.join("; ");
}

// "14:32" for a time today, "3d ago" for an earlier one.
export function contactAt(time: string, now: Date): string {
  return new Date(time).toDateString() === now.toDateString() ? shortTime(time, now) : `${shortTime(time, now, true)} ago`;
}

// "Last contact 13:14 · last message 2d ago": the newer of the last heartbeat and the last message,
// and the message too when it is the older one. Empty when neither is known.
export function lastContactText(contact: LastContact | undefined, now: Date): string {
  const times = [contact?.heartbeat, contact?.message].filter((time): time is string => !!time && !Number.isNaN(Date.parse(time)));
  if (times.length === 0) return "";
  const newest = times.reduce((a, b) => (Date.parse(b) > Date.parse(a) ? b : a));
  const text = `Last contact ${contactAt(newest, now)}`;
  return contact?.message && times.includes(contact.message) && contact.message !== newest ? `${text} · last message ${contactAt(contact.message, now)}` : text;
}

// One item as a row: the asker's short name and the title (or the type, for a message without one),
// with whether the agent is "on it" and how long ago.
export function waitingItemRow(item: WaitingItem, now: Date): { label: string; description: string } {
  const age = shortTime(item.time, now, true);
  return { label: `${shortName(item.from)}: ${item.title || item.type}`, description: [item.acked ? "on it" : "", age].filter(Boolean).join(" · ") };
}

// The quiet line under a list the monitor cut at 20 items; empty when nothing was cut. Worded as
// the web page words it.
export function waitingMoreText(more: number | undefined): string {
  return more ? `and ${more} more` : "";
}

// The open items and those older than a day, each as the monitor lists them.
export function splitWaiting(items: WaitingItem[]): { open: WaitingItem[]; stale: WaitingItem[] } {
  return { open: items.filter((item) => !item.stale), stale: items.filter((item) => item.stale) };
}
