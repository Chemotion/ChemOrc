package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/history"
	"github.com/gomarten/marten"
)

// TestSingleOperationGate verifies the GUI's one-mutation-at-a-time contract:
// while an operation holds the gate, a second mutating request is rejected
// with 409, but GETs (status reads, /api/operations/current, console
// websocket, log streaming, ...) always pass through untouched — they must
// stay live even during a long-running operation. The gate exists to keep
// mutating docker operations from overlapping each other; it is NOT what
// protects core.Conf from concurrent access (that's SafeViper — see
// core/safe-viper.go and TestSafeViper_* in core/safe-viper_test.go). Serializing
// GETs too would let a single slow GET (listing users boots a fresh Rails
// process, multi-second) block every unrelated request for its entire
// duration, which the dashboard shows as "connection lost".
func TestSingleOperationGate(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	// occupy the gate as if a long docker operation were streaming
	release, ok := beginOperation("POST /api/instances/testinst/upgrade", "POST /api/instances/testinst/upgrade")
	if !ok {
		t.Fatalf("gate unexpectedly already held")
	}

	// 1. a second mutating request is rejected with 409 + the running op label
	req := httptest.NewRequest("POST", "/api/instances/testinst/start", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Errorf("expected 409 while gate held, got %d", rec.Code)
	}
	var busy map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &busy)
	if busy["status"] != "busy" || busy["operation"] != "POST /api/instances/testinst/upgrade" {
		t.Errorf("unexpected busy payload: %v", busy)
	}

	// 2. reads of every kind stay live while the gate is held — this is the
	// whole point of NOT gating GETs
	for _, req := range []*http.Request{
		httptest.NewRequest("GET", "/api/instances", nil),
		httptest.NewRequest("GET", "/api/instances/testinst", nil),
		httptest.NewRequest("GET", "/api/instances/testinst/users", nil),
		httptest.NewRequest("GET", "/api/instances/testinst/backup/external/exists", nil),
		httptest.NewRequest("GET", "/api/instances/testinst/logs", nil),
		httptest.NewRequest("GET", "/api/instances/testinst/console/ws", nil),
	} {
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code == http.StatusConflict {
			t.Errorf("expected %s to stay live while gate held, got 409", req.URL.Path)
		}
	}

	// 3. the current-operation endpoint reports the in-flight operation
	req = httptest.NewRequest("GET", "/api/operations/current", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	var cur map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &cur)
	if cur["active"] != true || cur["operation"] != "POST /api/instances/testinst/upgrade" {
		t.Errorf("unexpected current-operation payload: %v", cur)
	}

	// 4. after release the gate is free again for mutations too
	release()
	req = httptest.NewRequest("POST", "/api/instances/testinst/start", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code == http.StatusConflict {
		t.Errorf("gate not released: still 409 after release()")
	}
	req = httptest.NewRequest("GET", "/api/operations/current", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	cur = map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &cur)
	if cur["active"] != false {
		t.Errorf("expected no active operation after release, got %v", cur)
	}
}

// A dashboard operation that changes chemOrc's files is recorded in the
// history (when it is on) before the operation releases the gate.
func TestHistoryRecordsDashboardOperations(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed; skipping a test of the history of chemOrc's files")
	}
	teardown := apiTestSetup(t)
	defer teardown()
	coretest.AllPortsFree(t)         // the proxy's ports are named; the machine may use them
	t.Setenv("GIT_DIR", t.TempDir()) // must not redirect chemOrc's git calls

	if err := history.HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	server := NewServer()
	payload := []byte(`{"proxyType":"nginx","httpPort":80,"httpsPort":443,"ssl":false}`)
	req, _ := http.NewRequest("POST", "/api/system/proxy/configure", bytes.NewBuffer(payload))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	server.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("configure failed: %d %s", rr.Code, rr.Body.String())
	}

	work := core.WorkDir
	cmd := exec.Command("git", "--git-dir="+work+"/"+core.HistoryDirName+"/"+core.HistoryGitDirName, "--work-tree="+work, "log", "--format=%s|%b")
	cmd.Env = []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "HOME=" + work}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	log := string(out)
	if !strings.HasPrefix(log, "POST /api/system/proxy/configure: proxy/compose.yml") || !strings.Contains(log, "Chemorc-Iface: gui") {
		t.Errorf("the dashboard's operation was not recorded as expected:\n%s", log)
	}
}

// An operation that panics still lets the gate and the operation lock go:
// the next change is not refused as "busy" until the dashboard restarts.
func TestAPanickingOperationReleasesTheGate(t *testing.T) {
	defer apiTestSetup(t)()
	server := NewServer()
	server.POST("/api/test-panic", func(c *marten.Ctx) error { panic("an operation blew up") })
	rec := httptest.NewRecorder()
	func() {
		defer func() { _ = recover() }() // whether the server answers or re-panics
		server.ServeHTTP(rec, httptest.NewRequest("POST", "/api/test-panic", nil))
	}()
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("POST", "/api/instances/testinst/stop", nil))
	if rec.Code == http.StatusConflict {
		t.Errorf("the next operation was refused as busy: %s", rec.Body.String())
	}
}

// A panic while the history records the hand edits before an operation
// still lets the gate go.
func TestAPanicBeforeTheOperationReleasesTheGate(t *testing.T) {
	defer apiTestSetup(t)()
	orig := historyBeforeAction
	t.Cleanup(func() { historyBeforeAction = orig })
	historyBeforeAction = func(string) { panic("the history blew up") }
	server := NewServer()
	server.POST("/api/test-noop", func(c *marten.Ctx) error { return c.OK(marten.M{}) })
	func() {
		defer func() { _ = recover() }()
		server.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/test-noop", nil))
	}()
	historyBeforeAction = orig
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("POST", "/api/test-noop", nil))
	if rec.Code == http.StatusConflict {
		t.Errorf("the next operation was refused as busy: %s", rec.Body.String())
	}
}

// A streamed operation answers 200 and says in its last line whether it
// worked; the history records a failed one as failed.
func TestAFailedStreamIsRecordedAsFailed(t *testing.T) {
	defer apiTestSetup(t)()
	orig := historyRecord
	t.Cleanup(func() { historyRecord = orig })
	var failed []bool
	historyRecord = func(_, _ string, f bool) { failed = append(failed, f) }
	server := NewServer()
	server.POST("/api/test-stream", func(c *marten.Ctx) error {
		return streamVirtualizerAction(c, "testinst", func() error { return errors.New("it broke") })
	})
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("POST", "/api/test-stream", nil))
	if rec.Code != http.StatusOK || len(failed) != 1 || !failed[0] {
		t.Errorf("status %d, recorded failed=%v", rec.Code, failed)
	}
}
