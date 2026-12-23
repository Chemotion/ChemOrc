package core

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

// shortNetTimeouts shortens the limits for one test.
func shortNetTimeouts(t *testing.T) {
	t.Helper()
	orig := NetTimeouts
	t.Cleanup(func() { NetTimeouts = orig })
	NetTimeouts = NetTimeoutSet{Connect: 150 * time.Millisecond, Stall: 200 * time.Millisecond, Request: 300 * time.Millisecond}
}

// noPartialFiles fails when dir holds anything.
func noPartialFiles(t *testing.T, dir string) {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		t.Errorf("left behind: %s", e.Name())
	}
}

func TestDownloadFileSucceedsAndRenamesIntoPlace(t *testing.T) {
	coreTestFixture(t)
	shortNetTimeouts(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("services: {}\n")) }))
	defer srv.Close()
	dir := t.TempDir()
	dest := filepath.Join(dir, "compose.yml")
	if _, err := DownloadFile(srv.URL, dest); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dest); string(got) != "services: {}\n" {
		t.Errorf("content: %q", got)
	}
	if _, err := os.Stat(dest + NetPartialSuffix); err == nil {
		t.Error("the temporary file is still there")
	}
}

// A server that accepts the connection and never answers ends within the
// connect limit, and leaves nothing behind.
func TestDownloadFileTimesOutWhenServerHangs(t *testing.T) {
	coreTestFixture(t)
	shortNetTimeouts(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	dir := t.TempDir()
	started := time.Now()
	_, err := DownloadFile(srv.URL, filepath.Join(dir, "f"))
	if err == nil {
		t.Fatal("expected a failure")
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("took %s, the limit is %s", took, NetTimeouts.Connect)
	}
	if !strings.Contains(err.Error(), "could not be reached") || !strings.Contains(err.Error(), "HTTPS_PROXY") {
		t.Errorf("the message should say what failed and what to do: %v", err)
	}
	noPartialFiles(t, dir)
}

// A body that stops in the middle is cut off by the stall limit, not left to
// hang, and the half file is removed.
func TestDownloadFileStallMidBodyLeavesNothing(t *testing.T) {
	coreTestFixture(t)
	shortNetTimeouts(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("first part"))
		w.(http.Flusher).Flush()
		<-release
	}))
	defer srv.Close()
	defer close(release)
	dir := t.TempDir()
	started := time.Now()
	_, err := DownloadFile(srv.URL, filepath.Join(dir, "f"))
	if err == nil {
		t.Fatal("expected a failure")
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("took %s, the stall limit is %s", took, NetTimeouts.Stall)
	}
	noPartialFiles(t, dir)
}

// A slow link that keeps delivering finishes, though it takes longer than
// the stall limit in total.
func TestDownloadFileSlowButWorkingFinishes(t *testing.T) {
	coreTestFixture(t)
	shortNetTimeouts(t)
	// gaps far below the stall limit (a busy CI machine with the race
	// detector stretches them), the whole well above it
	NetTimeouts.Stall = 500 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for range 6 {
			_, _ = w.Write([]byte("0123456789"))
			w.(http.Flusher).Flush()
			time.Sleep(150 * time.Millisecond)
		}
	}))
	defer srv.Close()
	dest := filepath.Join(t.TempDir(), "f")
	if _, err := DownloadFile(srv.URL, dest); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dest); len(got) != 60 {
		t.Errorf("got %d bytes", len(got))
	}
}

// A connection closed before the promised length is an incomplete download.
func TestDownloadFileShortBodyIsRejected(t *testing.T) {
	coreTestFixture(t)
	shortNetTimeouts(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("short"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	if _, err := DownloadFile(srv.URL, filepath.Join(dir, "f")); err == nil {
		t.Fatal("expected a failure")
	}
	noPartialFiles(t, dir)
}

func TestDownloadFileServerErrorAndClosedConnection(t *testing.T) {
	coreTestFixture(t)
	shortNetTimeouts(t)
	for name, handler := range map[string]http.HandlerFunc{
		"5xx": func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", http.StatusBadGateway) },
		"404": func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		"closed": func(w http.ResponseWriter, r *http.Request) {
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(handler)
			defer srv.Close()
			dir := t.TempDir()
			dest := filepath.Join(dir, "f")
			if err := os.WriteFile(dest, []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := DownloadFile(srv.URL, dest); err == nil {
				t.Fatal("expected a failure")
			}
			if got, _ := os.ReadFile(dest); string(got) != "old" {
				t.Errorf("an existing file was changed by a failed download: %q", got)
			}
			if _, err := os.Stat(dest + NetPartialSuffix); err == nil {
				t.Error("temporary file left behind")
			}
		})
	}
}

func TestNetGetBytesTimesOutAndRejects5xx(t *testing.T) {
	coreTestFixture(t)
	shortNetTimeouts(t)
	release := make(chan struct{})
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer hang.Close()
	defer close(release)
	started := time.Now()
	if _, _, err := NetGetBytes(hang.URL, nil, 1024); err == nil {
		t.Error("expected a timeout")
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("took %s", took)
	}
	// headers arrive, the body never ends: the total limit applies
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{"))
		w.(http.Flusher).Flush()
		time.Sleep(500 * time.Millisecond)
	}))
	defer slow.Close()
	started = time.Now()
	if _, _, err := NetGetBytes(slow.URL, nil, 1024); err == nil {
		t.Error("expected the body read to time out")
	}
	if took := time.Since(started); took > 800*time.Millisecond {
		t.Errorf("the body read took %s, the limit is %s", took, NetTimeouts.Request)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer bad.Close()
	if _, status, err := NetGetBytes(bad.URL, nil, 1024); err == nil || status != 503 {
		t.Errorf("a 503 is a failure: %d, %v", status, err)
	}
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "x/y" || !strings.HasPrefix(r.UserAgent(), NameCLI) {
			w.WriteHeader(400)
			return
		}
		_, _ = w.Write([]byte("hello"))
	}))
	defer ok.Close()
	if body, status, err := NetGetBytes(ok.URL, map[string]string{"Accept": "x/y"}, 1024); err != nil || status != 200 || string(body) != "hello" {
		t.Errorf("%q %d %v", body, status, err)
	}
}

// The client reads HTTP_PROXY / NO_PROXY from the environment.
func TestNetClientHonoursProxyEnvironment(t *testing.T) {
	coreTestFixture(t)
	shortNetTimeouts(t)
	var seen string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.String()
		_, _ = w.Write([]byte("via proxy"))
	}))
	defer proxy.Close()
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("http_proxy", proxy.URL)
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	body, _, err := NetGetBytes("http://files.example.test/compose.yml", nil, 1024)
	if err != nil || string(body) != "via proxy" || seen != "http://files.example.test/compose.yml" {
		t.Errorf("not sent through the proxy: %q %q %v", body, seen, err)
	}
	t.Setenv("NO_PROXY", "files.example.test")
	t.Setenv("no_proxy", "files.example.test")
	if _, _, err := NetGetBytes("http://files.example.test/compose.yml", nil, 1024); err == nil {
		t.Error("NO_PROXY should have made it connect directly (and fail here)")
	}
}

// --- reachability record and the one-week warning -----------------------

// githubFixture makes the test server count as GitHub, with a config file
// and a clock the test moves.
func githubFixture(t *testing.T) *time.Time {
	t.Helper()
	coreTestFixture(t)
	shortNetTimeouts(t)
	Conf.SetConfigFile(WorkPath(DefaultConfigFilepath))
	if err := os.WriteFile(Conf.ConfigFileUsed(), []byte("cli_state: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	origHosts, origNow := GitHubHosts, githubNow
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	GitHubHosts = []string{"127.0.0.1"}
	githubNow = func() time.Time { return now }
	githubWarned, githubFailedInRun = false, false
	t.Cleanup(func() { GitHubHosts, githubNow = origHosts, origNow; githubWarned, githubFailedInRun = false, false })
	return &now
}

func failingServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(502) }))
	t.Cleanup(srv.Close)
	return srv
}

func okServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("x")) }))
	t.Cleanup(srv.Close)
	return srv
}

func TestGitHubSuccessIsRecordedAndRewrittenOnlyAfterAnHour(t *testing.T) {
	srv := okServer(t)
	now := githubFixture(t)
	reachedKey := JoinKey(StateWord, GitHubReachedKey)
	if _, _, err := NetGetBytes(srv.URL, nil, 10); err != nil {
		t.Fatal(err)
	}
	first := Conf.GetTime(reachedKey)
	if !first.Equal(*now) {
		t.Fatalf("recorded %v, want %v", first, *now)
	}
	stat1, _ := os.Stat(Conf.ConfigFileUsed())
	*now = now.Add(30 * time.Minute)
	_, _, _ = NetGetBytes(srv.URL, nil, 10)
	if !Conf.GetTime(reachedKey).Equal(first) {
		t.Error("rewritten within the hour")
	}
	stat2, _ := os.Stat(Conf.ConfigFileUsed())
	if !stat2.ModTime().Equal(stat1.ModTime()) {
		t.Error("the file was rewritten within the hour")
	}
	*now = now.Add(45 * time.Minute)
	_, _, _ = NetGetBytes(srv.URL, nil, 10)
	if !Conf.GetTime(reachedKey).Equal(*now) {
		t.Error("not updated after more than an hour")
	}
}

// What a request to GitHub records in chem_orc.yml must still pass the
// schema: the next run validates the file before anything else.
func TestGitHubReachRecordPassesTheSchema(t *testing.T) {
	ok, failing := okServer(t), failingServer(t)
	now := githubFixture(t)
	valid := "version: \"3.0\"\ncli_state:\n  debug: false\n  quiet: true\n  selected: \"\"\n  version: 3.0.0\n"
	if err := os.WriteFile(Conf.ConfigFileUsed(), []byte(valid), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Conf.Reload(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NetGetBytes(ok.URL, nil, 10); err != nil {
		t.Fatal(err)
	}
	if err := ValidateConfig(Conf.ConfigFileUsed()); err != nil {
		t.Errorf("after a success: %v", err)
	}
	*now = now.Add(2 * time.Hour)
	_, _, _ = NetGetBytes(failing.URL, nil, 10)
	if Conf.GetString(JoinKey(StateWord, GitHubFailingSinceKey)) == "" {
		t.Fatal("the failure was not recorded")
	}
	if err := ValidateConfig(Conf.ConfigFileUsed()); err != nil {
		t.Errorf("after a failure: %v", err)
	}
}

func TestGitHubUnreachableWarnsAfterAWeek(t *testing.T) {
	bad, good := failingServer(t), okServer(t)
	now := githubFixture(t)
	buf, notified := captureLog(t)
	_, _, _ = NetGetBytes(good.URL, nil, 10) // reached on 2026-12-01
	*now = now.Add(3 * 24 * time.Hour)
	_, _, _ = NetGetBytes(bad.URL, nil, 10)
	if got := GitHubUnreachableNotice(*now); got != "" {
		t.Errorf("warned after 3 days: %s", got)
	}
	*now = now.Add(5 * 24 * time.Hour) // 8 days since the success
	_, _, _ = NetGetBytes(bad.URL, nil, 10)
	_, _, _ = NetGetBytes(bad.URL, nil, 10) // a second failure says nothing more
	notice := GitHubUnreachableNotice(*now)
	if !strings.Contains(notice, "has not reached GitHub since 2026-12-01") || !strings.Contains(notice, "air-gapped") {
		t.Errorf("notice: %q", notice)
	}
	warnings := 0
	for _, n := range *notified {
		if strings.HasPrefix(n, "warn|") && strings.Contains(n, "has not reached GitHub") {
			warnings++
		}
	}
	if warnings != 1 {
		t.Errorf("%d warnings, want exactly 1; log: %s", warnings, buf)
	}
	// reaching GitHub again clears it
	_, _, _ = NetGetBytes(good.URL, nil, 10)
	if got := GitHubUnreachableNotice(*now); got != "" {
		t.Errorf("still warning after success: %s", got)
	}
}

func TestGitHubNeverReachedCountsFromFirstFailure(t *testing.T) {
	bad := failingServer(t)
	now := githubFixture(t)
	captureLog(t)
	_, _, _ = NetGetBytes(bad.URL, nil, 10) // first failure on 2026-12-01
	*now = now.Add(6 * 24 * time.Hour)
	if got := GitHubUnreachableNotice(*now); got != "" {
		t.Errorf("warned after 6 days: %s", got)
	}
	*now = now.Add(2 * 24 * time.Hour)
	if got := GitHubUnreachableNotice(*now); !strings.Contains(got, "since 2026-12-01") {
		t.Errorf("notice: %q", got)
	}
}

func TestGitHubNoticeNeverOnAirgappedOrDisabledCheck(t *testing.T) {
	bad := failingServer(t)
	now := githubFixture(t)
	captureLog(t)
	_, _, _ = NetGetBytes(bad.URL, nil, 10)
	later := now.Add(10 * 24 * time.Hour)
	if GitHubUnreachableNotice(later) == "" {
		t.Fatal("setup: expected a notice")
	}
	Conf.Set(JoinKey(StateWord, "version_checked_on"), later.Add(876576*time.Hour))
	if got := GitHubUnreachableNotice(later); got != "" {
		t.Errorf("warned with the daily check switched off: %s", got)
	}
	Conf.Set(JoinKey(StateWord, "version_checked_on"), time.Time{})
	Conf.Set(JoinKey(StateWord, "airgap"), true)
	if got := GitHubUnreachableNotice(later); got != "" {
		t.Errorf("warned on an air-gapped installation: %s", got)
	}
}

func TestGitHubWarningInQuietModeOnlyGoesToTheLog(t *testing.T) {
	bad, good := failingServer(t), okServer(t)
	now := githubFixture(t)
	buf, notified := captureLog(t)
	_, _, _ = NetGetBytes(good.URL, nil, 10)
	*now = now.Add(9 * 24 * time.Hour)
	Conf.Set(JoinKey(StateWord, "quiet"), true)
	_, _, _ = NetGetBytes(bad.URL, nil, 10)
	for _, n := range *notified {
		if strings.Contains(n, "has not reached GitHub") {
			t.Errorf("quiet mode showed the warning: %s", n)
		}
	}
	if !strings.Contains(buf.String(), "has not reached GitHub") {
		t.Errorf("the warning is missing from the log: %s", buf)
	}
}

func TestFailureWithoutConfigFileIsNotWritten(t *testing.T) {
	bad := failingServer(t)
	githubFixture(t)
	_ = os.Remove(Conf.ConfigFileUsed())
	captureLog(t)
	_, _, _ = NetGetBytes(bad.URL, nil, 10)
	if _, err := os.Stat(Conf.ConfigFileUsed()); err == nil {
		t.Error("a config file was created by the record")
	}
}

// An unpublished release file answers 404 on every run: the failure warns
// once per URL in a run, and the caller can tell it was already warned about.
func TestDownloadFileWarnsOncePerURL(t *testing.T) {
	coreTestFixture(t)
	shortNetTimeouts(t)
	downloadWarnedMu.Lock()
	downloadWarned = map[string]bool{}
	downloadWarnedMu.Unlock()
	buf, _ := captureLog(t)
	srv := httptest.NewServer(http.HandlerFunc(http.NotFound))
	defer srv.Close()
	dest := filepath.Join(t.TempDir(), "f")
	for range 2 {
		_, err := DownloadFile(srv.URL+"/compose.yml", dest)
		if err == nil || !AlreadyLogged(err) {
			t.Fatalf("download error %v: want a failure marked as already logged", err)
		}
	}
	warnings := 0
	for _, line := range logLines(t, buf) {
		if line["level"] == "warn" {
			warnings++
		}
	}
	if warnings != 1 {
		t.Errorf("%d warnings for the same failing URL, want 1:\n%s", warnings, buf.String())
	}
}

// A mistyped path of a compose file is said to be one, not a failed download.
func TestDownloadFileRefusesWhatIsNoWebAddress(t *testing.T) {
	for _, name := range []string{"./none.yml", "none.yml", "/tmp/none/compose.yml", "ftp://example.org/x"} {
		_, err := DownloadFile(name, filepath.Join(t.TempDir(), "f"))
		if err == nil || !strings.Contains(err.Error(), name+" is neither an existing file nor a web address") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// A file the latest release doesn't have (an older release than this
// chemOrc) is no failure to warn about; the caller still gets the error. A
// file missing elsewhere, or a failing server, is.
func TestDownloadFileMissingInLatestReleaseIsNoWarning(t *testing.T) {
	status := http.StatusNotFound
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer srv.Close()
	for _, c := range []struct {
		path   string
		status int
		warns  bool
	}{
		{LatestReleaseFiles + "compose.yml", http.StatusNotFound, false},
		{LatestReleaseFiles + "matrix.yml", http.StatusForbidden, true},
		{"/releases/download/3.0.0/compose.yml", http.StatusNotFound, true},
	} {
		status = c.status
		var buf bytes.Buffer
		orig := ZLog
		ZLog = zerolog.New(&buf)
		_, err := DownloadFile(srv.URL+c.path, filepath.Join(t.TempDir(), "f"))
		ZLog = orig
		if err == nil || !AlreadyLogged(err) {
			t.Errorf("%s %d: %v", c.path, c.status, err)
		}
		if warned := strings.Contains(buf.String(), `"level":"warn"`); warned != c.warns || !strings.Contains(buf.String(), srv.URL+c.path) {
			t.Errorf("%s %d: warned %t, want %t: %s", c.path, c.status, warned, c.warns, buf.String())
		}
	}
}
