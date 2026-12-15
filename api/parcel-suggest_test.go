package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/parcel"
)

// The dashboard asks engine for the file name to offer for a parcel: from a
// request file (the instance, target version and platform are in it, the
// path is in its folder) or from an instance.
func TestParcelSuggestAPI(t *testing.T) {
	defer apiTestSetup(t)()
	req := parcel.ParcelRequest{ChemOrcVersion: core.VersionCLI, Instance: "air", ElnVersion: "4.0.0", TargetElnVersion: core.LatestForThisCLIRelease,
		Platform: core.PlatformLinuxArm64, Services: map[string]string{"eln": "c:eln-4.0.2"}}
	content, err := parcel.MarshalParcelRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "air.parcel-request.yml")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}

	rec := doRequest(t, "GET", "/api/system/parcel/suggest?request="+url.QueryEscape(path), "")
	var got struct{ Name, Path string }
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("suggest: %d %s (%v)", rec.Code, rec.Body, err)
	}
	shape := regexp.MustCompile(`^air-` + regexp.QuoteMeta(core.LatestForThisCLIRelease) + `-linux-arm64-\d{8}-\d{6}\.parcel\.tar\.gz$`)
	if !shape.MatchString(got.Name) || got.Path != filepath.Join(filepath.Dir(path), got.Name) {
		t.Errorf("suggestion = %+v", got)
	}

	for _, c := range []struct{ query, want string }{
		{"", "either request"},
		{"request=" + url.QueryEscape(path) + "&instance=testinst", "either request"},
		{"request=" + url.QueryEscape(filepath.Join(t.TempDir(), "none.yml")), "is not a file"},
		{"instance=nosuch", "no instance called nosuch"},
	} {
		rec := doRequest(t, "GET", "/api/system/parcel/suggest?"+c.query, "")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("suggest?%s: %d %s, want 400 with %q", c.query, rec.Code, rec.Body, c.want)
		}
	}
}
