package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func TestEnvSettingsAPI(t *testing.T) {
	defer apiTestSetup(t)()
	if err := core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")); err != nil {
		t.Fatal(err)
	}
	apiTestImageFiles[".env"] = "SMTP_PASSWORD='s3cr3t'\n"
	server := NewServer()
	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/instances/testinst/env-settings"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if strings.Contains(rec.Body.String(), "s3cr3t") {
			t.Errorf("%s %s answers with the password", method, path)
		}
		return rec
	}

	rec := call("GET", "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hasValue":true`) || !strings.Contains(rec.Body.String(), "People can create an account themselves") {
		t.Fatalf("GET: %d %s", rec.Code, rec.Body)
	}
	rec = call("POST", "", `{"values":{"SMTP_PORT":"465"}}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "465") {
		t.Errorf("a port the ELN can't use: %d %s", rec.Code, rec.Body)
	}
	rec = call("POST", "", `{"values":{"SMTP_PORT":"587","SMTP_ADDRESS":"smtp.example.org"}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"changed":true`) || !strings.Contains(rec.Body.String(), `"settings":{`) {
		t.Errorf("save: %d %s", rec.Code, rec.Body)
	}
	// the instance is off: nothing is sent, and the reason is there
	rec = call("POST", "/test-mail", `{"to":"me@example.org","values":{"SMTP_PASSWORD":"s3cr3t"}}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "turn it on first") {
		t.Errorf("test e-mail: %d %s", rec.Code, rec.Body)
	}
}
