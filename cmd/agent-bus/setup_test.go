package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupHooks(t *testing.T, home, workDir string, cmd SetupHooksCmd) (string, error) {
	t.Helper()
	var out strings.Builder
	err := cmd.setup(&out, home, workDir, filepath.Join(home, ".codex"))
	return out.String(), err
}

func TestSetupHooksMergesIntoTheUserSettingsOnceAndKeepsTheRest(t *testing.T) {
	home, work := t.TempDir(), t.TempDir()
	path := filepath.Join(home, ".claude", "settings.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(`{"theme":"dark","hooks":{"Stop":[{"hooks":[{"type":"command","command":"mine"}]}]}}`), 0o600)

	if _, err := setupHooks(t, home, work, SetupHooksCmd{Check: true}); err == nil {
		t.Error("--check passed with hooks missing")
	}
	if _, err := setupHooks(t, home, work, SetupHooksCmd{}); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(path)
	if !strings.Contains(string(first), `"theme": "dark"`) || !strings.Contains(string(first), `"mine"`) || !strings.Contains(string(first), "agent-bus pending --wait") {
		t.Errorf("settings after the merge: %s", first)
	}
	if out, err := setupHooks(t, home, work, SetupHooksCmd{}); err != nil || !strings.Contains(out, "all hooks are there") {
		t.Errorf("second run: %q, %v", out, err)
	}
	if second, _ := os.ReadFile(path); string(second) != string(first) {
		t.Error("the second run changed the file")
	}
	if _, err := setupHooks(t, home, work, SetupHooksCmd{Check: true}); err != nil {
		t.Errorf("--check with all hooks there: %v", err)
	}
}

func TestSetupHooksProjectWritesLocalSettingsInAFreshDirectory(t *testing.T) {
	home, work := t.TempDir(), t.TempDir()
	project := filepath.Join(work, "p")
	if _, err := setupHooks(t, home, work, SetupHooksCmd{Project: projectFlag{set: true, dir: project}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(project, ".claude", "settings.local.json")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude")); err == nil {
		t.Error("the user settings were touched")
	}
}

func TestSetupHooksWarnsAndWritesNothingWhenTheOtherLocationHasHooksUnlessForced(t *testing.T) {
	home, work := t.TempDir(), t.TempDir()
	if _, err := setupHooks(t, home, work, SetupHooksCmd{}); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(work, ".claude", "settings.local.json")
	out, err := setupHooks(t, home, work, SetupHooksCmd{Project: projectFlag{set: true}})
	if err == nil || !strings.Contains(out, "run twice") {
		t.Errorf("no warning: %q, %v", out, err)
	}
	if _, statErr := os.Stat(local); statErr == nil {
		t.Error("written despite the warning")
	}
	if _, err := setupHooks(t, home, work, SetupHooksCmd{Project: projectFlag{set: true}, Force: true}); err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(local); statErr != nil {
		t.Error("--force did not write")
	}
}

func TestSetupHooksCodexWritesTheCodexHomeAndProjectFilesAndTellsToTrust(t *testing.T) {
	home, work, codexHome := t.TempDir(), t.TempDir(), t.TempDir()
	var out strings.Builder
	if err := (&SetupHooksCmd{Codex: true}).setup(&out, home, work, codexHome); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(codexHome, "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"Interrupt"`) || strings.Contains(string(data), "--wait") || strings.Contains(string(data), "StopFailure") {
		t.Errorf("hooks.json: %s", data)
	}
	if !strings.Contains(out.String(), "/hooks") {
		t.Errorf("no advice to trust the hooks: %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".claude")); err == nil {
		t.Error("Claude Code's settings were touched")
	}

	if _, err := setupHooks(t, home, work, SetupHooksCmd{Codex: true, Check: true}); err == nil {
		t.Error("--check found the hooks in ~/.codex, but they are in the CODEX_HOME")
	}
}

func TestSetupHooksCodexProjectWritesDotCodexAndWarnsOfTheUserFile(t *testing.T) {
	home, work, codexHome := t.TempDir(), t.TempDir(), t.TempDir()
	project := filepath.Join(work, "p")
	if err := (&SetupHooksCmd{Codex: true}).setup(io.Discard, home, work, codexHome); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err := (&SetupHooksCmd{Codex: true, Project: projectFlag{set: true, dir: project}}).setup(&out, home, work, codexHome)
	if err == nil || !strings.Contains(out.String(), "run twice") {
		t.Errorf("no warning: %q, %v", out.String(), err)
	}
	if err := (&SetupHooksCmd{Codex: true, Force: true, Project: projectFlag{set: true, dir: project}}).setup(io.Discard, home, work, codexHome); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(project, ".codex", "hooks.json")); err != nil {
		t.Error(err)
	}
}

func TestSetupHooksCodexWarnsOfHooksInConfigToml(t *testing.T) {
	home, work, codexHome := t.TempDir(), t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte("[[hooks.Stop.hooks]]\ncommand = \"agent-bus pending --format=hook\"\n"), 0o600)
	var out strings.Builder
	if err := (&SetupHooksCmd{Codex: true}).setup(&out, home, work, codexHome); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "config.toml has agent-bus hooks too") {
		t.Errorf("no warning: %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(codexHome, "hooks.json")); err != nil {
		t.Error("the warning stopped the write")
	}
}

func TestSetupHooksCheckReportsDuplicates(t *testing.T) {
	home, work := t.TempDir(), t.TempDir()
	setupHooks(t, home, work, SetupHooksCmd{})
	path := filepath.Join(home, ".claude", "settings.json")
	data, _ := os.ReadFile(path)
	var settings map[string]any
	json.Unmarshal(data, &settings)
	hooks := settings["hooks"].(map[string]any)
	sessionEnd := hooks["SessionEnd"].([]any)
	hooks["SessionEnd"] = append(sessionEnd, sessionEnd[0])
	data, _ = json.Marshal(settings)
	os.WriteFile(path, data, 0o600)

	out, err := setupHooks(t, home, work, SetupHooksCmd{Check: true})
	if err != nil || !strings.Contains(out, "SessionEnd: agent-bus event --kind=session-end appears more than once") {
		t.Errorf("%q, %v", out, err)
	}
}

func TestSetupHooksCodexUpgradesAnOldHooksFileInPlace(t *testing.T) {
	home, work, codexHome := t.TempDir(), t.TempDir(), t.TempDir()
	file := filepath.Join(codexHome, "hooks.json")
	old := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"agent-bus event --kind=stop"}]}]}}`
	if err := os.WriteFile(file, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (&SetupHooksCmd{Codex: true, Check: true}).setup(io.Discard, home, work, codexHome); err == nil || !strings.Contains(err.Error(), "outdated") {
		t.Errorf("--check on an old file: %v", err)
	}
	if err := (&SetupHooksCmd{Codex: true}).setup(io.Discard, home, work, codexHome); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	if strings.Count(string(data), "agent-bus event --kind=stop") != 2 || strings.Contains(string(data), `kind=stop"`) {
		t.Errorf("hooks.json: %s", data) // the Stop and Interrupt entries, both with the flag
	}
	if err := (&SetupHooksCmd{Codex: true, Check: true}).setup(io.Discard, home, work, codexHome); err != nil {
		t.Errorf("--check after the upgrade: %v", err)
	}
}
