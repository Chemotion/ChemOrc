package core

import "testing"

// Every place of the backups is its kind and its where, and back.
func TestPlaceNameAndPartsAreInverse(t *testing.T) {
	for _, place := range BackupPlaces {
		kind, where := PlaceParts(place)
		if kind == "" || where == "" || PlaceName(kind, where) != place {
			t.Errorf("%q is %q + %q, which makes %q", place, kind, where, PlaceName(kind, where))
		}
	}
	if got := PlaceName(BackupKindArchive, BackupPlaceRemote); got != "archive-remote" {
		t.Errorf("got %q", got)
	}
}
