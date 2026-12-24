package core

import (
	"errors"
	"strings"
	"testing"
)

// Only a readable version newer than the shipped one is newer.
func TestELNNewerThanShipped(t *testing.T) {
	for version, want := range map[string]bool{
		"99.0.0":                         true,
		"99.0.0-rc1":                     true,
		LatestForThisCLIRelease:          false,
		LatestForThisCLIRelease + "-rc1": false,
		MinimumELNVersion:                false,
		"3.1.5":                          false,
		"custom":                         false, // can't tell: allowed
		"unknown":                        false,
		"":                               false,
	} {
		if got := ELNNewerThanShipped(version); got != want {
			t.Errorf("ELNNewerThanShipped(%q) = %v, want %v", version, got, want)
		}
	}
}

// Everything this chemOrc offers can be restored.
func TestOfferedVersionsAreNotNewer(t *testing.T) {
	for _, version := range OrderVersions {
		if err := RefuseNewerELN(version); err != nil {
			t.Errorf("OrderVersions offers %s, which a restore refuses: %v", version, err)
		}
	}
}

// A set of a newer ELN without compose files is told to update, not that its
// ELN is no longer supported.
func TestSupportedComposeURLOfANewerELN(t *testing.T) {
	_, _, err := SupportedComposeURL("99.0.0", true)
	if !errors.Is(err, ErrELNNewerThanShipped) || !strings.Contains(err.Error(), "system maintain update") {
		t.Errorf("SupportedComposeURL(99.0.0) = %v", err)
	}
}
