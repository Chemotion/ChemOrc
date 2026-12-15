package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// Both schedule answers carry the periodicity table, beside the schedule's
// own fields.
func TestScheduleAnswersCarryThePeriods(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	crontab := ""
	defer core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil })()
	server := NewServer()
	for _, path := range []string{"/api/instances/testinst/backups/schedule", "/api/system/backups/schedule"} {
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		var out struct {
			Supported bool                         `json:"supported"`
			Periods   map[string]map[string]string `json:"periods"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(out.Periods, core.SchedulePeriods) {
			t.Errorf("%s: periods %v, want %v", path, out.Periods, core.SchedulePeriods)
		}
		if out.Periods[core.ScheduleJobPrune]["daily"] != "0 4 * * *" {
			t.Errorf("%s: prune daily is %q", path, out.Periods[core.ScheduleJobPrune]["daily"])
		}
	}
}
