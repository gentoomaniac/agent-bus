package hooksetup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// docsSet is the first JSON block after a heading of a page in docs/.
func docsSet(t *testing.T, page, heading string) any {
	t.Helper()
	doc, err := os.ReadFile("../../docs/" + page)
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(doc), heading)
	_, block, found2 := strings.Cut(section, "```json\n")
	block, _, found3 := strings.Cut(block, "```")
	if !found || !found2 || !found3 {
		t.Fatalf("docs/%s has no JSON block after %q", page, heading)
	}
	var parsed any
	if err := json.Unmarshal([]byte(block), &parsed); err != nil {
		t.Fatal(err)
	}
	return parsed
}

func mustMerge(t *testing.T, settings Settings, set []Event) {
	t.Helper()
	if err := settings.Merge(set); err != nil {
		t.Fatal(err)
	}
}

func TestTheDocumentedConfigurationsAreTheHookSets(t *testing.T) {
	for _, doc := range []struct {
		page, heading string
		set           []Event
	}{
		{"claude-code.md", "## 3. Add the presence hooks", Canonical},
		{"codex.md", "## 2. Add the hooks", Codex},
	} {
		settings := Settings{}
		mustMerge(t, settings, doc.set)
		data, _ := json.Marshal(settings)
		var merged any
		json.Unmarshal(data, &merged)
		if !reflect.DeepEqual(merged, docsSet(t, doc.page, doc.heading)) {
			t.Errorf("docs/%s after %q differs from its hook set:\n%s", doc.page, doc.heading, data)
		}
	}
}

func TestMergeKeepsWhatIsThereAndAddsOnlyWhatIsMissing(t *testing.T) {
	settings := Settings{}
	json.Unmarshal([]byte(`{"model": "opus", "hooks": {
		"Stop": [{"matcher": "x", "hooks": [{"type": "command", "command": "/usr/bin/agent-bus pending --wait", "async": true}, {"type": "command", "command": "mine"}]}],
		"Other": [{"hooks": []}]}}`), &settings)

	mustMerge(t, settings, Canonical)

	if settings["model"] != "opus" || settings["hooks"].(map[string]any)["Other"] == nil {
		t.Errorf("unrelated settings lost: %v", settings)
	}
	if report := settings.Inspect(Canonical); len(report.Missing) != 0 || len(report.Duplicates) != 0 {
		t.Errorf("after the merge: %+v", report)
	}
	stop := settings["hooks"].(map[string]any)["Stop"].([]any)
	if len(stop) != 2 || len(stop[1].(map[string]any)["hooks"].([]any)) != 2 {
		t.Errorf("Stop: the existing group stays and a new one holds the 2 missing hooks: %v", stop)
	}
	before, _ := json.Marshal(settings)
	mustMerge(t, settings, Canonical)
	if after, _ := json.Marshal(settings); string(after) != string(before) {
		t.Error("a second merge changed the settings")
	}
}

func TestWriteKeepsTheModeAndCreatesDirectories(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "b", "settings.json")
	if err := Write(path, Settings{"x": 1.0}); err != nil {
		t.Fatal(err)
	}
	os.Chmod(path, 0o640)
	if err := Write(path, Settings{"x": 2.0}); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", info.Mode().Perm())
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Errorf("a temporary file is left: %v", entries)
	}
}

func TestReadRefusesAFileThatIsNotAnObject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte("[1]"), 0o600)
	if _, err := Read(path); err == nil {
		t.Error("an array was read as settings")
	}
}

func TestMergeRefusesHooksOfAnotherShape(t *testing.T) {
	for _, text := range []string{`{"hooks": []}`, `{"hooks": {"Stop": {}}}`} {
		settings := Settings{}
		json.Unmarshal([]byte(text), &settings)
		if err := settings.Merge(Canonical); err == nil {
			t.Errorf("%s was merged into", text)
		}
	}
}

func TestWriteFollowsASymlinkAndKeepsNumbersAndAmpersands(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles", "settings.json")
	link := filepath.Join(dir, "settings.json")
	os.MkdirAll(filepath.Dir(real), 0o755)
	os.WriteFile(real, []byte(`{"big": 12345678901234567890, "cmd": "a && b"}`), 0o600)
	os.Symlink(real, link)

	settings, err := Read(link)
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(link, settings); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Lstat(link); info.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced by a file")
	}
	data, _ := os.ReadFile(real)
	if !strings.Contains(string(data), "12345678901234567890") || !strings.Contains(string(data), "a && b") {
		t.Errorf("written: %s", data)
	}
}

func TestCodexEventHooksNameTheHarness(t *testing.T) {
	for _, event := range Codex {
		for _, hook := range event.Hooks {
			if strings.Contains(hook.Command, "agent-bus event") && !strings.HasSuffix(hook.Command, " --harness=codex") {
				t.Errorf("%s: %s does not name the harness", event.Name, hook.Command)
			}
		}
	}
}

func TestCodexSetHasNoWaiterAndNoEventsCodexLacks(t *testing.T) {
	for _, event := range Codex {
		if event.Name == "StopFailure" || event.Name == "Notification" {
			t.Errorf("Codex has no %s event", event.Name)
		}
		for _, hook := range event.Hooks {
			if hook.AsyncRewake || strings.Contains(hook.Command, "--wait") {
				t.Errorf("%s: %s cannot wake an idle Codex session", event.Name, hook.Command)
			}
		}
	}
}

func TestMergeAddsTheCodexSetToAnExistingFileOnceAndKeepsTheRest(t *testing.T) {
	settings := Settings{}
	json.Unmarshal([]byte(`{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "mine"}]}]}}`), &settings)

	mustMerge(t, settings, Codex)

	if report := settings.Inspect(Codex); len(report.Missing) != 0 || len(report.Duplicates) != 0 {
		t.Errorf("after the merge: %+v", report)
	}
	hooks := settings["hooks"].(map[string]any)
	if len(hooks["Stop"].([]any)) != 2 || hooks["Interrupt"] == nil {
		t.Errorf("hooks: %v", hooks)
	}
	if hooks["StopFailure"] != nil {
		t.Error("a Claude Code event was added")
	}
	before, _ := json.Marshal(settings)
	mustMerge(t, settings, Codex)
	if after, _ := json.Marshal(settings); string(after) != string(before) {
		t.Error("a second merge changed the settings")
	}
}

// codex038 is the Codex hook set of release 0.3.8, before the event hooks named their harness; the
// first hook of Stop also carries a key of the owner's.
const codex038 = `{"hooks": {
  "SessionStart": [{"hooks": [
    {"type": "command", "command": "agent-bus pending --format=session-start"},
    {"type": "command", "command": "/usr/bin/agent-bus event --kind=session-start"}]}],
  "UserPromptSubmit": [{"hooks": [{"type": "command", "command": "agent-bus event --kind=user-prompt"}]}],
  "PreToolUse": [{"hooks": [{"type": "command", "command": "agent-bus event --kind=pre-tool", "async": true}]}],
  "PostToolUse": [{"hooks": [{"type": "command", "command": "agent-bus event --kind=post-tool", "async": true}]}],
  "SubagentStart": [{"hooks": [{"type": "command", "command": "agent-bus event --kind=subagent-start"}]}],
  "SubagentStop": [{"hooks": [{"type": "command", "command": "agent-bus event --kind=subagent-stop"}]}],
  "Stop": [{"hooks": [
    {"type": "command", "command": "agent-bus event --kind=stop", "statusMessage": "mine"},
    {"type": "command", "command": "agent-bus pending --format=hook"}]}],
  "Interrupt": [{"hooks": [{"type": "command", "command": "agent-bus event --kind=stop", "timeout": 3}]}],
  "SessionEnd": [{"hooks": [{"type": "command", "command": "agent-bus event --kind=session-end", "timeout": 3}]}]
}}`

func TestMergeUpgradesTheCodexSetOf038InPlaceOnceAndThenChangesNothing(t *testing.T) {
	settings := Settings{}
	if err := json.Unmarshal([]byte(codex038), &settings); err != nil {
		t.Fatal(err)
	}
	report := settings.Inspect(Codex)
	if len(report.Missing) != 0 || len(report.Duplicates) != 0 || len(report.Outdated) != 9 {
		t.Fatalf("report = %+v", report)
	}

	mustMerge(t, settings, Codex)
	after := settings.Inspect(Codex)
	if len(after.Missing)+len(after.Duplicates)+len(after.Outdated) != 0 {
		t.Errorf("after the upgrade: %+v", after)
	}
	stop := settings["hooks"].(map[string]any)["Stop"].([]any)
	if len(stop) != 1 {
		t.Fatalf("Stop got another group: %v", stop)
	}
	first := stop[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	if first["command"] != "agent-bus event --kind=stop --harness=codex" || first["statusMessage"] != "mine" {
		t.Errorf("first Stop hook = %v", first)
	}
	start := settings["hooks"].(map[string]any)["SessionStart"].([]any)[0].(map[string]any)["hooks"].([]any)
	if start[1].(map[string]any)["command"] != "/usr/bin/agent-bus event --kind=session-start --harness=codex" || len(start) != 2 {
		t.Errorf("SessionStart hooks = %v", start)
	}

	before, _ := json.Marshal(settings)
	mustMerge(t, settings, Codex)
	if again, _ := json.Marshal(settings); string(again) != string(before) {
		t.Error("a second merge changed the settings")
	}
}

func TestClaudeCodeHooksAreNeverUpgraded(t *testing.T) {
	settings := Settings{}
	mustMerge(t, settings, Canonical)
	if report := settings.Inspect(Canonical); len(report.Outdated) != 0 {
		t.Errorf("outdated: %v", report.Outdated)
	}
	if outdated("agent-bus event --kind=stop --harness=codex", "agent-bus event --kind=stop") {
		t.Error("a Claude Code hook would lose a flag")
	}
}
