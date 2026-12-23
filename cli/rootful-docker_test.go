package cli

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

const (
	infoRootful  = "Ubuntu 24.04 LTS [name=apparmor name=seccomp,profile=builtin name=cgroupns]\n"
	infoRootless = "Ubuntu 24.04 LTS [name=seccomp,profile=builtin name=rootless name=cgroupns]\n"
	infoDesktop  = "Docker Desktop [name=seccomp,profile=unconfined name=cgroupns]\n"
)

// engineSays stands in for `docker info`, and counts how often it was asked.
func engineSays(t *testing.T, info string) *int {
	t.Helper()
	asked := 0
	orig := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = orig })
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		if len(args) == 0 || args[0] != "info" {
			t.Errorf("unexpected docker %v", args)
		}
		asked++
		return []byte(info), nil
	}
	return &asked
}

// asksAnswering makes the prompter answer the question and count it.
func asksAnswering(t *testing.T, yes bool) *int {
	t.Helper()
	asked := 0
	orig := prompter
	t.Cleanup(func() { prompter = orig })
	prompter = stubPrompter{confirmFn: func() bool { asked++; return yes }}
	return &asked
}

func rootfulFixture(t *testing.T) (logged func() string) {
	t.Helper()
	buf, _ := coretest.CaptureLog(t)
	origBoth := core.ZBoth
	core.ZBoth = core.ZLog
	t.Cleanup(func() { core.ZBoth = origBoth })
	return buf.String
}

func TestRootfulDockerRefusedUnlessAccepted(t *testing.T) {
	defer testSetup(t)()
	logged := rootfulFixture(t)
	engineSays(t, infoRootful)
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
	err := confirmRootfulDocker()
	if err == nil {
		t.Fatal("a quiet run on a rootful Docker went on without acceptance")
	}
	for _, want := range []string{"root", "--accept-rootful-docker", core.RootlessGuideURL} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal %q does not name %q", err, want)
		}
	}
	if logged() != "" {
		t.Errorf("the check itself logged before the refusal was reported: %s", logged())
	}
}

func TestRootfulDockerAsksOnceAndStoresYes(t *testing.T) {
	defer testSetup(t)()
	logged := rootfulFixture(t)
	engineSays(t, infoRootful)
	asked := asksAnswering(t, true)
	if err := confirmRootfulDocker(); err != nil {
		t.Fatal(err)
	}
	if *asked != 1 || !core.RootfulDockerAccepted() {
		t.Fatalf("asked %d times, accepted %v", *asked, core.RootfulDockerAccepted())
	}
	// the next run: no question, one warning line
	before := strings.Count(logged(), core.RootlessGuideURL)
	if err := confirmRootfulDocker(); err != nil {
		t.Fatal(err)
	}
	if *asked != 1 {
		t.Errorf("asked again after a yes")
	}
	if n := strings.Count(logged(), core.RootlessGuideURL) - before; n != 1 {
		t.Errorf("%d warning lines on an accepted run, want 1", n)
	}
}

func TestRootfulDockerNoIsRefused(t *testing.T) {
	defer testSetup(t)()
	rootfulFixture(t)
	engineSays(t, infoRootful)
	asked := asksAnswering(t, false)
	if err := confirmRootfulDocker(); err == nil || *asked != 1 || core.RootfulDockerAccepted() {
		t.Fatalf("err %v, asked %d, accepted %v", err, *asked, core.RootfulDockerAccepted())
	}
}

func TestRootlessAndDesktopPassSilently(t *testing.T) {
	for _, info := range []string{infoRootless, infoDesktop, "no list of options", ""} {
		t.Run(info, func(t *testing.T) {
			defer testSetup(t)()
			logged := rootfulFixture(t)
			engineSays(t, info)
			asked := asksAnswering(t, false)
			core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
			if err := confirmRootfulDocker(); err != nil || *asked != 0 || logged() != "" {
				t.Errorf("err %v, asked %d, logged %q", err, *asked, logged())
			}
		})
	}
}

func TestRootfulDockerDryRunWarnsAndGoesOn(t *testing.T) {
	defer testSetup(t)()
	logged := rootfulFixture(t)
	engineSays(t, infoRootful)
	asked := asksAnswering(t, false)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	if err := confirmRootfulDocker(); err != nil || *asked != 0 {
		t.Fatalf("err %v, asked %d", err, *asked)
	}
	if !strings.Contains(logged(), "this would be refused") {
		t.Errorf("no warning: %s", logged())
	}
}

// The takeover of a chemCLI folder is checked before it starts: without the
// acceptance nothing is taken over, and a yes is kept for the file the
// takeover writes.
func TestRootfulDockerComesBeforeTheTakeover(t *testing.T) {
	defer testSetup(t)()
	rootfulFixture(t)
	engineSays(t, infoRootful)
	asked := asksAnswering(t, true)
	core.PendingMigration = "0.2_to_3.0"
	t.Cleanup(func() { core.PendingMigration = "" })
	if err := confirmRootfulDocker(); err != nil || *asked != 1 || !core.RootfulDockerAccepted() {
		t.Fatalf("err %v, asked %d", err, *asked)
	}
	if i, j := strings.Index(rootStartup(t), "confirmRootfulDocker"), strings.Index(rootStartup(t), "handlePendingMigration"); i < 0 || j < 0 || i > j {
		t.Errorf("the start-up checks the engine at %d, the takeover at %d", i, j)
	}
}

func TestAcceptFlagIsStickyAndHonoursItsValue(t *testing.T) {
	defer testSetup(t)()
	flag := rootCmd.Flag("accept-rootful-docker")
	if flag == nil || flag.DefValue != "false" {
		t.Fatalf("flag %v", flag)
	}
	if err := core.PersistRootfulDockerAccepted(true); err != nil || !core.RootfulDockerAccepted() {
		t.Fatalf("not stored: %v", err)
	}
	if err := core.PersistRootfulDockerAccepted(false); err != nil || core.RootfulDockerAccepted() {
		t.Fatalf("not taken back: %v", err)
	}
}

// rootStartup is the source of the start-up hook of root.go.
func rootStartup(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	src, err := os.ReadFile(filepath.Join(filepath.Dir(file), "root.go"))
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}
