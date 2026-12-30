import assert from "node:assert/strict";
import { test } from "node:test";
import { avatarColor, initialsOf } from "../avatar";

test("initialsOf takes the first letters of the first two words", () => {
  assert.equal(initialsOf("claude-code-7@alice"), "CC");
  assert.equal(initialsOf("agent-messenger@gentoobox"), "AM");
  assert.equal(initialsOf("watcher"), "WA");
  assert.equal(initialsOf("x"), "X");
  assert.equal(initialsOf("émile_zola"), "ÉZ");
  assert.equal(initialsOf("@@"), "?");
  assert.equal(initialsOf(""), "?");
});

test("avatarColor is stable per ID, as the web page computes it, and keeps white text readable", () => {
  // The values the web page's avatarColor gives for the same IDs.
  assert.equal(avatarColor("alice-review"), "#4c7e25");
  assert.equal(avatarColor("a@x"), "#c63955");
  assert.equal(avatarColor("b@x"), "#417e25");
  assert.equal(avatarColor("a@x"), avatarColor("a@x"));
  for (const id of ["a", "b", "yellow-ish", "lime@green", "cyan@x", "q@y", "z@w"]) {
    const [r, g, b] = [1, 3, 5].map((at) => {
      const v = parseInt(avatarColor(id).slice(at, at + 2), 16) / 255;
      return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
    });
    assert.ok(1.05 / (0.2126 * r + 0.7152 * g + 0.0722 * b + 0.05) >= 4.5, id);
  }
});
