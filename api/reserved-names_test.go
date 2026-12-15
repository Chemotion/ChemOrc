package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// The dashboard's ways to a new instance refuse a reserved name with 400
// and the reason, before anything starts.
func TestReservedNamesRefusedByTheAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := NewServer()
	for _, c := range []struct{ path, body string }{
		{"/api/instances", `{"name":"dozzle"}`},
		{"/api/instances/testinst/restore", `{"givenName":"proxy","dbFile":"x.sql.gz","dataFile":"x.tar.gz"}`},
		{"/api/instances/testinst/duplicate", `{"duplicateName":"nmrium"}`},
		{"/api/instances/testinst/replace", `{"newName":"retired-testinst-2026-12-07"}`},
	} {
		code, res := post(t, server, c.path, c.body)
		if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(res), "reserved name") {
			t.Errorf("%s %s: %d %v, want 400 with the reason", c.path, c.body, code, res)
		}
	}
	if got := core.AllInstances(); len(got) != 1 {
		t.Errorf("instances after the refusals: %v", got)
	}
}
