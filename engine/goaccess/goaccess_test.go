package goaccess

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/chigopher/pathlib"
)

func workDir(t *testing.T) string {
	t.Helper()
	origDir, origConf := core.WorkDir, core.Conf
	t.Cleanup(func() { core.WorkDir, core.Conf = origDir, origConf })
	dir := t.TempDir()
	core.WorkDir = *pathlib.NewPath(dir)
	core.Conf = core.NewSafeViper()
	return dir
}

// It can be set up before there is a reverse proxy, has no rights beyond
// reading the proxy's log and writing its own folders, and answers on this
// machine only, to the dashboard's server only.
func TestConfigureWithoutAProxy(t *testing.T) {
	dir := workDir(t)
	if err := Configure(24400, true); err != nil {
		t.Fatal(err)
	}
	if core.ProxyCompanion.IsConfigured() {
		t.Error("the proxy counts as configured")
	}
	for _, folder := range []string{"proxy/logs", "goaccess/report", "goaccess/data"} {
		if info, err := os.Stat(filepath.Join(dir, folder)); err != nil || !info.IsDir() {
			t.Errorf("%s was not made: %v", folder, err)
		}
	}
	got := string(Tool.ComposeContent())
	for _, want := range []string{
		"    image: " + core.ImageGoAccess + "\n",
		`"127.0.0.1:24400:7890"`,
		"    read_only: true\n", "    tmpfs: [/tmp, /var/www/goaccess]\n", "    cap_drop: [ALL]\n", "no-new-privileges:true", "    user: \"",
		"      - ../proxy/logs:/logs:ro\n",
		"until [ -s /logs/access.log ]; do sleep 2; done; exec goaccess /logs/access.log",
		" --anonymize-ip ", " --persist --restore --db-path=/data ", " --origin=" + core.GoAccessOrigin + " ",
		"      - " + core.ComponentLabel + "=goaccess\n", "      - " + core.ManagedLabel + "\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if Tool.Port() != 24400 || !Tool.Configured() {
		t.Errorf("port %d, configured %t", Tool.Port(), Tool.Configured())
	}
}

func TestAnonymizes(t *testing.T) {
	workDir(t)
	if !Anonymizes() {
		t.Error("the default is to shorten the addresses")
	}
	for _, want := range []bool{false, true} {
		if err := Configure(24400, want); err != nil {
			t.Fatal(err)
		}
		if Anonymizes() != want {
			t.Errorf("Anonymizes() = %t, want %t", !want, want)
		}
	}
}

// The page gets its figures from the address it was opened at.
func TestReportUsesTheBrowsersAddress(t *testing.T) {
	dir := workDir(t)
	if err := Configure(24400, true); err != nil {
		t.Fatal(err)
	}
	if HasVisits() {
		t.Error("visits without a log")
	}
	if _, err := Report("k"); err == nil {
		t.Error("a page that isn't there")
	}
	page := filepath.Join(dir, "goaccess", "report", "index.html")
	if err := os.WriteFile(page, []byte(`<script>var connection = {"url": "ws://chemorc.invalid/goaccess/ws","port": 7890}</script>`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Report("k123")
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"url": ` + browserURL + `+"?key=k123","port": 7890}`; !strings.Contains(string(got), want) || strings.Contains(string(got), "chemorc.invalid") {
		t.Errorf("page %s, want %s", got, want)
	}
	if err := os.WriteFile(page, []byte("<html></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Report("k"); err == nil {
		t.Error("a page without the address must fail")
	}
	if err := os.WriteFile(filepath.Join(dir, "proxy", "logs", "access.log"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !HasVisits() {
		t.Error("the log has a visit")
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	dir := workDir(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	if err := Configure(24400, true); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("wrote %v", entries)
	}
}
