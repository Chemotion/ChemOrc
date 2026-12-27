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
	t.Chdir(core.WorkDir)
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst", core.InstanceArchiveFolder)
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{("x" + core.SnapshotSecretsSuffix), "config"} {
		if err := core.WriteFileDefault(core.JoinPath(dir, f), []byte("my-secret")); err != nil {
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
	if !strings.Contains(list, ("x"+core.SnapshotSecretsSuffix)+`","isDir":false,"size":9,"secret":true`) || !strings.Contains(list, "archive/config") || strings.Contains(list, "my-secret") {
		t.Errorf("the listing: %s", list)
	}
	path := "/api/workspace/file?path=instances/testinst/archive/" + ("x" + core.SnapshotSecretsSuffix)
	// shown: how to see it in a terminal, never what it holds
	if rec := call("GET", path, ""); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "my-secret") || !strings.Contains(rec.Body.String(), "cat '") || !strings.Contains(rec.Body.String(), `"secret":true`) {
		t.Errorf("GET: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call("POST", path, `{"content":"x"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("POST: %d %s", rec.Code, rec.Body.String())
	}
}

// The credentials file is listed as a secret; its view says how to copy it
// and how to see it in a terminal, never what it holds; it is never saved.
func TestWorkspaceHidesTheCredentialsFile(t *testing.T) {
	defer apiTestSetup(t)()
	t.Chdir(core.WorkDir)
	if err := os.WriteFile(core.CredentialsPath(), []byte("version: 1\n# my-secret\n"), core.CredentialsFileMode); err != nil {
		t.Fatal(err)
	}
	list := apiJSON(t, "GET", "/api/workspace/files", nil).Body.String()
	if !strings.Contains(list, core.CredentialsFilename+`","isDir":false,"size":23,"secret":true`) || strings.Contains(list, "my-secret") {
		t.Errorf("the listing: %s", list)
	}
	path := "/api/workspace/file?path=" + core.CredentialsFilename
	if rec := apiJSON(t, "GET", path, nil); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "my-secret") ||
		!strings.Contains(rec.Body.String(), "cat '") || !strings.Contains(rec.Body.String(), "maintain credentials copy") {
		t.Errorf("GET: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, "POST", path, `{"content":"x"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("POST: %d %s", rec.Code, rec.Body.String())
	}
	if content, _ := os.ReadFile(core.CredentialsPath()); !strings.Contains(string(content), "my-secret") {
		t.Error("the file was changed")
	}
}

// chem_orc.yml and its debug copy are shown with their secrets redacted (the
// installation's private key, passwords), and what is shown can't be saved
// back over the file.
func TestWorkspaceShowsConfigFilesRedactedAndReadOnly(t *testing.T) {
	defer apiTestSetup(t)()
	t.Chdir(core.WorkDir)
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
	t.Chdir(core.WorkDir)
	inst := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst")
	if err := core.MkdirAllDefault(core.JoinPath(inst, "shared", "backup")); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "planted")
	if err := os.Symlink(outside, core.JoinPath(inst, "shared", "dangling")); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"backup-261215-010101" + core.SnapshotSecretsSuffix, ("x" + core.SnapshotSecretsSuffix), "k" + core.BackupKeyFileSuffix} {
		if err := core.WriteFileDefault(core.JoinPath(inst, "shared", "backup", f), []byte("my-secret")); err != nil {
			t.Fatal(err)
		}
	}
	private := core.JoinPath(inst, "shared", "private.txt")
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
	for _, f := range []string{core.SnapshotSecretsSuffix, ("x" + core.SnapshotSecretsSuffix), core.BackupKeyFileSuffix} {
		if !strings.Contains(list, f+`","isDir":false,"size":9,"secret":true`) {
			t.Errorf("the listing doesn't mark %s as secret: %s", f, list)
		}
	}
	if rec := call("GET", "/api/workspace/file?path=instances/testinst/shared/backup/"+("x"+core.SnapshotSecretsSuffix), ""); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "my-secret") || !strings.Contains(rec.Body.String(), "cat '") {
		t.Errorf("the archive password: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call("POST", "/api/workspace/file?path=instances/testinst/shared/private.txt", `{"content":"b"}`); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	if info, err := os.Stat(private); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode after the save: %v %v", info.Mode(), err)
	}
}

// A folder of an instance that is a link back to the work folder opens no way
// to the files at its top: none is created there, and the configuration
// behind it is judged as the configuration (shown redacted, never saved).
func TestWorkspaceLinkToWorkFolderReachesNothingAtTheTop(t *testing.T) {
	defer apiTestSetup(t)()
	t.Chdir(core.WorkDir)
	const body = "version: \"3.0\"\nsomething:\n  restic_password: PLANTEDPASSWORD\n"
	if err := os.WriteFile(core.DefaultConfigFilepath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	inst := core.JoinPath(core.WorkDir, core.InstancesWord, "a")
	if err := core.MkdirAllDefault(inst); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", ".."), core.JoinPath(inst, "link")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	server := NewServer()
	call := func(method, path, content string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(content))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}
	if rec := call("POST", "/api/workspace/file?path=instances/a/link/evil.txt", `{"content":"x"}`); rec.Code == http.StatusOK {
		t.Errorf("a file was created at the top of the work folder: %d", rec.Code)
	}
	if _, err := os.Lstat("evil.txt"); !os.IsNotExist(err) {
		t.Errorf("evil.txt exists: %v", err)
	}
	if rec := call("GET", "/api/workspace/file?path=instances/a/link/chem_orc.yml", ""); strings.Contains(rec.Body.String(), "PLANTED") {
		t.Errorf("the configuration was read unredacted through a link: %s", rec.Body.String())
	}
	if rec := call("POST", "/api/workspace/file?path=instances/a/link/chem_orc.yml", `{"content":"x"}`); rec.Code == http.StatusOK {
		t.Errorf("the configuration was saved through a link: %d", rec.Code)
	}
	if data, _ := os.ReadFile(core.DefaultConfigFilepath); string(data) != body {
		t.Errorf("chem_orc.yml changed: %q", data)
	}
}

// A credential file answers with how to see it only when it exists, as a
// regular file, below instances/ and not behind a link.
func TestWorkspaceCredentialHintOnlyForARealFile(t *testing.T) {
	defer apiTestSetup(t)()
	t.Chdir(core.WorkDir)
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, "a", core.InstanceArchiveFolder)
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	server := NewServer()
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/workspace/file?path=instances/a/archive/"+("x"+core.SnapshotSecretsSuffix), nil))
	if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), "cat '") {
		t.Errorf("a hint for a file that doesn't exist: %d %s", rec.Code, rec.Body.String())
	}
}

// The log is shown but never saved over: the logger appends to it and the
// audit trail must stay what was written.
func TestWorkspaceLogsAreReadOnly(t *testing.T) {
	defer apiTestSetup(t)()
	t.Chdir(core.WorkDir)
	if err := os.MkdirAll(core.LogFolder, core.LogFolderMode); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{core.LogFolder + "/" + core.LogFilename, "old.log"} {
		if err := os.WriteFile(name, []byte("kept\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		rec := apiJSON(t, "GET", "/api/workspace/file?path="+name, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "kept") || !strings.Contains(rec.Body.String(), `"readOnly":"`) {
			t.Errorf("GET %s: %d %s", name, rec.Code, rec.Body.String())
		}
		if rec := doRequest(t, "POST", "/api/workspace/file?path="+name, `{"content":"x"}`); rec.Code != http.StatusForbidden {
			t.Errorf("saving %s: %d", name, rec.Code)
		}
		if data, _ := os.ReadFile(name); string(data) != "kept\n" {
			t.Errorf("%s changed: %q", name, data)
		}
	}
}

// A file that is not UTF-8 text can't be edited: JSON would change its bytes.
// A dry run writes nothing.
func TestWorkspaceBinaryFilesAndDryRun(t *testing.T) {
	defer apiTestSetup(t)()
	dir := filepath.Join(core.WorkDir, core.InstancesWord, "enc-1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"latin.txt": "Gr\xfc\xdfe", "text.txt": "Grüße"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	latin := decode(t, apiJSON(t, "GET", "/api/workspace/file?path=instances/enc-1/latin.txt", nil).Body.String())
	if latin["binary"] != true || latin["readOnly"] == nil {
		t.Errorf("latin.txt: %v", latin)
	}
	if text := decode(t, apiJSON(t, "GET", "/api/workspace/file?path=instances/enc-1/text.txt", nil).Body.String()); text["binary"] != nil || text["readOnly"] != nil || text["content"] != "Grüße" {
		t.Errorf("text.txt: %v", text)
	}
	key := core.JoinKey(core.StateWord, "dry-run")
	core.Conf.Set(key, true)
	defer core.Conf.Set(key, false)
	if rec := apiJSON(t, "POST", "/api/workspace/file?path=instances/enc-1/text.txt", map[string]string{"content": "other"}); rec.Code != 200 {
		t.Errorf("dry run: %d %s", rec.Code, rec.Body.String())
	}
	if content, _ := os.ReadFile(filepath.Join(dir, "text.txt")); string(content) != "Grüße" {
		t.Errorf("a dry run wrote %q", content)
	}
}

func TestWorkspaceContainment(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	t.Chdir(core.WorkDir)

	server := NewServer()

	// 1. Create instances/testinst directory
	instDir := core.JoinPath(core.WorkDir, "instances", "testinst")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create inst dir: %v", err)
	}

	// Write a valid file inside instances/
	validFile := core.JoinPath(instDir, "config.yml")
	if err := core.WriteFileDefault(validFile, []byte("hello content")); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	// 2. Test GET valid file -> Expect 200 OK
	req := httptest.NewRequest("GET", "/api/workspace/file?path=instances/testinst/config.yml", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 3. Test GET invalid path escaping via ".." -> Expect 400 Bad Request
	req = httptest.NewRequest("GET", "/api/workspace/file?path=instances/testinst/../../../outside.txt", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", rec.Code)
	}

	// 4. Test GET file outside instances/ (unallowed) -> Expect 400 Bad Request
	req = httptest.NewRequest("GET", "/api/workspace/file?path=go.mod", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", rec.Code)
	}

	// 5. Test SAVE valid file -> Expect 200 OK
	saveBody := `{"content": "new hello content"}`
	req = httptest.NewRequest("POST", "/api/workspace/file?path=instances/testinst/config.yml", strings.NewReader(saveBody))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	// Verify content was written
	writtenContent, _ := os.ReadFile(validFile)
	if string(writtenContent) != "new hello content" {
		t.Errorf("Expected content 'new hello content', got %q", string(writtenContent))
	}

	// 6. Test symlink escape
	outsideFile := core.JoinPath(core.WorkDir, "outside.txt")
	_ = core.WriteFileDefault(outsideFile, []byte("secret stuff"))

	symlinkPath := core.JoinPath(instDir, "escapelnk")
	if err := os.Symlink(outsideFile, symlinkPath); err == nil {
		defer os.Remove(symlinkPath)
		// Try to GET via symlink path
		req = httptest.NewRequest("GET", "/api/workspace/file?path=instances/testinst/escapelnk", nil)
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("Expected symlink access to be blocked (400 Bad Request), got %d", rec.Code)
		}
	}
}

// The dashboard writes its in-memory copy of chem_orc.yml back on every
// change, so saving chem_orc.yml through the workspace view would be silently
// undone; it's refused, other files still save.
func TestWorkspaceRefusesToSaveConfigFile(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	t.Chdir(core.WorkDir)
	if err := os.WriteFile(core.DefaultConfigFilepath, []byte("version: \"3.0\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	server := NewServer()

	req := httptest.NewRequest("POST", "/api/workspace/file?path=chem_orc.yml", strings.NewReader(`{"content": "edited"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "files edit chem_orc.yml") {
		t.Errorf("saving chem_orc.yml: status %d body %s, want 403 pointing to the CLI", rec.Code, rec.Body.String())
	}
	if data, _ := os.ReadFile(core.DefaultConfigFilepath); string(data) != "version: \"3.0\"\n" {
		t.Errorf("chem_orc.yml changed: %q", data)
	}
}
