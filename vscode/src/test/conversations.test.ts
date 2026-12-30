import assert from "node:assert/strict";
import { test } from "node:test";
import { ambiguousNames, byActivity, conversationSides, displayName, isOwnDirect, otherAgent, RECENT_CONVERSATION_MS, splitDirects } from "../conversations";
import { Channel } from "../types";

const dm = (a: string, b: string, lastTime?: string, extra: Partial<Channel> = {}): Channel => ({
  id: "dm:" + [a, b].sort().join(":"), kind: "dm", name: [a, b].sort().join(" + "), description: "", agents: [a, b].sort(),
  messages: 1, last_sequence: 1, last_time: lastTime, unread: 0, targeted_unread: 0, ...extra,
});
const NOW = Date.parse("2026-12-10T12:00:00Z");
const hoursAgo = (hours: number) => new Date(NOW - hours * 3_600_000).toISOString();

test("a DM is the owner's own when the monitor's agent is a party", () => {
  const own = dm("monitor@alice", "dk2@stealth");
  assert.equal(isOwnDirect(own, "monitor@alice"), true);
  assert.equal(otherAgent(own, "monitor@alice"), "dk2@stealth");
  assert.equal(isOwnDirect(dm("a@alice", "b@alice"), "monitor@alice"), false);
  assert.equal(isOwnDirect(own, ""), false, "a read-only monitor has no own DMs");
  assert.equal(isOwnDirect({ ...own, kind: "group" }, "monitor@alice"), false);
});

test("splitDirects separates own and agent DMs, newest first, and cuts the agent ones at 24 hours", () => {
  const channels = [
    dm("monitor@alice", "old@x", hoursAgo(50)),
    dm("a@x", "b@x", hoursAgo(23)),
    dm("z@x", "y@x", hoursAgo(24)), // exactly 24 hours: no longer recent
    dm("monitor@alice", "new@x", hoursAgo(1)),
    dm("c@x", "d@x", hoursAgo(25)),
    dm("e@x", "f@x", hoursAgo(2)),
    dm("g@x", "h@x"), // no time known: not recent
    { ...dm("x@x", "y@x"), kind: "group" as const },
  ];
  const result = splitDirects(channels, "monitor@alice", NOW);
  assert.deepEqual(result.own.map((c) => c.id), ["dm:monitor@alice:new@x", "dm:monitor@alice:old@x"]);
  assert.deepEqual(result.agents.map((c) => c.id), ["dm:e@x:f@x", "dm:a@x:b@x", "dm:y@x:z@x", "dm:c@x:d@x", "dm:g@x:h@x"]);
  assert.deepEqual(result.recentAgents.map((c) => c.id), ["dm:e@x:f@x", "dm:a@x:b@x"]);
  assert.equal(RECENT_CONVERSATION_MS, 86_400_000);
});

test("a read-only monitor lists every DM as an agent conversation", () => {
  const result = splitDirects([dm("a@x", "b@x", hoursAgo(1))], "", NOW);
  assert.equal(result.own.length, 0);
  assert.equal(result.agents.length, 1);
});

test("byActivity falls back to the sequence without times", () => {
  const older = dm("a@x", "b@x", undefined, { last_sequence: 3 });
  const newer = dm("c@x", "d@x", undefined, { last_sequence: 9 });
  assert.deepEqual([older, newer].sort(byActivity), [newer, older]);
});

test("an agent conversation shows bare names, and owners only when both sides share a name", () => {
  assert.deepEqual(conversationSides(["dk2@gentoobox", "dk2-worker@xps15"]), { prefix: "", sides: ["dk2", "dk2-worker"] });
  assert.deepEqual(conversationSides(["dk2@gentoobox", "dk2@stealth"]), { prefix: "dk2: ", sides: ["gentoobox", "stealth"] });
});

test("a name gets its owner only when two known agents share it", () => {
  const ambiguous = ambiguousNames(["dk2@stealth", "dk2@gentoobox", "dk2-worker@xps15", "watcher@x", "watcher@x"]);
  assert.deepEqual([...ambiguous], ["dk2"]);
  assert.equal(displayName("dk2@stealth", ambiguous), "dk2 · stealth");
  assert.equal(displayName("dk2-worker@xps15", ambiguous), "dk2-worker");
});
