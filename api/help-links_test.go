package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func TestHelpLinksAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/help-links", nil))
	var links HelpLinks
	if err := json.Unmarshal(rec.Body.Bytes(), &links); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("%d %v: %s", rec.Code, err, rec.Body)
	}
	want := HelpLinks{
		GettingStarted: "https://chemotion.net/docs/eln/install-configure/ChemOrc",
		ChemOrcDocs:    "https://chemotion.github.io/ChemOrc",
		ElnDocs:        core.ElnDocsURL,
		Helpdesk:       "https://chemotion.net/helpdesk",
	}
	if links != want {
		t.Errorf("links = %+v", links)
	}
}
