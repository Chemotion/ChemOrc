package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

const folderPath = "/api/instances/testinst/backups/folder"

// The dashboard reads the folder, tries another one (nothing changes), is
// asked to confirm the move with its size, and moves the snapshots; a
// folder that can't be used is a 400 with the reason.
func TestLocalFolderAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	own := core.WorkPath(core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(own, "testinst-12345-3.1.2-20261201-000000"+core.SnapshotDBSuffix), []byte("dump"), 0o600); err != nil {
		t.Fatal(err)
	}
	chosen := filepath.Join(t.TempDir(), "eln-snapshots")

	rec := apiJSON(t, "GET", folderPath+"?kind=snapshot", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"chosen":false`) {
		t.Fatalf("GET: %d %s", rec.Code, rec.Body)
	}
	rec = apiJSON(t, "POST", folderPath+"/check", map[string]any{"kind": "snapshot", "path": chosen})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"entries":1`) || core.ExistingDir(chosen) {
		t.Fatalf("check: %d %s (folder left: %v)", rec.Code, rec.Body, core.ExistingDir(chosen))
	}
	rec = apiJSON(t, "POST", folderPath, map[string]any{"kind": "snapshot", "path": chosen})
	var conflict struct {
		Confirm string `json:"confirm"`
		Change  struct {
			Bytes uint64 `json:"bytes"`
		} `json:"change"`
	}
	if rec.Code != http.StatusConflict || json.Unmarshal(rec.Body.Bytes(), &conflict) != nil || conflict.Confirm != "move" || conflict.Change.Bytes != 4 {
		t.Fatalf("unconfirmed: %d %s", rec.Code, rec.Body)
	}
	rec = apiJSON(t, "POST", folderPath, map[string]any{"kind": "snapshot", "path": chosen, "move": true})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"chosen":true`) {
		t.Fatalf("confirmed: %d %s", rec.Code, rec.Body)
	}
	if entries, _ := os.ReadDir(chosen); len(entries) != 1 {
		t.Errorf("the snapshot did not move: %v", entries)
	}
	rec = apiJSON(t, "POST", folderPath, map[string]any{"kind": "archive", "path": chosen, "move": true})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "folder of its own") {
		t.Errorf("the snapshot folder for the archives: %d %s", rec.Code, rec.Body)
	}
	if rec = apiJSON(t, "POST", folderPath, map[string]any{"path": chosen}); rec.Code != http.StatusBadRequest {
		t.Errorf("without a kind: %d", rec.Code)
	}
}
