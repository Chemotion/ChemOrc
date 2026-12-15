package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func bundleMembers(t *testing.T, body []byte) map[string]string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("not a gzip archive: %v", err)
	}
	members := map[string]string{}
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		content, _ := io.ReadAll(tr)
		members[header.Name] = string(content)
	}
	return members
}

// The dashboard downloads the support bundle: an attachment named as the
// CLI names it, holding the README and the configuration; the personal-data
// choice changes the name; a dry run writes nothing and says so.
func TestSupportBundleAPI(t *testing.T) {
	defer apiTestSetup(t)()

	for _, withPII := range []bool{false, true} {
		path := "/api/system/support-bundle"
		if withPII {
			path += "?with-pii=true"
		}
		rec := httptest.NewRecorder()
		NewServer().ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body.String())
		}
		disposition := rec.Header().Get("Content-Disposition")
		wantPrefix := "attachment; filename=" + core.SupportBundlePrefix
		if !strings.HasPrefix(disposition, wantPrefix) || !strings.HasSuffix(disposition, ".tar.gz") ||
			strings.Contains(disposition, core.SupportBundlePIIInfix) != withPII {
			t.Errorf("with-pii %t: Content-Disposition = %q", withPII, disposition)
		}
		members := bundleMembers(t, rec.Body.Bytes())
		if _, ok := members["README.txt"]; !ok {
			t.Errorf("with-pii %t: no README.txt in %v", withPII, members)
		}
		if _, ok := members["chemorc/"+core.DefaultConfigFilepath]; !ok {
			t.Errorf("with-pii %t: no chemorc/%s in the bundle", withPII, core.DefaultConfigFilepath)
		}
	}

	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/support-bundle?dry-run=true", nil))
	var dry map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &dry); err != nil || rec.Code != http.StatusOK || !strings.Contains(dry["message"], "DRY-RUN") {
		t.Errorf("dry run: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Disposition") != "" {
		t.Error("a dry run sent a download")
	}
}
