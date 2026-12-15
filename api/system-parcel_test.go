package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// parcelTestFile is a file that is not a parcel, to see what the routes make
// of the path they are given.
func parcelTestFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x.parcel")
	if err := os.WriteFile(path, []byte("not a parcel"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func jsonPath(path string) string {
	return `"` + strings.ReplaceAll(path, `\`, `\\`) + `"`
}

// Every parcel route checks its input first (a 400 changes nothing), then
// streams the work: a file that is no parcel ends the stream with the
// verification's error and no image is loaded; a dry run changes nothing.
func TestParcelImportSideRoutes(t *testing.T) {
	defer apiTestSetup(t)()
	file := parcelTestFile(t)
	log := recordDocker(nil)

	for _, c := range []struct{ path, body, want string }{
		{"/api/system/parcel/load", `{}`, "name the parcel file"},
		{"/api/system/parcel/load", `{"path":"/nonexistent/x.parcel"}`, "is not a file on this machine"},
		{"/api/system/parcel/load", `{`, "invalid request body"},
		{"/api/system/parcel/import", `{"path":` + jsonPath(file) + `,"name":"testinst"}`, "name is invalid"},
		{"/api/system/parcel/import", `{"path":` + jsonPath(file) + `,"name":"fresh","address":"not an address"}`, "address is invalid"},
		{"/api/system/parcel/import", `{"path":"/nonexistent/x.parcel","name":"fresh"}`, "is not a file"},
		{"/api/instances/testinst/parcel/upgrade", `{}`, "name the parcel file"},
		{"/api/instances/nosuch/parcel/upgrade", `{"path":` + jsonPath(file) + `}`, "no instance called nosuch"},
	} {
		rec := doRequest(t, "POST", c.path, c.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("POST %s %s: %d %s, want 400 with %q", c.path, c.body, rec.Code, rec.Body.String(), c.want)
		}
	}

	// a file that is not a parcel: the stream says why, nothing is loaded or created
	for _, c := range []struct{ path, body string }{
		{"/api/system/parcel/load", `{"path":` + jsonPath(file) + `}`},
		{"/api/system/parcel/import", `{"path":` + jsonPath(file) + `,"name":"fresh","address":"http://localhost:4100"}`},
		{"/api/instances/testinst/parcel/upgrade", `{"path":` + jsonPath(file) + `}`},
	} {
		rec := doRequest(t, "POST", c.path, c.body)
		if status, msg := streamStatus(t, rec); status != "error" || msg == "" {
			t.Errorf("POST %s with a file that is no parcel: %q", c.path, rec.Body.String())
		}
	}
	if log.has("load") || len(core.AllInstances()) != 1 {
		t.Errorf("a file that is no parcel changed something: calls %v, instances %v", log.calls, core.AllInstances())
	}

	// a running instance is not refused (no 400): the parcel is verified
	// first, and a file that is no parcel leaves it running, untouched
	apiTestRunningState = true
	rec := doRequest(t, "POST", "/api/instances/testinst/parcel/upgrade", `{"path":`+jsonPath(file)+`}`)
	if status, _ := streamStatus(t, rec); rec.Code != http.StatusOK || status != "error" || log.has("stop") {
		t.Errorf("upgrade of a running instance with a file that is no parcel: %d %s, calls %v", rec.Code, rec.Body.String(), log.calls)
	}
	apiTestRunningState = false

	// dry runs
	for _, c := range []struct{ path, body string }{
		{"/api/system/parcel/load?dry-run=true", `{"path":` + jsonPath(file) + `}`},
		{"/api/system/parcel/import?dry-run=true", `{"path":` + jsonPath(file) + `,"name":"fresh"}`},
		{"/api/instances/testinst/parcel/upgrade?dry-run=true", `{"path":` + jsonPath(file) + `,"startAfter":true}`},
	} {
		if status, msg := streamStatus(t, doRequest(t, "POST", c.path, c.body)); status != "success" {
			t.Errorf("dry-run POST %s: %s %s", c.path, status, msg)
		}
	}
	if log.has("up ") || len(core.AllInstances()) != 1 {
		t.Errorf("a dry run changed something: calls %v, instances %v", log.calls, core.AllInstances())
	}
}

// The export routes refuse what makes no sense before any work starts, and
// a dry run writes no parcel.
func TestParcelExportRoutes(t *testing.T) {
	defer apiTestSetup(t)()
	out := filepath.Join(t.TempDir(), "out.parcel")
	request := parcelTestFile(t)

	for _, c := range []struct{ path, body, want string }{
		{"/api/system/parcel/export", `{}`, "name the parcel file to write"},
		{"/api/system/parcel/export", `{"out":` + jsonPath(out) + `,"request":` + jsonPath(request) + `,"platform":"linux/amd64"}`, "can't be combined"},
		{"/api/system/parcel/export", `{"out":` + jsonPath(out) + `,"request":"/nonexistent/r.yml"}`, "cannot use the parcel request"},
		{"/api/system/parcel/image", `{"out":` + jsonPath(out) + `}`, "name the image"},
		{"/api/system/parcel/image", `{"image":"--evil","out":` + jsonPath(out) + `}`, "name the image"},
		{"/api/system/parcel/image", `{"image":"complat/chemotion:spectra-4.0.1"}`, "name the parcel file to write"},
	} {
		rec := doRequest(t, "POST", c.path, c.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("POST %s %s: %d %s, want 400 with %q", c.path, c.body, rec.Code, rec.Body.String(), c.want)
		}
	}

	for _, c := range []struct{ path, body, want string }{
		{"/api/system/parcel/export?dry-run=true", `{"out":` + jsonPath(out) + `,"platform":"linux/amd64"}`, "Parcel written to"},
		{"/api/system/parcel/image?dry-run=true", `{"image":"complat/chemotion:spectra-4.0.1","out":` + jsonPath(out) + `,"platform":"linux/amd64"}`, "Parcel of complat/chemotion:spectra-4.0.1 written to"},
	} {
		status, msg := streamStatus(t, doRequest(t, "POST", c.path, c.body))
		if status != "success" || !strings.Contains(msg, c.want) {
			t.Errorf("dry-run POST %s: %s %s, want success with %q", c.path, status, msg, c.want)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("a dry run wrote %s", out)
		}
	}
}

// The result of a parcel upgrade says whether the instance was turned off
// and whether it was started again.
func TestParcelUpgradeResultText(t *testing.T) {
	for _, c := range []struct {
		wasRunning, started bool
		want                string
	}{
		{false, false, "Upgraded alpha from the parcel"},
		{false, true, "Upgraded alpha from the parcel, and started it again"},
		{true, false, "Upgraded alpha from the parcel; it was turned off for the upgrade"},
		{true, true, "Upgraded alpha from the parcel; it was turned off for the upgrade, and started again"},
	} {
		if got := parcelUpgradeResult("alpha", c.wasRunning, c.started); got != c.want {
			t.Errorf("parcelUpgradeResult(%v, %v) = %q, want %q", c.wasRunning, c.started, got, c.want)
		}
	}
}
