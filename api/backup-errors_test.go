package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// A schedule that turns on the prune of a remote place the instance does not
// have is a request the user can correct: 400 with the reason, nothing
// written to the crontab.
func TestScheduleOfAPruneWithoutAPlaceIsRefused(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	crontab := ""
	t.Cleanup(core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil }))
	for _, place := range []string{"snapshot-remote", "archive-remote"} {
		body := `{"supported":true,"prunes":{"` + place + `":{"enabled":true,"cron":"0 4 * * *"}}}`
		rec := apiJSON(t, "POST", "/api/instances/testinst/backups/schedule", decode(t, body))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "no remote place") {
			t.Errorf("%s: %d %s", place, rec.Code, rec.Body.String())
		}
	}
	if crontab != "" {
		t.Errorf("the crontab was written: %q", crontab)
	}
}

// Replacing from the remote place answers by who is at fault: a set that is
// not there, a place that is not set, or a place that refused, is the
// request's or the place's; anything else is the server's.
func TestReplaceFromTheRemotePlaceMapsItsFailures(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	origFetch := fetchRemoteSnapshot
	t.Cleanup(func() { fetchRemoteSnapshot = origFetch })
	for _, c := range []struct {
		err  error
		code int
	}{
		{backup.NoRemotePlaceError("testinst", core.BackupKindSnapshot), http.StatusBadRequest},
		{core.ToError("no space: %w", backup.ErrNoSuchSet), http.StatusBadRequest},
		{core.ToError("%w", backup.ErrSetAmbiguous), http.StatusBadRequest},
		{core.ToError("%w", backup.ErrSetIncomplete), http.StatusBadRequest},
		{&backup.RemotePlaceError{Err: core.ToError("refused")}, http.StatusBadGateway},
		{core.ToError("no space left on device"), http.StatusInternalServerError},
	} {
		fetchRemoteSnapshot = func(string, string) (string, error) { return "", c.err }
		rec := apiJSON(t, "POST", "/api/instances/testinst/replace", map[string]any{"remote": true, "takeName": true})
		if rec.Code != c.code {
			t.Errorf("%v: %d %s, want %d", c.err, rec.Code, rec.Body.String(), c.code)
		}
	}
}
