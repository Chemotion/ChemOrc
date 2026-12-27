package api

import (
	"bytes"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func TestFileCopy(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	// Create instances directory and instance directory structure
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}

	// 1. Test POST /api/instances/testinst/copy/in with multipart file
	var b bytes.Buffer
	w := multipart.NewWriter(&b)

	// Add destPath parameter
	if err := w.WriteField("destPath", "shared/pullin/testfile.txt"); err != nil {
		t.Fatalf("failed to write field destPath: %v", err)
	}

	// Add file parameter
	fw, err := w.CreateFormFile("file", "testfile.txt")
	if err != nil {
		t.Fatalf("failed to create form file: %v", err)
	}
	if _, err := fw.Write([]byte("hello world inside container")); err != nil {
		t.Fatalf("failed to write to form file: %v", err)
	}
	w.Close()

	req := httptest.NewRequest("POST", "/api/instances/testinst/copy/in", &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 2. Test GET /api/instances/testinst/copy/out?srcPath=shared/pullin/testfile.txt
	core.CallVirtualizer = func(args []string) error {
		argsStr := strings.Join(args, " ")
		t.Logf("CallVirtualizer called with: %s", argsStr)
		if strings.Contains(argsStr, ":/dest") {
			for _, part := range args {
				if before, ok := strings.CutSuffix(part, ":/dest"); ok {
					hostPath := before
					destFile := filepath.Join(hostPath, copyTarget(args))
					t.Logf("Mocking copy out: writing to %s", destFile)
					_ = os.WriteFile(destFile, []byte("hello world inside container"), 0644)
				}
			}
		}
		return nil
	}

	req = httptest.NewRequest("GET", "/api/instances/testinst/copy/out?srcPath=shared/pullin/testfile.txt", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "hello world inside container" {
		t.Errorf("Expected content %q, got %q", "hello world inside container", rec.Body.String())
	}
}

// copyTarget is the name the copy helper is told to write in /dest.
func copyTarget(args []string) string {
	for _, a := range args {
		if name, ok := strings.CutPrefix(a, "/dest/"); ok {
			return name
		}
	}
	return ""
}

// A downloaded file's name cannot break out of the Content-Disposition
// header, and an uploaded file keeps only its own name.
func TestFileCopyNamesStayInTheirPlace(t *testing.T) {
	defer apiTestSetup(t)()
	server := NewServer()
	if err := core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")); err != nil {
		t.Fatal(err)
	}
	const name = `we"ird; filename=evil.txt`
	core.CallVirtualizer = func(args []string) error {
		for _, part := range args {
			if host, ok := strings.CutSuffix(part, ":/dest"); ok {
				_ = os.WriteFile(filepath.Join(host, copyTarget(args)), []byte("data"), 0o644)
			}
		}
		return nil
	}
	req := httptest.NewRequest("GET", "/api/instances/testinst/copy/out?srcPath=shared/"+url.QueryEscape(name), nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d: %s", rec.Code, rec.Body.String())
	}
	disp, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
	if err != nil || disp != "attachment" || params["filename"] != name || len(params) != 1 {
		t.Errorf("Content-Disposition %q parses as %v %v (%v)", rec.Header().Get("Content-Disposition"), disp, params, err)
	}

	var sent []string
	core.CallVirtualizer = func(args []string) error { sent = args; return nil }
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("destPath", "shared/up.txt")
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="../../evil.txt"`)
	fw, _ := w.CreatePart(h)
	_, _ = fw.Write([]byte("x"))
	w.Close()
	req = httptest.NewRequest("POST", "/api/instances/testinst/copy/in", &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(sent) == 0 || sent[len(sent)-1] != "/src/evil.txt" {
		t.Errorf("upload: %d %v", rec.Code, sent)
	}
}

// Only a regular file leaves an instance through the download, and never the
// file with the storage credentials.
func TestFileDownloadRefusesLinksFoldersAndCredentials(t *testing.T) {
	defer apiTestSetup(t)()
	server := NewServer()
	if err := core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "host-secret")
	if err := os.WriteFile(secret, []byte("HOSTSECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	var made func(dest, target string) error
	calls := 0
	core.CallVirtualizer = func(args []string) error {
		calls++
		for _, part := range args {
			if host, ok := strings.CutSuffix(part, ":/dest"); ok {
				return made(host, copyTarget(args))
			}
		}
		return nil
	}
	get := func(srcPath string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/instances/testinst/copy/out?srcPath="+url.QueryEscape(srcPath), nil)
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}

	made = func(dest, target string) error { return os.Symlink(secret, filepath.Join(dest, target)) }
	if rec := get("shared/note.txt"); rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "HOSTSECRET") {
		t.Errorf("link: %d %s", rec.Code, rec.Body.String())
	}
	made = func(dest, target string) error {
		if err := os.Mkdir(filepath.Join(dest, target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dest, target, "a.txt"), []byte("a"), 0o600)
	}
	if rec := get("shared"); rec.Code != http.StatusBadRequest {
		t.Errorf("folder: %d %s", rec.Code, rec.Body.String())
	}
	before := calls
	for _, p := range []string{"archive/" + ("x" + core.SnapshotSecretsSuffix), "archive/../archive//" + ("x" + core.SnapshotSecretsSuffix), "shared/link/" + strings.ToUpper(("x" + core.SnapshotSecretsSuffix))} {
		if rec := get(p); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body.String())
		}
	}
	if calls != before {
		t.Error("the helper was run for a credentials file")
	}
	// paths that name the instance folder itself or leave it run no helper
	for _, p := range []string{"a/..", ".", "..", "../x", "/etc/passwd", "shared/../.."} {
		if rec := get(p); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body.String())
		}
	}
	if calls != before {
		t.Error("the helper was run for a path outside the instance folder")
	}
}

// An upload into an instance has a limit: past it the answer is 413 and
// nothing is copied.
func TestUploadIntoInstanceIsLimited(t *testing.T) {
	defer apiTestSetup(t)()
	was := copyInLimit
	copyInLimit = 1 << 10
	t.Cleanup(func() { copyInLimit = was })
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("destPath", "shared/pullin/big.bin")
	fw, _ := w.CreateFormFile("file", "big.bin")
	_, _ = fw.Write(bytes.Repeat([]byte("x"), 8<<10))
	w.Close()
	req := httptest.NewRequest("POST", "/api/instances/testinst/copy/in", &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("an upload past the limit: %d %s", rec.Code, rec.Body.String())
	}
}
