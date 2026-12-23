package engine

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// decisionLines are the decision lines in buf, by `decision`.
func decisionLines(t *testing.T, lines []map[string]any) map[string][]map[string]any {
	t.Helper()
	out := map[string][]map[string]any{}
	for _, line := range lines {
		if d, ok := line["decision"].(string); ok {
			out[d] = append(out[d], line)
		}
	}
	return out
}

// A choice chemOrc makes on its own is one info line with what was decided,
// the choice and the reason; for the log only.
func TestLogDecisionIsALogOnlyInfoLine(t *testing.T) {
	buf, notified := coretest.CaptureLog(t)
	core.LogDecision("main", "port binding").Str("choice", "loopback").Str("reason", "the proxy routes it").Msg("x")
	core.LogDecision("", "telemetry").Str("choice", "skip").Str("reason", "air-gapped").Msg("y")
	lines := coretest.LogLines(t, buf)
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %v", lines)
	}
	if l := lines[0]; l["level"] != "info" || l["decision"] != "port binding" || l["instance"] != "main" || l["choice"] != "loopback" || l["reason"] == nil {
		t.Errorf("instance decision: %v", l)
	}
	if l := lines[1]; l["decision"] != "telemetry" || l["instance"] != nil {
		t.Errorf("installation decision: %v", l)
	}
	if len(*notified) != 0 {
		t.Errorf("a decision line reached the interface: %v", *notified)
	}
}

// Making the installation key, and healing a lost copy, are decisions with
// their reason.
func TestInstallationKeyDecisions(t *testing.T) {
	coretest.CoreTestFixture(t)
	defer core.SetCrontabMocksForTest(func() (string, error) { return "", nil }, func(string) error { return nil })()
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return nil, nil }
	buf, _ := coretest.CaptureLog(t)
	configPath := core.JoinPath(core.WorkDir, core.DefaultConfigFilepath)
	if err := core.WriteFileDefault(configPath, []byte("cli_state:\n  version: 3.0.0\n")); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(configPath)
	if _, err := CheckInstallation(InstallationAtStart); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(core.InstallationFilePath()); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckInstallation(InstallationAtStart); err != nil {
		t.Fatal(err)
	}
	got := decisionLines(t, coretest.LogLines(t, buf))["installation key"]
	if len(got) != 2 {
		t.Fatalf("want two installation key decisions, got %v", got)
	}
	if got[0]["choice"] != "make a new key" || got[1]["choice"] != "rewrite the copy" || !strings.Contains(got[1]["reason"].(string), "missing") {
		t.Errorf("decisions %v", got)
	}
	if got[0]["id"] == "" || got[0]["id"] != got[1]["id"] {
		t.Errorf("the decisions don't name the same id: %v", got)
	}
}
