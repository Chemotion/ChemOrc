package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/history"
)

func historyRequest(t *testing.T, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: %v (%s)", method, path, err, rec.Body.String())
	}
	return rec.Code, out
}

// historyEntries is the records of a GET /api/system/history answer.
func historyEntries(t *testing.T, answer map[string]any) []map[string]any {
	t.Helper()
	raw, _ := answer["entries"].([]any)
	var entries []map[string]any
	for _, e := range raw {
		entries = append(entries, e.(map[string]any))
	}
	return entries
}

// The dashboard reaches every `system history` command: state, show, diff,
// on, off, restore and prune, against a real git repository below a work
// folder of its own.
func TestHistoryAPI(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	defer apiTestSetup(t)()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		t.Setenv(name, "")
		_ = os.Unsetenv(name)
	}
	compose := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.ComposeFilename)
	if err := core.MkdirAllDefault(filepath.Dir(compose)); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(compose, []byte("services: {}\n")); err != nil {
		t.Fatal(err)
	}

	// off by default: no records, and nothing to show
	code, state := historyRequest(t, "GET", "/api/system/history", "")
	if code != http.StatusOK || state["enabled"] != false || len(historyEntries(t, state)) != 0 {
		t.Fatalf("GET while off: %d %v", code, state)
	}
	if code, _ := historyRequest(t, "GET", "/api/system/history/show?id=abcd", ""); code != http.StatusBadRequest {
		t.Errorf("show while off: %d, want 400", code)
	}

	// a dry run turns nothing on
	if code, _ := historyRequest(t, "POST", "/api/system/history/enable?dry-run=true", ""); code != http.StatusOK || history.HistoryEnabled() {
		t.Errorf("dry-run enable: %d, enabled %t", code, history.HistoryEnabled())
	}
	code, answer := historyRequest(t, "POST", "/api/system/history/enable", "")
	if code != http.StatusOK || answer["status"] != "success" || !history.HistoryEnabled() {
		t.Fatalf("enable: %d %v", code, answer)
	}
	_, state = historyRequest(t, "GET", "/api/system/history", "")
	entries := historyEntries(t, state)
	if state["enabled"] != true || len(entries) == 0 {
		t.Fatalf("GET after enable: %v", state)
	}
	first := entries[len(entries)-1]["id"].(string)

	// a change of a compose file, then the records show and diff it
	if err := core.WriteFileDefault(compose, []byte("services: {eln: {image: new}}\n")); err != nil {
		t.Fatal(err)
	}
	history.HistoryRecord("test change", "gui", false)
	_, state = historyRequest(t, "GET", "/api/system/history", "")
	entries = historyEntries(t, state)
	if len(entries) < 2 {
		t.Fatalf("no record of the change: %v", state)
	}
	newest := entries[0]["id"].(string)
	if code, shown := historyRequest(t, "GET", "/api/system/history/show?id="+url.QueryEscape(newest), ""); code != http.StatusOK ||
		!strings.Contains(shown["text"].(string), "compose.yml") {
		t.Errorf("show: %d %v", code, shown)
	}
	if code, diff := historyRequest(t, "GET", "/api/system/history/diff?from="+url.QueryEscape(first)+"&to="+url.QueryEscape(newest), ""); code != http.StatusOK ||
		!strings.Contains(diff["text"].(string), "+services: {eln: {image: new}}") {
		t.Errorf("diff: %d %v", code, diff)
	}
	if code, _ := historyRequest(t, "GET", "/api/system/history/show?id=--output=/tmp/x", ""); code != http.StatusBadRequest {
		t.Errorf("show of an option: %d, want 400", code)
	}

	// restore: the file goes back, the answer names it
	if code, _ := historyRequest(t, "POST", "/api/system/history/restore", `{}`); code != http.StatusBadRequest {
		t.Errorf("restore without id: %d, want 400", code)
	}
	code, restored := historyRequest(t, "POST", "/api/system/history/restore", `{"id":"`+first+`"}`)
	if code != http.StatusOK || restored["id"] != first {
		t.Fatalf("restore: %d %v", code, restored)
	}
	if got, _ := os.ReadFile(compose); string(got) != "services: {}\n" {
		t.Errorf("the compose file was not put back: %q", got)
	}
	if files, _ := restored["restored"].([]any); len(files) == 0 {
		t.Errorf("restored files not named: %v", restored)
	}
	if composeRestored, _ := restored["composeRestored"].([]any); len(composeRestored) != 1 || composeRestored[0] != "testinst-12345" {
		t.Errorf("composeRestored = %v, want the instance folder", restored["composeRestored"])
	}

	// prune: one record is left
	if code, _ := historyRequest(t, "POST", "/api/system/history/prune", ""); code != http.StatusOK {
		t.Errorf("prune: %d", code)
	}
	if _, state = historyRequest(t, "GET", "/api/system/history", ""); len(historyEntries(t, state)) != 1 {
		t.Errorf("after prune: %v", state)
	}

	// off keeps the repository; off with delete drops it
	_, off := historyRequest(t, "POST", "/api/system/history/disable", `{}`)
	if hist, _ := off["history"].(map[string]any); hist["enabled"] != false || hist["repoExists"] != true {
		t.Errorf("disable: %v", off)
	}
	historyRequest(t, "POST", "/api/system/history/enable", "")
	_, off = historyRequest(t, "POST", "/api/system/history/disable", `{"delete":true}`)
	if hist, _ := off["history"].(map[string]any); hist["enabled"] != false || hist["repoExists"] != false {
		t.Errorf("disable with delete: %v", off)
	}
}

// Without a usable git the state says so (the dashboard shows the message
// and disables Turn On), and turning the history on is refused with it.
func TestHistoryAPIWithoutGit(t *testing.T) {
	defer apiTestSetup(t)()
	defer history.StubLookup(func(string) (string, error) { return "", exec.ErrNotFound })()
	code, state := historyRequest(t, "GET", "/api/system/history", "")
	want := "git must be installed and available in PATH for this feature to work."
	if code != http.StatusOK || state["gitProblem"] != want {
		t.Fatalf("GET: %d %v", code, state)
	}
	code, out := historyRequest(t, "POST", "/api/system/history/enable", "")
	if code == http.StatusOK || !strings.Contains(fmt.Sprint(out), want) {
		t.Errorf("enable: %d %v", code, out)
	}
}
