package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// The API refuses a schedule and a prune of every instance at once, as the
// CLI does; turning off what is still scheduled is accepted.
func TestAllInstancesUpkeepIsRefused(t *testing.T) {
	defer apiTestSetup(t)()
	crontab := ""
	defer core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil })()
	const schedule = "/api/system/backups/schedule"
	for path, body := range map[string]string{
		schedule:                  `{"snapshotEnabled":true,"snapshotCron":"0 2 * * *"}`,
		"/api/system/backups/run": `{"job":"prune-snapshot"}`,
	} {
		if rec := doRequest(t, "POST", path, body); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "for each instance") || crontab != "" {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if rec := doRequest(t, "POST", schedule, `{"snapshotEnabled":false}`); rec.Code != http.StatusOK {
		t.Errorf("turning off: %d %s", rec.Code, rec.Body)
	}
}
