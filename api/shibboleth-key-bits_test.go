package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// The Shibboleth guide carries the Shibboleth SP key sizes the form offers and
// the default, from the constants the CLI flag uses.
func TestShibbolethGuideReportsKeyBits(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/sign-in/shibboleth", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Default int   `json:"keyBitsDefault"`
		Allowed []int `json:"keyBitsAllowed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Default != core.ShibbolethSPKeyBits || !slices.Equal(got.Allowed, core.ShibbolethSPKeyBitsAllowed) {
		t.Errorf("got default %d allowed %v", got.Default, got.Allowed)
	}
}
