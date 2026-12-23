package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// The dashboard's notice of an unsaved credentials file: its status holds
// no secret, a download is a private attachment that ends the notice, and
// acknowledging names the version seen.
func TestCredentialsStatusDownloadAcknowledge(t *testing.T) {
	defer apiTestSetup(t)()
	t.Cleanup(core.ResetCredentialsChangedForTest)
	status := func() map[string]any {
		t.Helper()
		rec := apiJSON(t, "GET", "/api/system/credentials", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status: %d %s", rec.Code, rec.Body.String())
		}
		return decode(t, rec.Body.String())
	}
	if s := status(); s["exists"] != false || s["unsaved"] != false {
		t.Errorf("no file: %v", s)
	}
	if rec := apiJSON(t, "POST", "/api/system/credentials/download", nil); rec.Code != http.StatusNotFound {
		t.Errorf("download of no file: %d", rec.Code)
	}

	coretest.SetArchivePassword(t, "testinst-12345", "pass-of-the-archive")
	s := status()
	version, _ := s["version"].(string)
	if s["exists"] != true || s["unsaved"] != true || len(version) != core.CredentialsVersionLength || s["filename"] != core.CredentialsFilename || s["warning"] != core.CredentialsLossWarning {
		t.Errorf("unsaved: %v", s)
	}
	if info := apiJSON(t, "GET", "/api/system/info", nil); !strings.Contains(info.Body.String(), `"unsaved":true`) {
		t.Errorf("system info does not carry the notice: %s", info.Body.String())
	}
	for _, path := range []string{"/api/system/credentials", "/api/system/info"} {
		if body := apiJSON(t, "GET", path, nil).Body.String(); strings.Contains(body, "pass-of-the-archive") {
			t.Errorf("%s holds the password", path)
		}
	}

	// acknowledging another version is refused
	if rec := apiJSON(t, "POST", "/api/system/credentials/acknowledge", map[string]string{"version": "000000000000"}); rec.Code != http.StatusConflict {
		t.Errorf("acknowledge of another version: %d %s", rec.Code, rec.Body.String())
	}

	rec := apiJSON(t, "POST", "/api/system/credentials/download", nil)
	want, _ := os.ReadFile(core.CredentialsPath())
	if rec.Code != http.StatusOK || rec.Body.String() != string(want) {
		t.Fatalf("download: %d", rec.Code)
	}
	if h := rec.Header(); !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") || !strings.Contains(h.Get("Content-Disposition"), core.CredentialsFilename) ||
		h.Get("Cache-Control") != "no-store" {
		t.Errorf("headers: %v", h)
	}
	if s := status(); s["unsaved"] != true {
		t.Errorf("the download changed what counts as saved: %v", s)
	}
	if rec := apiJSON(t, "POST", "/api/system/credentials/acknowledge", map[string]string{"version": version}); rec.Code != http.StatusOK {
		t.Fatalf("acknowledge after the download: %d %s", rec.Code, rec.Body.String())
	}
	if s := status(); s["unsaved"] != false {
		t.Errorf("still unsaved after acknowledging the download: %v", s)
	}
	if log, _ := os.ReadFile(core.LogFilename); strings.Contains(string(log), "pass-of-the-archive") {
		t.Error("the log holds the password")
	}

	// a change: unsaved again, until acknowledged
	coretest.SetArchivePassword(t, "testinst-12345", "another-pass")
	version, _ = status()["version"].(string)
	if rec := apiJSON(t, "POST", "/api/system/credentials/acknowledge", map[string]string{"version": version}); rec.Code != http.StatusOK {
		t.Fatalf("acknowledge: %d %s", rec.Code, rec.Body.String())
	}
	if s := status(); s["unsaved"] != false {
		t.Errorf("still unsaved after acknowledging: %v", s)
	}
}

// The kept entries of removed instances are listed without a secret and
// dropped by key; an instance's entry and kept backups are refused; the
// change brings the notice of a copy back.
func TestCredentialsKeptListAndForget(t *testing.T) {
	defer apiTestSetup(t)()
	t.Cleanup(core.ResetCredentialsChangedForTest)
	logged, _ := coretest.CaptureLog(t)
	coretest.SetArchivePassword(t, "testinst-12345", "live-pass")
	const kept, aside = "gone-1111.removed-20261215-101112", "aside-2222.removed-20261216-080000"
	if err := core.UpdateInstanceCredentials(kept, "test", func(e *core.InstanceCredentials) error {
		e.ArchivePassword = "restic-secret"
		e.Places = map[string]core.CredentialsPlace{core.BackupKindArchive: {Location: "s3:https://s3.example.org/bucket/gone", Variables: map[string]string{"AWS_SECRET_ACCESS_KEY": "aws-secret"}}}
		e.BackupKeys = map[string]string{"aaaaaaaaaaaa": "AGE-SECRET-KEY-1"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	coretest.SetArchivePassword(t, aside, "other-secret")
	if err := os.MkdirAll(core.WorkPath(core.InstancesWord, aside, core.InstanceArchiveFolder), 0700); err != nil {
		t.Fatal(err)
	}

	rec := apiJSON(t, "GET", "/api/system/credentials/kept", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{kept, aside, "s3.example.org/bucket/gone", `"backupKeys":1`, `"backupsKept":true`, "2026-12-15 10:11:12"} {
		if !strings.Contains(body, want) {
			t.Errorf("the list lacks %q: %s", want, body)
		}
	}
	for _, not := range []string{"secret", "testinst-12345", "AGE-"} {
		if strings.Contains(body, not) {
			t.Errorf("the list shows %q: %s", not, body)
		}
	}

	forget := func(key string) *httptest.ResponseRecorder {
		return apiJSON(t, "POST", "/api/system/credentials/forget", map[string]string{"key": key})
	}
	for key, want := range map[string]int{"": http.StatusBadRequest, "nothing-here": http.StatusNotFound, "testinst-12345": http.StatusBadRequest, aside: http.StatusConflict} {
		if rec := forget(key); rec.Code != want {
			t.Errorf("forget %q: %d %s, want %d", key, rec.Code, rec.Body.String(), want)
		}
	}
	if c, _ := core.ReadCredentials(); len(c.Instances) != 3 {
		t.Fatalf("a refusal changed the file: %v", c.Instances)
	}
	if err := core.MarkCredentialsSaved(mustVersion(t), "test"); err != nil {
		t.Fatal(err)
	}
	rec = forget(kept)
	if rec.Code != http.StatusOK {
		t.Fatalf("forget: %d %s", rec.Code, rec.Body.String())
	}
	if c, _ := core.ReadCredentials(); len(c.Instances) != 2 || c.Instances[kept].ArchivePassword != "" {
		t.Errorf("the entry is still there: %v", c.Instances)
	}
	if !strings.Contains(rec.Body.String(), `"unsaved":true`) || strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("the answer lacks the copy notice or shows a secret: %s", rec.Body.String())
	}
	if log := logged.String(); !strings.Contains(log, `"decision":"credentials forgotten"`) || !strings.Contains(log, kept) || strings.Contains(log, "restic-secret") || strings.Contains(log, "aws-secret") {
		t.Error("the log lacks the decision or holds a secret")
	}
}

func mustVersion(t *testing.T) string {
	t.Helper()
	v, ok := core.CredentialsVersion()
	if !ok {
		t.Fatal("no credentials file")
	}
	return v
}
