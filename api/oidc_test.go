package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestOIDCAPI(t *testing.T) {
	defer apiTestSetup(t)()
	code, guide := shibRequest(t, http.MethodGet, "/api/system/sign-in/oidc", "")
	if instances, _ := guide["instances"].([]any); code != http.StatusOK || len(instances) == 0 || guide["scopes"] != "openid email profile" {
		t.Errorf("guide: %d %v", code, guide)
	}
	const secret = "a-secret-that-must-not-come-back"
	post := func(path, body string) (int, string) {
		code, answer := shibRequest(t, http.MethodPost, path, body)
		text, _ := json.Marshal(answer)
		if strings.Contains(string(text), secret) {
			t.Errorf("%s: the answer holds the secret: %s", path, text)
		}
		return code, string(text)
	}
	const set = "/api/instances/testinst/sign-in/oidc"
	for _, path := range []string{set, set + "/disable", set + "/test"} {
		if code, text := post(path, `{}`); code != http.StatusBadRequest || !strings.Contains(text, "must be Up") {
			t.Errorf("%s of an instance that is off: %d %s", path, code, text)
		}
	}
	apiTestRunningState = true
	for _, tc := range []struct{ body, want string }{
		{`{"issuer":"https://login.example.org","clientId":"eln","secret":"` + secret + `` + `"`, "not valid JSON"},
		{`{"issuer":"http://login.example.org","clientId":"eln","secret":"` + secret + `"}`, "https"},
		{`{"issuer":"https://login.example.org","clientId":"","secret":"` + secret + `"}`, "client ID"},
		{`{"issuer":"https://login.example.org","clientId":"eln","secret":"two\nlines"}`, "control character"},
	} {
		if code, text := post(set, tc.body); code != http.StatusBadRequest || !strings.Contains(text, tc.want) {
			t.Errorf("%s: %d %s, want %q", tc.body, code, text, tc.want)
		}
	}
	if code, _ := post("/api/instances/nobody/sign-in/oidc/test", `{}`); code != http.StatusBadRequest {
		t.Errorf("an unknown instance: %d", code)
	}
}
