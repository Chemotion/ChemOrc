package patch

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// shortFeedLimits makes the network's time limits short and counts the
// local test server as GitHub.
func shortFeedLimits(t *testing.T) {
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

// The index comes through NetGetBytes and a patch file through
// DownloadFile; a 5xx, an oversized answer and a server that never answers
// are errors, the last within the time limit.
func TestNetFeedGet(t *testing.T) {
	patchTestSetup(t, &patchFake{})
	shortFeedLimits(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.yml":
			_, _ = w.Write([]byte("schema: 1\n"))
		case "/CP-2026-0001/v1.patch":
			_, _ = w.Write(feedPatchFile("CP-2026-0001", 1))
		case "/broken.yml":
			w.WriteHeader(http.StatusBadGateway)
		case "/hang.yml":
			<-release
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	defer close(release)

	if got, err := netFeedGet(srv.URL+"/index.yml", 100); err != nil || string(got) != "schema: 1\n" {
		t.Errorf("index: %q, %v", got, err)
	}
	if _, err := netFeedGet(srv.URL+"/index.yml", 4); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("oversized index: %v", err)
	}
	if got, err := netFeedGet(srv.URL+"/CP-2026-0001/v1.patch", 1<<20); err != nil || string(got) != string(feedPatchFile("CP-2026-0001", 1)) {
		t.Errorf("patch file: %q, %v", got, err)
	}
	if _, err := netFeedGet(srv.URL+"/CP-2026-0001/v1.patch", 4); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("oversized patch file: %v", err)
	}
	if _, err := netFeedGet(srv.URL+"/missing.patch", 1<<20); err == nil {
		t.Error("a missing patch file was not an error")
	}
	if _, err := netFeedGet(srv.URL+"/broken.yml", 100); err == nil {
		t.Error("a 502 was not an error")
	}
	started := time.Now()
	if _, err := netFeedGet(srv.URL+"/hang.yml", 100); err == nil || time.Since(started) > 2*time.Second {
		t.Errorf("hanging server: %v after %s", err, time.Since(started))
	}
	if _, err := netFeedGet("https://raw.githubusercontent.com/x/index.yml", 100); err == nil || !strings.Contains(err.Error(), "tests don't download") {
		t.Errorf("a test reached the network: %v", err)
	}
}

// Once GitHub failed in a run, the index is not asked for again: the cache
// is used, and the command goes on.
func TestLoadFeedIndexSkipsGitHubAfterAFailure(t *testing.T) {
	patchTestSetup(t, &patchFake{})
	shortFeedLimits(t)
	fx := newFixture()
	fx.addEntry("CP-2026-0001", 1, "high", "global", ">=4.0.0")
	stubFeed(t, fx)
	if _, err := LoadFeedIndex(RefreshAlways); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer srv.Close()
	if _, err := netFeedGet(srv.URL+"/index.yml", 100); err == nil || !core.GitHubFailedThisRun() {
		t.Fatalf("the failure was not recorded: %v", err)
	}
	fx.gets = nil
	fi, err := LoadFeedIndex(RefreshAlways)
	if err != nil || fi.Source != "cache" || len(fx.gets) != 0 {
		t.Errorf("after a failure: %+v, %v, downloads %v", fi, err, fx.gets)
	}
}

// An index that is not published yet (404) is no error and no warning;
// any other trouble stays one, and an installation that had an index keeps
// using it.
func TestNotPublishedIndexIsNoError(t *testing.T) {
	patchTestSetup(t, &patchFake{})
	fx := newFixture()
	fx.addEntry("CP-2026-0001", 1, "high", "global", ">=4.0.0")
	stubFeed(t, fx)
	answer := func(err error) { feedGet = func(string, int64) ([]byte, error) { return nil, err } }

	answer(core.ToError("%s answered 404: %w", core.PatchFeedIndexURL, errNotFound))
	if _, err := LoadFeedIndex(RefreshAlways); !errors.Is(err, ErrFeedNotPublished) {
		t.Fatalf("404: %v", err)
	}
	report, err := AvailablePatches("inst1", true, "")
	if err != nil || !report.NotPublished || len(report.Lines) != 0 {
		t.Errorf("report %+v, %v", report, err)
	}
	if ReadFeedState().NotPublished.IsZero() {
		t.Error("the state does not say that nothing is published")
	}

	answer(core.ToError("%s answered 502", core.PatchFeedIndexURL))
	if _, err := LoadFeedIndex(RefreshAlways); err == nil || errors.Is(err, ErrFeedNotPublished) || !errors.Is(err, ErrNoFeedIndex) {
		t.Errorf("502: %v", err)
	}

	// with an index downloaded before, a 404 keeps the present behaviour: the copy is used
	feedGet = func(string, int64) ([]byte, error) { return fx.indexBytes(t), nil }
	if _, err := LoadFeedIndex(RefreshAlways); err != nil {
		t.Fatal(err)
	}
	if !ReadFeedState().NotPublished.IsZero() {
		t.Error("an index was published, but the state still says it is not")
	}
	answer(core.ToError("%s answered 404: %w", core.PatchFeedIndexURL, errNotFound))
	if fi, err := LoadFeedIndex(RefreshAlways); err != nil || fi.Source != "cache" {
		t.Errorf("404 with a cache: %+v, %v", fi, err)
	}
}

// Only an answer of 404 for the index is "not found"; a 5xx is not.
func TestNetFeedGetTellsNotFoundFromFailure(t *testing.T) {
	patchTestSetup(t, &patchFake{})
	shortFeedLimits(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/broken.yml" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	if _, err := netFeedGet(srv.URL+"/index.yml", 100); !errors.Is(err, errNotFound) {
		t.Errorf("404: %v", err)
	}
	if _, err := netFeedGet(srv.URL+"/broken.yml", 100); err == nil || errors.Is(err, errNotFound) {
		t.Errorf("502: %v", err)
	}
}
