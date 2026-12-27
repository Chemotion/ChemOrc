package proxy

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// stateTestSetup is a work folder with a proxy that routes inst1 at
// eln.example.org; *status is what docker says of the instance.
func stateTestSetup(t *testing.T) (status *string) {
	t.Helper()
	origWorkDir, origConf, origExec := core.WorkDir, core.Conf, core.ExecCommand
	core.WorkDir, core.Conf = t.TempDir(), core.NewSafeViper()
	core.Conf.Set("instances.inst1.name", "inst1-name")
	core.Conf.Set("instances.inst1.port", 4000)
	core.Conf.Set("instances.inst1.accessaddress", "http://ELN.example.org")
	status = new(string)
	*status = "Up 2 minutes"
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return []byte(*status + "\n"), nil }
	t.Cleanup(func() { core.WorkDir, core.Conf, core.ExecCommand = origWorkDir, origConf, origExec })
	dir := core.ProxyCompanion.Dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, core.ComposeFilename), []byte("services:\n  nginx:\n    image: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return status
}

func readState(t *testing.T) (state pageState, page string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(statePageDir("eln.example.org"), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	html, err := os.ReadFile(filepath.Join(statePageDir("eln.example.org"), "state.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), state.Title) {
		t.Errorf("the page doesn't say %q", state.Title)
	}
	return state, string(html)
}

// The outermost action names the state, its steps show, and afterwards the
// page says what is so.
func TestStatePageFollowsActions(t *testing.T) {
	status := stateTestSetup(t)

	upgrade := core.ActionStart("upgrade", "inst1")
	off := core.ActionStart("off", "inst1")
	off(nil, nil)
	on := core.ActionStart("on", "inst1")
	step := core.StartStep("inst1", "The ELN is migrating the database")
	got, page := readState(t)
	if got.State != "maintenance" || got.Step != "The ELN is migrating the database." || !strings.Contains(page, got.Step) {
		t.Errorf("during an upgrade: %+v", got)
	}
	if got.Until == nil || got.Until.Before(time.Now()) || got.Until.After(time.Now().Add(core.StatePageLease+time.Minute)) {
		t.Errorf("a state of an action must end by itself: %v", got.Until)
	}
	if !strings.Contains(page, `id="later" hidden`) {
		t.Error("the page can't tell what is so when the state was left behind")
	}
	step()
	if got, _ := readState(t); got.Step != "" {
		t.Errorf("the step stays: %+v", got)
	}
	on(nil, nil)
	upgrade(nil, nil)
	if got, page := readState(t); got.State != "unreachable" || got.Until != nil || strings.Contains(page, "<script") {
		t.Errorf("after the upgrade: %+v", got)
	}

	off = core.ActionStart("off", "inst1")
	*status = "Exited (0) 1 second ago"
	off(nil, nil)
	if got, _ := readState(t); got.State != "off" || got.Until != nil {
		t.Errorf("switched off: %+v", got)
	}

	// an instance that is down because something failed isn't "switched off"
	on = core.ActionStart("on", "inst1")
	if got, _ := readState(t); got.State != "starting" {
		t.Errorf("starting: %+v", got)
	}
	on(errors.New("no"), nil)
	if got, _ := readState(t); got.State != "unreachable" {
		t.Errorf("after a failed start: %+v", got)
	}
	if len(stateLeases) != 0 {
		t.Errorf("leases stay: %v", stateLeases)
	}
}

func TestStatePageLeavesOthersAlone(t *testing.T) {
	stateTestSetup(t)
	core.ActionStart("snapshot", "inst1")(nil, nil) // the ELN runs on
	core.ActionStart("on", "nobody")(nil, nil)
	core.RunDry(func() { core.ActionStart("off", "inst1")(nil, nil) })
	if _, err := os.Stat(statePageDir("eln.example.org")); err == nil {
		t.Error("a state was written")
	}
	core.Conf.Set("instances.inst1.accessaddress", "http://localhost")
	core.ActionStart("on", "inst1")(nil, nil)
	if _, err := os.Stat(filepath.Join(core.ProxyCompanion.Dir(), core.ProxyPagesFolder)); err == nil {
		t.Error("an instance without an address of its own got a page")
	}
}

func TestSyncStatePages(t *testing.T) {
	status := stateTestSetup(t)
	*status = "Exited (0) 2 hours ago"
	old := statePageDir("old.example.org")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	syncStatePages()
	if got, _ := readState(t); got.State != "off" {
		t.Errorf("an instance that is off: %+v", got)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the page of an address no longer routed stays")
	}
	// what an action wrote stays
	*status = "Up 1 second"
	syncStatePages()
	if got, _ := readState(t); got.State != "off" {
		t.Errorf("sync replaced the state: %+v", got)
	}
}

// The web servers run as another user: they must get into the folders of the
// pages, also into those that a strict umask closed.
func TestPageFoldersAreOpenToTheWebServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no such modes on Windows")
	}
	stateTestSetup(t)
	root := filepath.Join(core.ProxyCompanion.Dir(), core.ProxyPagesFolder)
	folders := []string{root, filepath.Join(root, core.ProxyDefaultPageFolder), statePageDir("eln.example.org")}
	for _, folder := range folders {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(statePageDir("eln.example.org"), "state.html"), []byte("page"), 0o600); err != nil {
		t.Fatal(err)
	}
	syncStatePages()
	for _, folder := range folders {
		info, err := os.Stat(folder)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o755 {
			t.Errorf("%s has mode %o, want 755", folder, info.Mode().Perm())
		}
	}
}

// Each web server sends its own "can't reach the ELN" to the files, and
// leaves the ELN's errors alone.
func TestStatePagesInTheProxies(t *testing.T) {
	stateTestSetup(t)
	nginx := GenerateNginxConf("none", 80, 443)
	for _, want := range []string{"map $http_accept $eln_state {", "error_page 502 =503 /.chemorc/$eln_state;", "internal;", "alias /usr/share/chemorc-pages/eln.example.org/;", "Retry-After 15 always"} {
		if !strings.Contains(nginx, want) {
			t.Errorf("nginx.conf lacks %q", want)
		}
	}
	if strings.Contains(nginx, "proxy_intercept_errors") {
		t.Error("nginx hides the ELN's own errors")
	}
	apache := GenerateApacheConf("none", 443, false)
	for _, want := range []string{"LoadModule alias_module", "Alias /.chemorc/ /usr/share/chemorc-pages/eln.example.org/", "ErrorDocument 500 /.chemorc/state.html", "ErrorDocument 503 /.chemorc/state.json", "retry=0"} {
		if !strings.Contains(apache, want) {
			t.Errorf("httpd.conf lacks %q", want)
		}
	}
	if strings.Index(apache, "<Location /.chemorc/>") < strings.Index(apache, `<Location "/">`) {
		t.Error("the pages' Location must follow the ELN's, or Apache asks the ELN for them")
	}
	if strings.Count(GenerateApacheConf("letsencrypt", 443, false), "LoadModule alias_module") != 1 {
		t.Error("the alias module is loaded twice")
	}
	traefik := GenerateTraefikCompose(core.TraefikDashboardDefaultPort, 80, 443, "self-signed", "")
	for _, want := range []string{"  proxy-pages:\n", "traefik.http.routers.inst1-state.priority=2", "traefik.http.routers.inst1-state.entrypoints=websecure", "traefik.http.routers.inst1-state.tls=true", "./pages.conf:/etc/nginx/conf.d/default.conf:ro"} {
		if !strings.Contains(traefik, want) {
			t.Errorf("Traefik's compose file lacks %q", want)
		}
	}
	if conf := generateStatePagesConf(); !strings.Contains(conf, "server_name eln.example.org;") && !strings.Contains(conf, "server_name ELN.example.org;") {
		t.Errorf("pages.conf has no server for the instance:\n%s", conf)
	}
}
