import { isTargeted } from "./messages";
import { Message } from "./types";

export type NotifyMode = "targetedAndSubscribed" | "subscribedOnly" | "off";
export const DEFAULT_NOTIFY_MODE: NotifyMode = "targetedAndSubscribed";
export const COALESCE_MS = 5000;
const SUMMARY_LENGTH = 80;

export function parseNotifyMode(value: unknown): NotifyMode {
  return value === "subscribedOnly" || value === "off" ? value : DEFAULT_NOTIFY_MODE;
}

// Why a live message notifies, if it does. A mute wins over everything: the channel of a muted own
// DM is the same in both directions, so it silences the partner's replies too. A subscription wins
// over being addressed: muting it is then an unsubscribe. Without an agent only subscriptions
// count, and own messages never do.
export function notifyReason(message: Message, self: string, subscribed: ReadonlySet<string>, muted: ReadonlySet<string>, mode: NotifyMode): "subscribed" | "targeted" | undefined {
  if (mode === "off" || (self !== "" && message.from === self) || muted.has(message.channel)) return undefined;
  if (subscribed.has(message.channel)) return "subscribed";
  if (mode === "subscribedOnly" || self === "") return undefined;
  const directToSelf = message.channel.startsWith("dm:") && message.to === self;
  return directToSelf || isTargeted(message, self) ? "targeted" : undefined;
}

// "<sender> in <channel>: <title or first line of the text>", the part after the colon cut to 80 characters.
export function describeNotification(message: Message, channelLabel: string): string {
  const firstLine = (message.text ?? "").split("\n").find((line) => line.trim() !== "") ?? "";
  const summary = Array.from((message.title?.trim() || firstLine).trim());
  const cut = summary.length > SUMMARY_LENGTH ? summary.slice(0, SUMMARY_LENGTH - 1).join("") + "…" : summary.join("");
  return `${message.from ?? "unknown"} in ${channelLabel}: ${cut}`;
}

// The button that silences what just notified: a subscribed channel is muted, and so is an own DM
// (by its partner's name); for mail that only targets the agent, the thing to turn off is the setting.
export function muteLabel(reason: "subscribed" | "targeted", channelLabel: string, directPartner?: string): string {
  if (directPartner !== undefined) return "Mute " + directPartner;
  return reason === "subscribed" ? "Mute " + channelLabel : "Turn off @-notifications";
}

// The preferences that decide a bell; Prefs holds them.
export interface NotifyPrefs {
  readonly subscribed: ReadonlySet<string>;
  readonly muted: ReadonlySet<string>;
  setSubscribed(channelId: string, subscribed: boolean): void;
  setMuted(channelId: string, muted: boolean): void;
}

// Whether the bell of a channel or own DM is on. An own DM notifies unless it is muted, and the
// mode "subscribedOnly" takes that default away, leaving the explicit subscription. The mode "off"
// is not looked at: it silences everything, and the bells keep showing what each conversation is set to.
function notifiesHere(channelId: string, ownDirect: boolean, prefs: NotifyPrefs, mode: NotifyMode): boolean {
  if (!ownDirect) return prefs.subscribed.has(channelId);
  return !prefs.muted.has(channelId) && (prefs.subscribed.has(channelId) || mode !== "subscribedOnly");
}

export interface Bell {
  on: boolean;
  title: string; // says what a click does
}

export function bellOf(channelId: string, ownDirect: boolean, prefs: NotifyPrefs, mode: NotifyMode): Bell {
  const on = notifiesHere(channelId, ownDirect, prefs, mode);
  if (ownDirect) return { on, title: on ? "Mute notifications for this conversation" : "Notify for this conversation" };
  return { on, title: on ? "Subscribed: every new message notifies. Click to unsubscribe" : "Subscribe: notify for every new message here" };
}

// Turns the bell of a channel or own DM on or off. Muting and subscribing exclude each other for
// an own DM, so its bell and notifyReason always agree; turning it on subscribes it only when
// unmuting is not enough, that is, in the mode "subscribedOnly".
export function setNotifies(channelId: string, ownDirect: boolean, on: boolean, prefs: NotifyPrefs, mode: NotifyMode): void {
  if (!ownDirect) {
    prefs.setSubscribed(channelId, on);
  } else if (!on) {
    prefs.setMuted(channelId, true);
    prefs.setSubscribed(channelId, false);
  } else {
    prefs.setMuted(channelId, false);
    if (!notifiesHere(channelId, true, prefs, mode)) prefs.setSubscribed(channelId, true);
  }
}

// Lets the first item through at once and holds the ones that follow within the window; they come
// out together when it ends, which opens the next window.
export class Coalescer<T> {
  private held: T[] = [];
  private timer: ReturnType<typeof setTimeout> | undefined;

  constructor(private readonly emit: (items: T[]) => void, private readonly windowMs = COALESCE_MS) {}

  offer(item: T): void {
    if (this.timer !== undefined) {
      this.held.push(item);
      return;
    }
    this.emit([item]);
    this.openWindow();
  }

  private openWindow(): void {
    this.timer = setTimeout(() => {
      this.timer = undefined;
      const items = this.held;
      this.held = [];
      if (items.length === 0) return;
      this.emit(items);
      this.openWindow();
    }, this.windowMs);
  }

  dispose(): void {
    clearTimeout(this.timer);
    this.timer = undefined;
    this.held = [];
  }
}
