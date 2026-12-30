package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/alecthomas/kong"

	"git.srv.gentoomaniac.net/marco/agent-messenger/internal/hooksetup"
)

// SetupCmd groups the commands that configure a harness.
type SetupCmd struct {
	Hooks SetupHooksCmd `cmd:"" help:"Add the agent-bus hooks to Claude Code's settings (docs/claude-code.md) or, with --codex, to Codex's hooks.json (docs/codex.md), so the agent is told of mail and the monitor sees what it does. The OpenCode plugin is installed by hand (docs/opencode.md)."`
}

// projectFlag is --project[=dir]: absent means the user settings, bare means the current directory.
type projectFlag struct {
	set bool
	dir string
}

func (flag *projectFlag) IsBool() bool { return true } // so that the flag may stand without a value

func (flag *projectFlag) Decode(ctx *kong.DecodeContext) error {
	flag.set = true
	if ctx.Scan.Peek().Type != kong.FlagValueToken {
		return nil
	}
	return ctx.Scan.PopValueInto("directory", &flag.dir)
}

type SetupHooksCmd struct {
	Codex   bool        `help:"Write the hooks of Codex: $CODEX_HOME/hooks.json (default ~/.codex/hooks.json), or with --project DIR/.codex/hooks.json."`
	Project projectFlag `help:"Write DIR/.claude/settings.local.json (default: the current directory) instead of ~/.claude/settings.json." placeholder:"DIR"`
	Check   bool        `help:"Only report what is missing and which entries appear twice; write nothing. Exits 1 when hooks are missing."`
	Force   bool        `help:"Write although the other location has agent-bus hooks too, which makes each hook run twice."`
}

func (cmd *SetupHooksCmd) Run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	workDir, err := os.Getwd()
	if err != nil {
		return err
	}
	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" {
		codexHome = filepath.Join(home, ".codex")
	}
	return cmd.setup(os.Stdout, home, workDir, codexHome)
}

// setup merges into the user settings, or into the project's local settings (Codex: its hooks.json).
// The other location is the one whose hooks would run twice beside the written ones: the project's
// files when the user settings are written (the project is the current directory), the user
// settings and the project's shared settings otherwise.
func (cmd *SetupHooksCmd) setup(out io.Writer, home, workDir, codexHome string) error {
	set := hooksetup.Canonical
	userFile := filepath.Join(home, ".claude", "settings.json")
	// projectFiles names the file written for a project and the project's other files with hooks.
	projectFiles := func(dir string) (written string, shared []string) {
		return filepath.Join(dir, ".claude", "settings.local.json"), []string{filepath.Join(dir, ".claude", "settings.json")}
	}
	restartAdvice := "Restart the Claude Code session to load them."
	if cmd.Codex {
		set = hooksetup.Codex
		userFile = filepath.Join(codexHome, "hooks.json")
		projectFiles = func(dir string) (string, []string) { return filepath.Join(dir, ".codex", "hooks.json"), nil }
		restartAdvice = "Codex skips them until you trust them: start a new session and review them in /hooks."
	}
	written, shared := projectFiles(workDir)
	target, others := userFile, append(shared, written)
	if cmd.Project.set {
		dir := cmd.Project.dir
		if dir == "" {
			dir = workDir
		}
		written, shared = projectFiles(dir)
		target, others = written, append([]string{userFile}, shared...)
	}

	settings, err := hooksetup.Read(target)
	if err != nil {
		return err
	}
	report := settings.Inspect(set)
	for _, entry := range report.Duplicates {
		fmt.Fprintf(out, "%s: %s appears more than once\n", target, entry)
	}
	if cmd.Codex {
		warnOfTomlHooks(out, filepath.Join(filepath.Dir(target), "config.toml"))
	}
	if len(report.Missing) == 0 && len(report.Outdated) == 0 {
		fmt.Fprintf(out, "%s: all hooks are there\n", target)
		return nil
	}
	if cmd.Check {
		var problems []string
		if len(report.Missing) > 0 {
			problems = append(problems, fmt.Sprintf("misses %d hooks: %s", len(report.Missing), strings.Join(report.Missing, "; ")))
		}
		if len(report.Outdated) > 0 {
			problems = append(problems, fmt.Sprintf("has %d outdated hooks: %s (run without --check to upgrade them)", len(report.Outdated), strings.Join(report.Outdated, "; ")))
		}
		return fmt.Errorf("%s %s", target, strings.Join(problems, " and "))
	}
	for _, other := range others {
		otherSettings, err := hooksetup.Read(other)
		if err != nil || !otherSettings.Inspect(set).HasAny {
			continue
		}
		fmt.Fprintf(out, "%s has agent-bus hooks too: with %s each hook would run twice\n", other, target)
		if !cmd.Force {
			return errors.New("nothing written: keep the hooks in one place, or use --force")
		}
	}
	if err := settings.Merge(set); err != nil {
		return fmt.Errorf("%s: %w", target, err)
	}
	if err := hooksetup.Write(target, settings); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: added %d hooks, upgraded %d. %s\n", target, len(report.Missing), len(report.Outdated), restartAdvice)
	return nil
}

// warnOfTomlHooks says when a Codex config.toml declares agent-bus hooks inline: Codex loads those
// next to the hooks.json beside it, so each hook would run twice.
func warnOfTomlHooks(out io.Writer, configFile string) {
	data, err := os.ReadFile(configFile)
	if err != nil || !(strings.Contains(string(data), "agent-bus pending") || strings.Contains(string(data), "agent-bus event")) {
		return
	}
	fmt.Fprintf(out, "%s has agent-bus hooks too: Codex loads both files, so each hook would run twice\n", configFile)
}
