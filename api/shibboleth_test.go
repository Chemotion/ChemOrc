package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func shibRequest(t *testing.T, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	var answer map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &answer)
	return rec.Code, answer
}

func TestShibbolethAPI(t *testing.T) {
	defer apiTestSetup(t)()
	code, guide := shibRequest(t, http.MethodGet, "/api/system/sign-in/shibboleth", "")
	if code != http.StatusOK || len(guide["steps"].([]any)) != 3 || guide["configured"] != false {
		t.Errorf("guide: %d %v", code, guide)
	}
	for _, tc := range []struct{ path, body, want string }{
		{"/api/system/sign-in/shibboleth/idp/check", `{}`, "either the address"},
		{"/api/system/sign-in/shibboleth/idp/check", `{"source":"https://x.example.org","content":"<x/>"}`, "either the address"},
		{"/api/system/sign-in/shibboleth/idp/check", `{"content":"<x/>"}`, "no SAML metadata"},
		{"/api/system/sign-in/shibboleth/idp/check", `{"content":"` + strings.Repeat("x", core.IdpMetadataMaxBytes+1) + `"}`, "too large"},
		{"/api/system/sign-in/shibboleth/idp/check", `{"content":"` + strings.Repeat("x", 3*core.IdpMetadataMaxBytes) + `"}`, "too large"},
		{"/api/system/sign-in/shibboleth/idp", `{"content":"<x/>"}`, "no reverse proxy yet"},
		{"/api/system/sign-in/shibboleth/apache", `{"apache":"iis"}`, "no choice of an Apache"},
		{"/api/system/sign-in/shibboleth/off", `{}`, "not set up"},
		{"/api/instances/testinst/sign-in/shibboleth/registration", `{"state":"sent"}`, "public address"},
		{"/api/instances/testinst/sign-in/shibboleth/app-id", `{"appId":"a b"}`, "applicationId"},
	} {
		code, answer := shibRequest(t, http.MethodPost, tc.path, tc.body)
		if text, _ := json.Marshal(answer); code != http.StatusBadRequest || !strings.Contains(string(text), tc.want) {
			t.Errorf("%s: %d %s, want %q", tc.path, code, text, tc.want)
		}
	}
	code, answer := shibRequest(t, http.MethodPost, "/api/system/sign-in/shibboleth/apache", `{"apache":"own-shibboleth","elsewhere":true}`)
	if _, ok := answer["restartInstances"].([]any); code != http.StatusOK || !ok {
		t.Errorf("choice: %d %v", code, answer)
	}
	if _, guide = shibRequest(t, http.MethodGet, "/api/system/sign-in/shibboleth", ""); guide["apache"] != "own-shibboleth" || guide["elsewhere"] != true {
		t.Errorf("guide after the choice: %v", guide)
	}
	if code, _ := shibRequest(t, http.MethodGet, "/api/instances/testinst/sign-in/shibboleth/metadata", ""); code != http.StatusBadRequest {
		t.Errorf("metadata without a proxy: %d", code)
	}
}

// Metadata of the allowed size fits, however much JSON's escapes add to it.
func TestIdpBodyLeavesRoomForEscapes(t *testing.T) {
	content := strings.Repeat("\"\n", core.IdpMetadataMaxBytes/2)
	body, err := json.Marshal(map[string]any{"content": content, "contact": "admin@example.org", "keyBits": 4096})
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > core.APIIdpBodyMaxBytes {
		t.Errorf("the request has %d bytes, the limit is %d", len(body), core.APIIdpBodyMaxBytes)
	}
}
