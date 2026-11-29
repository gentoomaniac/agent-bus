package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupHooks(t *testing.T, home, workDir string, cmd SetupHooksCmd) (string, error) {
	t.Helper()
	var out strings.Builder
	err := cmd.setup(&out, home, workDir)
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
