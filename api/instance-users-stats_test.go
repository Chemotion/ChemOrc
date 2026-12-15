package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// GET .../users returns the statistics as objects, most recent sign-in
// first; ?inactive=N keeps the users inactive for N days or more.
func TestAPIUsersListStats(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	apiTestRunningState = true
	orig := core.ExecCommandDir
	defer func() { core.ExecCommandDir = orig }()
	core.ExecCommandDir = func(dir string, in io.Reader, name string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "rails runner") {
			return []byte(`[{"email":"stale@example.org","abbr":"SS","current":"2020-01-01T00:00:00Z","last":null,"has_space":true,"used":0,"allocated":0},{"email":"never@example.org","abbr":null,"current":null,"last":null,"has_space":false,"used":null,"allocated":null},{"email":"recent@example.org","abbr":"RR","current":"2999-01-01T00:00:00Z","last":null,"has_space":true,"used":2048,"allocated":0}]`), nil
		}
		return orig(dir, in, name, args...)
	}
	server := NewServer()

	get := func(url string) (int, []map[string]any) {
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest("GET", url, nil))
		var out []map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	code, all := get("/api/instances/testinst/users")
	if code != http.StatusOK || len(all) != 3 {
		t.Fatalf("got %d, %v", code, all)
	}
	if all[0]["email"] != "recent@example.org" || all[2]["email"] != "never@example.org" || all[2]["days_since_login"] != nil {
		t.Errorf("order or never-signed-in wrong: %v", all)
	}
	if all[0]["used_space"] != "2.0 KiB" || all[1]["used_space"] != "not set" || all[2]["used_space"] != "n/a" {
		t.Errorf("space columns wrong: %v", all)
	}

	_, stale := get("/api/instances/testinst/users?inactive=365")
	if len(stale) != 2 || stale[0]["email"] != "stale@example.org" {
		t.Errorf("inactive filter: %v", stale)
	}

	if code, _ := get("/api/instances/testinst/users?inactive=abc"); code != http.StatusBadRequest {
		t.Errorf("bad inactive = %d, want 400", code)
	}
}
