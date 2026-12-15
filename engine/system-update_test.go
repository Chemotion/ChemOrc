package engine

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/chigopher/pathlib"
)

// TestSelfUpdateNonexistentCurrentExecutableDoesNotPanic is the regression
// guard for SelfUpdate's os.Stat of the currently-running executable: its
// error must not be discarded before calling stat.Mode(), because a nil
// os.FileInfo panics there. (A bare os.Args[0] from a $PATH lookup would have
// made it fail; the path comes from os.Executable, but a stat can still fail.)
func TestSelfUpdateNonexistentCurrentExecutableDoesNotPanic(t *testing.T) {
	coretest.CoreTestFixture(t)

	origCurrentExecutable := currentExecutable
	origDownloadFile := core.DownloadFile
	t.Cleanup(func() {
		currentExecutable = origCurrentExecutable
		core.DownloadFile = origDownloadFile
	})

	missing := filepath.Join(t.TempDir(), "does-not-exist-chemOrc")
	currentExecutable = func() (string, error) { return missing, nil }

	core.DownloadFile = func(fileURL, downloadLocation string) (pathlib.Path, error) {
		path := pathlib.NewPath(downloadLocation)
		_ = path.WriteFile([]byte("fake binary content"))
		return *path, nil
	}

	// Must not panic.
	SelfUpdate("v9.9.9")

	// Since the "old" executable never existed, the rename-swap could never
	// have succeeded - the new version must NOT be persisted to Conf, or a
	// later `--version`/AutoCheckUpdate would believe an update happened
	// that never actually did.
	if got := core.Conf.GetString(core.JoinKey(core.StateWord, "version")); got != "" {
		t.Errorf("expected no version to be persisted after a failed swap, got %q", got)
	}
}

// The swap happens in the executable's own directory, whatever the
// current directory is; the asset is the one built for this OS/arch, not one
// named after the (renamed) binary; and the owner-execute bit is 0100, not
// decimal 100.
func TestSelfUpdateSwapsNextToTheExecutable(t *testing.T) {
	coretest.CoreTestFixture(t)
	binDir, elsewhere := t.TempDir(), t.TempDir()
	exe := filepath.Join(binDir, "my-renamed-chemOrc")
	if err := os.WriteFile(exe, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	origExe, origDownload := currentExecutable, core.DownloadFile
	origWd, _ := os.Getwd()
	t.Cleanup(func() { currentExecutable, core.DownloadFile = origExe, origDownload; _ = os.Chdir(origWd) })
	currentExecutable = func() (string, error) { return exe, nil }
	var gotURL string
	core.DownloadFile = func(fileURL, downloadLocation string) (pathlib.Path, error) {
		p := pathlib.NewPath(downloadLocation)
		if strings.HasSuffix(fileURL, core.ComposeFilename) {
			return *p, core.ToError("offline")
		}
		gotURL = fileURL
		return *p, p.WriteFile([]byte("new"))
	}
	if err := os.Chdir(elsewhere); err != nil {
		t.Fatal(err)
	}

	SelfUpdate("v9.9.9")

	asset, err := ReleaseAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Skipf("no release asset for this platform: %v", err)
	}
	if want := core.RepositoryGH + "/releases/download/v9.9.9/" + asset; gotURL != want {
		t.Errorf("downloaded %q, want %q", gotURL, want)
	}
	if got, _ := os.ReadFile(exe); string(got) != "new" {
		t.Errorf("%s holds %q, want the new version", exe, got)
	}
	if got, _ := os.ReadFile(exe + ".old"); string(got) != "old" {
		t.Errorf("old version not kept next to the executable: %q", got)
	}
	if stat, err := os.Stat(exe); err != nil || stat.Mode().Perm() != 0o740 {
		t.Errorf("new executable mode = %v (%v), want 0740 (0640 | 0100)", stat.Mode().Perm(), err)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Errorf("the update wrote into the current directory: %v", entries)
	}
	if got := core.Conf.GetString(core.JoinKey(core.StateWord, "version")); got != "v9.9.9" {
		t.Errorf("cli_state.version = %q, want v9.9.9", got)
	}
}

// A dry run of the self-update downloads nothing and leaves the executable
// and the configuration as they are.
func TestSelfUpdateDryRunChangesNothing(t *testing.T) {
	coretest.CoreTestFixture(t)
	binDir := t.TempDir()
	exe := filepath.Join(binDir, "chemOrc")
	if err := os.WriteFile(exe, []byte("old"), 0o750); err != nil {
		t.Fatal(err)
	}
	origExe, origDownload := currentExecutable, core.DownloadFile
	t.Cleanup(func() { currentExecutable, core.DownloadFile = origExe, origDownload })
	currentExecutable = func() (string, error) { return exe, nil }
	core.DownloadFile = func(fileURL, downloadLocation string) (pathlib.Path, error) {
		t.Errorf("a dry run downloaded %s to %s", fileURL, downloadLocation)
		p := pathlib.NewPath(downloadLocation)
		return *p, p.WriteFile([]byte("new"))
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)

	SelfUpdate("v9.9.9")

	if entries, _ := os.ReadDir(binDir); len(entries) != 1 {
		t.Errorf("the dry run changed the executable's folder: %v", entries)
	}
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Errorf("%s holds %q after a dry run", exe, got)
	}
	if got := core.Conf.GetString(core.JoinKey(core.StateWord, "version")); got != "" {
		t.Errorf("a dry run recorded version %q", got)
	}
}

func TestReleaseAssetName(t *testing.T) {
	if name, err := ReleaseAssetName("linux", "amd64"); err != nil || name != "chemOrc" {
		t.Errorf("linux/amd64 = %q, %v", name, err)
	}
	if _, err := ReleaseAssetName("plan9", "386"); err == nil {
		t.Error("plan9/386: want an error, no such release")
	}
}

// ReleaseAssets must name exactly what the release workflow builds.
func TestReleaseAssetsMatchReleaseWorkflow(t *testing.T) {
	raw, err := os.ReadFile("../.github/workflows/release-cli.yml")
	if err != nil {
		t.Fatal(err)
	}
	build := regexp.MustCompile(`GOOS=(\S+)\s+GOARCH=(\S+)\s+go\s+build\b.*\s-o\s+(\S+)`)
	built := map[string]string{}
	for _, m := range build.FindAllStringSubmatch(string(raw), -1) {
		built[m[1]+"/"+m[2]] = m[3]
	}
	if !reflect.DeepEqual(built, core.ReleaseAssets) {
		t.Errorf("release workflow builds %v; ReleaseAssets says %v", built, core.ReleaseAssets)
	}
}

// A tag such as 3.0.0-rc.1 must not become the latest release, which every
// installation is offered as an update.
func TestReleaseWorkflowMarksPreReleases(t *testing.T) {
	raw, err := os.ReadFile("../.github/workflows/release-cli.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "prerelease: ${{ contains(github.ref_name, '-') }}") {
		t.Error("the release workflow doesn't mark a tag with a hyphen as a pre-release")
	}
}

func TestOlderThanThis(t *testing.T) {
	orig := core.VersionCLI
	t.Cleanup(func() { core.VersionCLI = orig })
	for _, c := range []struct {
		running, latest string
		older           bool
	}{
		{"3.0.0-rc.1", "0.2.33", true},
		{"3.0.0-rc.1", "3.0.0", false},
		{"3.0.0-rc.2", "3.0.0-rc.1", true},
		{"3.0.0", "3.0.0", false},
		{"3.0.0", "3.0.1", false},
		{"3.0.0", "latest", false},
	} {
		core.VersionCLI = c.running
		if got := OlderThanThis(c.latest); got != c.older {
			t.Errorf("running %s, latest %s: older = %v", c.running, c.latest, got)
		}
	}
}

// stubUpdateSources replaces GitHub and the compose download; it returns a
// counter of GitHub calls.
func stubUpdateSources(t *testing.T, latest string, downloadErr error) *int {
	t.Helper()
	origLatest, origDownload := GetLatestVersion, core.DownloadFile
	t.Cleanup(func() { GetLatestVersion, core.DownloadFile = origLatest, origDownload })
	calls := 0
	GetLatestVersion = func() string { calls++; return latest }
	core.DownloadFile = func(_, dest string) (pathlib.Path, error) {
		if downloadErr != nil {
			return pathlib.Path{}, downloadErr
		}
		path := pathlib.NewPath(dest)
		return *path, path.WriteFile([]byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.1\n"))
	}
	core.ReleaseConfigLock()
	return &calls
}

// The check runs before every command, so between daily checks it must not
// touch the network (not query GitHub on every command).
func TestAutoCheckUpdateSkipsNetworkWithinInterval(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	calls := stubUpdateSources(t, "9.9.9", nil)
	core.Conf.Set(core.JoinKey(core.StateWord, "version_checked_on"), time.Now().Add(-time.Hour))

	if AutoCheckUpdate() {
		t.Error("reported an update without checking")
	}
	if *calls != 0 {
		t.Errorf("queried GitHub %d times within the check interval", *calls)
	}
}

// A failed compose download must only warn: going through
// ParseCompose's logFatal would abort whatever command the user had typed.
func TestAutoCheckUpdateNetworkFailureDoesNotAbort(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	stubUpdateSources(t, "9.9.9", errors.New("network unreachable"))
	core.Conf.Set(core.JoinKey(core.StateWord, "version_checked_on"), time.Now().Add(-48*time.Hour))

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("AutoCheckUpdate aborted on a network failure: %v", r)
		}
	}()
	if !AutoCheckUpdate() {
		t.Error("the newer chemOrc release should still be reported")
	}
}

// A due check refreshes latest_eln and records the check time.
func TestAutoCheckUpdateRefreshesLatestEln(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	calls := stubUpdateSources(t, core.VersionCLI, nil)
	core.Conf.Set(core.JoinKey(core.StateWord, "version_checked_on"), time.Now().Add(-48*time.Hour))

	if AutoCheckUpdate() {
		t.Error("reported an update although GitHub has the current version")
	}
	if *calls != 1 {
		t.Errorf("GitHub queried %d times, want 1", *calls)
	}
	if got := core.Conf.GetString(core.JoinKey(core.StateWord, "latest_eln")); got != "4.0.1" {
		t.Errorf("latest_eln = %q, want 4.0.1", got)
	}
	if time.Since(core.Conf.GetTime(core.JoinKey(core.StateWord, "version_checked_on"))) > time.Minute {
		t.Error("check time not updated")
	}
}
