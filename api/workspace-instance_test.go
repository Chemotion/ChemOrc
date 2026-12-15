package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// An instance's folder carries a unique suffix after the name the user gave:
// the file list says which instance each folder belongs to, because that is
// the name the upload and download routes take (not the folder's). A folder
// of no instance (a removed one's kept backups) belongs to none.
func TestWorkspaceListNamesTheInstanceOfAFolder(t *testing.T) {
	defer apiTestSetup(t)()
	origPwd, _ := os.Getwd()
	if err := os.Chdir(core.WorkDir.String()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origPwd) }()
	addTestInstance(t, "main")
	for _, folder := range []string{"main-12345678", "gone-87654321.removed-261201"} {
		dir := core.WorkDir.Join(core.InstancesWord, folder, "shared")
		if err := dir.MkdirAll(); err != nil {
			t.Fatal(err)
		}
		if err := dir.Join("x.txt").WriteFile([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}

	rec := doRequest(t, "GET", "/api/workspace/files", "")
	var files []WorkspaceFile
	if err := json.Unmarshal(rec.Body.Bytes(), &files); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	owner := map[string]string{}
	for _, f := range files {
		owner[f.Path] = f.Instance
	}
	for path, want := range map[string]string{
		"instances":                                           "",
		"instances/main-12345678":                             "main",
		"instances/main-12345678/shared/x.txt":                "main",
		"instances/gone-87654321.removed-261201":              "",
		"instances/gone-87654321.removed-261201/shared/x.txt": "",
	} {
		if got, ok := owner[path]; !ok || got != want {
			t.Errorf("%s: instance %q (listed %v), want %q", path, got, ok, want)
		}
	}

	// the folder's name is not an instance's name
	rec = doRequest(t, "GET", "/api/instances/main-12345678/copy/out?srcPath=shared/x.txt", "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "no instance called") {
		t.Errorf("download by folder name: %d %s", rec.Code, rec.Body)
	}
}
