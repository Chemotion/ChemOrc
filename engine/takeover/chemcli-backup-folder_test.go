// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").

package takeover

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// replaceInFile replaces old (once, which must be there) in the file at path.
func replaceInFile(t *testing.T, path, old, replacement string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), old) {
		t.Fatalf("%s has no %q", path, old)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(content), old, replacement, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A folder that a chemCLI instance mounted at /backup in place of its
// shared/backup becomes the folder of its snapshots: for the executor
// (where chemCLI's backups went) and for a line added by hand to the eln
// service, which leaves the admin's file, so the instance starts. The
// backups there and in shared/backup become snapshot sets in that folder.
func TestTakeOverChemCLICarriesTheBackupMount(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	nas := t.TempDir()
	nasFolder := filepath.Join(nas, "main")
	handFolder := filepath.Join(nas, "proxied")
	for _, folder := range []string{nasFolder, handFolder} {
		if err := os.Mkdir(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(nasFolder, "backup-251201-101112.sql.gz"), []byte("dump"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(handFolder, "unrelated.txt"), []byte("kept"), 0o644); err != nil {
		t.Fatal(err)
	}
	replaceInFile(t, filepath.Join(dir, core.InstancesWord, fixtureMain, core.ChemCLIOverrideFilename),
		"- ./shared/backup:/backup", "- "+nasFolder+":/backup")
	replaceInFile(t, filepath.Join(dir, core.InstancesWord, fixtureProxied, core.ChemCLIOverrideFilename),
		"        networks:\n            - proxy6\n    executor:",
		"        networks:\n            - proxy6\n        volumes:\n            - "+handFolder+":/backup/\n    executor:")

	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	folders := map[string]string{}
	for _, in := range p.Instances {
		folders[in.GivenName] = in.BackupFolder
	}
	if folders["main"] != nasFolder || folders["proxied"] != handFolder || folders["legacy"] != "" {
		t.Fatalf("backup folders in the preview = %v", folders)
	}
	if _, err := TakeOverChemCLI(p); err != nil {
		t.Fatal(err)
	}

	core.Conf = core.NewSafeViper()
	core.Conf.SetConfigFile(filepath.Join(dir, core.DefaultConfigFilepath))
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	if got := core.InstanceBackupDir(fixtureMain); got != nasFolder {
		t.Errorf("main's snapshot folder = %s; want %s", got, nasFolder)
	}
	if got := core.InstanceBackupDir(fixtureProxied); got != handFolder {
		t.Errorf("proxied's snapshot folder = %s; want %s", got, handFolder)
	}
	if got := core.InstanceBackupDir(fixtureLegacy); got != filepath.Join(dir, core.InstancesWord, fixtureLegacy, core.InstanceBackupFolder) {
		t.Errorf("legacy's snapshot folder = %s", got)
	}
	admin, err := os.ReadFile(filepath.Join(dir, core.InstancesWord, fixtureProxied, core.AdminComposeFilename))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(admin), core.BackupMountTarget) {
		t.Errorf("proxied's %s still mounts %s:\n%s", core.AdminComposeFilename, core.BackupMountTarget, admin)
	}
	if !strings.Contains(string(admin), "traefik.enable") {
		t.Errorf("proxied's %s lost its other hand edits:\n%s", core.AdminComposeFilename, admin)
	}
	for _, given := range []string{"main", "proxied", "legacy"} {
		if err := backup.CheckBackupMount(given); err != nil {
			t.Errorf("%s: %v", given, err)
		}
	}
	// main: its shared/backup's set and the NAS's own, both in the NAS folder
	for _, name := range []string{
		fixtureMain + "-4.0.2-20251130-090807.sql.gz",
		fixtureMain + "-4.0.2-20251130-090807.data.tar.gz",
		fixtureMain + "-4.0.2-20251201-101112.sql.gz",
	} {
		if _, err := os.Stat(filepath.Join(nasFolder, name)); err != nil {
			t.Errorf("%s is not in the NAS folder: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, core.InstancesWord, fixtureMain, core.InstanceBackupFolder)); !os.IsNotExist(err) {
		t.Errorf("main got a backup folder of its own: %v", err)
	}
	if _, err := os.Stat(filepath.Join(handFolder, "unrelated.txt")); err != nil {
		t.Errorf("a file of the hand folder went: %v", err)
	}
}

// Two instances mounting one folder at /backup is a problem of the preview:
// each instance needs a snapshot folder of its own.
func TestTakeOverChemCLIRefusesASharedBackupMount(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	shared := t.TempDir()
	for _, name := range []string{fixtureMain, fixtureProxied} {
		replaceInFile(t, filepath.Join(dir, core.InstancesWord, name, core.ChemCLIOverrideFilename),
			"- ./shared/backup:/backup", "- "+shared+":/backup")
	}
	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(p.Problems, "\n"), "both mount "+shared) {
		t.Errorf("problems = %q; want one about %s", p.Problems, shared)
	}
}

// A shared/backup that is itself a link (to a NAS) is not copied: its
// target becomes the folder of the snapshots and the sets there are made in
// place; undoing the takeover puts the files back under their names.
func TestTakeOverChemCLICarriesALinkedBackupFolder(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	nas := filepath.Join(t.TempDir(), "main")
	own := filepath.Join(dir, core.InstancesWord, fixtureMain, filepath.FromSlash(core.ChemCLIBackupFolder))
	if err := os.Rename(own, nas); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(nas, own); err != nil {
		t.Fatal(err)
	}

	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	resolved, _ := filepath.EvalSymlinks(nas)
	for _, in := range p.Instances {
		if want := map[string]string{"main": resolved}[in.GivenName]; in.BackupFolder != want {
			t.Errorf("%s: backup folder in the preview = %q; want %q", in.GivenName, in.BackupFolder, want)
		}
	}
	if _, err := TakeOverChemCLI(p); err != nil {
		t.Fatal(err)
	}
	core.Conf = core.NewSafeViper()
	core.Conf.SetConfigFile(filepath.Join(dir, core.DefaultConfigFilepath))
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	if got := core.InstanceBackupDir(fixtureMain); got != resolved {
		t.Errorf("main's snapshot folder = %s; want %s", got, resolved)
	}
	for _, name := range []string{fixtureMain + "-4.0.2-20251130-090807.sql.gz", fixtureMain + "-4.0.2-20251130-090807.data.tar.gz"} {
		if _, err := os.Stat(filepath.Join(nas, name)); err != nil {
			t.Errorf("%s is not in the linked folder: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, core.InstancesWord, fixtureMain, core.InstanceBackupFolder)); !os.IsNotExist(err) {
		t.Errorf("main got a backup folder of its own: %v", err)
	}
}

// A failure after the sets were made in the linked folder puts the files
// back under their names there.
func TestTakeOverChemCLIUndoesALinkedBackupFolder(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	nas := filepath.Join(t.TempDir(), "main")
	own := filepath.Join(dir, core.InstancesWord, fixtureMain, filepath.FromSlash(core.ChemCLIBackupFolder))
	if err := os.Rename(own, nas); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(nas, own); err != nil {
		t.Fatal(err)
	}
	beforeNAS, beforeDir := coretest.SnapshotTree(t, nas), coretest.SnapshotTree(t, dir)
	orig := takeoverFault
	t.Cleanup(func() { takeoverFault = orig })
	takeoverFault = func(at string) error {
		if at == takeoverStepRetire {
			return coretest.ErrStubFailed
		}
		return nil
	}
	if _, err := takeOverFixture(t); err == nil {
		t.Fatal("the takeover did not fail")
	}
	sameTree(t, beforeNAS, coretest.SnapshotTree(t, nas))
	sameTree(t, beforeDir, coretest.SnapshotTree(t, dir))
}

// Two instances whose shared/backup link to one folder is a problem of the
// preview, as two mounts of one folder are.
func TestTakeOverChemCLIRefusesSharedLinkedBackupFolders(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	shared := t.TempDir()
	for _, name := range []string{fixtureMain, fixtureProxied} {
		own := filepath.Join(dir, core.InstancesWord, name, filepath.FromSlash(core.ChemCLIBackupFolder))
		if err := os.RemoveAll(own); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(shared, own); err != nil {
			t.Fatal(err)
		}
	}
	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(p.Problems, "\n"), "both mount") {
		t.Errorf("problems = %q; want one about the shared folder", p.Problems)
	}
}

// A folder mounted at /backup is taken over only when it could be chosen:
// one inside the work folder (an uninstall would remove it), one inside
// another's, or one whose path a mount can't hold is a problem of the
// preview, and nothing is taken over.
func TestTakeOverChemCLIChecksTheBackupMount(t *testing.T) {
	for name, folder := range map[string]func(dir, nas string) string{
		"in the work folder": func(dir, _ string) string { return filepath.Join(dir, "backups-main") },
		"with a $":           func(_, nas string) string { return filepath.Join(nas, "$main") },
		"inside another's":   func(_, nas string) string { return filepath.Join(nas, "proxied", "main") },
	} {
		t.Run(name, func(t *testing.T) {
			dir := takeoverFolder(t)
			stubChemCLIDocker(t)
			nas := t.TempDir()
			mainFolder := folder(dir, nas)
			for _, f := range []string{mainFolder, filepath.Join(nas, "proxied")} {
				if err := os.MkdirAll(f, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			replaceInFile(t, filepath.Join(dir, core.InstancesWord, fixtureMain, core.ChemCLIOverrideFilename),
				"- ./shared/backup:/backup", "- "+mainFolder+":/backup")
			replaceInFile(t, filepath.Join(dir, core.InstancesWord, fixtureProxied, core.ChemCLIOverrideFilename),
				"        networks:\n            - proxy6\n    executor:",
				"        networks:\n            - proxy6\n        volumes:\n            - "+filepath.Join(nas, "proxied")+":/backup/\n    executor:")
			p, err := PreviewChemCLITakeover()
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(p.Problems, func(s string) bool { return strings.Contains(s, mainFolder) }) {
				t.Errorf("no problem names %s: %v", mainFolder, p.Problems)
			}
		})
	}
}

// A named volume mounted at /backup is no folder of this computer: its
// backups are not carried, and the preview says so.
func TestTakeOverChemCLINamedBackupVolume(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	replaceInFile(t, filepath.Join(dir, core.InstancesWord, fixtureMain, core.ChemCLIOverrideFilename),
		"- ./shared/backup:/backup", "- eln-backups:/backup")
	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range p.Instances {
		if in.GivenName != "main" {
			continue
		}
		if in.BackupFolder != "" {
			t.Errorf("the volume became a folder: %s", in.BackupFolder)
		}
		if !slices.ContainsFunc(in.NotCarried, func(s string) bool { return strings.Contains(s, "eln-backups") }) {
			t.Errorf("not carried: %v", in.NotCarried)
		}
	}
}
