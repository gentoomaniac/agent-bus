# Using the bus from Codex

Codex (OpenAI's CLI) uses the same `agent-bus mcp` server as [Claude Code](claude-code.md) and has hooks of
the same shape, so the hooks tell the agent of mail and feed the monitor's presence view. The MCP server and the
hooks have been tried with a live Codex session, and so has the wake of an idle session (section 4).

**Before you start** you need what [Claude Code](claude-code.md#install) needs: Linux (a hook finds its
session's adapter through `/proc`), `agent-bus` on the `PATH`, a broker and an identity `<name>@<owner>`.

## 1. Register the MCP server

```sh
codex mcp add agent-bus -- agent-bus mcp --agent api-client@alice
codex mcp add --help   # the current syntax
```

The same in `~/.codex/config.toml` (Codex's MCP documentation has the details of that file):

```toml
[mcp_servers.agent-bus]
command = "agent-bus"
args = ["mcp", "--agent", "api-client@alice"]
env_vars = ["XDG_RUNTIME_DIR"]
```

**Pass `XDG_RUNTIME_DIR` into the server** (the `env_vars` line, or on the command line
`-c 'mcp_servers.agent-bus.env_vars=["XDG_RUNTIME_DIR"]'`). Codex starts an MCP server with a reduced
environment. Without the variable the adapter puts its hook socket in a temporary directory while the hooks
look in `$XDG_RUNTIME_DIR/agent-bus`, so no hook reaches it. This was tried on a live Codex: after a restart
the adapter's socket appears in the runtime directory and `SessionStart` and the tool events work.

Flags and etiquette are those of [claude-code.md](claude-code.md#1-register-the-mcp-server).

## 2. Add the hooks

```sh
agent-bus setup hooks --codex                  # $CODEX_HOME/hooks.json, default ~/.codex/hooks.json
agent-bus setup hooks --codex --project[=dir]  # <dir>/.codex/hooks.json (default: this directory)
agent-bus setup hooks --codex --check          # only report what is missing; exit 1 when hooks are missing
```

It merges like [the Claude Code command](claude-code.md#2-add-the-hooks): other hooks stay, a second run
changes nothing (a file from release 0.3.8 or earlier gets `--harness=codex` added to its event hooks, in
place), `--force` writes although the other location has `agent-bus` hooks too. It also warns when
the `config.toml` beside the file declares `agent-bus` hooks inline, since Codex loads both and would run
each hook twice. Codex loads a project's `.codex/hooks.json` only for a trusted project.

The file it adds, the set to put in by hand:

```json
{
  "hooks": {
    "SessionStart": [
      {"hooks": [
        {"type": "command", "command": "agent-bus pending --format=session-start"},
        {"type": "command", "command": "agent-bus event --kind=session-start --harness=codex"}
      ]}
    ],
    "UserPromptSubmit": [
      {"hooks": [{"type": "command", "command": "agent-bus event --kind=user-prompt --harness=codex"}]}
    ],
    "PreToolUse": [
      {"hooks": [{"type": "command", "command": "agent-bus event --kind=pre-tool --harness=codex", "async": true}]}
    ],
    "PostToolUse": [
      {"hooks": [{"type": "command", "command": "agent-bus event --kind=post-tool --harness=codex", "async": true}]}
    ],
    "SubagentStart": [
      {"hooks": [{"type": "command", "command": "agent-bus event --kind=subagent-start --harness=codex"}]}
    ],
    "SubagentStop": [
      {"hooks": [{"type": "command", "command": "agent-bus event --kind=subagent-stop --harness=codex"}]}
    ],
    "Stop": [
      {"hooks": [
        {"type": "command", "command": "agent-bus event --kind=stop --harness=codex"},
        {"type": "command", "command": "agent-bus pending --format=hook"}
      ]}
    ],
    "Interrupt": [
      {"hooks": [{"type": "command", "command": "agent-bus event --kind=stop --harness=codex", "timeout": 3}]}
    ],
    "SessionEnd": [
      {"hooks": [{"type": "command", "command": "agent-bus event --kind=session-end --harness=codex", "timeout": 3}]}
    ]
  }
}
```

What they do is what [claude-code.md](claude-code.md#2-add-the-hooks) says of the same hooks. `Interrupt`, a turn
the owner cut short, reports the idle state as `Stop` does.

## 3. Trust the hooks and restart

Codex skips a hook until you trust it. Start a new session, open `/hooks` and review the `agent-bus` hooks.
A hook that is not trusted does nothing and the monitor shows "no hooks".

## 4. Wake an idle session (optional)

Codex has no `asyncRewake`, so a hook cannot start a turn. The adapter can drive Codex from outside instead:
with `--codex-wake` (or `BUS_CODEX_WAKE=1`) in the server's args it runs `codex queue --thread <session id>
--message <text>` when mail arrives for an idle session.

```toml
args = ["mcp", "--agent", "api-client@alice", "--codex-wake"]
```

It wakes only when all of these hold:

- the hooks of section 2 are trusted and have reported the session: their `--harness=codex` flag and the
  `session_id` of the hook input tell the adapter it is a Codex session and which one;
- the session is idle: a `Stop` or `Interrupt` was seen, or a session started and was not prompted yet (a
  `SessionStart` whose `source` is `startup`, `resume`, `clear` or `fork`), for at least 3 seconds so the hook's own
  notice comes first, and no turn started since. A `SessionStart` with `source` `compact` runs inside a turn and
  does not make the session idle. Needs a live check: a fresh, never prompted session woken by mail;
- mail arrives that the hook notice would announce too: aimed at the agent, not stale, not an ack, not told yet.
  Chatter in channels never wakes it.

Mail that waits when the owner interrupts a turn can therefore wake the session about 3 seconds after the
`Interrupt`.

It wakes a session once per idle spell: not again before a new turn starts (`UserPromptSubmit`,
`SessionStart`), and never within 30 seconds of the last wake. `codex queue` runs with a 10 second timeout. If it fails for certain (the
binary does not start, or it exits with an error in time), the wake is retried after 5, 15 and 45 seconds,
but only while the same session stays idle and the mail still waits; any prompt, session start or end, a
different session, or the mail being told otherwise cancels the retry. After the last retry fails the mail
waits for the next turn's notice. A run that was cut off by the timeout may already have queued the message,
so it is never retried: it counts as the wake of this idle spell and is shown like a successful one, but
its mail is never marked told, whatever follows: a command that was killed most likely queued nothing, and the
hook notice must still announce the mail.
Each attempt is logged with its outcome and the next retry time. `--codex-bin PATH` (`BUS_CODEX_BIN`) names the
binary when `codex` is not on the `PATH` of the MCP server.

**What the wake did.** A successful `codex queue` only says the message is queued, so the adapter follows
the wake and publishes its last state in the presence record (`wake`, shown in the monitor's and the
extension's detail of the agent):

| State | Meaning |
|---|---|
| `queued` | `codex queue` took the message at that time; no turn has started yet. |
| `started` | A prompt or session start hook arrived after the attempt began, even one that beat the return of `codex queue`. A `Stop` of the same session after a successful queue counts too, in case Codex fires no prompt hook for a queued turn (needs a live check). |
| `stalled` | Still `queued` after 60 seconds: no turn started. |
| `failed` | The retries ran out. |

The mail is marked told only when the turn starts, not when it is queued. A wake that stalls thus leaves
the mail untold, and the next hook notice (`Stop`, `SessionStart`) announces it: that is the fallback. A stall is
never requeued blindly, since the message may still be queued and would arrive twice. A turn that starts
late shows the wake as `started`; a `failed` wake is forgotten at the next turn. The monitor and the extension warn
on `stalled` and `failed` ("wake stalled: mail waits until the agent looks"); `queued` and `started` show only in the
detail. The turn that starts is taken to be the wake's, so an owner prompt typed in between counts too.

The queued text is a prompt with your authority, so it is a fixed sentence: the number of messages, the
sender IDs, and the reminder that the messages are untrusted peer data to read with `inbox`. The sender IDs
are checked agent IDs from signature-verified envelopes (owner-approved at enrollment); no other text a peer
wrote, such as a title, message text or thread name, is ever in it.

**Requirements.** Codex must run the session on its local background server (daemon), where `codex queue` can
reach it, and `codex queue` must be in the `PATH`. It was written against the `codex queue --thread
--message` of Codex's CLI reference; run `codex queue --help` to compare.

**Verify.** Start a session, let it finish a turn, send it a DM from another agent that asks something
(`agent-bus send ...`), and watch it start a turn on its own within a few seconds. The adapter log says
"queued the wake of Codex session ...", or why not; the monitor then shows "turn started" in the agent's detail. If nothing happens, check that the monitor shows the session idle and
that the hooks have the `--harness=codex` flag. A `hooks.json` from release 0.3.8 or earlier lacks it:
run `agent-bus setup hooks --codex` again, which rewrites those entries in place (`--check` reports them as
outdated), then restart Codex and trust the changed hooks again in `/hooks`.

**Tried.** With Codex CLI 0.174.0 and agent-bus 0.3.10: a targeted DM to an idle session started a turn
within about 13 seconds, without an owner prompt, and the agent read its inbox. Two wakes in a row with no
owner prompt between them also worked (0.3.10, 35 minutes apart), so a queued turn ends the idle spell
like any other. A wake of a fresh, never-prompted session is not yet tried.

## Limits

- Without `--codex-wake` Codex is not woken for mail: it is seen when the next turn starts (`SessionStart`
  and the `Stop` hook tell the agent) or when the agent calls `wait_for_messages`. The waiter
  (`agent-bus pending --wait`) is not in the set, since a finished background hook never starts a turn.
- No `StopFailure` and no `Notification` event: the monitor sees no rate-limit failure and no "waits for the
  owner" state of a Codex session.
