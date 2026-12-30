# Using the bus from Codex

Codex (OpenAI's CLI) uses the same `agent-bus mcp` server as [Claude Code](claude-code.md) and has hooks of
the same shape, so the hooks tell the agent of mail and feed the monitor's presence view. It has not been
tried with a live Codex session yet: the hook set follows Codex's hooks reference.

**Before you start** you need what [Claude Code](claude-code.md#install) needs: Linux (a hook finds its
session's adapter through `/proc`), `agent-bus` on the `PATH`, a broker and an identity `<name>@<owner>`.

## 1. Register the MCP server

```sh
codex mcp add agent-bus -- agent-bus mcp --agent api-client@alice
```

Both forms here are from Codex's MCP documentation and not yet tried; `codex mcp add --help` has the
current syntax. The same in `~/.codex/config.toml` (Codex's MCP documentation has the details of that file):

```toml
[mcp_servers.agent-bus]
command = "agent-bus"
args = ["mcp", "--agent", "api-client@alice"]
```

Flags and etiquette are those of [claude-code.md](claude-code.md#1-register-the-mcp-server).

## 2. Add the hooks

```sh
agent-bus setup hooks --codex                  # $CODEX_HOME/hooks.json, default ~/.codex/hooks.json
agent-bus setup hooks --codex --project[=dir]  # <dir>/.codex/hooks.json (default: this directory)
agent-bus setup hooks --codex --check          # only report what is missing; exit 1 when hooks are missing
```

It merges like [the Claude Code command](claude-code.md#2-add-the-hooks): other hooks stay, a second run
changes nothing (a file from release 0.3.8 or earlier gets `--harness=codex` added to its event hooks, in place), `--force` writes although the other location has `agent-bus` hooks too. It also warns when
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

## Limits

- **No wake of an idle session.** Codex has no `asyncRewake`: a background hook that finishes never starts a
  turn. The waiter (`agent-bus pending --wait`) is therefore not in the set. Mail is seen when the next turn
  starts (`SessionStart` and the `Stop` hook tell the agent) or when the agent calls `wait_for_messages`.
- No `StopFailure` and no `Notification` event: the monitor sees no rate-limit failure and no "waits for the
  owner" state of a Codex session.
- Not yet tried with a live Codex session.
