package api

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// What a container writes for a terminal is shown as text: in the log of a
// service, and in the live output of an operation.
func TestTerminalCodesStayOutOfTheDashboard(t *testing.T) {
	defer apiTestSetup(t)()
	run := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = run })
	core.ExecCommand = func(in io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "logs" {
			return []byte("\x1b[90mTask [backup] finished.\x1b[0m\n"), nil
		}
		return run(in, name, args...)
	}
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/logs?service=eln", nil))
	var res struct{ Logs string }
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Logs != "Task [backup] finished.\n" {
		t.Errorf("log: %d %q (%v)", rec.Code, rec.Body, err)
	}

	var out strings.Builder
	fw := &flushingWriter{writer: &out}
	for _, part := range []string{"\x1b[35m[backup]\x1b", "[0m Backup finished\n\x1b[90mDuration: 215s\x1b[0", "m\n"} {
		if n, err := fw.Write([]byte(part)); n != len(part) || err != nil {
			t.Fatalf("%d, %v", n, err)
		}
	}
	writeStreamResult(fw, nil, "ok")
	if want := "[backup] Backup finished\nDuration: 215s\n\n{\"message\":\"ok\",\"status\":\"success\"}\n"; out.String() != want {
		t.Errorf("live output %q", out.String())
	}
}
