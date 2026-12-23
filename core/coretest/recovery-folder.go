package coretest

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// ReplacedInstanceFolder is a copied work folder in which the instance main
// was replaced: two snapshot sets of the older one (of 1 and 2 December
// 2026), and an archive of the newer one that is newer whatever the date, with its password.
func ReplacedInstanceFolder(t *testing.T) string {
	t.Helper()
	scan := t.TempDir()
	write := func(path string, content []byte) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, stamp := range []string{"20261201-120000", "20261202-120000"} {
		set := filepath.Join(scan, core.InstancesWord, "main-aaaaaaaa", core.InstanceBackupFolder, "main-aaaaaaaa-"+stamp)
		write(set+core.SnapshotDBSuffix, FakeDumpGz())
		write(set+core.SnapshotDataSuffix, FakeTarGz("x"))
		write(set+core.SnapshotFolderSuffix, FakeTarGz("x"))
		write(set+core.SnapshotSettingsSuffix, []byte("name: main-aaaaaaaa\n"))
	}
	archive := filepath.Join(scan, core.InstancesWord, "main-bbbbbbbb", core.InstanceArchiveFolder)
	write(filepath.Join(archive, "config"), []byte("repo"))
	write(filepath.Join(archive, core.ArchiveStampFilename), []byte(time.Now().AddDate(10, 0, 0).Format(time.RFC3339)+"\n"))
	write(filepath.Join(scan, core.CredentialsFilename), []byte("version: 1\ninstances:\n  main-bbbbbbbb:\n    archive_password: archive-pass-secret\n"))
	return scan
}
