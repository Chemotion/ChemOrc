package api

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
)

// captureAPILog points core.ZLog at a buffer at trace level for one test.
func captureAPILog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	origLog, origLevel := core.ZLog, zerolog.GlobalLevel()
	t.Cleanup(func() { core.ZLog = origLog; zerolog.SetGlobalLevel(origLevel) })
	zerolog.SetGlobalLevel(zerolog.TraceLevel)
	core.ZLog = zerolog.New(&buf)
	return &buf
}

// Each GUI request is one trace line: method, path, status, duration — never
// the query string, which can carry the token.
func TestGUIRequestsAreLoggedAtTraceWithoutTheQuery(t *testing.T) {
	buf := captureAPILog(t)
	origToken := APIToken
	t.Cleanup(func() { APIToken = origToken })
	APIToken = ""
	server := NewServer()
	req := httptest.NewRequest("GET", "/api/operations/current?token=secrettoken", nil)
	server.ServeHTTP(httptest.NewRecorder(), req)

	var line string
	for l := range strings.SplitSeq(buf.String(), "\n") {
		if strings.Contains(l, `"message":"GUI request"`) {
			line = l
		}
	}
	for _, want := range []string{`"level":"trace"`, `"method":"GET"`, `"path":"/api/operations/current"`, `"status":200`, `"duration_ms":`} {
		if !strings.Contains(line, want) {
			t.Errorf("request line lacks %s: %q", want, line)
		}
	}
	if strings.Contains(buf.String(), "secrettoken") {
		t.Errorf("the query string reached the log:\n%s", buf)
	}
}
