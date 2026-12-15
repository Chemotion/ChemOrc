package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Chemotion/chemOrc/engine"
)

func TestHealthAPI(t *testing.T) {
	defer apiTestSetup(t)()
	for name, want := range map[string]int{"testinst": http.StatusOK, "nobody": http.StatusBadRequest} {
		w := httptest.NewRecorder()
		NewServer().ServeHTTP(w, httptest.NewRequest("GET", "/api/instances/"+name+"/health", nil))
		if w.Code != want {
			t.Errorf("%s: %d, want %d: %s", name, w.Code, want, w.Body)
			continue
		}
		var health engine.InstanceHealth
		if err := json.Unmarshal(w.Body.Bytes(), &health); want == http.StatusOK && (err != nil || health.Problems == nil) {
			t.Errorf("problems must be a list, also when empty: %s (%v)", w.Body, err)
		}
	}
}
