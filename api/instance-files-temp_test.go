package api

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"testing"
)

// An upload that is refused (no destination given) leaves no temporary
// file behind, also when it was large enough to be spooled to disk.
func TestRefusedUploadLeavesNoTempFile(t *testing.T) {
	defer apiTestSetup(t)()
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, _ := w.CreateFormFile("file", "big.bin")
	_, _ = part.Write(bytes.Repeat([]byte("x"), 33<<20)) // above the 32 MiB kept in memory
	_ = w.Close()
	req := httptest.NewRequest("POST", "/api/instances/testinst/copy/in", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	if rec.Code < 400 {
		t.Fatalf("an upload without destPath answered %d", rec.Code)
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("left behind in the temporary folder: %v", left)
	}
}
