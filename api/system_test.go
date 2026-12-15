package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/engine"
)

// The dashboard's image cleanup: the candidates as the CLI lists them, and
// removal of an explicit list of IDs only (an empty list is refused, never
// read as "all").
func TestImageCleanupAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	origList, origRemove := listImageCandidates, removeImageIDs
	t.Cleanup(func() { listImageCandidates, removeImageIDs = origList, origRemove })
	listImageCandidates = func() (engine.ImageCleanup, error) {
		return engine.ImageCleanup{
			Tracked:   []engine.ImageCandidate{{ID: "sha256:ours", Refs: []string{"ptrxyz/chemotion:eln-3.1.2"}, Size: 5, Tracked: true}},
			Untracked: []engine.ImageCandidate{{ID: "sha256:theirs", Refs: []string{"complat/chemotion:eln-3.1.5"}, Size: 7}},
			History:   "embedded",
		}, nil
	}
	var removed []string
	removeImageIDs = func(ids []string) ([]engine.RemovedImage, int64, error) {
		removed = append(removed, ids...)
		return []engine.RemovedImage{{ID: ids[0], Size: 5}}, 5, nil
	}
	server := NewServer()

	req, _ := http.NewRequest("GET", "/api/system/cleanup/images", nil)
	rr := httptest.NewRecorder()
	server.ServeHTTP(rr, req)
	var listing engine.ImageCleanup
	if err := json.Unmarshal(rr.Body.Bytes(), &listing); rr.Code != http.StatusOK || err != nil {
		t.Fatalf("GET: %d %s", rr.Code, rr.Body.String())
	}
	if len(listing.Tracked) != 1 || len(listing.Untracked) != 1 || listing.Kept == nil {
		t.Errorf("listing %+v", listing)
	}

	for _, body := range []string{`{}`, `{"ids": []}`, `{"ids": ["--force"]}`, `{"ids": ["a b"]}`} {
		req, _ = http.NewRequest("POST", "/api/system/cleanup/images/remove", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rr = httptest.NewRecorder()
		server.ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", body, rr.Code)
		}
	}
	if len(removed) != 0 {
		t.Fatalf("a refused request removed %v", removed)
	}

	req, _ = http.NewRequest("POST", "/api/system/cleanup/images/remove", strings.NewReader(`{"ids": ["sha256:ours"]}`))
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	server.ServeHTTP(rr, req)
	var out struct {
		Removed []engine.RemovedImage `json:"removed"`
		Freed   int64                 `json:"freed"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); rr.Code != http.StatusOK || err != nil || out.Freed != 5 {
		t.Fatalf("POST: %d %s", rr.Code, rr.Body.String())
	}
	if !slices.Equal(removed, []string{"sha256:ours"}) {
		t.Errorf("removed %v, want exactly the IDs named", removed)
	}
}
