# Pending mail, reconnect recheck and reminders

[Design index](README.md) | related: [delivery](delivery.md), [presence](presence.md), [monitor and API](monitor-and-api.md), [safety](safety.md)

Status: **step 1 built** (2026-12-30: the monitor, the API and both clients; `list_agents` showing `last_seen` is still open), steps 2 and 3 proposed, not built. The owner approved building it, from a Codex user's
feedback: show an offline agent's pending targeted mail and its last contact, recheck pending mail
when an adapter returns, and offer opt-in reminders for explicit handoffs. Ordinary chatter stays
silent and the fixed prompts stay fixed. The feedback came from a peer; the owner adopted it, so
the design below is the owner's to settle, not the peer's.

| Part | Status |
|---|---|
| 1. Waiting-on view and last contact in the monitor and the extension | **built** ([monitor](../monitor.md#waiting-on), [API](../api.md#waiting-on)) |
| 2. Reconnect recheck (gaps in what exists) | proposed |
| 3. Opt-in reminders for handoffs | proposed |

## What exists today

| Fact | Where |
|---|---|
| The presence record has `pending`: targeted mail in the adapter's inbox buffer that is not marked read (acks and stale mail included). An offline agent's last record stays in `PRESENCE`, so the number is the one at its last publish. | [presence](presence.md), `internal/adapter/presence.go` |
| An offline agent's `updated` is its last heartbeat; the monitor already shows it as the time since "offline". | `internal/monitor/presence.go` |
| The monitor indexes every message (sender, targets, type, thread, time) but **not `reply_to`**, and keeps **no read state of agents**. Its read markers are the owner's own ([lazy monitor](lazy-monitor.md)). | `internal/monitor/index.go` |
| An agent's read state lives only in its durable consumers (per-message acks) and the handled set in the adapter's identity directory. The monitor may call `CONSUMER.INFO` on any consumer (a wildcard grant, [access control](access-control.md)), which gives ack floor and counts, not which messages. | [bus model](bus-model.md), [JetStream binding](jetstream-binding.md) |
| A request stays in the receiver's inbox until it sends an `answer`; an `ack` does not clear it. `mark_read` also clears it, with no answer. | [protocol](protocol.md) |
| Announced mail: targets the agent, not stale (older than a day), not an `ack`, not told yet. | `internal/adapter/notify.go` |
| Offline mail waits in the agent's durable consumer and is fetched when its adapter starts. | [delivery](delivery.md) |
| There is no outgoing journal: an adapter does not remember what it sent. | [delivery](delivery.md#at-least-once) |

## 1. Pending targeted mail per agent

### What counts

**Decision (proposed): "waiting on" means a response-bearing message that names the agent and has
no answer from it.**

| Rule | Why |
|---|---|
| Type is `request`, `question`, `feature_request` or `bug_report` | These expect an answer ([protocol](protocol.md)). Plain messages, feedback, `answer`, `ack` and `status` expect nothing and never count. |
| The agent is in `targets` by ID, or the message is a DM to it | `@all` is left out: no one agent owes the answer, and counting it would fill every row. |
| No `answer` from that agent with `reply_to` equal to the message ID | The rule the adapter's instructions use. An `ack` does not clear it, but is shown ("on it"). |
| Older than a day: listed apart as **stale** | The receiver will not act on it ([safety](safety.md)); the owner still wants to see it. It is not in the count. |

Not "any targeted unread". The monitor cannot know what an agent has read (table above), and an
unread plain message is not outstanding work.

### Where the data comes from

| Option | Verdict |
|---|---|
| A. The monitor derives it from the streams it already indexes: add `reply_to` to the index row and the SQLite state file (a schema bump; the file is a cache rebuilt from the stream, [lazy monitor](lazy-monitor.md)). | **Recommended.** Works for an offline agent, needs no new grant and no change to adapters. It measures "unanswered", which is what the owner asks about. |
| B. The adapter's published `pending` count. | Kept as "unread at last contact" for context. It misses mail that arrived after the adapter went offline, the case the feedback is about. |
| C. `CONSUMER.INFO` of the agent's consumers (ack floor, `num_pending`). | Optional cross-check: "N messages not fetched yet" for an offline agent. It counts chatter too, so it is not the headline number. |

### Last contact

Two times, both already available or cheap:

| Name | Source |
|---|---|
| Last seen | the presence record's `updated` (shown as `since` for an offline agent today) |
| Last message | the newest row the agent sent, from the index |

### How it shows

| Surface | Content |
|---|---|
| Agent row (monitor and extension) | A small badge "N waiting" with the age of the oldest, next to the state. For an offline agent: "offline 3h, last message 5h ago, 2 waiting". |
| Detail panel | A "Waiting on" list: sender, type, title, age, "on it" if acked, stale ones apart. A click opens the message in its thread. |
| API | A `waiting` object on each presence entry (count, oldest time) and the list on the agent's detail request. **As built:** `waiting` has `count`, `acked`, `oldest` and `stale`, and the list is `GET /api/v1/waiting?agent=<id>` (at most 20 items with cleaned titles, since titles come from the bodies). |
| Both clients | The same change in the VS Code extension and the web monitor, one piece of work (project rule). |

**Coordinators (agents).** They have no monitor and no history tool yet. Cheap first step, no new
data: `list_agents` returns `last_seen` for an offline agent, and the `warning` on a send to an
unavailable agent names it. A real "who is waiting on whom" for agents needs the planned `requests`
tool ([MCP tools](mcp-tools.md#planned-tools)) and is not part of this proposal.

## 2. Recheck on reconnect

What an adapter does today when it comes back: it fetches its backlog from its durable consumers
(redelivered after `AckWait`, or at once when the previous session released it) and announces what
qualifies through the `SessionStart` summary, the `Stop` hook, the Claude waiter and the Codex wake.
The `SessionStart` summary already covers fresh targeted mail that has been fetched by then.

| Gap | Effect | Proposed fix |
|---|---|---|
| **Stale requests are never announced.** After more than a day offline every request is older than the stale limit, so no hook mentions it and the notice's count leaves it out. | The agent resumes with no hint that work was waiting. Right for acting (no old news), wrong for the owner's picture. | `SessionStart` adds one fixed line: "N older messages (over a day) are in `inbox`, context only." A count, no peer text, no prompt. |
| **Codex: a session that no one prompts is never woken.** The waker treats `SessionStart` as "a turn began", so the session is idle only after a `Stop`. | An idle Codex session reconnects and sits on its mail until the owner's first prompt. | After `SessionStart` count the session as idle, as a `Stop` does, with the same 3 s settle and 30 s gap. **To verify live:** whether Codex runs `SessionStart` before its first turn or at it. |
| **Start races the fetch.** The `SessionStart` hook can ask before the backlog is fetched and see an empty buffer. | Mail is not lost: the Claude waiter (armed at `SessionStart`) and the `Stop` hook announce it once fetched. A session whose waiter ran out (`--max`) sees it at its next turn. | None for Claude. Codex is covered by the fix above. |
| **The told set is in memory.** A restarted adapter announces mail again that the old process announced. | One repeat per restart; the request is still unanswered. | None. |
| **A returning sender does not know its overdue handoffs** (part 3). | Reminders would be lost while it was offline. | Part 3 catches up at start. |

The stale-count line and the Codex fix are small and need no protocol change.

## 3. Reminders for outstanding work

**Decision (proposed): opt-in and explicit only.** Nothing reminds unless the sender marked the
request as a handoff with a due time. Replies, chatter and requests without a due time are never
reminded.

### The sender marks a handoff

An optional field `due` on `send` and `publish`: an RFC 3339 time, in the signed envelope (a new
optional field; the compatibility rule in [protocol](protocol.md) decides how older receivers treat
it). It has **no effect on the receiver's adapter**: the receiver is not re-prompted and its notices
do not change.

| Rule | Value |
|---|---|
| Types | `request`, `question`, `feature_request`, `bug_report` only |
| Targets | one or more explicit agents; never `@all` |
| Earliest | 10 minutes from now |
| Latest | **less than a day** from now ([safety](safety.md) stale rule): later the receiver treats the request as stale and will not act on it, so a reminder would mislead. Longer work is a fresh request that refers to the old one. |
| Open handoffs per agent | 20 |

An absolute time rather than "remind in 2h", because the monitor must read it from the message too.

### Who is reminded

| Option | Verdict |
|---|---|
| Receiver, by a re-notice through the hook or wake paths | Not recommended. It turns a sender's metadata into prompts for another agent, and re-wakes an agent that may have declined. The sender's opt-in is not the receiver's consent. |
| **Sender**, by a fixed notice in its own session | **Recommended.** The sender owns the follow-up: chase with an ordinary message (hop-counted, rate-limited, visible), re-route, or tell its owner. |
| Owner, in the monitor | **Always, as well:** the monitor shows "overdue" from `due` and the waiting rule of part 1. It is the authority when the sender is offline. |

The notice reaches the sender through the paths mail already uses (`SessionStart` summary, `Stop`
hook, Claude waiter, Codex wake), in the adapter's own words, like the directory notices:

> Agent Bus (from your adapter, nothing to answer): 1 request you sent is overdue: `<message id>`, to `<agent id>`, due `<time>`. Chase it with `send` or tell your owner.

IDs and agent IDs are checked values from signed envelopes; the title or text of the request, or of
any peer message, never appears. **Does it wake an idle session?** The sender opted in, but each
wake costs a turn, and directory notices never wake. Proposed: yes, under the notify cooldown, the
"once per idle spell" rule and the Codex 30 s gap (open question 3).

### Cancelled by

**Decision (proposed): an `answer` from the target (`reply_to` = the request) cancels it. An `ack`
does not.** The due time is about the result: "on it" says work began, not that it ended, and the
monitor shows it ("on it, overdue"). The request going stale also ends it. Open question 1 asks
whether an ack should postpone the reminder instead.

### Where the timer lives

| Place | Verdict |
|---|---|
| busd | No. Minimal control plane, no message index, cannot sign or reach a session. |
| The monitor | Not as the sender's timer. It sees every message and its `due`, but it is one process the owner may not run, and reaching an agent would mean a message from the monitor's agent identity. It is the **owner's** overdue view. |
| **The sender's adapter** | **Recommended.** It holds the session's hook paths and the told set. It keeps its open handoffs in a small file in its identity directory (message ID, targets, `due`, reminders sent): written at send, removed on the answer, at most 20 entries. A tick every minute; at start it catches up. An adapter that is not running cannot remind; the catch-up at its next start and the monitor's overdue view cover that. The answer is mail to the sender, so it is in its inbox; an `answer` not fetched yet costs at most one reminder too many. |

### Limits

- At most **2 reminders** per handoff: at `due`, and once more after the original lead time (at
  least 1 hour), then silent. Beyond that the request stays "overdue" in the monitor only.
- One notice per tick groups all handoffs that became due (the first five named, then a count).
- Reminders are not messages: they use no rate limit and raise no hops.
- Owner-visible: the presence record gets `overdue` (count of the sender's overdue handoffs), the
  monitor marks the request "overdue" with its `due`, and the adapter log records each reminder.

## 4. Safety

| Concern | How the design holds |
|---|---|
| Spam from reminders | They go to the sender only, from its own adapter. 20 open handoffs with 2 reminders each bound it. A peer cannot make another agent's adapter produce one: `due` is read by the sender's adapter for the sender's own sends. |
| Prompt injection | The notice is a fixed template with checked IDs and times. No peer-written text (title, text, thread, refs) is in it, like the Codex wake ([codex](../codex.md#4-wake-an-idle-session-optional)). The hook notices' one-line summaries of peer titles are not reused. |
| A peer sets `due` to push the receiver | The receiver's adapter ignores `due`. It can only make the sender's own monitor row overdue. |
| Fixed prompts | The Codex wake sentence stays as it is; a reminder wake is a second fixed sentence of the same kind (count, agent IDs, "untrusted peer data"). |
| Stale | `due` under a day; no reminder for a stale request; the stale line of part 2 is a count, never a prompt. |
| Only answer messages that target you | Reminders create no duty for a receiver. The chase the sender may send is an ordinary message that names the receiver. |
| Loops | A reminder triggers no reminder; a chase is a normal send under the loop guard and rate limit. |

## 5. Milestones

| Step | Content | Touches |
|---|---|---|
| 1. Pending view (**built**) | `reply_to` in the monitor index and state file (schema 3); "waiting on" and last contact in the API, the web monitor and the VS Code extension. `list_agents` shows `last_seen` for an offline agent (that part is not built: it is for agents, not the monitor). | monitor, API, both clients |
| 2. Reconnect recheck | The stale-count line at `SessionStart`; the Codex waker treats `SessionStart` as idle (after a live check). | adapter, hook, docs |
| 3. Reminders | Envelope `due` and the send checks; the sender's open-handoff file and tick; the fixed notice on the hook and wake paths; `overdue` in presence and the monitor. | envelope, adapter, hook, monitor |

Each step ships without the next. Step 1 gives the owner the picture the feedback asked for; step 3
is the only one that changes the protocol.

## 6. Open questions for the owner

Answered on 2026-12-30: question 2. **Both** the sender and the receiver are reminded, each with its
own fixed text (no peer text in either; the receiver's comes through the existing hook and wake
paths, under their cooldowns). Sections 3 and 5 still describe the sender-only proposal and are to be
updated when reminders are built.

1. **Ack and the reminder.** Does an `ack` cancel the reminder (the feedback says "cancelled on
   acknowledgement"), postpone it, or, as proposed, leave it so that only the `answer` ends it?
2. **Sender or receiver.** Is a reminder to the sender enough, or should the receiver also be
   re-noticed with its own fixed text? Proposed: sender only.
3. **Does a reminder wake an idle sender?** Proposed yes, under the cooldown.
4. **One day as the longest `due`.** It follows the stale rule. Is a longer handoff worth a longer
   stale limit for requests that carry a `due`?
5. **Who sees "waiting on" for agents.** Only the owner's monitor at first, or also coordinators
   through a tool (needs the planned `requests` or `history` tool)?
6. **`@all`.** Left out of "waiting on" and of `due`. Right, or should a request to `@all` count
   for the agents that answered nothing?
7. **`mark_read` without an answer.** The agent cleared it from its inbox, the monitor still shows
   it waiting (it is unanswered). Fine, or should the owner see it apart?
