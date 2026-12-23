package engine

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// A newer source without sets takes the older one's sets with the internal
// name their files start with, and their keys; the copy then finds them.
func TestMergeSourceKeepsTheSetsOwnName(t *testing.T) {
	coretest.CoreTestFixture(t)
	setsDir := t.TempDir()
	stamp := "20261201-120000"
	for _, suffix := range []string{core.SnapshotDBSuffix, core.SnapshotDataSuffix} {
		if err := os.WriteFile(filepath.Join(setsDir, "main-aaaaaaaa-"+stamp+suffix), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	into := RecoverySource{GivenName: "main", Internal: "main-bbbbbbbb", ArchiveDir: "/elsewhere/archive"}
	other := RecoverySource{GivenName: "main", Internal: "main-aaaaaaaa", SetsDir: setsDir,
		Sets:   []backup.SnapshotInfo{{TimestampStr: stamp, Full: true, Time: time.Now()}},
		KeyIDs: []string{"key1"}, MissingKeys: []string{"key1"}}
	mergeSource(&into, other)
	if into.setsOwner() != "main-aaaaaaaa" || into.Internal != "main-bbbbbbbb" {
		t.Fatalf("merged: internal %s, sets of %s", into.Internal, into.setsOwner())
	}
	if !slices.Equal(into.KeyIDs, []string{"key1"}) || !slices.Equal(into.MissingKeys, []string{"key1"}) {
		t.Errorf("keys of the adopted sets: %v, missing %v", into.KeyIDs, into.MissingKeys)
	}
	into.KeyIDs = nil // no key to keep in this test
	into.ArchiveDir = ""
	if err := copyRecoveredBackups(into, "main", "main-cccccccc"); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{core.SnapshotDBSuffix, core.SnapshotDataSuffix} {
		if !core.ExistingFile(filepath.Join(core.InstanceBackupDir("main-cccccccc"), "main-cccccccc-"+stamp+suffix)) {
			t.Errorf("the set's %s file was not copied", suffix)
		}
	}
}

// The keys of sets that are not used (the newer source has its own) are
// not asked for.
func TestMergeSourceSkipsTheKeysOfUnusedSets(t *testing.T) {
	into := RecoverySource{GivenName: "main", Internal: "main-bbbbbbbb", SetsDir: "/b",
		Sets: []backup.SnapshotInfo{{TimestampStr: "20261202-120000", Full: true}}, KeyIDs: []string{"keyB"}}
	other := RecoverySource{GivenName: "main", Internal: "main-aaaaaaaa", SetsDir: "/a",
		Sets: []backup.SnapshotInfo{{TimestampStr: "20261201-120000", Full: true}}, KeyIDs: []string{"keyA"}, MissingKeys: []string{"keyA"}}
	mergeSource(&into, other)
	if !slices.Equal(into.KeyIDs, []string{"keyB"}) || len(into.MissingKeys) != 0 || into.setsOwner() != "main-bbbbbbbb" {
		t.Errorf("merged: %+v", into)
	}
	if missing := StillMissingKeys([]RecoverySource{into}, nil); len(missing) != 0 {
		t.Errorf("keys asked for: %v", missing)
	}
}

// Of two archive folders of one instance found without their archives
// listed, the one with the newer archive is kept, whatever the names.
func TestMergeSameNameKeepsTheNewerArchiveFolder(t *testing.T) {
	coretest.CoreTestFixture(t)
	older, newer := t.TempDir(), t.TempDir()
	write := func(dir string, at time.Time) {
		if err := os.WriteFile(filepath.Join(dir, core.ArchiveStampFilename), []byte(at.Format(time.RFC3339)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(older, time.Now().Add(-72*time.Hour))
	write(newer, time.Now().Add(-time.Hour))
	for _, order := range [][2]string{{"main-aaaaaaaa", "main-zzzzzzzz"}, {"main-zzzzzzzz", "main-aaaaaaaa"}} {
		merged := mergeSameName([]RecoverySource{
			{GivenName: "main", Internal: order[0], ArchiveDir: older},
			{GivenName: "main", Internal: order[1], ArchiveDir: newer},
		})
		if len(merged) != 1 || merged[0].ArchiveDir != newer || merged[0].Internal != order[1] {
			t.Errorf("names %v: merged %+v", order, merged)
		}
	}
}

// The sets of an older instance of the name don't win over the archive of
// the newer one, unless one of them is chosen.
func TestPrepareRecoveryPrefersTheNewerInstancesArchive(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	into := RecoverySource{GivenName: "main", Internal: "main-bbbbbbbb", ArchiveDir: t.TempDir(), HasArchivePassword: true, archivePassword: "p"}
	mergeSource(&into, RecoverySource{GivenName: "main", Internal: "main-aaaaaaaa", Sets: []backup.SnapshotInfo{{TimestampStr: "20261201-120000", Full: true}}})
	if p, err := PrepareRecovery(into, ""); err != nil || p.From != "its newest archive" {
		t.Errorf("from %q, %v", p.From, err)
	}
	if p, _ := PrepareRecovery(into, "20261201-120000"); p.From == "its newest archive" {
		t.Error("the chosen set was passed over")
	}
}

// The keys of an older instance's sets are asked for only when one of the
// sets is chosen; the newer archive does not need them.
func TestKeysOfOlderSetsOnlyWhenChosen(t *testing.T) {
	coretest.CoreTestFixture(t)
	into := RecoverySource{GivenName: "main", Internal: "main-bbbbbbbb", ArchiveDir: "/x/archive", HasArchivePassword: true, archivePassword: "p"}
	mergeSource(&into, RecoverySource{GivenName: "main", Internal: "main-aaaaaaaa", KeyIDs: []string{"keyA"}, MissingKeys: []string{"keyA"},
		Sets: []backup.SnapshotInfo{{TimestampStr: "20261201-120000", Full: true}, {TimestampStr: "20261130-120000", Full: true}}})
	if !into.ArchiveFirst() {
		t.Fatal("the archive is not first")
	}
	if got := StillMissingKeys([]RecoverySource{into}, nil); len(got) != 0 {
		t.Errorf("for the archive: %v", got)
	}
	if got := StillMissingKeys([]RecoverySource{into}, map[string]string{"main": "20261130-120000"}); !slices.Equal(got, []string{"keyA"}) {
		t.Errorf("for a chosen set: %v", got)
	}
}
