package parcel

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

var nameAt = time.Date(2026, time.December, 9, 14, 5, 59, 0, time.Local)

// The name is <instance>-<ELN version>-<platform with / as ->-<YYYYYYMMDD-HHMMSS>.parcel.tar.gz.
func TestParcelFileName(t *testing.T) {
	got := ParcelFileName("air", "4.1.0", core.PlatformLinuxArm64, "", nameAt)
	want := "air-4.1.0-linux-arm64-20261209-140559.parcel.tar.gz"
	if got != want {
		t.Errorf("name = %q, want %q", got, want)
	}
}

// For a request file the instance, target version and platform come from
// the request; the suggested path is in the request's own folder.
func TestSuggestParcelForRequest(t *testing.T) {
	requestFixture(t)
	req := ParcelRequest{ChemOrcVersion: core.VersionCLI, Instance: "air", ElnVersion: "4.0.0", TargetElnVersion: core.LatestForThisCLIRelease,
		Platform: core.PlatformLinuxAmd64, Services: map[string]string{"eln": "c:eln-4.0.2"}}
	path := writeRequest(t, req)
	name, out, err := SuggestParcelForRequest(path, nameAt)
	if err != nil {
		t.Fatal(err)
	}
	wantName := "air-" + core.LatestForThisCLIRelease + "-linux-amd64-20261209-140559.parcel.tar.gz"
	if name != wantName || out != filepath.Join(filepath.Dir(path), wantName) {
		t.Errorf("name, path = %q, %q", name, out)
	}
}

func TestSuggestParcelForRequestUnreadable(t *testing.T) {
	requestFixture(t)
	if _, _, err := SuggestParcelForRequest(filepath.Join(t.TempDir(), "missing.yml"), nameAt); err == nil {
		t.Error("a missing request file must be an error, not a suggestion")
	}
}

// For an instance parcel: the instance, the version it runs and the engine's
// platform.
func TestSuggestParcelForInstance(t *testing.T) {
	d := requestFixture(t)
	d.platform = core.PlatformLinuxArm64
	name, err := SuggestParcelForInstance("air", nameAt)
	if err != nil {
		t.Fatal(err)
	}
	if want := "air-4.0.0-linux-arm64-20261209-140559.parcel.tar.gz"; name != want {
		t.Errorf("name = %q, want %q", name, want)
	}
	if _, err := SuggestParcelForInstance("nosuch", nameAt); err == nil {
		t.Error("an unknown instance must be an error")
	}
}
