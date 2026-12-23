package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// snapshotVerify in the schedule makes the scheduled snapshot run with
// --verify, for an instance and for all instances; it reads back.
func TestScheduleSnapshotVerifyAPI(t *testing.T) {
	coretest.OfferAllInstancesUpkeep(t)
	defer apiTestSetup(t)()
	crontab := ""
	defer core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil })()

	for _, path := range []string{"/api/instances/testinst/backups/schedule", "/api/system/backups/schedule"} {
		crontab = ""
		body := `{"snapshotEnabled":true,"snapshotCron":"0 2 * * *","snapshotVerify":true}`
		if rec := doRequest(t, "POST", path, body); rec.Code != http.StatusOK {
			t.Fatalf("POST %s: %d %s", path, rec.Code, rec.Body)
		}
		if !strings.Contains(crontab, "'snapshot'") || !strings.Contains(crontab, "'--verify'") {
			t.Errorf("%s: the scheduled snapshot lacks --verify:\n%s", path, crontab)
		}
		var got struct {
			SnapshotVerify bool `json:"snapshotVerify"`
		}
		rec := doRequest(t, "GET", path, "")
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || !got.SnapshotVerify {
			t.Errorf("GET %s: %s (%v)", path, rec.Body, err)
		}

		if rec := doRequest(t, "POST", path, strings.Replace(body, `"snapshotVerify":true`, `"snapshotVerify":false`, 1)); rec.Code != http.StatusOK {
			t.Fatalf("POST %s: %d %s", path, rec.Code, rec.Body)
		}
		if strings.Contains(crontab, "--verify") {
			t.Errorf("%s: verify is off but the crontab has it:\n%s", path, crontab)
		}
	}
}
