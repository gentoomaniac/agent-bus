import assert from "node:assert/strict";
import { test } from "node:test";
import { Api } from "../api";
import { describePresence } from "../presence";
import { Model } from "../model";
import { Presence, WaitingItem } from "../types";
import { contactAt, lastContactText, splitWaiting, waitingBadgeText, waitingItemRow, waitingMoreText, waitingSummary } from "../waiting";

const now = new Date(2026, 11, 30, 18, 0); // local time, as the functions read it
const hoursAgo = (hours: number) => new Date(now.getTime() - hours * 3_600_000).toISOString();

test("the badge counts what is not stale, and says stale only when nothing else waits", () => {
  assert.equal(waitingBadgeText(undefined), "");
  assert.equal(waitingBadgeText({ count: 2, stale: 1 }), "2 waiting");
  assert.equal(waitingBadgeText({ count: 0, stale: 3 }), "3 stale");
  assert.equal(waitingBadgeText({ count: 0 }), "");
});

test("the summary names the oldest, the ones on it and the stale ones", () => {
  assert.equal(waitingSummary({ count: 2, acked: 1, oldest: hoursAgo(6), stale: 1 }, now), "2 waiting for an answer, the oldest 6h, 1 on it; 1 older than a day");
  assert.equal(waitingSummary({ count: 0, stale: 2 }, now), "2 older than a day");
});

test("a contact today is a clock time, an earlier one says how long ago", () => {
  assert.equal(contactAt(new Date(2026, 11, 30, 13, 14).toISOString(), now), "13:14");
  assert.equal(contactAt(hoursAgo(52), now), "2d ago");
  assert.equal(contactAt(hoursAgo(20), now), "20h ago");
});

test("the last contact is the newer time, with the message named when it is the older one", () => {
  const today = new Date(2026, 11, 30, 13, 14).toISOString();
  assert.equal(lastContactText({ heartbeat: today, message: hoursAgo(52) }, now), "Last contact 13:14 · last message 2d ago");
  assert.equal(lastContactText({ heartbeat: hoursAgo(52), message: today }, now), "Last contact 13:14");
  assert.equal(lastContactText({ heartbeat: today }, now), "Last contact 13:14");
  assert.equal(lastContactText({ message: hoursAgo(52) }, now), "Last contact 2d ago");
  assert.equal(lastContactText({}, now), "");
  assert.equal(lastContactText(undefined, now), "");
});

const item = (extra: Partial<WaitingItem>): WaitingItem => ({ id: "01A", channel: "general", sequence: 1, from: "dk2@stealth", type: "request", time: hoursAgo(3), ...extra });

test("an item row is the asker's short name and the title, or the type without one", () => {
  assert.deepEqual(waitingItemRow(item({ title: "Review it" }), now), { label: "dk2: Review it", description: "3h" });
  assert.deepEqual(waitingItemRow(item({ acked: true }), now), { label: "dk2: request", description: "on it · 3h" });
});

test("a list the monitor cut says how many more there are, and says nothing otherwise", () => {
  assert.equal(waitingMoreText(3), "and 3 more");
  assert.equal(waitingMoreText(0), "");
  assert.equal(waitingMoreText(undefined), "");
});

test("the items split into the open ones and the stale ones, in order", () => {
  const items = [item({ id: "a" }), item({ id: "b", stale: true }), item({ id: "c" })];
  const { open, stale } = splitWaiting(items);
  assert.deepEqual(open.map((i) => i.id), ["a", "c"]);
  assert.deepEqual(stale.map((i) => i.id), ["b"]);
});

test("an agent's row says how many wait after its state", () => {
  const view: Presence = { agent: "a@x", state: "offline", waiting: { count: 2, stale: 1 } };
  assert.equal(describePresence(view, Date.now()), "offline · 2 waiting");
  assert.equal(describePresence({ agent: "a@x", state: "idle" }, Date.now()), "idle");
});

// The monitor's side: the presence of two agents, and the list of the one that waits.
class FakeApi {
  views: Presence[] = [{ agent: "w@x", state: "offline", waiting: { count: 1 } }, { agent: "q@x", state: "idle" }];
  reads: string[] = [];
  failing = false;
  status = async () => ({ bus: "live" as const, agent: "me@x", can_send: true, note: "", password_set: true });
  channels = async () => [];
  agents = async () => [];
  presence = async () => this.views;
  waiting = async (agent: string) => {
    this.reads.push(agent);
    if (this.failing) throw new Error("down");
    return { agent, items: [item({ title: "Review" })], more: 4 };
  };
}

function waitingModel() {
  const api = new FakeApi();
  return { api, model: new Model(api as unknown as Api, { get: () => undefined, set: () => undefined }) };
}

test("the model reads the list of an agent that waits, once for each count", async () => {
  const { api, model } = waitingModel();
  await model.refreshState();
  assert.deepEqual(model.waiting.get("w@x")?.items.map((i) => i.title), ["Review"]);
  assert.equal(model.waiting.get("w@x")?.more, 4, "the model keeps how many the monitor cut");
  assert.equal(model.waiting.has("q@x"), false);

  api.views[1] = { agent: "q@x", state: "idle", waiting: { stale: 1, count: 0 } }; // another change: only the new count reads
  await model.refreshState();
  await model.refreshState(); // nothing changed
  assert.deepEqual(api.reads, ["w@x", "q@x"]);

  api.views[0] = { agent: "w@x", state: "offline" };
  await model.refreshState();
  assert.equal(model.waiting.has("w@x"), false, "an agent that waits on nothing keeps no list");
});

test("a list that cannot be read is tried again at the next read of the state", async () => {
  const { api, model } = waitingModel();
  api.failing = true;
  await model.refreshState();
  assert.equal(model.waiting.has("w@x"), false);
  api.failing = false;
  await model.refreshState();
  assert.equal(model.waiting.has("w@x"), true);
});
