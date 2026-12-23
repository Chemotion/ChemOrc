package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A body that can't be read, an unknown portion or type and a bad cron
// expression are refused with 400 and the reason, and nothing is done; an
// empty body (a client that sends none) keeps its meaning: the defaults.
func TestBackupAndUpgradeRefuseWhatTheyCannotRead(t *testing.T) {
	defer apiTestSetup(t)()
	crontab := ""
	defer core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil })()
	log := recordDocker(nil)
	log.calls = nil

	for _, c := range []struct{ path, body, reason string }{
		{"/api/instances/testinst/backup", `{`, "invalid JSON"},
		{"/api/instances/testinst/backup", `{"portion":"half"}`, "portion must be"},
		{"/api/instances/testinst/backup", `{"type":"tape"}`, "type must be"},
		{"/api/instances/testinst/upgrade", `{`, "invalid JSON"},
		{"/api/instances/testinst/backups/schedule", `{`, "invalid JSON"},
		{"/api/instances/testinst/backups/schedule", `{"snapshotEnabled":true,"snapshotCron":"nonsense"}`, "invalid snapshot cron"},
		{"/api/system/backups/schedule", `{"prunes":{"archive-local":{"enabled":true,"cron":"nonsense"}}}`, "invalid prune of archive-local cron"},
	} {
		rec := doRequest(t, "POST", c.path, c.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.reason) {
			t.Errorf("POST %s %s: %d %s, want 400 with %q", c.path, c.body, rec.Code, rec.Body, c.reason)
		}
	}
	if crontab != "" {
		t.Errorf("a refused schedule wrote the crontab: %q", crontab)
	}
	if len(log.calls) != 0 {
		t.Errorf("a refused request ran docker: %v", log.calls)
	}

	// no body: the defaults (a full snapshot is started, not refused)
	if rec := doRequest(t, "POST", "/api/instances/testinst/backup", ""); rec.Code == http.StatusBadRequest {
		t.Errorf("an empty body was refused: %s", rec.Body)
	}
}

// An update of a user is one update with every field in it: all of them
// change or none does.
func TestUpdateUserChangesAllFieldsInOneUpdate(t *testing.T) {
	defer apiTestSetup(t)()
	apiTestRunningState = true
	apiTestUserExists = true
	log := recordDocker(nil)
	rec := doRequest(t, "PUT", "/api/instances/testinst/users/test@example.com", `{"firstname":"Anna","lastname":"Berg","password":"secret"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	updates := 0
	for _, in := range log.stdin {
		if !strings.Contains(in, `"updates"`) {
			continue
		}
		updates++
		for _, want := range []string{`"first_name":"Anna"`, `"last_name":"Berg"`, `"password":"secret"`} {
			if !strings.Contains(in, want) {
				t.Errorf("the update lacks %s: %s", want, in)
			}
		}
	}
	if updates != 1 {
		t.Errorf("%d updates, want one with every field", updates)
	}
}

// The upgrade's snapshot is left out only for "all" and only when asked to
// (the CLI's --no-backup); the other actions are as they were.
func TestUpgradeStagesNoBackup(t *testing.T) {
	for _, c := range []struct {
		action                      string
		noBackup                    bool
		pull, backup, stop, upgrade bool
	}{
		{"all", false, true, true, true, true},
		{"", false, true, true, true, true},
		{"all", true, true, false, true, true},
		{"prepare", true, true, true, false, false},
		{"upgrade-only", true, false, false, false, true},
		{"pull-only", true, true, false, false, false},
	} {
		pull, backup, stop, upgrade, err := upgradeStages(c.action, c.noBackup)
		if err != nil || pull != c.pull || backup != c.backup || stop != c.stop || upgrade != c.upgrade {
			t.Errorf("%q noBackup=%v: %v %v %v %v (%v)", c.action, c.noBackup, pull, backup, stop, upgrade, err)
		}
	}
	if _, _, _, _, err := upgradeStages("everything", false); err == nil {
		t.Error("an unknown action was accepted")
	}
}

// A new e-mail address goes into the same update as the other fields,
// checked before anything is changed.
func TestUpdateUserNewEmail(t *testing.T) {
	defer apiTestSetup(t)()
	apiTestRunningState = true
	apiTestUserExists = true
	if rec := doRequest(t, "PUT", "/api/instances/testinst/users/test@example.com", `{"newEmail":"not an address"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a malformed new e-mail: %d %s", rec.Code, rec.Body)
	}
	log := recordDocker(nil)
	rec := doRequest(t, "PUT", "/api/instances/testinst/users/test@example.com", `{"newEmail":"anna@example.org","abbreviation":"AB"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	found := false
	for _, in := range log.stdin {
		if strings.Contains(in, `"email":"anna@example.org"`) && strings.Contains(in, `"name_abbreviation":"AB"`) {
			found = true
		}
	}
	if !found {
		t.Errorf("the new e-mail is not in the update: %q", log.stdin)
	}
}

// A body of unknown length that turns out empty (chunked) is no force, not an
// error; one that can't be read is refused.
func TestProxyStopTakesAnEmptyChunkedBody(t *testing.T) {
	defer apiTestSetup(t)()
	recordDocker(nil)
	for _, c := range []struct {
		body    string
		refused bool
	}{{"", false}, {`{`, true}} {
		req := httptest.NewRequest("POST", "/api/system/proxy/stop", io.NopCloser(strings.NewReader(c.body)))
		req.ContentLength = -1
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		NewServer().ServeHTTP(rec, req)
		if (rec.Code == http.StatusBadRequest) != c.refused {
			t.Errorf("body %q: %d %s", c.body, rec.Code, rec.Body)
		}
	}
}
