package backup

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// folderRestoreHost runs the busybox container of RestoreFolderInto on the
// host with the shell and tar there: the folders it mounts are the host's.
func folderRestoreHost(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("needs tar")
	}
	orig := core.CallVirtualizer
	t.Cleanup(func() { core.CallVirtualizer = orig })
	core.CallVirtualizer = func(args []string) error {
		mounts := map[string]string{}
		for i, a := range args {
			if a == "-v" {
				parts := strings.Split(args[i+1], ":")
				mounts[parts[1]] = parts[0]
			}
		}
		i := slices.Index(args, "-c")
		rest := append([]string{}, args[i+2:]...)
		for j, a := range rest {
			switch {
			case a == "/mountedFolder":
				rest[j] = mounts["/mountedFolder"]
			case strings.HasPrefix(a, "/archive/"):
				rest[j] = filepath.Join(mounts["/archive"], strings.TrimPrefix(a, "/archive/"))
			}
		}
		out, err := exec.Command("sh", append([]string{"-c", args[i+1]}, rest...)...).CombinedOutput()
		if err != nil {
			t.Logf("%s", out)
		}
		return err
	}
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, path)
			content, _ := os.ReadFile(path)
			tree[rel] = string(content)
		}
		return nil
	})
	return tree
}

// tarGzOf packs the files of a folder as the folder part of a snapshot is.
func tarGzOf(t *testing.T, src, archive string) {
	t.Helper()
	if out, err := exec.Command("tar", "-czf", archive, "-C", src, ".").CombinedOutput(); err != nil {
		t.Fatalf("tar: %v %s", err, out)
	}
}

// The folder part of a snapshot goes into a new instance's folder: what the
// archive holds is copied in, but not the three compose files chemOrc
// prepared for the instance; a file of shared/ or services/ the archive
// lacks goes, while the contents of the folders kept apart stay.
func TestRestoreFolderIntoKeepsTheNewInstancesComposeFiles(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "foldrest")
	folderRestoreHost(t)
	dir := core.WorkDir.Join(core.InstancesWord, internal).String()
	writeTree(t, dir, map[string]string{
		core.ComposeFilename:      "new compose",
		core.OrcComposeFilename:   "new orc",
		core.AdminComposeFilename: "new admin",
		"shared/stray.txt":        "not in the archive",
		"shared/log/ours.log":     "the instance's own log",
		"services/old.yml":        "not in the archive either",
	})
	src := t.TempDir()
	writeTree(t, src, map[string]string{
		core.ComposeFilename:      "archived compose",
		core.OrcComposeFilename:   "archived orc",
		core.AdminComposeFilename: "archived admin",
		".env":                    "COMPOSE_FILE=x",
		"shared/pullin/a.txt":     "archived pullin",
		"services/new.yml":        "archived service",
	})
	archive := filepath.Join(t.TempDir(), "foldrest-4.0.2-20261201-000000.folder.tar.gz")
	tarGzOf(t, src, archive)

	if err := RestoreFolderInto("foldrest", archive); err != nil {
		t.Fatal(err)
	}
	got := readTree(t, dir)
	want := map[string]string{
		core.ComposeFilename:      "new compose",
		core.OrcComposeFilename:   "new orc",
		core.AdminComposeFilename: "new admin",
		".env":                    "COMPOSE_FILE=x",
		"shared/pullin/a.txt":     "archived pullin",
		"shared/log/ours.log":     "the instance's own log",
		"services/new.yml":        "archived service",
	}
	for name, content := range want {
		if got[name] != content {
			t.Errorf("%s = %q, want %q", name, got[name], content)
		}
	}
	for _, gone := range []string{"shared/stray.txt", "services/old.yml"} {
		if _, there := got[gone]; there {
			t.Errorf("%s stayed although the archive lacks it", gone)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".folder_restore_tmp")); len(left) != 0 {
		t.Errorf("the working folder of the restore was left: %v", left)
	}
}

// An archive that is damaged is found before anything is changed: the
// folder of the instance is as it was, and the error names the archive.
func TestRestoreFolderIntoWithADamagedArchiveChangesNothing(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "foldbad")
	folderRestoreHost(t)
	dir := core.WorkDir.Join(core.InstancesWord, internal).String()
	writeTree(t, dir, map[string]string{"shared/keep.txt": "mine", "services/s.yml": "mine too"})
	before := readTree(t, dir)

	archive := filepath.Join(t.TempDir(), "foldbad-4.0.2-20261201-000000.folder.tar.gz")
	if err := os.WriteFile(archive, []byte("this is not a tar archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := RestoreFolderInto("foldbad", archive)
	if err == nil || !strings.Contains(err.Error(), filepath.Base(archive)) {
		t.Fatalf("a damaged archive: %v", err)
	}
	after := readTree(t, dir)
	if len(after) != len(before) {
		t.Errorf("the folder changed: before %v, after %v", before, after)
	}
	for name, content := range before {
		if after[name] != content {
			t.Errorf("%s changed to %q", name, after[name])
		}
	}
	if err := RestoreFolderInto("foldbad", filepath.Join(t.TempDir(), "missing.tar.gz")); err == nil {
		t.Error("an archive that is not there was restored")
	}
}

// An encrypted folder archive is read through a private plain copy that is
// gone afterwards.
func TestRestoreFolderIntoDecryptsItsArchive(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "foldenc")
	t.Cleanup(ResetKeyringForTest)
	folderRestoreHost(t)
	if _, _, err := EncryptionOn("foldenc", false); err != nil {
		t.Fatal(err)
	}
	r, err := parseRecipient(EncryptionOf("foldenc").Recipient)
	if err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	writeTree(t, src, map[string]string{"shared/pullin/a.txt": "from the encrypted archive"})
	archive := filepath.Join(t.TempDir(), "foldenc-4.0.2-20261201-000000.folder.tar.gz")
	tarGzOf(t, src, archive)
	encrypted, err := encryptFileInPlace(archive, r)
	if err != nil {
		t.Fatal(err)
	}
	if err := RestoreFolderInto("foldenc", encrypted); err != nil {
		t.Fatal(err)
	}
	dir := core.WorkDir.Join(core.InstancesWord, internal).String()
	if got := readTree(t, dir)["shared/pullin/a.txt"]; got != "from the encrypted archive" {
		t.Errorf("restored %q", got)
	}
	if left, _ := filepath.Glob(filepath.Join(core.WorkDir.String(), ".restore-folder-*")); len(left) != 0 {
		t.Errorf("the plain copy was left: %v", left)
	}
}
