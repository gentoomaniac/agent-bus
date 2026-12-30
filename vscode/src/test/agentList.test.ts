import assert from "node:assert/strict";
import { test } from "node:test";
import { isOffline, onlineFirst, visibleAgents } from "../agentList";

const states: Record<string, string> = {
  "b@alice": "idle", "a@alice": "offline", "c@alice": "working", "z@bob": "offline", "y@bob": "unresponsive",
  "m@carol": "offline", "n@carol": "offline",
};
const offline = (id: string) => isOffline(states[id]);
const ids = Object.keys(states);

test("a missing or offline state is offline, every other state is online", () => {
  for (const state of ["offline", undefined]) assert.equal(isOffline(state), true);
  for (const state of ["working", "idle", "unresponsive", "waiting_for_owner", "rate_limited", "error:auth"]) assert.equal(isOffline(state), false);
});

test("shown offline agents sort below the online ones of their owner, each by name", () => {
  const { shown, hiddenOffline } = visibleAgents(ids, offline, true);
  assert.deepEqual(shown, ["b@alice", "c@alice", "a@alice", "y@bob", "z@bob", "m@carol", "n@carol"]);
  assert.equal(hiddenOffline, 0);
});

test("hidden offline agents leave the list, and an owner with only offline agents leaves with them", () => {
  const { shown, hiddenOffline } = visibleAgents(ids, offline, false);
  assert.deepEqual(shown, ["b@alice", "c@alice", "y@bob"]);
  assert.equal(hiddenOffline, 4);
});

test("an agent that goes offline leaves the hidden list and one that comes online enters it", () => {
  const later: Record<string, string> = { ...states, "c@alice": "offline", "a@alice": "idle" };
  const { shown } = visibleAgents(ids, (id) => isOffline(later[id]), false);
  assert.deepEqual(shown, ["a@alice", "b@alice", "y@bob"]);
});

test("offline agents that wait on a request stay hidden, and the count says how many of them", () => {
  const waiting = (id: string) => id === "a@alice" || id === "z@bob" || id === "b@alice"; // b is online
  const hidden = visibleAgents(ids, offline, false, waiting);
  assert.deepEqual(hidden.shown, ["b@alice", "c@alice", "y@bob"]);
  assert.equal(hidden.hiddenWaiting, 2);
  assert.equal(visibleAgents(ids, offline, true, waiting).hiddenWaiting, 0);
});

test("the picker puts every online agent before the offline ones, then by owner and name", () => {
  assert.deepEqual([...ids].sort(onlineFirst(offline)), ["b@alice", "c@alice", "y@bob", "a@alice", "z@bob", "m@carol", "n@carol"]);
});
