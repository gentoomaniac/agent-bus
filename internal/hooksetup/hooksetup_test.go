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
