import assert from "node:assert/strict";
import { test } from "node:test";
import { composerNote, conversationSubtitle, describeConnection, describePending, describeVersions, statusBarText } from "../statusText";

test("describeConnection tells a closed event stream from a bus that is down", () => {
  assert.deepEqual(describeConnection(true, { bus: "live" }), { ok: true, text: "live" });
  assert.deepEqual(describeConnection(true, undefined), { ok: true, text: "live" });
  assert.deepEqual(describeConnection(true, { bus: "reconnecting" }), { ok: false, text: "bus disconnected, reconnecting" });
  assert.deepEqual(describeConnection(false, { bus: "live" }), { ok: false, text: "reconnecting" });
  assert.deepEqual(describeConnection(false, { bus: "reconnecting" }), { ok: false, text: "reconnecting" });
});

test("composerNote says who sends, or why nobody can", () => {
  const status = { agent: "monitor@bob", can_send: true, note: "" };
  assert.equal(composerNote(status, true), "Sending as monitor@bob");
  assert.equal(composerNote(status, false), "Read-only: this conversation is between other agents.");
  assert.equal(composerNote({ ...status, can_send: false, note: "started without --agent" }, true), "started without --agent");
  assert.equal(composerNote({ ...status, can_send: false }, true), "Read-only: the monitor has no identity.");
});

test("statusBarText is empty when all is well and there is no mail", () => {
  const live = { ok: true, text: "live" };
  const down = { ok: false, text: "reconnecting" };
  assert.equal(statusBarText(live, 0, 0), "");
  assert.equal(statusBarText(live, 3, 0), "$(mail) 3");
  assert.equal(statusBarText(down, 0, 0), "$(debug-disconnect) Agent Bus: reconnecting");
  assert.equal(statusBarText(down, 2, 1), "$(debug-disconnect) Agent Bus: reconnecting  $(mail) 2  $(person-add) 1");
});

test("describePending counts the agents waiting for approval, and says nothing for none or an older monitor", () => {
  assert.equal(describePending({ pending_enrollments: 1 }), "1 pending enrollment");
  assert.equal(describePending({ pending_enrollments: 3 }), "3 pending enrollments");
  assert.equal(describePending({ pending_enrollments: 0 }), "");
  assert.equal(describePending({}), "");
  assert.equal(describePending(undefined), "");
});

test("describeVersions names the extension and the monitor it talks to", () => {
  assert.equal(describeVersions("0.1.0", { version: "0.3.3 (81c25a6)" }), "extension 0.1.0 · bus-monitor 0.3.3 (81c25a6)");
  assert.equal(describeVersions("0.1.0", {}), "extension 0.1.0");
  assert.equal(describeVersions("0.1.0", undefined), "extension 0.1.0");
});

test("conversationSubtitle gives a partner's state, or the description and the members", () => {
  assert.equal(conversationSubtitle("", 0, "working since 14:05"), "working since 14:05");
  assert.equal(conversationSubtitle("Operations", 3, undefined), "Operations · 3 members");
  assert.equal(conversationSubtitle("", 2, undefined), "2 members");
  assert.equal(conversationSubtitle("", 1, undefined), "1 member");
  assert.equal(conversationSubtitle("Operations", 0, undefined), "Operations");
  assert.equal(conversationSubtitle("", 0, undefined), "");
});
