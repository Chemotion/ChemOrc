package api

import (
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// Archives kept only at a remote place that does not let restic in: the
// list, a verification and a replacement from one of them answer 502 (the
// place failed), as the other remote routes do, not 500.
func TestRemoteOnlyArchivesAnswerBadGateway(t *testing.T) {
	defer apiTestSetup(t)()
	coretest.SetArchivePassword(t, "testinst-12345", "pw")
	coretest.SetPlace(t, "testinst-12345", core.BackupKindArchive, "s3:https://s3.example.org/bucket/testinst")
	exec := core.ExecCommandDir
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), core.ImageRestic) {
			return []byte("Fatal: unable to open repository: 403 Forbidden"), errors.New("exit status 1")
		}
		return exec(dir, stdin, name, args...)
	}
	if rec := apiJSON(t, "GET", "/api/instances/testinst/backups?type=archive", nil); rec.Code != http.StatusBadGateway {
		t.Errorf("list: %d %s", rec.Code, rec.Body)
	}
	if rec := apiJSON(t, "POST", "/api/instances/testinst/backups/verify", map[string]any{"target": "abcdef01"}); rec.Code != http.StatusBadGateway {
		t.Errorf("verify: %d %s", rec.Code, rec.Body)
	}
	if rec := apiJSON(t, "POST", "/api/instances/testinst/replace", map[string]any{"takeName": true, "archiveId": "abcdef01"}); rec.Code != http.StatusBadGateway {
		t.Errorf("replace: %d %s", rec.Code, rec.Body)
	}
}

// A folder that can't be chosen is a 400; a move or record that fails after
// the checks passed is the server's failure, a 500.
func TestLocalFolderFailureAfterTheChecks(t *testing.T) {
	defer apiTestSetup(t)()
	orig := setLocalFolder
	t.Cleanup(func() { setLocalFolder = orig })
	setLocalFolder = func(string, string, string, bool) (backup.LocalFolderChange, error) {
		return backup.LocalFolderChange{}, errors.New("could not record the new folder")
	}
	rec := apiJSON(t, "POST", folderPath, map[string]any{"kind": "snapshot", "path": filepath.Join(t.TempDir(), "chosen"), "move": true})
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("a failed record: %d %s", rec.Code, rec.Body)
	}
	setLocalFolder = orig
	if rec = apiJSON(t, "POST", folderPath, map[string]any{"kind": "snapshot", "path": "relative/folder", "move": true}); rec.Code != http.StatusBadRequest {
		t.Errorf("a refused folder: %d %s", rec.Code, rec.Body)
	}
}
