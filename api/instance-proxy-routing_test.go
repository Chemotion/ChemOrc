package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

func decodeRouting(t *testing.T, body []byte) map[string]any {
	t.Helper()
	out := map[string]any{}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return out
}

// A new instance asked for with proxy false is kept out of the proxy.
func TestCreateWithProxyFalseKeepsTheInstanceOut(t *testing.T) {
	defer apiTestSetup(t)()
	recordDocker(nil)
	if code, body := requestBackgroundCreate(t, `,"proxy":false,"start":false`); code != http.StatusOK {
		t.Fatalf("create: %d %v", code, body)
	}
	waitForSetup(t)
	if !core.InstanceNoProxy("bg") {
		t.Error("the instance is not kept out")
	}
	rec := doRequest(t, "GET", "/api/instances/bg/address", "")
	if got := decodeRouting(t, rec.Body.Bytes()); got["noProxy"] != true || got["routed"] != false {
		t.Errorf("address answer: %v", got)
	}
}

// The routing of an instance changes through its own route, and the
// address answer says how it stands.
func TestProxyRoutingRoute(t *testing.T) {
	defer apiTestSetup(t)()
	recordDocker(nil)
	origLookup := core.LookupHost
	core.LookupHost = func(string) ([]string, error) { return []string{"192.0.2.1"}, nil }
	t.Cleanup(func() { core.LookupHost = origLookup })
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "accessAddress"), "http://eln.example.org:4000")
	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := decodeRouting(t, doRequest(t, "GET", "/api/instances/testinst/address", "").Body.Bytes()); got["routed"] != true || got["noProxy"] != false {
		t.Fatalf("before: %v", got)
	}
	rec := doRequest(t, "POST", "/api/instances/testinst/proxy-routing", `{"routed":false}`)
	got := decodeRouting(t, rec.Body.Bytes())
	if rec.Code != http.StatusOK || got["routed"] != false || got["noProxy"] != true || got["changed"] != true || got["publicUrl"] != "http://eln.example.org:4000" {
		t.Errorf("kept out: %d %v", rec.Code, got)
	}
	rec = doRequest(t, "POST", "/api/instances/testinst/proxy-routing", `{"routed":false}`)
	if got := decodeRouting(t, rec.Body.Bytes()); got["changed"] != false {
		t.Errorf("the same again: %v", got)
	}
	rec = doRequest(t, "POST", "/api/instances/testinst/proxy-routing", `{"routed":true}`)
	if got := decodeRouting(t, rec.Body.Bytes()); got["routed"] != true || got["changed"] != true {
		t.Errorf("routed again: %v", got)
	}
	if rec := doRequest(t, "POST", "/api/instances/testinst/proxy-routing", `{}`); rec.Code != http.StatusBadRequest {
		t.Errorf("no choice: %d", rec.Code)
	}
}

// The address check says whether the host is one the proxy can route.
func TestAddressCheckSaysWhetherTheHostIsPublic(t *testing.T) {
	defer apiTestSetup(t)()
	for address, public := range map[string]bool{"https://eln.example.org": true, "http://localhost": false, "http://127.0.0.1:4000": false} {
		got := decodeRouting(t, doRequest(t, "POST", "/api/system/address-check", `{"address":"`+address+`"}`).Body.Bytes())
		if got["publicHost"] != public {
			t.Errorf("%s: %v", address, got)
		}
	}
}
