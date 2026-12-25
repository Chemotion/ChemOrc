package engine

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/rs/zerolog"
)

// shortLimits shortens the network limits and makes the test servers count
// as GitHub, for one test.
func shortLimits(t *testing.T) {
	t.Helper()
	origTimeouts, origHosts := core.NetTimeouts, core.GitHubHosts
	core.NetTimeouts = core.NetTimeoutSet{Connect: 150 * time.Millisecond, Stall: 200 * time.Millisecond, Request: 300 * time.Millisecond}
	core.GitHubHosts = []string{"127.0.0.1"}
	core.ResetGitHubRunState()
	t.Cleanup(func() {
		core.NetTimeouts, core.GitHubHosts = origTimeouts, origHosts
		core.ResetGitHubRunState()
	})
}

// hangingServer accepts requests and never answers.
func hangingServer(t *testing.T) *httptest.Server {
	t.Helper()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	t.Cleanup(func() { close(release); srv.Close() })
	return srv
}

// The update check reports "nothing newer" when GitHub does not answer, and
// does so within the limit.
func TestGetLatestVersionFallsBackWhenGitHubHangs(t *testing.T) {
	coretest.CoreTestFixture(t)
	shortLimits(t)
	srv := hangingServer(t)
	orig := githubAPIBase
	githubAPIBase = srv.URL
	t.Cleanup(func() { githubAPIBase = orig })
	started := time.Now()
	if got := GetLatestVersion(); got != core.VersionCLI {
		t.Errorf("got %q, want the running version %q", got, core.VersionCLI)
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("took %s", took)
	}
}

func TestGetLatestVersionReadsTheAnswer(t *testing.T) {
	coretest.CoreTestFixture(t)
	shortLimits(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"tag_name":"v9.9.9"}`)) }))
	defer srv.Close()
	orig := githubAPIBase
	githubAPIBase = srv.URL
	t.Cleanup(func() { githubAPIBase = orig })
	if got := GetLatestVersion(); got != "v9.9.9" {
		t.Errorf("got %q", got)
	}
}

// The daily check must not fail or block the command when GitHub hangs, and
// must not wait again for the second request.
func TestAutoCheckUpdateWithGitHubHangingContinues(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	shortLimits(t)
	srv := hangingServer(t)
	orig, origDownload := githubAPIBase, core.DownloadFile
	githubAPIBase = srv.URL
	downloads := 0
	core.DownloadFile = func(_, _ string) (string, error) {
		downloads++
		return "", core.ToError("unexpected")
	}
	t.Cleanup(func() { githubAPIBase, core.DownloadFile = orig, origDownload })
	core.Conf.Set(core.JoinKey(core.StateWord, "version_checked_on"), time.Now().Add(-48*time.Hour))
	core.ReleaseConfigLock()

	started := time.Now()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("the check aborted the command: %v", r)
		}
	}()
	if AutoCheckUpdate() {
		t.Error("reported an update that was never seen")
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("took %s", took)
	}
	if downloads != 0 {
		t.Errorf("asked GitHub %d more times after it had not answered", downloads)
	}
	if time.Since(core.Conf.GetTime(core.JoinKey(core.StateWord, "version_checked_on"))) > time.Minute {
		t.Error("the failed check was not recorded, so every command would try again")
	}
}

// selfUpdateFixture sets up a binary to update and points the download at
// handler through the real DownloadFile.
func selfUpdateFixture(t *testing.T, handler http.HandlerFunc) (exe string) {
	t.Helper()
	coretest.CoreTestFixture(t)
	shortLimits(t)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	exe = filepath.Join(t.TempDir(), "chemOrc")
	if err := os.WriteFile(exe, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	origExe, origDownload := CurrentExecutable, core.DownloadFile
	t.Cleanup(func() { CurrentExecutable, core.DownloadFile = origExe, origDownload })
	CurrentExecutable = func() (string, error) { return exe, nil }
	stubDigest(t, "new binary")
	core.DownloadFile = func(_, dest string) (string, error) { return origDownload(srv.URL+"/chemOrc", dest) }
	return exe
}

// A download that hangs, stalls, is cut short or is refused leaves the
// running binary as it was, and nothing else beside it.
func TestSelfUpdateKeepsTheOldBinaryWhenTheDownloadFails(t *testing.T) {
	cases := map[string]func(release chan struct{}) http.HandlerFunc{
		"hangs": func(release chan struct{}) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { <-release }
		},
		"stalls": func(release chan struct{}) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", "100000")
				_, _ = w.Write([]byte("half"))
				w.(http.Flusher).Flush()
				<-release
			}
		},
		"cut short": func(chan struct{}) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", "100000")
				_, _ = w.Write([]byte("half"))
			}
		},
		"5xx": func(chan struct{}) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", http.StatusServiceUnavailable) }
		},
	}
	for name, makeHandler := range cases {
		t.Run(name, func(t *testing.T) {
			release := make(chan struct{})
			exe := selfUpdateFixture(t, makeHandler(release))
			t.Cleanup(func() { close(release) }) // runs before the server closes
			started := time.Now()
			if err := SelfUpdate("v9.9.9"); err == nil {
				t.Error("no error")
			}
			if took := time.Since(started); took > 2*time.Second {
				t.Errorf("took %s", took)
			}
			if got, _ := os.ReadFile(exe); string(got) != "old binary" {
				t.Errorf("the running binary changed: %q", got)
			}
			entries, _ := os.ReadDir(filepath.Dir(exe))
			if len(entries) != 1 {
				var names []string
				for _, e := range entries {
					names = append(names, e.Name())
				}
				t.Errorf("left beside the binary: %s", strings.Join(names, ", "))
			}
			if got := core.Conf.GetString(core.JoinKey(core.StateWord, "version")); got != "" {
				t.Errorf("recorded version %q for an update that did not happen", got)
			}
		})
	}
}

// Telemetry is not waited for beyond the limit either.
func TestTelemetryPostEndsWhenTheReceiverHangs(t *testing.T) {
	coretest.CoreTestFixture(t)
	shortLimits(t)
	srv := hangingServer(t)
	t.Setenv(core.TelemetryURLEnv, srv.URL)
	started := time.Now()
	if _, _, err := postTelemetry(core.TelemetryReportPath, []byte("{}"), TelemetrySignature{}); err == nil {
		t.Error("expected an error")
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("took %s", took)
	}
}

// The release file is not published yet (404): the daily check says so with
// one warning, not two, and still records that it ran.
func TestAutoCheckUpdateUnpublishedReleaseWarnsOnce(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	shortLimits(t)
	srv := httptest.NewServer(http.HandlerFunc(http.NotFound))
	defer srv.Close()
	origAPI, origDownload := githubAPIBase, core.DownloadFile
	githubAPIBase = srv.URL
	real := origDownload
	core.DownloadFile = func(_, dest string) (string, error) { return real(srv.URL+"/compose.yml", dest) }
	t.Cleanup(func() { githubAPIBase, core.DownloadFile = origAPI, origDownload })
	core.Conf.Set(core.JoinKey(core.StateWord, "version_checked_on"), time.Now().Add(-48*time.Hour))
	core.ReleaseConfigLock()

	var buf bytes.Buffer
	origLog := core.ZLog
	t.Cleanup(func() { core.ZLog = origLog })
	core.ZLog = zerolog.New(&buf)
	AutoCheckUpdate()
	n := 0 // the patch feed's own warning (the test's stub refuses it) is not this check's
	for line := range strings.SplitSeq(buf.String(), "\n") {
		if strings.Contains(line, `"level":"warn"`) && (strings.Contains(line, "compose.yml") || strings.Contains(line, "newer")) {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d warnings about the release check, want 1:\n%s", n, buf.String())
	}
	if time.Since(core.Conf.GetTime(core.JoinKey(core.StateWord, "version_checked_on"))) > time.Minute {
		t.Error("the check was not recorded")
	}
}

// A chemOrc newer than the one that last wrote chem_orc.yml, as after every
// update by hand, is nothing to warn about; an older one is.
func TestOnlyAnOlderProgramIsWarnedAbout(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	orig, origLog := core.VersionCLI, core.ZLog
	t.Cleanup(func() { core.VersionCLI, core.ZLog = orig, origLog })
	core.VersionCLI = "3.1.0"
	core.Conf.Set(core.JoinKey(core.StateWord, "version_checked_on"), time.Now())
	for recorded, warned := range map[string]bool{"3.1.0": false, "3.0.0": false, "3.1.0-rc.2": false, "3.2.0": true, "": false} {
		var buf bytes.Buffer
		core.ZLog = zerolog.New(&buf)
		core.Conf.Set(core.JoinKey(core.StateWord, "version"), recorded)
		AutoCheckUpdate()
		if got := strings.Contains(buf.String(), `"level":"warn"`); got != warned {
			t.Errorf("written by %q: warned %v, want %v\n%s", recorded, got, warned, buf.String())
		}
	}
}
