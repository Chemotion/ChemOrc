package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// The credentials of a storage for archives are written only: the file
// explorer neither lists nor reads nor changes their file.
func TestWorkspaceHidesArchiveCredentials(t *testing.T) {
	defer apiTestSetup(t)()
	orig, _ := os.Getwd()
	if err := os.Chdir(core.WorkDir.String()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(orig) }()
	dir := core.WorkDir.Join(core.InstancesWord, "testinst", core.InstanceArchiveFolder)
	if err := dir.MkdirAll(); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{core.ArchiveLocationFilename, "config"} {
		if err := dir.Join(f).WriteFile([]byte("my-secret")); err != nil {
			t.Fatal(err)
		}
	}
	server := NewServer()
	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}
	list := call("GET", "/api/workspace/files", "").Body.String()
	if !strings.Contains(list, core.ArchiveLocationFilename+`","isDir":false,"size":9,"secret":true`) || !strings.Contains(list, "archive/config") || strings.Contains(list, "my-secret") {
		t.Errorf("the listing: %s", list)
	}
	path := "/api/workspace/file?path=instances/testinst/archive/" + core.ArchiveLocationFilename
	// shown: how to see it in a terminal, never what it holds
	if rec := call("GET", path, ""); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "my-secret") || !strings.Contains(rec.Body.String(), "cat '") || !strings.Contains(rec.Body.String(), `"secret":true`) {
		t.Errorf("GET: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call("POST", path, `{"content":"x"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("POST: %d %s", rec.Code, rec.Body.String())
	}
}

// chem_orc.yml and its debug copy are shown with their secrets redacted (the
// installation's private key, passwords), and what is shown can't be saved
// back over the file.
func TestWorkspaceShowsConfigFilesRedactedAndReadOnly(t *testing.T) {
	defer apiTestSetup(t)()
	orig, _ := os.Getwd()
	if err := os.Chdir(core.WorkDir.String()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(orig) }()
	const body = "version: \"3.0\"\ninstallation:\n  seed: PLANTEDSEEDVALUE\nsomething:\n  restic_password: PLANTEDPASSWORD\n  note: kept\n"
	server := NewServer()
	for _, name := range []string{"chem_orc.yml", "chem_orc.debug.yml"} {
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("GET", "/api/workspace/file?path="+name, nil)
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		got := rec.Body.String()
		if rec.Code != http.StatusOK || strings.Contains(got, "PLANTED") || !strings.Contains(got, "kept") || !strings.Contains(got, "redacted") {
			t.Errorf("%s: %d %s", name, rec.Code, got)
		}
		if !strings.Contains(got, `"readOnly":"`) {
			t.Errorf("%s: no readOnly reason: %s", name, got)
		}
		req = httptest.NewRequest("POST", "/api/workspace/file?path="+name, strings.NewReader(`{"content":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("saving %s: %d", name, rec.Code)
		}
		if data, _ := os.ReadFile(name); string(data) != body {
			t.Errorf("%s changed: %q", name, data)
		}
	}
}

// The file view writes through no link, a broken one included (it would
// create the file it points to, anywhere on the host), hides every file that
// holds a secret as it is, and leaves a private file private when saved.
func TestWorkspaceRefusesLinksHidesSecretsKeepsModes(t *testing.T) {
	defer apiTestSetup(t)()
	orig, _ := os.Getwd()
	if err := os.Chdir(core.WorkDir.String()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(orig) }()
	inst := core.WorkDir.Join(core.InstancesWord, "testinst")
	if err := inst.Join("shared", "backup").MkdirAll(); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "planted")
	if err := os.Symlink(outside, inst.Join("shared", "dangling").String()); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"backup-261215-010101" + core.SnapshotSecretsSuffix, core.ResticPasswordFilename, "k" + core.BackupKeyFileSuffix} {
		if err := inst.Join("shared", "backup", f).WriteFile([]byte("my-secret")); err != nil {
			t.Fatal(err)
		}
	}
	private := inst.Join("shared", "private.txt").String()
	if err := os.WriteFile(private, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := NewServer()
	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}
	if rec := call("POST", "/api/workspace/file?path=instances/testinst/shared/dangling", `{"content":"x"}`); rec.Code == http.StatusOK {
		t.Errorf("saved through a broken link: %d", rec.Code)
	}
	if _, err := os.Lstat(outside); !os.IsNotExist(err) {
		t.Errorf("the link's target was created: %v", err)
	}
	list := call("GET", "/api/workspace/files", "").Body.String()
	for _, f := range []string{core.SnapshotSecretsSuffix, core.ResticPasswordFilename, core.BackupKeyFileSuffix} {
		if !strings.Contains(list, f+`","isDir":false,"size":9,"secret":true`) {
			t.Errorf("the listing doesn't mark %s as secret: %s", f, list)
		}
	}
	if rec := call("GET", "/api/workspace/file?path=instances/testinst/shared/backup/"+core.ResticPasswordFilename, ""); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "my-secret") || !strings.Contains(rec.Body.String(), "cat '") {
		t.Errorf("the archive password: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call("POST", "/api/workspace/file?path=instances/testinst/shared/private.txt", `{"content":"b"}`); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	if info, err := os.Stat(private); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode after the save: %v %v", info.Mode(), err)
	}
}
