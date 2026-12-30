// Package hooksetup merges the agent-bus hooks into the hook files of Claude Code (settings files,
// docs/claude-code.md, "Add the hooks") and of Codex (hooks.json, docs/codex.md). Both keep them
// under the same "hooks" key; only the set of events differs. The OpenCode plugin is installed by
// hand (docs/opencode.md).
package hooksetup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Hook is one command hook as the settings of Claude Code and Codex hold it.
type Hook struct {
	Type        string `json:"type"`
	Command     string `json:"command"`
	Async       bool   `json:"async,omitempty"`
	AsyncRewake bool   `json:"asyncRewake,omitempty"`
	Timeout     int    `json:"timeout,omitempty"`
}

// Event is the hooks of one event, in the order they run.
type Event struct {
	Name  string
	Hooks []Hook
}

func command(text string) Hook { return Hook{Type: "command", Command: text} }

func background(text string) Hook { return Hook{Type: "command", Command: text, Async: true} }

// waiter is the idle waiter that wakes the session for mail; its timeout outlives the default.
var waiter = Hook{Type: "command", Command: "agent-bus pending --wait", Async: true, AsyncRewake: true, Timeout: 86400}

// Canonical is the full hook set: the delivery hooks and the presence hooks. docs/claude-code.md
// section 3 shows the same set, and a test keeps the two equal.
var Canonical = []Event{
	{"SessionStart", []Hook{command("agent-bus pending --format=session-start"), command("agent-bus event --kind=session-start"), waiter}},
	{"UserPromptSubmit", []Hook{command("agent-bus event --kind=user-prompt")}},
	{"PreToolUse", []Hook{background("agent-bus event --kind=pre-tool")}},
	{"PostToolUse", []Hook{background("agent-bus event --kind=post-tool")}},
	{"SubagentStart", []Hook{command("agent-bus event --kind=subagent-start")}},
	{"SubagentStop", []Hook{command("agent-bus event --kind=subagent-stop")}},
	{"Stop", []Hook{command("agent-bus event --kind=stop"), command("agent-bus pending --format=hook"), waiter}},
	{"StopFailure", []Hook{command("agent-bus event --kind=stop-failure")}},
	{"Notification", []Hook{command("agent-bus event --kind=notification")}},
	{"SessionEnd", []Hook{command("agent-bus event --kind=session-end")}},
}

// Codex is the hook set for Codex (docs/codex.md; a test keeps the two equal). Its event hooks name
// the harness, so the adapter knows the session id they carry is a Codex one (agent-bus mcp
// --codex-wake). Codex has no asyncRewake, so no hook can wake an idle session: there is no waiter,
// and mail is seen at the next turn. It has no StopFailure and no Notification event. Interrupt, a turn cut short, says "idle"
// like Stop; it and SessionEnd allow a timeout of 1 to 3 seconds only, so they get the longest.
var Codex = []Event{
	{"SessionStart", []Hook{command("agent-bus pending --format=session-start"), command("agent-bus event --kind=session-start --harness=codex")}},
	{"UserPromptSubmit", []Hook{command("agent-bus event --kind=user-prompt --harness=codex")}},
	{"PreToolUse", []Hook{background("agent-bus event --kind=pre-tool --harness=codex")}},
	{"PostToolUse", []Hook{background("agent-bus event --kind=post-tool --harness=codex")}},
	{"SubagentStart", []Hook{command("agent-bus event --kind=subagent-start --harness=codex")}},
	{"SubagentStop", []Hook{command("agent-bus event --kind=subagent-stop --harness=codex")}},
	{"Stop", []Hook{command("agent-bus event --kind=stop --harness=codex"), command("agent-bus pending --format=hook")}},
	{"Interrupt", []Hook{{Type: "command", Command: "agent-bus event --kind=stop --harness=codex", Timeout: 3}}},
	{"SessionEnd", []Hook{{Type: "command", Command: "agent-bus event --kind=session-end --harness=codex", Timeout: 3}}},
}

// arguments is a command without the path of the binary, so that "/usr/bin/agent-bus pending
// --wait" counts as the entry "agent-bus pending --wait". It is empty for a command that is not an
// agent-bus hook.
func arguments(command string) string {
	fields := strings.Fields(command)
	if len(fields) < 2 || filepath.Base(fields[0]) != "agent-bus" || (fields[1] != "pending" && fields[1] != "event") {
		return ""
	}
	return strings.Join(fields[1:], " ")
}

// signature is what makes two commands the same hook: the arguments without --harness=..., so that
// a hooks.json written before the flag existed is the same hook as the one with it.
func signature(command string) string {
	var kept []string
	for _, field := range strings.Fields(arguments(command)) {
		if !strings.HasPrefix(field, "--harness=") {
			kept = append(kept, field)
		}
	}
	return strings.Join(kept, " ")
}

// harnessFlag is the --harness=... argument of a command, or "".
func harnessFlag(command string) string {
	for _, field := range strings.Fields(arguments(command)) {
		if strings.HasPrefix(field, "--harness=") {
			return field
		}
	}
	return ""
}

// outdated says that an entry is the hook but lacks the harness flag the set's command has. That
// flag is all an upgrade adds: the rest of the entry, such as the path of the binary, stays.
func outdated(entry, canonical string) bool {
	return harnessFlag(entry) == "" && harnessFlag(canonical) != ""
}

// Settings is a settings file as read, with every key it holds.
type Settings map[string]any

// Read loads a settings file. A missing file is empty settings; one that is not a JSON object is an
// error, since writing over it would lose the owner's settings.
func Read(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return nil, err
	}
	settings := Settings{}
	if strings.TrimSpace(string(data)) == "" {
		return settings, nil
	}
	// UseNumber keeps a large integer of the owner's settings as it is written.
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	if err := decoder.Decode(&settings); err != nil {
		return nil, fmt.Errorf("%s is not a JSON object: %w", path, err)
	}
	return settings, nil
}

// entries calls visit with the fields of each hook entry of an event.
func (settings Settings) entries(event string, visit func(fields map[string]any, command string)) {
	hooks, _ := settings["hooks"].(map[string]any)
	groups, _ := hooks[event].([]any)
	for _, group := range groups {
		groupFields, _ := group.(map[string]any)
		entries, _ := groupFields["hooks"].([]any)
		for _, entry := range entries {
			entryFields, _ := entry.(map[string]any)
			text, _ := entryFields["command"].(string)
			visit(entryFields, text)
		}
	}
}

// found counts the agent-bus hooks of an event by signature.
func (settings Settings) found(event string) map[string]int {
	counts := map[string]int{}
	settings.entries(event, func(_ map[string]any, command string) {
		if sig := signature(command); sig != "" {
			counts[sig]++
		}
	})
	return counts
}

// Report says what a settings file has of a hook set.
type Report struct {
	Missing    []string // "Event: command"
	Outdated   []string // entries that are the hook without the harness flag the set has; Merge rewrites them
	Duplicates []string // entries of the set that an event has more than once
	HasAny     bool     // any agent-bus hook at all
}

// Inspect compares the settings with a hook set.
func (settings Settings) Inspect(set []Event) Report {
	var report Report
	for _, event := range set {
		counts := settings.found(event.Name)
		for _, hook := range event.Hooks {
			switch n := counts[signature(hook.Command)]; {
			case n == 0:
				report.Missing = append(report.Missing, event.Name+": "+hook.Command)
			case n > 1:
				report.Duplicates = append(report.Duplicates, event.Name+": "+hook.Command)
			}
			settings.entries(event.Name, func(_ map[string]any, command string) {
				if signature(command) == signature(hook.Command) && outdated(command, hook.Command) {
					report.Outdated = append(report.Outdated, event.Name+": "+command)
				}
			})
		}
		report.HasAny = report.HasAny || len(counts) > 0
	}
	return report
}

// Merge adds the missing hooks of a set, per event as one new matcher group at the end, and rewrites
// the outdated ones in place. Everything else in the settings stays as it is. It refuses settings whose hooks have another shape than
// the harnesses', since replacing them would lose the owner's.
func (settings Settings) Merge(set []Event) error {
	hooks := map[string]any{}
	if existing, present := settings["hooks"]; present {
		var ok bool
		if hooks, ok = existing.(map[string]any); !ok {
			return errors.New(`"hooks" is not an object`)
		}
	}
	for _, event := range set {
		if groups, present := hooks[event.Name]; present {
			if _, ok := groups.([]any); !ok {
				return fmt.Errorf("hooks.%s is not an array", event.Name)
			}
		}
	}
	for _, event := range set {
		for _, hook := range event.Hooks {
			settings.entries(event.Name, func(fields map[string]any, command string) {
				if signature(command) == signature(hook.Command) && outdated(command, hook.Command) {
					fields["command"] = command + " " + harnessFlag(hook.Command)
				}
			})
		}
		counts := settings.found(event.Name)
		var missing []any
		for _, hook := range event.Hooks {
			if counts[signature(hook.Command)] == 0 {
				missing = append(missing, asMap(hook))
			}
		}
		if len(missing) == 0 {
			continue
		}
		groups, _ := hooks[event.Name].([]any)
		hooks[event.Name] = append(groups, map[string]any{"hooks": missing})
	}
	settings["hooks"] = hooks
	return nil
}

// asMap is the hook as a decoded settings file would hold it, so that the settings read the same
// before and after they are written.
func asMap(hook Hook) map[string]any {
	data, _ := json.Marshal(hook) // plain fields cannot fail
	var fields map[string]any
	json.Unmarshal(data, &fields)
	return fields
}

// Write saves the settings atomically: a temporary file in the same directory, renamed over the
// old one, which keeps its mode. A symbolic link (a dotfile manager's) is followed, so it stays a
// link. Missing directories are created. The file is rewritten formatted, with sorted keys.
func Write(path string, settings Settings) error {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	var data strings.Builder
	encoder := json.NewEncoder(&data) // writes the newline itself
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false) // "a && b" stays readable
	if err := encoder.Encode(settings); err != nil {
		return err
	}
	mode := fs.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.WriteString(data.String()); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Chmod(mode); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
