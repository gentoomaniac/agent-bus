// Which live messages notify, how the notification reads, and how a burst is coalesced.
import assert from "node:assert/strict";
import { test } from "node:test";
import { Coalescer, NotifyPrefs, bellOf, describeNotification, muteLabel, notifyReason, parseNotifyMode, setNotifies } from "../notify";
import { Message } from "../types";

const SELF = "monitor@bob";
const subscribed = new Set(["group:ops"]);

function message(extra: Partial<Message>): Message {
  return { sequence: 1, channel: "general", status: "verified", from: "a@x", targets: [], ...extra };
}
const reason = (extra: Partial<Message>, mode = parseNotifyMode(undefined), self = SELF, muted = new Set<string>()) => notifyReason(message(extra), self, subscribed, muted, mode);

test("a message to the agent or to @all notifies", () => {
  assert.equal(reason({ targets: [SELF] }), "targeted");
  assert.equal(reason({ targets: ["other@x", "@all"] }), "targeted");
  assert.equal(reason({ targets: ["other@x"] }), undefined);
  assert.equal(reason({}), undefined);
});

test("a direct message to the agent notifies without targets", () => {
  assert.equal(reason({ channel: "dm:a@x:monitor@bob", to: SELF }), "targeted");
  assert.equal(reason({ channel: "dm:a@x:other@x", to: "other@x" }), undefined);
});

test("a message in a subscribed channel notifies, and that wins over being addressed", () => {
  assert.equal(reason({ channel: "group:ops" }), "subscribed");
  assert.equal(reason({ channel: "group:ops", targets: [SELF] }), "subscribed");
});

test("the own messages never notify, subscribed or not", () => {
  assert.equal(reason({ from: SELF, targets: ["@all"] }), undefined);
  assert.equal(reason({ from: SELF, channel: "group:ops" }), undefined);
});

test("the mode narrows or turns off", () => {
  assert.equal(reason({ targets: ["@all"] }, "subscribedOnly"), undefined);
  assert.equal(reason({ channel: "group:ops" }, "subscribedOnly"), "subscribed");
  assert.equal(reason({ channel: "group:ops", targets: ["@all"] }, "off"), undefined);
  assert.equal(parseNotifyMode("nonsense"), "targetedAndSubscribed");
});

test("without an agent only subscriptions notify", () => {
  assert.equal(reason({ targets: ["@all"] }, "targetedAndSubscribed", ""), undefined);
  assert.equal(reason({ channel: "group:ops", from: undefined }, "targetedAndSubscribed", ""), "subscribed");
});

test("the notification names sender and channel and shows the title, else the first line", () => {
  assert.equal(describeNotification(message({ title: "Deploy", text: "body" }), "# ops"), "a@x in # ops: Deploy");
  assert.equal(describeNotification(message({ text: "\n first\nsecond" }), "# ops"), "a@x in # ops: first");
});

test("the part after the colon is at most 80 characters", () => {
  const text = describeNotification(message({ text: "x".repeat(200) }), "# ops");
  assert.equal(text, "a@x in # ops: " + "x".repeat(79) + "…");
  assert.equal(describeNotification(message({ text: "y".repeat(80) }), "# ops").length, "a@x in # ops: ".length + 80);
});

test("the mute button names the channel only for a subscription, and the partner for an own DM", () => {
  assert.equal(muteLabel("subscribed", "# ops"), "Mute # ops");
  assert.equal(muteLabel("targeted", "# ops"), "Turn off @-notifications");
  assert.equal(muteLabel("targeted", "a@x ↔ monitor@bob", "a"), "Mute a");
  assert.equal(muteLabel("subscribed", "a@x ↔ monitor@bob", "a"), "Mute a");
});

const DM = "dm:a@x:monitor@bob";

test("a muted own DM never notifies, whichever way the message goes or whatever it targets", () => {
  const muted = new Set([DM]);
  const mode = parseNotifyMode(undefined);
  assert.equal(reason({ channel: DM, from: "a@x", to: SELF }, mode, SELF, muted), undefined);
  assert.equal(reason({ channel: DM, from: "a@x", to: SELF, targets: [SELF, "@all"] }, mode, SELF, muted), undefined);
  assert.equal(reason({ channel: DM, from: SELF, to: "a@x" }, mode, SELF, muted), undefined);
  assert.equal(reason({ channel: DM, from: "a@x", to: SELF }, mode, SELF), "targeted"); // not muted
  assert.equal(reason({ channel: "dm:b@x:monitor@bob", from: "b@x", to: SELF }, mode, SELF, muted), "targeted"); // another DM
});

test("a muted own DM stays silent even if it is also subscribed", () => {
  assert.equal(notifyReason(message({ channel: DM, to: SELF }), SELF, new Set([DM]), new Set([DM]), "targetedAndSubscribed"), undefined);
});

test("the mode still decides for an own DM: subscribedOnly silences it unless it is subscribed, off silences it always", () => {
  const direct = message({ channel: DM, from: "a@x", to: SELF });
  assert.equal(notifyReason(direct, SELF, new Set(), new Set(), "subscribedOnly"), undefined);
  assert.equal(notifyReason(direct, SELF, new Set([DM]), new Set(), "subscribedOnly"), "subscribed");
  assert.equal(notifyReason(direct, SELF, new Set([DM]), new Set(), "off"), undefined);
});

class FakeNotifyPrefs implements NotifyPrefs {
  subscribed = new Set<string>();
  muted = new Set<string>();
  setSubscribed(channelId: string, on: boolean) { if (on) this.subscribed.add(channelId); else this.subscribed.delete(channelId); }
  setMuted(channelId: string, on: boolean) { if (on) this.muted.add(channelId); else this.muted.delete(channelId); }
}

test("the bell of an own DM is on by default, off when muted, and says what a click does", () => {
  const prefs = new FakeNotifyPrefs();
  assert.deepEqual(bellOf(DM, true, prefs, "targetedAndSubscribed"), { on: true, title: "Mute notifications for this conversation" });
  prefs.muted.add(DM);
  assert.deepEqual(bellOf(DM, true, prefs, "targetedAndSubscribed"), { on: false, title: "Notify for this conversation" });
});

test("in the mode subscribedOnly the bell of an own DM is off until it is subscribed; a channel's bell is its subscription", () => {
  const prefs = new FakeNotifyPrefs();
  assert.equal(bellOf(DM, true, prefs, "subscribedOnly").on, false);
  prefs.subscribed.add(DM);
  assert.equal(bellOf(DM, true, prefs, "subscribedOnly").on, true);
  assert.deepEqual(bellOf("group:ops", false, prefs, "targetedAndSubscribed"), { on: false, title: "Subscribe: notify for every new message here" });
  prefs.subscribed.add("group:ops");
  assert.equal(bellOf("group:ops", false, prefs, "targetedAndSubscribed").title, "Subscribed: every new message notifies. Click to unsubscribe");
});

test("a click mutes an own DM and unmutes it; only in subscribedOnly does turning it on subscribe it", () => {
  const prefs = new FakeNotifyPrefs();
  const state = () => [[...prefs.muted], [...prefs.subscribed]];
  setNotifies(DM, true, false, prefs, "targetedAndSubscribed");
  assert.deepEqual(state(), [[DM], []]);
  setNotifies(DM, true, true, prefs, "targetedAndSubscribed");
  assert.deepEqual(state(), [[], []]);
  setNotifies(DM, true, true, prefs, "subscribedOnly");
  assert.deepEqual(state(), [[], [DM]]);
  setNotifies(DM, true, false, prefs, "subscribedOnly"); // muting drops the subscription, so the two never disagree
  assert.deepEqual(state(), [[DM], []]);
  setNotifies("group:ops", false, true, prefs, "targetedAndSubscribed");
  assert.deepEqual(state(), [[DM], ["group:ops"]]);
});

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

test("the first message goes out at once, a burst after it as one batch when the window ends", async () => {
  const batches: number[][] = [];
  const coalescer = new Coalescer<number>((items) => batches.push(items), 30);
  coalescer.offer(1);
  coalescer.offer(2);
  coalescer.offer(3);
  assert.deepEqual(batches, [[1]]);
  await sleep(50);
  assert.deepEqual(batches, [[1], [2, 3]]);
  coalescer.dispose();
});

test("a quiet window ends without a notification, and the next message goes out at once", async () => {
  const batches: number[][] = [];
  const coalescer = new Coalescer<number>((items) => batches.push(items), 20);
  coalescer.offer(1);
  await sleep(40);
  coalescer.offer(2);
  assert.deepEqual(batches, [[1], [2]]);
  coalescer.dispose();
});

test("a batch opens its own window: the next message waits for it", async () => {
  const batches: number[][] = [];
  const coalescer = new Coalescer<number>((items) => batches.push(items), 40);
  coalescer.offer(1);
  coalescer.offer(2);
  await sleep(55);
  coalescer.offer(3);
  assert.deepEqual(batches, [[1], [2]]);
  await sleep(50);
  assert.deepEqual(batches, [[1], [2], [3]]);
  coalescer.dispose();
});
