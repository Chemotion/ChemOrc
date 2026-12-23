package engine

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// pingFixture registers instance alpha with the given access address and a
// compose file publishing the given port mapping; it returns the port of a
// local HTTP server standing in for the instance's own published port.
func pingFixture(t *testing.T, accessAddress, mappingFormat string) (port string) {
	t.Helper()
	coretest.ConfigBaselineFixture(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	port = u.Port()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "accessAddress"), accessAddress)
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "alpha-a1b2c3")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	compose := fmt.Sprintf("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n    ports:\n      - \""+mappingFormat+"\"\n", port)
	if err := os.WriteFile(core.JoinPath(instDir, core.ComposeFilename), []byte(compose), 0600); err != nil {
		t.Fatal(err)
	}
	return port
}

// The startup check asks the instance's own published port, not accessAddress.
func TestInstancePingUsesPublishedPort(t *testing.T) {
	t.Run("no proxy", func(t *testing.T) {
		port := pingFixture(t, "http://localhost:4000", "%s:4000")
		// the address has a port too, but it is nothing that listens
		core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "accessAddress"), "http://127.0.0.1:1")
		if got := InstancePing("alpha"); got != "200 OK" {
			t.Errorf("InstancePing = %q; want 200 OK (port %s)", got, port)
		}
	})
	t.Run("proxy on a non-default port, address without it", func(t *testing.T) {
		// --http-port 8088: the address names no port, nothing answers on 80
		pingFixture(t, "http://127.0.0.1", "127.0.0.1:%s:4000")
		if got := InstancePing("alpha"); got != "200 OK" {
			t.Errorf("InstancePing = %q; want 200 OK", got)
		}
	})
	t.Run("wildcard bind", func(t *testing.T) {
		pingFixture(t, "http://127.0.0.1", "0.0.0.0:%s:4000")
		if got := InstancePing("alpha"); got != "200 OK" {
			t.Errorf("InstancePing = %q; want 200 OK", got)
		}
	})
}

// Without a compose file or a port mapping the access address is used.
func TestInstancePingFallsBackToAccessAddress(t *testing.T) {
	port := pingFixture(t, "", "%s:4000")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "accessAddress"), "http://127.0.0.1:"+port)
	if err := os.Remove(core.WorkPath(core.InstancesWord, "alpha-a1b2c3", core.ComposeFilename)); err != nil {
		t.Fatal(err)
	}
	if got := core.InstancePingURL("alpha"); got != "http://127.0.0.1:"+port {
		t.Errorf("InstancePingURL = %q; want the access address", got)
	}
}
