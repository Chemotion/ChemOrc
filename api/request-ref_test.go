package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/gomarten/marten"
)

// Every response carries the request's reference in RefHeader; a JSON
// error body carries it as `ref` too, which the dashboard shows. A mutating
// request is the operation: what runs inside it has the request's id as op.
func TestEveryResponseCarriesTheRequestReference(t *testing.T) {
	defer apiTestSetup(t)()
	buf := captureAPILog(t)
	server := NewServer()
	var opInside string
	server.POST("/api/test/failing", func(c *marten.Ctx) error {
		opInside = core.CurrentOpID()
		return c.JSON(http.StatusInternalServerError, marten.M{"error": "it broke"})
	})
	server.GET("/api/test/fine", func(c *marten.Ctx) error {
		return c.OK(marten.M{"status": "ok"})
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/test/failing", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	server.ServeHTTP(rec, req)
	ref := rec.Header().Get(core.RefHeader)
	run, reqID, found := strings.Cut(ref, "/")
	if !found || run != core.RunID() || len(reqID) != 2*core.OpIDBytes {
		t.Fatalf("%s = %q, want <run>/<req>", core.RefHeader, ref)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body not JSON: %s", rec.Body)
	}
	if body["ref"] != ref || body["error"] != "it broke" {
		t.Errorf("error body %v, want the error and ref %q", body, ref)
	}
	if opInside != reqID {
		t.Errorf("op inside the mutating request %q, want the request's id %q", opInside, reqID)
	}
	if op := core.CurrentOpID(); op != "" {
		t.Errorf("the request's op is still current after it: %s", op)
	}
	// the failed request is logged at info with its id
	var logged bool
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, `"message":"GUI request"`) && strings.Contains(line, `"req":"`+reqID+`"`) {
			logged = strings.Contains(line, `"level":"info"`) && strings.Contains(line, `"status":500`)
		}
	}
	if !logged {
		t.Errorf("no info line for the failed request %s:\n%s", reqID, buf)
	}

	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/test/fine", nil))
	if got := rec.Header().Get(core.RefHeader); !strings.HasPrefix(got, core.RunID()+"/") || got == ref {
		t.Errorf("a successful request's %s = %q, want its own reference", core.RefHeader, got)
	}
	if strings.Contains(rec.Body.String(), `"ref"`) {
		t.Errorf("a successful body got a ref: %s", rec.Body)
	}
}

func TestJSONWithRef(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`{"error":"x"}`, `{"ref":"r/1","error":"x"}`},
		{"{\"error\":\"x\"}\n", "{\"ref\":\"r/1\",\"error\":\"x\"}\n"},
		{`{}`, `{"ref":"r/1"}`},
		{`{"ref":"mine"}`, ""},
		{`["a"]`, ""},
		{`Access Denied`, ""},
	} {
		got, ok := jsonWithMember([]byte(c.in), "ref", "r/1")
		if (c.want == "") == ok || string(got) != c.want {
			t.Errorf("jsonWithMember(%q) = %q, %v; want %q", c.in, got, ok, c.want)
		}
	}
}
