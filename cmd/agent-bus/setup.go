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
	Hooks SetupHooksCmd `cmd:"" help:"Add the agent-bus hooks to Claude Code's settings, so the agent is told of mail and the monitor sees what it does (docs/claude-code.md). Only Claude Code: the OpenCode plugin is installed by hand (docs/opencode.md)."`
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
	return cmd.setup(os.Stdout, home, workDir)
}

// setup merges into the user settings, or into the project's local settings. The other location
// is the one whose hooks would run twice beside the written ones: the project's files when the user
// settings are written (the project is the current directory), the user settings and the project's
// shared settings otherwise.
func (cmd *SetupHooksCmd) setup(out io.Writer, home, workDir string) error {
	userFile := filepath.Join(home, ".claude", "settings.json")
	projectFiles := func(dir string) []string {
		return []string{filepath.Join(dir, ".claude", "settings.json"), filepath.Join(dir, ".claude", "settings.local.json")}
	}
	target, others := userFile, projectFiles(workDir)
	if cmd.Project.set {
		dir := cmd.Project.dir
		if dir == "" {
			dir = workDir
		}
		files := projectFiles(dir)
		target, others = files[1], []string{userFile, files[0]}
	}

	settings, err := hooksetup.Read(target)
	if err != nil {
		return err
	}
	report := settings.Inspect(hooksetup.Canonical)
	for _, entry := range report.Duplicates {
		fmt.Fprintf(out, "%s: %s appears more than once\n", target, entry)
	}
	if len(report.Missing) == 0 {
		fmt.Fprintf(out, "%s: all hooks are there\n", target)
		return nil
	}
	if cmd.Check {
		return fmt.Errorf("%s misses %d hooks: %s", target, len(report.Missing), strings.Join(report.Missing, "; "))
	}
	for _, other := range others {
		otherSettings, err := hooksetup.Read(other)
		if err != nil || !otherSettings.Inspect(hooksetup.Canonical).HasAny {
			continue
		}
		fmt.Fprintf(out, "%s has agent-bus hooks too: with %s each hook would run twice\n", other, target)
		if !cmd.Force {
			return errors.New("nothing written: keep the hooks in one place, or use --force")
		}
	}
	if err := settings.Merge(hooksetup.Canonical); err != nil {
		return fmt.Errorf("%s: %w", target, err)
	}
	if err := hooksetup.Write(target, settings); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: added %d hooks. Restart the Claude Code session to load them.\n", target, len(report.Missing))
	return nil
}
