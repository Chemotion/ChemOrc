package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
)

func apiJSON(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	return rec
}

// The dashboard reads the state with the warning, can't switch on without
// confirming the warning, and switches on and off; the key is never sent.
func TestBackupEncryptionAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	t.Cleanup(backup.ResetKeyringForTest)
	const path = "/api/instances/testinst/backups/encryption"

	rec := apiJSON(t, "GET", path, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "can only be restored with their key") || !strings.Contains(rec.Body.String(), `"enabled":false`) {
		t.Fatalf("GET: %d %s", rec.Code, rec.Body.String())
	}
	if rec = apiJSON(t, "POST", path, map[string]any{"enabled": true}); rec.Code != http.StatusBadRequest || backup.GetEncryptionStatus("testinst").Enabled {
		t.Fatalf("on without the confirmation: %d %s", rec.Code, rec.Body.String())
	}
	rec = apiJSON(t, "POST", path, map[string]any{"enabled": true, "iUnderstandKeyLoss": true})
	if rec.Code != http.StatusOK || !backup.GetEncryptionStatus("testinst").Enabled || !strings.Contains(rec.Body.String(), `"keyStored":true`) {
		t.Fatalf("on: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "AGE-SECRET-KEY") {
		t.Error("the secret key was sent")
	}
	if rec = apiJSON(t, "POST", path, map[string]any{"enabled": false}); rec.Code != http.StatusOK || backup.GetEncryptionStatus("testinst").Enabled {
		t.Fatalf("off: %d %s", rec.Code, rec.Body.String())
	}
}

// A restore by replacement from a set whose key is not here answers 422
// with the key id; with keyFile it gets past the key.
func TestReplaceNeedsBackupKey(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	t.Cleanup(backup.ResetKeyringForTest)
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	recipient := id.Recipient().String()
	keyID := backup.KeyIDFor(recipient)
	dir := core.WorkDir.Join(core.InstancesWord, "testinst-12345", core.InstanceBackupFolder).String()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(dir, "testinst-12345-4.0.2-20260101-100000")
	for _, suffix := range []string{core.SnapshotDBSuffix, core.SnapshotDataSuffix, core.SnapshotFolderSuffix, core.SnapshotSettingsSuffix} {
		var buf bytes.Buffer
		w, err := age.Encrypt(&buf, id.Recipient())
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("x"))
		_ = w.Close()
		if err := os.WriteFile(prefix+suffix+".age", buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := "instance: testinst-12345\nstamp: \"20260101-100000\"\nencrypted: true\nformat: age\nrecipient: " + recipient + "\nkey_id: \"" + keyID + "\"\n"
	if err := os.WriteFile(prefix+".manifest.yml", []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}

	rec := apiJSON(t, "POST", "/api/instances/testinst/replace", map[string]any{"takeName": true, "stamp": "20260101-100000"})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"missingKeyId":"`+keyID+`"`) {
		t.Fatalf("without the key: %d %s", rec.Code, rec.Body.String())
	}
	keyFile := filepath.Join(t.TempDir(), "key.txt")
	if err := os.WriteFile(keyFile, []byte(id.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec = apiJSON(t, "POST", "/api/instances/testinst/replace", map[string]any{"takeName": true, "stamp": "20260101-100000", "keyFile": keyFile})
	if rec.Code == http.StatusUnprocessableEntity || strings.Contains(rec.Body.String(), "missingKeyId") {
		t.Fatalf("with the key file: %d %s", rec.Code, rec.Body.String())
	}
}
