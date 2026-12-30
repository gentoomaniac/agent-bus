const WEEKDAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const DAY_MS = 24 * 60 * 60 * 1000;

const startOfDay = (date: Date): number => new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime();
const two = (n: number): string => String(n).padStart(2, "0");

// A message time for the narrow column, in local time: "14:05" today, "Mon 14:05" within the last
// week, "24 Nov" earlier this year, "24 Nov 2025" before that. Relative: "now", "5m", "2h", "3d".
// Empty for a time that is no date.
export function shortTime(time: string, now: Date, relative = false): string {
  const date = new Date(time);
  if (Number.isNaN(date.getTime())) return "";
  if (relative) {
    const age = now.getTime() - date.getTime();
    if (age < 60_000) return "now";
    if (age < 3_600_000) return `${Math.floor(age / 60_000)}m`;
    if (age < DAY_MS) return `${Math.floor(age / 3_600_000)}h`;
    return `${Math.floor(age / DAY_MS)}d`;
  }
  const clock = `${two(date.getHours())}:${two(date.getMinutes())}`;
  const daysAgo = Math.round((startOfDay(now) - startOfDay(date)) / DAY_MS);
  if (daysAgo === 0) return clock;
  if (daysAgo > 0 && daysAgo < 7) return `${WEEKDAYS[date.getDay()]} ${clock}`;
  const day = `${date.getDate()} ${MONTHS[date.getMonth()]}`;
  return date.getFullYear() === now.getFullYear() ? day : `${day} ${date.getFullYear()}`;
}

// The day a time falls on, in local time: a date line goes where it changes.
export const dayKey = (time: string): string => new Date(time).toDateString();

// The date line between the days of a conversation, as the web page words it: "Today", "Yesterday",
// "9 Jun", "28 Feb 2025". Empty for a time that is no date.
export function dayLabel(time: string, now: Date): string {
  const date = new Date(time);
  if (Number.isNaN(date.getTime())) return "";
  const daysAgo = Math.round((startOfDay(now) - startOfDay(date)) / DAY_MS);
  if (daysAgo === 0) return "Today";
  if (daysAgo === 1) return "Yesterday";
  const day = `${date.getDate()} ${MONTHS[date.getMonth()]}`;
  return date.getFullYear() === now.getFullYear() ? day : `${day} ${date.getFullYear()}`;
}
