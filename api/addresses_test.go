package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

func TestAddressesRoutes(t *testing.T) {
	defer apiTestSetup(t)()
	origProbe := engine.AddressProbe
	t.Cleanup(func() { engine.AddressProbe = origProbe })
	var probed atomic.Int32
	engine.AddressProbe = func(string) (int, error) { probed.Add(1); return 404, nil }

	rec := doRequest(t, "GET", "/api/system/addresses", "")
	var list struct {
		Addresses []struct {
			Host, Who, For, Without string
		}
		Airgapped bool
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK || len(list.Addresses) < 20 || list.Airgapped {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	if probed.Load() != 0 {
		t.Error("listing contacted something")
	}

	if rec := doRequest(t, "POST", "/api/system/addresses/test", `{"instance":"nosuch"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown instance: %d", rec.Code)
	}

	// the instance is off in the test setup: its rows say so, chemOrc's are tried here
	rec = doRequest(t, "POST", "/api/system/addresses/test", `{"instance":"testinst"}`)
	var tested struct {
		Addresses []struct{ Host, Status, Text, From string }
		Summary   string
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tested); err != nil || rec.Code != http.StatusOK || tested.Summary == "" {
		t.Fatalf("test: %d %s", rec.Code, rec.Body.String())
	}
	seen := map[string]string{}
	for _, a := range tested.Addresses {
		seen[a.Host] = a.Status
	}
	if seen["api.github.com"] != core.AddressReachable || seen["service.tib.eu"] != core.AddressBrowser || seen["pubchem.ncbi.nlm.nih.gov"] != core.AddressNotTested {
		t.Errorf("statuses: %v", seen)
	}

	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	before := probed.Load()
	rec = doRequest(t, "POST", "/api/system/addresses/test", `{"instance":"testinst"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "air-gapped") || probed.Load() != before {
		t.Errorf("air-gapped: %d %s (%d probes)", rec.Code, rec.Body.String(), probed.Load()-before)
	}
}
