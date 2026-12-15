package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

const apiPatchListTwo = `[patch] patches on top of v4.0.2 (git describe: v4.0.2-3-g1a2b3c4):
  989d489 2026-11-10 Fix the README
        from: 0001-Fix-the-README.patch
  5e6f7a8 2026-11-11 Speed up the search
        from: 0002-Speed-up-the-search.patch
  1a2b3c4 2026-11-12 Revert "Fix the README"
        from:
`

var apiFakeBackupClock atomic.Int64

// apiPatchStub answers `compose ps --services` with running and `chemotion
// patch <sub>` with outputs[sub]/errs[sub]; the executor's `chemotion
// backup` of the snapshot writes its files. It records the chemotion and
// virtualizer calls, and what the add found staged.
func apiPatchStub(t *testing.T, running string, outputs map[string]string, errs map[string]error) *[]string {
	t.Helper()
	var calls []string
	prevExec, prevCall := core.ExecCommandDir, core.CallVirtualizerDir
	// a restart waits for the ELN: its container is healthy
	prevHost := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = prevHost })
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 1 && args[0] == "ps" && args[1] == "-a" && strings.Contains(running, "eln") {
			return []byte("eln\trunning\tUp 5 seconds (healthy)\n"), nil
		}
		return prevHost(stdin, name, args...)
	}
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "ps --status running --services") {
			return []byte(running), nil
		}
		if i := strings.Index(joined, "chemotion patch "); i >= 0 {
			calls = append(calls, joined)
			sub := strings.Fields(joined[i+len("chemotion patch "):])[0]
			if sub == "add" {
				_ = filepath.WalkDir(filepath.Join(dir, core.PatchStagingFolder), func(p string, d os.DirEntry, err error) error {
					if err == nil && !d.IsDir() {
						calls = append(calls, "staged "+filepath.Base(p))
					}
					return nil
				})
			}
			return []byte(outputs[sub]), errs[sub]
		}
		return prevExec(dir, stdin, name, args...)
	}
	core.CallVirtualizerDir = func(dir string, args []string) error {
		joined := strings.Join(args, " ")
		calls = append(calls, joined)
		if strings.Contains(joined, "eln chemotion backup") {
			backupDir := filepath.Join(dir, "backup")
			_ = os.MkdirAll(backupDir, 0755)
			stamp := fmt.Sprintf("010101-%06d", apiFakeBackupClock.Add(1))
			_ = os.WriteFile(filepath.Join(backupDir, "backup-"+stamp+core.SnapshotDBSuffix), []byte("dump"), 0644)
			_ = os.WriteFile(filepath.Join(backupDir, "backup-"+stamp+core.SnapshotDataSuffix), []byte("data"), 0644)
			return nil
		}
		return prevCall(dir, args)
	}
	if err := core.WorkDir.Join(core.InstancesWord, "testinst-12345").MkdirAll(); err != nil {
		t.Fatal(err)
	}
	return &calls
}

func patchRequest(t *testing.T, server http.Handler, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestPatchAPIList(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	apiPatchStub(t, "eln\n", map[string]string{"list": apiPatchListTwo}, nil)
	server := NewServer()

	code, out := patchRequest(t, server, "GET", "/api/instances/testinst/patches", nil)
	if code != http.StatusOK {
		t.Fatalf("got %d: %v", code, out)
	}
	if out["supported"] != true || out["release"] != "v4.0.2" || out["running"] != true {
		t.Errorf("got %v", out)
	}
	patches, _ := out["patches"].([]any)
	if len(patches) != 2 {
		t.Fatalf("patches = %v, want 2 (the revert folded in)", patches)
	}
	first, _ := patches[0].(map[string]any)
	if first["sha"] != "989d489" || first["reverted"] != true || first["revertedBy"] != "1a2b3c4" {
		t.Errorf("first patch = %v, want reverted by 1a2b3c4", first)
	}
}

// ELN 3.x: the list says unsupported; a change is refused with 409.
func TestPatchAPIUnsupported(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	apiPatchStub(t, "eln\n", map[string]string{"list": "Unknown command: patch\n"}, map[string]error{"list": errors.New("exit status 2")})
	server := NewServer()

	code, out := patchRequest(t, server, "GET", "/api/instances/testinst/patches", nil)
	if code != http.StatusOK || out["supported"] != false {
		t.Errorf("list: %d %v, want supported=false", code, out)
	}
	code, out = patchRequest(t, server, "POST", "/api/instances/testinst/patches/reset", nil)
	if code != http.StatusConflict || out["unsupported"] != true {
		t.Errorf("reset: %d %v, want 409 unsupported", code, out)
	}
}

// Uploaded files are added through a temporary folder; the answer carries
// the image's output and whether eln runs (for the restart prompt).
func TestPatchAPIAddUpload(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	calls := apiPatchStub(t, "db\neln\nworker\n", map[string]string{
		"list": "[patch] no patches: /chemotion/app is the v4.0.2 release tree.\n",
		"add":  "[patch] applied 0001-a.patch as 1a2b3c4: a\n",
	}, nil)
	server := NewServer()

	upload := func(names ...string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		for _, n := range names {
			fw, _ := w.CreateFormFile("files", n)
			_, _ = fw.Write([]byte("From x\nSubject: a\n---\ndiff --git a/README.md b/README.md\n"))
		}
		_ = w.Close()
		req := httptest.NewRequest("POST", "/api/instances/testinst/patches/add", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}

	rec := upload("0001-a.patch", "../0002-b.patch")
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d: %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["running"] != true || !strings.Contains(out["output"].(string), "applied 0001-a.patch") {
		t.Errorf("got %v", out)
	}
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "staged 0001-a.patch") || !strings.Contains(joined, "staged 0002-b.patch") {
		t.Errorf("staged files missing (the ../ must be cut off):\n%s", joined)
	}

	if rec := upload("a.patch", "notes.txt"); rec.Code != http.StatusBadRequest {
		t.Errorf("a non-.patch file among several: got %d, want 400", rec.Code)
	}
}

func TestPatchAPIAddRepoAirgapped(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	apiPatchStub(t, "eln\n", map[string]string{"list": "[patch] no patches: /chemotion/app is the v4.0.2 release tree.\n"}, nil)
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	server := NewServer()

	code, out := patchRequest(t, server, "POST", "/api/instances/testinst/patches/add",
		map[string]any{"repoUrl": "https://example.org/eln.git", "shas": []string{"0123456789abcdef0123456789abcdef01234567"}})
	if code == http.StatusOK || !strings.Contains(out["error"].(string), "air-gapped") {
		t.Errorf("got %d %v, want the air-gap refusal", code, out)
	}
	code, _ = patchRequest(t, server, "POST", "/api/instances/testinst/patches/add", map[string]any{})
	if code != http.StatusBadRequest {
		t.Errorf("empty add: got %d, want 400", code)
	}
}

func TestPatchAPIRevertAndRestart(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	calls := apiPatchStub(t, "db\neln\nworker\n", map[string]string{"list": apiPatchListTwo, "revert": "[patch] reverted 5e6f7a8 as 9f9f9f9.\n"}, nil)
	server := NewServer()

	code, out := patchRequest(t, server, "POST", "/api/instances/testinst/patches/revert", map[string]any{"sha": "5e6f7a8"})
	if code != http.StatusOK || out["running"] != true {
		t.Fatalf("revert: %d %v", code, out)
	}
	code, out = patchRequest(t, server, "POST", "/api/instances/testinst/patches/restart", nil)
	if code != http.StatusOK {
		t.Fatalf("restart: %d %v", code, out)
	}
	joined := strings.Join(*calls, "\n")
	for _, want := range []string{"chemotion patch revert 5e6f7a8", "compose restart --timeout " + core.StopTimeoutSeconds + " eln worker"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
}
