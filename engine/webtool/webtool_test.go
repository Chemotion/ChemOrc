package webtool

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// testTool is a tool in a work folder of its own; the docker compose calls
// it makes land in *calls.
func testTool(t *testing.T, name string, port int) (*Tool, *[]string) {
	t.Helper()
	origDir, origConf, origCall, origTools := core.WorkDir, core.Conf, core.CallVirtualizerDir, tools
	t.Cleanup(func() {
		core.WorkDir, core.Conf, core.CallVirtualizerDir, tools = origDir, origConf, origCall, origTools
	})
	core.WorkDir = t.TempDir()
	core.Conf = core.NewSafeViper()
	var calls []string
	core.CallVirtualizerDir = func(_ string, args []string) error {
		calls = append(calls, strings.Join(args, " "))
		return nil
	}
	tools = nil
	return Register(&Tool{
		Companion:   &core.Companion{Name: name, Folder: name, ComposeFile: core.ComposeFilename, Images: []string{"example/" + name + ":1"}},
		Title:       name,
		DefaultPort: port,
		PortPattern: regexp.MustCompile(`"127\.0\.0\.1:(\d+):80"`),
		BasePath:    "/" + name,
	}), &calls
}

func composeWithPort(port int) string {
	return fmt.Sprintf("services:\n  web:\n    ports:\n      - \"127.0.0.1:%d:80\"\n", port)
}

// A restart makes the containers again: the changed settings and a newly
// pulled image only take effect that way.
func TestRestartRecreates(t *testing.T) {
	tool, calls := testTool(t, "tool", 24000)
	if err := tool.Restart(); err == nil {
		t.Error("restarted a tool that isn't configured")
	}
	if err := tool.WriteCompose(composeWithPort(24001)); err != nil {
		t.Fatal(err)
	}
	if err := tool.Restart(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"compose up -d --force-recreate"}; !slices.Equal(*calls, want) {
		t.Errorf("ran %v, want %v", *calls, want)
	}
}

// Without a compose file a stop has nothing to do, and the rest says what is
// missing.
func TestUnconfigured(t *testing.T) {
	tool, calls := testTool(t, "tool", 24000)
	if err := tool.Stop(); err != nil {
		t.Errorf("stop: %v", err)
	}
	for name, run := range map[string]func() error{"start": tool.Start, "pull": tool.Pull, "url": func() error { _, err := tool.URL(); return err }} {
		if err := run(); err == nil || !strings.Contains(err.Error(), "not configured") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if status, err := tool.Status(); err != nil || status != "Not Configured" {
		t.Errorf("status %q, %v", status, err)
	}
	if len(*calls) != 0 || tool.Port() != 0 || tool.Companion.IsConfigured() {
		t.Errorf("calls %v, port %d", *calls, tool.Port())
	}
}

// The port and the address come from the compose file; the project is the
// installation's own.
func TestComposeFileIsTheRecord(t *testing.T) {
	tool, _ := testTool(t, "tool", 24000)
	seed, id, err := core.NewInstallationKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := core.SetInstallation(seed, nil); err != nil {
		t.Fatal(err)
	}
	if err := tool.WriteCompose(composeWithPort(24001)); err != nil {
		t.Fatal(err)
	}
	if url, err := tool.URL(); err != nil || url != "http://127.0.0.1:24001/tool/" {
		t.Errorf("url %q, %v", url, err)
	}
	data, err := os.ReadFile(tool.Companion.ComposePath())
	if err != nil {
		t.Fatal(err)
	}
	if want := "name: chemorc-tool-" + id[:core.InstallationProxyIDChars] + "\n"; !strings.HasPrefix(string(data), want) {
		t.Errorf("no %q in front of:\n%s", want, data)
	}
}

// A tool doesn't get a port that is in use, nor one that belongs to another
// tool, even while that one is stopped.
func TestFreePortLeavesOutTheOtherTools(t *testing.T) {
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port
	if busy > 60000 {
		t.Skip("no room above the port that is in use")
	}
	first, _ := testTool(t, "first", busy)
	second := Register(&Tool{Companion: &core.Companion{Name: "second", Folder: "second", ComposeFile: core.ComposeFilename}, Title: "second", DefaultPort: busy + 1, PortPattern: first.PortPattern})
	if err := second.WriteCompose(composeWithPort(busy + 2)); err != nil {
		t.Fatal(err)
	}
	port, err := first.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	if port <= busy+2 || port >= busy+core.ToolPortTries {
		t.Errorf("port %d, want one after %d", port, busy+2)
	}
}

// A change of any of its files counts, not only of its compose file.
func TestFilesCoversTheExtraFiles(t *testing.T) {
	tool, _ := testTool(t, "tool", 24000)
	tool.Companion.ExtraFiles = []string{"conf/*.conf"}
	if tool.Files() != nil {
		t.Error("files of a tool that isn't configured")
	}
	if err := tool.WriteCompose(composeWithPort(24001)); err != nil {
		t.Fatal(err)
	}
	conf := core.JoinPath(tool.Companion.Dir(), "conf")
	if err := os.MkdirAll(conf, 0o755); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, content := range []string{"a=1\n", "a=2\n", "a=1\n"} {
		if err := os.WriteFile(conf+"/tool.conf", []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		seen[string(tool.Files())] = true
	}
	if len(seen) != 2 {
		t.Errorf("%d different contents, want 2", len(seen))
	}
}

// A port is refused before anything is written when it is out of range, in
// use, or belongs to another tool or to the proxy; the port a running tool
// holds itself is no collision.
func TestCheckPortRefusals(t *testing.T) {
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port
	// the other ports are asked of the system: any may be taken on a shared machine
	p := coretest.FreePorts(t, 5)
	own, free, secondDefault, secondPort, proxyPort := p[0], p[1], p[2], p[3], p[4]
	first, _ := testTool(t, "first", own)
	second := Register(&Tool{Companion: &core.Companion{Name: "second", Folder: "second", ComposeFile: core.ComposeFilename}, Title: "Second", DefaultPort: secondDefault, PortPattern: first.PortPattern})
	if err := second.WriteCompose(composeWithPort(secondPort)); err != nil {
		t.Fatal(err)
	}
	origPorts, origExec := ProxyPorts, core.ExecCommand
	t.Cleanup(func() { ProxyPorts, core.ExecCommand = origPorts, origExec })
	ProxyPorts = func() []int { return []int{proxyPort} }
	running := false
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) {
		if running {
			return []byte(core.StatusUp), nil
		}
		return []byte(""), nil
	}

	for port, want := range map[int]string{0: "between", 70000: "between", busy: "in use", secondDefault: "Second", secondPort: "Second", proxyPort: "proxy"} {
		if err := first.CheckPort(port); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("port %d: %v, want a refusal with %q", port, err, want)
		}
	}
	if err := first.CheckPort(free); err != nil {
		t.Errorf("a free port: %v", err)
	}
	// its own port, in use because it runs
	if err := first.WriteCompose(composeWithPort(busy)); err != nil {
		t.Fatal(err)
	}
	if err := first.CheckPort(busy); err == nil {
		t.Error("the port of a stopped tool that something else holds was allowed")
	}
	running = true
	if err := first.CheckPort(busy); err != nil {
		t.Errorf("the port the running tool holds: %v", err)
	}
	// the proxy's ports are kept out of the free ones too
	if port, err := first.FreePort(); err != nil || port == proxyPort {
		t.Errorf("free port %d, %v", port, err)
	}
}

// stubRuns makes the compose status answer status and the settling time
// nothing, and every port free.
func stubRuns(t *testing.T, status *string) {
	t.Helper()
	origExec, origSettle, origListen := core.ExecCommand, Settle, core.ListenTCP
	t.Cleanup(func() { core.ExecCommand, Settle, core.ListenTCP = origExec, origSettle, origListen })
	core.ListenTCP = func(string, string) (net.Listener, error) { return net.Listen("tcp", "127.0.0.1:0") }
	Settle = func(time.Duration) {}
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), " ps") {
			return []byte(*status), nil
		}
		return nil, nil
	}
}

// A restart that fails puts the old files back, starts the old one again,
// removes what was made, and names the cause.
func TestFailedRestartPutsTheOldOnesBack(t *testing.T) {
	tool, _ := testTool(t, "tool", 24000)
	status := core.StatusUp
	stubRuns(t, &status)
	if err := tool.WriteCompose(composeWithPort(24001)); err != nil {
		t.Fatal(err)
	}
	old := string(tool.ComposeContent())
	saved := tool.Save()
	if err := tool.WriteCompose(composeWithPort(24002)); err != nil {
		t.Fatal(err)
	}
	var calls []string
	core.CallVirtualizerDir = func(_ string, args []string) error {
		calls = append(calls, strings.Join(args, " "))
		if len(calls) == 1 { // the first up, with the new settings
			return errors.New("port is already allocated")
		}
		return nil
	}
	err := tool.RestartKeeping(saved)
	if err == nil || !strings.Contains(err.Error(), "port is already allocated") || !strings.Contains(err.Error(), "runs again") {
		t.Errorf("error %v", err)
	}
	if string(tool.ComposeContent()) != old {
		t.Errorf("the compose file was not put back:\n%s", tool.ComposeContent())
	}
	want := []string{"compose up -d --force-recreate", "compose down", "compose up -d --force-recreate"}
	if !slices.Equal(calls, want) {
		t.Errorf("ran %v, want %v", calls, want)
	}
}

// A start that leaves nothing running is no success: what was made is
// removed and the log's end is in the error.
func TestStartChecksThatItRuns(t *testing.T) {
	tool, calls := testTool(t, "tool", 24000)
	status := ""
	stubRuns(t, &status)
	if err := tool.WriteCompose(composeWithPort(24001)); err != nil {
		t.Fatal(err)
	}
	err := tool.Start()
	if err == nil || !strings.Contains(err.Error(), "does not keep running") {
		t.Fatalf("error %v", err)
	}
	if got := *calls; len(got) == 0 || got[len(got)-1] != "compose down" {
		t.Errorf("ran %v, want a down at the end", got)
	}
	status = core.StatusUp
	if err := tool.Start(); err != nil {
		t.Errorf("a tool that runs: %v", err)
	}
}

// A tool that isn't running is not started on a port something else listens
// on: nothing is pulled or made. One that runs holds the port itself.
func TestStartRefusesATakenPort(t *testing.T) {
	tool, calls := testTool(t, "tool", 24000)
	status := ""
	stubRuns(t, &status)
	core.ListenTCP = func(string, string) (net.Listener, error) { return nil, errors.New("address already in use") }
	if err := tool.WriteCompose(composeWithPort(24001)); err != nil {
		t.Fatal(err)
	}
	for name, run := range map[string]func() error{"start": tool.Start, "restart": tool.Restart} {
		if err := run(); err == nil || !strings.Contains(err.Error(), "24001") || !strings.Contains(err.Error(), "in use") {
			t.Errorf("%s: error %v", name, err)
		}
	}
	if len(*calls) != 0 {
		t.Errorf("ran %v, want nothing", *calls)
	}
	status = core.StatusUp
	if err := tool.Restart(); err != nil {
		t.Errorf("restart of a tool that runs: %v", err)
	}
}

// The port of an instance that is stopped is its own all the same: a tool is
// refused it and never offered it.
func TestToolsKeepClearOfInstancePorts(t *testing.T) {
	p := coretest.FreePorts(t, 3)
	instance, free := p[0], p[1]
	tool, _ := testTool(t, "first", p[2])
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "name"), "alpha-a1b2c3")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "port"), instance)
	coretest.AllPortsFree(t)
	if err := tool.CheckPort(instance); err == nil || !strings.Contains(err.Error(), "alpha") {
		t.Errorf("the port of an instance: %v, want a refusal naming it", err)
	}
	if err := tool.CheckPort(free); err != nil {
		t.Errorf("a free port: %v", err)
	}
	tool.DefaultPort = instance
	if port, err := tool.FreePort(); err != nil || port == instance {
		t.Errorf("free port %d, %v: the instance's was offered", port, err)
	}
}

// A tool registered for a test is gone once the test ends.
func TestRegisterForTestRestores(t *testing.T) {
	before := len(tools)
	t.Run("registers", func(t *testing.T) {
		RegisterForTest(t, &Tool{Companion: &core.Companion{Name: "leaktool", Folder: "leaktool", ComposeFile: core.ComposeFilename}, Title: "Leaktool"})
		if len(tools) != before+1 {
			t.Fatalf("not registered: %d tools", len(tools))
		}
	})
	if len(tools) != before || slices.ContainsFunc(tools, func(tool *Tool) bool { return tool.Title == "Leaktool" }) {
		t.Errorf("the test's tool stayed registered: %d tools", len(tools))
	}
}
