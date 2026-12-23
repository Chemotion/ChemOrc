package engine

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// portProbeFixture sets up inst1 with a compose file publishing port and
// stubs the compose calls; it returns the count of `compose up` calls.
func portProbeFixture(t *testing.T, port, psOutput string) (ups *int) {
	t.Helper()
	origCallVirtualizerDir, origExecCommand, origPing, origSpinner := core.CallVirtualizerDir, core.ExecCommand, InstancePing, core.StartSpinner
	t.Cleanup(func() {
		core.CallVirtualizerDir, core.ExecCommand, InstancePing, core.StartSpinner = origCallVirtualizerDir, origExecCommand, origPing, origSpinner
	})
	powerTestSetup(t)
	core.StartSpinner = nil
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) { return []byte(psOutput), nil }
	InstancePing = func(givenName string) string { return "200 OK" }
	ups = new(int)
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "compose up") {
			*ups++
		}
		return nil
	}
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, "inst1-123")
	_ = core.MkdirAllDefault(dir)
	_ = core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte("services:\n  eln:\n    image: eln:4.0.2\n    ports:\n      - \"127.0.0.1:"+port+":4000\"\n"))
	return ups
}

func portOf(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	u, _ := url.Parse(srv.URL)
	return u.Port()
}

// Something else answering on the instance's published port refuses the
// start before `compose up`, naming the port and the server.
func TestInstanceStartRefusesABusyPort(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "SimpleHTTP/0.6 Python/3.12")
	}))
	defer srv.Close()
	ups := portProbeFixture(t, portOf(t, srv), "")
	err := powerTestRecoverFatal(func() { InstanceStart("inst1") })
	if err == nil || !strings.Contains(err.Error(), portOf(t, srv)) || !strings.Contains(err.Error(), "SimpleHTTP/0.6") {
		t.Errorf("err = %v; want a refusal naming the port and the server", err)
	}
	if *ups != 0 {
		t.Errorf("%d compose up calls; want none", *ups)
	}
}

// Nothing listening is the normal case: the instance starts.
func TestInstanceStartProceedsOnAFreePort(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	port := portOf(t, srv)
	srv.Close()
	ups := portProbeFixture(t, port, "")
	if err := powerTestRecoverFatal(func() { InstanceStart("inst1") }); err != nil || *ups != 1 {
		t.Errorf("err %v, %d starts; want a start", err, *ups)
	}
}

// An instance that already runs holds its own port: no probe.
func TestInstanceStartDoesNotProbeARunningInstance(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer srv.Close()
	ups := portProbeFixture(t, portOf(t, srv), "eln\tUp 3 minutes inst1-123-eln-1\n")
	if err := powerTestRecoverFatal(func() { InstanceStart("inst1") }); err != nil || *ups != 1 || hits != 0 {
		t.Errorf("err %v, %d starts, %d probes; want a start without a probe", err, *ups, hits)
	}
}

// The access address fallback is not probed: behind a proxy it answers.
func TestPortAnsweredSkipsTheAccessAddress(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer srv.Close()
	portProbeFixture(t, "1", "")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "accessAddress"), srv.URL)
	_ = os.Remove(core.WorkPath(core.InstancesWord, "inst1-123", core.ComposeFilename))
	if _, _, answered := PortAnswered("inst1"); answered || hits != 0 {
		t.Errorf("answered %v, %d probes; want none", answered, hits)
	}
}
