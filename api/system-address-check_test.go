package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The address check answers {ok, reason} for what is typed: the reason of
// the refusal, the way the command line's prompts give it.
func TestAddressCheck(t *testing.T) {
	defer apiTestSetup(t)()
	server := NewServer()
	for _, tc := range []struct {
		address, reason string
		ok              bool
	}{
		{"https://eln.example.org", "", true},
		{"http://eln.example.org:4100", "", true},
		{"eln.example.org", "must start with protocol", false},
		{"https://", "address cannot be empty", false},
		{"https://eln.example.org:99999", "port must be an integer", false},
		{"ftp://eln.example.org", "must start with protocol", false},
	} {
		req := httptest.NewRequest("POST", "/api/system/address-check", strings.NewReader(`{"address":"`+tc.address+`"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		var out struct {
			OK     bool   `json:"ok"`
			Reason string `json:"reason"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("%q: %d %s", tc.address, rec.Code, rec.Body.String())
		}
		if out.OK != tc.ok || !strings.Contains(out.Reason, tc.reason) {
			t.Errorf("%q: ok %v reason %q, want ok %v reason containing %q", tc.address, out.OK, out.Reason, tc.ok, tc.reason)
		}
	}
}
