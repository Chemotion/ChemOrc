package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// dockerLog records what a route made chemOrc ask of the engine: the compose
// and docker calls (CallVirtualizer(Dir), ExecCommandDir) and the stdin each
// received, on top of the stubs apiTestSetup put in.
type dockerLog struct {
	mu    sync.Mutex
	calls []string // "<dir>: <args>" of a call that changes things, "exec: <args>" of a query
	stdin []string // the stdin of an exec call that had any
}

func (d *dockerLog) add(call string) {
	d.mu.Lock()
	d.calls = append(d.calls, call)
	d.mu.Unlock()
}

// has reports whether a recorded call contains part.
func (d *dockerLog) has(part string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.calls {
		if strings.Contains(c, part) {
			return true
		}
	}
	return false
}

// recordDocker wraps the stubs apiTestSetup installed (its teardown puts the
// originals back). answer may return (output, true) to answer an exec call
// itself.
func recordDocker(answer func(args string) ([]byte, bool)) *dockerLog {
	d := &dockerLog{}
	origVirt, origVirtDir, origExecDir := core.CallVirtualizer, core.CallVirtualizerDir, core.ExecCommandDir
	core.CallVirtualizer = func(args []string) error {
		d.add("virt: " + strings.Join(args, " "))
		return origVirt(args)
	}
	core.CallVirtualizerDir = func(dir string, args []string) error {
		d.add(filepath.Base(dir) + ": " + strings.Join(args, " "))
		return origVirtDir(dir, args)
	}
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		d.add("exec: " + joined)
		if stdin != nil {
			body, _ := io.ReadAll(stdin)
			d.mu.Lock()
			d.stdin = append(d.stdin, string(body))
			d.mu.Unlock()
			stdin = bytes.NewReader(body)
		}
		if answer != nil {
			if out, ok := answer(joined); ok {
				return out, nil
			}
		}
		return origExecDir(dir, stdin, name, args...)
	}
	return d
}

func doRequest(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	return rec
}

// streamStatus is the status line a streamed operation ends with.
func streamStatus(t *testing.T, rec *httptest.ResponseRecorder) (status, message string) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
	var last struct{ Status, Message string }
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatalf("a streamed answer ends with a status line, got %q", rec.Body.String())
	}
	return last.Status, last.Message
}

// addSecondInstance puts a second, stopped instance "other" in chem_orc.yml
// with a folder holding a compose file.
func addSecondInstance(t *testing.T) string {
	t.Helper()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "other", "name"), "other-67890")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "other", "accessAddress"), "http://localhost:4001")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "other", "image"), "eln-image-4.0.2")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "other", "port"), 4001)
	if err := core.WriteConfig(false); err != nil {
		t.Fatal(err)
	}
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, "other-67890")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte("services:\n  eln:\n    image: e\n")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPingRoute(t *testing.T) {
	defer apiTestSetup(t)()
	rec := doRequest(t, "GET", "/api/instances/testinst/ping", "")
	var out map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || out["ping"] != "200 OK" {
		t.Errorf("ping: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, "GET", "/api/instances/nosuch/ping", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("ping of an unknown instance: %d, want 400", rec.Code)
	}
}

// Reset takes the containers down, removes the app volume and brings them
// back; it refuses while the instance runs, and a dry run asks the engine
// for nothing.
func TestResetRoute(t *testing.T) {
	defer apiTestSetup(t)()
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: e\n")); err != nil {
		t.Fatal(err)
	}
	log := recordDocker(func(args string) ([]byte, bool) {
		if strings.HasPrefix(args, "volume rm") {
			return []byte("testinst-12345_chemotion_app"), true
		}
		return nil, false
	})

	apiTestRunningState = true
	rec := doRequest(t, "POST", "/api/instances/testinst/reset", "")
	if status, _ := streamStatus(t, rec); status != "error" || log.has("volume rm") {
		t.Errorf("reset of a running instance: %q, volume removed %t", rec.Body.String(), log.has("volume rm"))
	}

	apiTestRunningState = false
	rec = doRequest(t, "POST", "/api/instances/testinst/reset?dry-run=true", "")
	if status, _ := streamStatus(t, rec); status != "success" || log.has("volume rm") || log.has("down") {
		t.Errorf("dry-run reset: %q, calls %v", rec.Body.String(), log.calls)
	}

	rec = doRequest(t, "POST", "/api/instances/testinst/reset", "")
	if status, msg := streamStatus(t, rec); status != "success" {
		t.Fatalf("reset: %s %s (%q)", status, msg, rec.Body.String())
	}
	if !log.has("testinst-12345: compose down") || !log.has("volume rm testinst-12345_chemotion_app") || !log.has("compose up") {
		t.Errorf("reset did not take down, remove the volume and bring up again: %v", log.calls)
	}
	if rec := doRequest(t, "POST", "/api/instances/nosuch/reset", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("reset of an unknown instance: %d, want 400", rec.Code)
	}
}

// Unlock clears the lock of the user the address or the abbreviation names,
// in a running instance, in one call; an unknown user is 404, several are
// 409 with the matches, a bad address 400, a stopped instance 400.
func TestUnlockUserRoute(t *testing.T) {
	defer apiTestSetup(t)()
	apiTestRunningState = true
	apiTestUserExists = true
	const jane = `{"id":1,"email":"test@example.com","abbr":"TT","name":"first last"}`
	var log *dockerLog
	// the user is test@example.com, TT for short; any other key matches no one
	log = recordDocker(func(args string) ([]byte, bool) {
		if !strings.Contains(args, "locked_at") {
			return nil, false
		}
		log.mu.Lock()
		last := log.stdin[len(log.stdin)-1]
		log.mu.Unlock()
		if !strings.Contains(last, `"user":"test@example.com"`) && !strings.Contains(last, `"user":"TT"`) {
			return []byte(`{"found":[]}`), true
		}
		return []byte(`{"found":[` + jane + `],"result":"unlocked"}`), true
	})
	const path = "/api/instances/testinst/users/test@example.com/unlock"

	for _, p := range []string{path, "/api/instances/testinst/users/TT/unlock"} {
		rec := doRequest(t, "POST", p, "")
		var out map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || out["message"] != "User unlocked successfully" {
			t.Fatalf("unlock %s: %d %s", p, rec.Code, rec.Body.String())
		}
	}
	// the key went by stdin, never into the script
	log.mu.Lock()
	asked := strings.Join(log.stdin, "\n")
	log.mu.Unlock()
	if !log.has("locked_at") || strings.Contains(strings.Join(log.calls, "\n"), "test@example.com") {
		t.Errorf("the lock was not looked up in the script, or the key is in it: %v", log.calls)
	}
	if !strings.Contains(asked, `"user":"test@example.com"`) || !strings.Contains(asked, `"user":"TT"`) {
		t.Errorf("stdin did not carry both keys: %v", log.stdin)
	}

	if rec := doRequest(t, "POST", "/api/instances/testinst/users/nobody@example.com/unlock", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown user: %d, want 404", rec.Code)
	}
	if rec := doRequest(t, "POST", "/api/instances/testinst/users/nobody/unlock", ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "nobody") {
		t.Errorf("unknown abbreviation: %d %s, want 404 naming the key", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, "POST", "/api/instances/testinst/users/not@address/unlock", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("bad address: %d, want 400", rec.Code)
	}
	apiTestRunningState = false
	if rec := doRequest(t, "POST", path, ""); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "must be Up") {
		t.Errorf("stopped instance: %d %s", rec.Code, rec.Body.String())
	}
}

// Removing an instance takes its containers down, deletes its folder and
// forgets it, and keeps its backups; the last instance is refused.
func TestDeleteInstanceRoute(t *testing.T) {
	defer apiTestSetup(t)()
	if rec := doRequest(t, "DELETE", "/api/instances/testinst", ""); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "only instance") {
		t.Errorf("the only instance: %d %s", rec.Code, rec.Body.String())
	}
	dir := addSecondInstance(t)
	if rec := doRequest(t, "DELETE", "/api/instances/nosuch", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown instance: %d, want 400", rec.Code)
	}
	backupDir := filepath.Join(dir, core.InstanceBackupFolder)
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backupDir, "set.manifest.yml"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	log := recordDocker(nil)

	rec := doRequest(t, "DELETE", "/api/instances/other?dry-run=true", "")
	if status, _ := streamStatus(t, rec); status != "success" {
		t.Errorf("dry-run remove: %q", rec.Body.String())
	}
	if _, err := os.Stat(dir); err != nil || len(core.AllInstances()) != 2 {
		t.Errorf("a dry run removed something: %v, instances %v", err, core.AllInstances())
	}

	rec = doRequest(t, "DELETE", "/api/instances/other", "")
	if status, msg := streamStatus(t, rec); status != "success" {
		t.Fatalf("remove: %s %s (%q)", status, msg, rec.Body.String())
	}
	if !log.has("other-67890: compose down --remove-orphans --volumes") {
		t.Errorf("the containers were not taken down: %v", log.calls)
	}
	if got := core.AllInstances(); len(got) != 1 || got[0] != "testinst" {
		t.Errorf("instances after the removal: %v", got)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the instance folder is still there: %v", err)
	}
	kept, _ := filepath.Glob(filepath.Join(core.WorkDir, core.InstancesWord, "other-67890.removed-*", core.InstanceBackupFolder, "set.manifest.yml"))
	if len(kept) != 1 {
		t.Errorf("the backups were not kept aside: %v", kept)
	}
}

// Deleting an instance's backups with it keeps the logins of its remote
// places, and the answer says so.
func TestDeleteInstanceWithBackupsKeepsRemoteLogins(t *testing.T) {
	defer apiTestSetup(t)()
	addSecondInstance(t)
	if err := core.UpdateInstanceCredentials("other-67890", "test", func(c *core.InstanceCredentials) error {
		c.Places = map[string]core.CredentialsPlace{core.BackupKindArchive: {Location: "s3:https://s3.example.org/b/other"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	recordDocker(nil)
	rec := doRequest(t, "DELETE", "/api/instances/other?withBackups=true", "")
	status, msg := streamStatus(t, rec)
	if status != "success" || !strings.Contains(msg, "the logins of the remote places") || !strings.Contains(msg, "other-67890"+core.RemovedFolderInfix) {
		t.Errorf("remove: %s %q", status, msg)
	}
}

// The proxy and Dozzle companions start and stop through compose in their
// own folders; not configured is an error for start and nothing to do for
// stop.
func TestProxyAndDozzleStartStopRoutes(t *testing.T) {
	for _, c := range []struct {
		name string
		dir  func() string
	}{
		{"proxy", func() string { return core.ProxyCompanion.Dir() }},
		{"dozzle", func() string { return core.DozzleCompanion.Dir() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			defer apiTestSetup(t)()
			log := recordDocker(nil)
			start, stop := "/api/system/"+c.name+"/start", "/api/system/"+c.name+"/stop"

			if rec := doRequest(t, "POST", start, ""); rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "not configured") {
				t.Errorf("start unconfigured: %d %s", rec.Code, rec.Body.String())
			}
			if rec := doRequest(t, "POST", stop, ""); rec.Code != http.StatusOK || len(log.calls) != 0 {
				t.Errorf("stop unconfigured: %d %s, calls %v", rec.Code, rec.Body.String(), log.calls)
			}

			dir := c.dir()
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, core.ComposeFilename), []byte("services: {}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			base := filepath.Base(dir)
			if rec := doRequest(t, "POST", start, ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success"`) || !log.has(base+": compose up -d") {
				t.Errorf("start: %d %s, calls %v", rec.Code, rec.Body.String(), log.calls)
			}
			if rec := doRequest(t, "POST", stop, ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success"`) || !log.has(base+": compose down") {
				t.Errorf("stop: %d %s, calls %v", rec.Code, rec.Body.String(), log.calls)
			}
		})
	}
}

// The cleanup lists this installation's stale resources and prunes them,
// never a foreign one.
func TestPruneStaleResourcesRoute(t *testing.T) {
	defer apiTestSetup(t)()
	const mine = "this-installation"
	core.Conf.Set(core.JoinKey(core.InstallationWord, "previous_ids"), []string{mine})
	list := func(args string) ([]byte, bool) {
		if strings.HasPrefix(args, "ps -a --filter label=net.chemotion.orc.project") {
			return []byte("c1\tgone-eln-1\tgone-111\t" + mine + "\nc9\tother-eln-1\tother-9\tsomeone-else\n"), true
		}
		if strings.HasPrefix(args, "ps -a") || strings.HasPrefix(args, "volume ls") || strings.HasPrefix(args, "network ls") {
			return []byte(""), true
		}
		return nil, false
	}
	log := recordDocker(list)

	rec := doRequest(t, "GET", "/api/system/cleanup/stale", "")
	var stale []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &stale); err != nil || len(stale) != 1 || stale[0]["ID"] != "c1" {
		t.Fatalf("stale list: %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, "POST", "/api/system/cleanup/prune", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "successfully pruned") {
		t.Fatalf("prune: %d %s", rec.Code, rec.Body.String())
	}
	if !log.has("exec: rm -f c1") || log.has("rm -f c9") {
		t.Errorf("prune removed the wrong containers: %v", log.calls)
	}

	empty := recordDocker(func(args string) ([]byte, bool) {
		if strings.HasPrefix(args, "ps ") || strings.HasPrefix(args, "volume ls") || strings.HasPrefix(args, "network ls") {
			return []byte(""), true
		}
		return nil, false
	})
	if rec := doRequest(t, "POST", "/api/system/cleanup/prune", ""); !strings.Contains(rec.Body.String(), "No stale resources found") || empty.has("exec: rm ") {
		t.Errorf("nothing stale: %s, calls %v", rec.Body.String(), empty.calls)
	}
}

// The workspace listing shows chem_orc.yml and the instances' folders only.
func TestListWorkspaceFilesRoute(t *testing.T) {
	defer apiTestSetup(t)()
	t.Chdir(core.WorkDir)
	inst := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(inst); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(inst, core.ComposeFilename), []byte("services: {}\n")); err != nil {
		t.Fatal(err)
	}
	if err := core.MkdirAllDefault(core.JoinPath(core.WorkDir, "stray-folder")); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(core.WorkDir, "stray-folder", "x.txt"), []byte("x")); err != nil {
		t.Fatal(err)
	}

	rec := doRequest(t, "GET", "/api/workspace/files", "")
	var files []WorkspaceFile
	if err := json.Unmarshal(rec.Body.Bytes(), &files); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	got := map[string]bool{}
	for _, f := range files {
		got[f.Path] = f.IsDir
	}
	for _, want := range []string{core.DefaultConfigFilepath, "instances", "instances/testinst-12345/" + core.ComposeFilename} {
		if _, ok := got[want]; !ok {
			t.Errorf("%s is not listed: %v", want, got)
		}
	}
	for path := range got {
		if strings.HasPrefix(path, "stray-folder") {
			t.Errorf("%s is listed: only chem_orc.yml and the instances' folders belong here", path)
		}
	}
}

// The schedule of every instance is written to the crontab and read back,
// and a bad cron expression is refused with nothing written.
func TestAllInstancesScheduleRoute(t *testing.T) {
	coretest.OfferAllInstancesUpkeep(t)
	defer apiTestSetup(t)()
	crontab := ""
	defer core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil })()

	body := `{"snapshotEnabled":true,"snapshotCron":"0 2 * * *","prunes":{"snapshot-local":{"enabled":false,"cron":"0 4 * * *"}},"archiveEnabled":false,"archiveCron":"0 3 * * 0"}`
	if rec := doRequest(t, "POST", "/api/system/backups/schedule", `{`); rec.Code != http.StatusBadRequest {
		t.Errorf("bad body: %d, want 400", rec.Code)
	}
	if rec := doRequest(t, "POST", "/api/system/backups/schedule", strings.Replace(body, "0 2 * * *", "nonsense", 1)); rec.Code == http.StatusOK || crontab != "" {
		t.Errorf("a bad cron expression: %d, crontab %q", rec.Code, crontab)
	}
	if rec := doRequest(t, "POST", "/api/system/backups/schedule", strings.Replace(body, "0 2 * * *", "61 * * * *", 1)); rec.Code == http.StatusOK || crontab != "" || !strings.Contains(rec.Body.String(), "minute") {
		t.Errorf("a minute out of range: %d %s, crontab %q", rec.Code, rec.Body.String(), crontab)
	}
	if rec := doRequest(t, "POST", "/api/system/backups/schedule", body); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success"`) {
		t.Fatalf("set: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(crontab, "0 2 * * *") || strings.Contains(crontab, "0 3 * * 0") {
		t.Errorf("the crontab holds the snapshot job only: %q", crontab)
	}
	rec := doRequest(t, "GET", "/api/system/backups/schedule", "")
	var out struct {
		SnapshotEnabled bool   `json:"snapshotEnabled"`
		SnapshotCron    string `json:"snapshotCron"`
		ArchiveEnabled  bool   `json:"archiveEnabled"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || !out.SnapshotEnabled || out.SnapshotCron != "0 2 * * *" || out.ArchiveEnabled {
		t.Errorf("get: %s", rec.Body.String())
	}
}

// Running a job for every instance skips retired and never-started ones and
// reports what was done and what failed; an unknown job is refused.
func TestRunAllInstancesRoute(t *testing.T) {
	coretest.OfferAllInstancesUpkeep(t)
	defer apiTestSetup(t)()
	apiTestRunningState = true
	if rec := doRequest(t, "POST", "/api/system/backups/run", `{"job":"reboot"}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "job must be one of") {
		t.Errorf("unknown job: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, "POST", "/api/system/backups/run", `{`); rec.Code != http.StatusBadRequest {
		t.Errorf("bad body: %d, want 400", rec.Code)
	}
	addSecondInstance(t)
	core.SetRetired("other", &core.Retired{Since: "2026-01-01", ReplacedBy: "testinst"})
	if err := core.WriteConfig(false); err != nil {
		t.Fatal(err)
	}
	addThirdInstance := func() { // a third, never started: skipped by every job but the snapshot prune
		core.Conf.Set(core.JoinKey(core.InstancesWord, "third", "name"), "third-11111")
		core.Conf.Set(core.JoinKey(core.InstancesWord, "third", "accessAddress"), "http://localhost:4002")
		core.Conf.Set(core.JoinKey(core.InstancesWord, "third", "image"), "eln-image-4.0.2")
		core.Conf.Set(core.JoinKey(core.InstancesWord, "third", "port"), 4002)
		if err := core.WriteConfig(false); err != nil {
			t.Fatal(err)
		}
	}
	addThirdInstance()
	log := recordDocker(func(args string) ([]byte, bool) {
		// the third instance was never started
		if strings.Contains(args, "third-11111") {
			return []byte("Created third-11111-eln-1"), true
		}
		return nil, false
	})

	type answer struct {
		Done   []string          `json:"done"`
		Failed map[string]string `json:"failed"`
	}
	run := func(path, body string) answer {
		rec := doRequest(t, "POST", path, body)
		var out answer
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("run: %d %s", rec.Code, rec.Body.String())
		}
		return out
	}

	// the retired instance is never touched; the others are
	out := run("/api/system/backups/run", `{"job":"prune-snapshot"}`)
	if len(out.Failed) != 0 || len(out.Done) != 2 || out.Done[0] == "other" || out.Done[1] == "other" {
		t.Errorf("prune-snapshot: %+v, want testinst and third done, other skipped", out)
	}

	// a prune of the remote places passes over the instances without one
	if out = run("/api/system/backups/run", `{"job":"prune-archive-remote"}`); len(out.Failed) != 0 || len(out.Done) != 0 {
		t.Errorf("prune-archive-remote: %+v, want none without a remote place", out)
	}

	// a dry-run snapshot asks the engine to change nothing, and skips the
	// retired and the never-started instance
	before := len(log.calls)
	out = run("/api/system/backups/run?dry-run=true", `{"job":"snapshot"}`)
	if len(out.Failed) != 0 || len(out.Done) != 1 || out.Done[0] != "testinst" {
		t.Errorf("dry-run snapshot: %+v, want only testinst", out)
	}
	for _, c := range log.calls[before:] {
		if strings.Contains(c, "run ") || strings.Contains(c, "up ") {
			t.Errorf("a dry-run snapshot called the engine: %s", c)
		}
	}
}

// Creating an instance streams the work and ends with the instance in
// chem_orc.yml; a taken name, a bad port and a bad address are refused first.
func TestCreateInstanceRoute(t *testing.T) {
	defer apiTestSetup(t)()
	for _, c := range []struct{ body, want string }{
		{`{"name":"testinst"}`, "already exists"},
		{`{"name":"-bad name"}`, "name is invalid"},
		{`{"name":"fresh","port":70000}`, "port must be between"},
		{`{"name":"fresh","address":"not an address"}`, "address is invalid"},
		{`{`, ""},
	} {
		rec := doRequest(t, "POST", "/api/instances", c.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %d %s, want 400 with %q", c.body, rec.Code, rec.Body.String(), c.want)
		}
	}
	if len(core.AllInstances()) != 1 {
		t.Errorf("a refused request created an instance: %v", core.AllInstances())
	}

	rec := doRequest(t, "POST", "/api/instances?dry-run=true", `{"name":"fresh","use":"embedded","address":"http://localhost:4100"}`)
	if status, msg := streamStatus(t, rec); status != "success" || !strings.Contains(msg, "created") {
		t.Errorf("dry-run create: %q", rec.Body.String())
	}
	if len(core.AllInstances()) != 1 {
		t.Errorf("a dry run created an instance: %v", core.AllInstances())
	}
}

// Reset-2fa switches off the two-factor sign-in of the user the address or
// the abbreviation names, in one call; the key goes by stdin, an unknown user
// is 404, a bad address 400, a stopped instance 400.
func TestResetTwoFactorRoute(t *testing.T) {
	defer apiTestSetup(t)()
	apiTestRunningState = true
	apiTestUserExists = true
	const jane = `{"id":1,"email":"test@example.com","abbr":"TT","name":"first last"}`
	result := "reset"
	var log *dockerLog
	log = recordDocker(func(args string) ([]byte, bool) {
		if !strings.Contains(args, "otp_backup_codes: nil") {
			return nil, false
		}
		log.mu.Lock()
		last := log.stdin[len(log.stdin)-1]
		log.mu.Unlock()
		if !strings.Contains(last, `"user":"test@example.com"`) && !strings.Contains(last, `"user":"TT"`) {
			return []byte(`{"found":[]}`), true
		}
		return []byte(`{"found":[` + jane + `],"result":"` + result + `"}`), true
	})
	const path = "/api/instances/testinst/users/test@example.com/reset-2fa"

	for _, p := range []string{path, "/api/instances/testinst/users/TT/reset-2fa"} {
		rec := doRequest(t, "POST", p, "")
		var out map[string]string
		want := "Two-factor sign-in of first last <test@example.com> (TT) is off. They sign in with their password only, and can turn it on again in their profile."
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || out["message"] != want {
			t.Fatalf("reset %s: %d %s", p, rec.Code, rec.Body.String())
		}
	}
	log.mu.Lock()
	asked := strings.Join(log.stdin, "\n")
	log.mu.Unlock()
	if strings.Contains(strings.Join(log.calls, "\n"), "test@example.com") {
		t.Errorf("the key is in the script: %v", log.calls)
	}
	if !strings.Contains(asked, `"user":"test@example.com"`) || !strings.Contains(asked, `"user":"TT"`) {
		t.Errorf("stdin did not carry both keys: %v", log.stdin)
	}

	result = "off"
	rec := doRequest(t, "POST", path, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "doesn't use two-factor sign-in; nothing to reset.") && !strings.Contains(rec.Body.String(), "doesn\u0027t use two-factor sign-in; nothing to reset.") {
		t.Errorf("no two-factor: %d %s", rec.Code, rec.Body.String())
	}

	if rec := doRequest(t, "POST", "/api/instances/testinst/users/nobody@example.com/reset-2fa", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown user: %d, want 404", rec.Code)
	}
	if rec := doRequest(t, "POST", "/api/instances/testinst/users/not@address/reset-2fa", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("bad address: %d, want 400", rec.Code)
	}
	apiTestRunningState = false
	if rec := doRequest(t, "POST", path, ""); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "must be Up") {
		t.Errorf("stopped instance: %d %s", rec.Code, rec.Body.String())
	}
}
