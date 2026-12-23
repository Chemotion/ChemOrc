package parcel

import (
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
