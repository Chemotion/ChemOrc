//go:build !windows

package backup

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// The folder part of a snapshot holds the whole instance folder but the
// backups and the ELN's logs (never a recursive backup), and goes into a new
// instance whole but its compose.orc.yml (chemOrc writes the new one's).
// The scripts run here with the host's sh and tar instead of busybox's.
func TestFolderArchiveAndRestoreScripts_RoundTrip(t *testing.T) {
	for _, tool := range []string{"sh", "tar"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	write := func(root, rel, content string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	src := t.TempDir()
	for rel, content := range map[string]string{
		core.ComposeFilename:                         "services: {}",
		core.OrcComposeFilename:                      "old instance's keys",
		core.AdminComposeFilename:                    "admin",
		".env":                                       "COMPOSE_FILE=x",
		"shared/pullin/a.yml":                        "config a",
		"shared/log/production.log":                  "a log",
		"shared/backup/backup.sql.gz":                "an old dump",
		"services/converter/profiles/p.txt":          "profile",
		"backup/main-1-4.0.2-20261201-020000.sql.gz": "a snapshot",
		"archive/config":                             "the restic repository",
	} {
		write(src, rel, content)
	}
	out := t.TempDir()
	script := strings.Replace(strings.Replace(FolderArchiveScript("f.tar.gz"), "cd /src", "cd "+src, 1), "/out/", out+"/", 1)
	if b, err := exec.Command("sh", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("archive script: %v\n%s", err, b)
	}
	list, err := exec.Command("tar", "-tzf", filepath.Join(out, "f.tar.gz")).Output()
	if err != nil {
		t.Fatal(err)
	}
	members := string(list)
	for _, never := range []string{"./backup", "./archive", "production.log", "backup.sql.gz"} {
		if strings.Contains(members, never) {
			t.Errorf("the folder archive holds %s:\n%s", never, members)
		}
	}
	for _, want := range []string{"./" + core.ComposeFilename, "./.env", "./shared/pullin/a.yml", "./shared/log/", "./services/converter/profiles/p.txt"} {
		if !strings.Contains(members, want+"\n") {
			t.Errorf("the folder archive lacks %s:\n%s", want, members)
		}
	}

	dst := t.TempDir()
	for _, f := range []string{core.ComposeFilename, core.OrcComposeFilename, core.AdminComposeFilename} {
		write(dst, f, "the new instance's own")
	}
	write(dst, "shared/pullin/default.yml", "not in the snapshot")
	write(dst, "backup/moved-in.sql.gz", "kept")
	if b, err := exec.Command("sh", "-c", FolderRestoreScript(), "sh", dst, filepath.Join(out, "f.tar.gz")).CombinedOutput(); err != nil {
		t.Fatalf("restore script: %v\n%s", err, b)
	}
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(dst, rel))
		if err != nil {
			return "<missing>"
		}
		return string(b)
	}
	for rel, want := range map[string]string{
		core.OrcComposeFilename:             "the new instance's own",
		core.ComposeFilename:                "the new instance's own",
		core.AdminComposeFilename:           "the new instance's own",
		".env":                              "COMPOSE_FILE=x",
		"shared/pullin/a.yml":               "config a",
		"shared/pullin/default.yml":         "<missing>",
		"services/converter/profiles/p.txt": "profile",
		"backup/moved-in.sql.gz":            "kept",
	} {
		if got := read(rel); got != want {
			t.Errorf("%s = %q, want %q", rel, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, ".folder_restore_tmp")); !os.IsNotExist(err) {
		t.Error("the temp folder was left behind")
	}
}

// The contents of shared/backup and shared/log stay the instance's own, also
// with an archive that holds some.
func TestFolderRestoreScriptKeepsTheInstancesOwnDumpsAndLogs(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	writeTree(t, src, map[string]string{"shared/log/production.log": "theirs", "shared/log/other.log": "theirs", "shared/backup/.hidden": "theirs"})
	writeTree(t, dst, map[string]string{"shared/log/production.log": "mine", "shared/backup/dump": "mine"})
	if out, err := runFolderRestore(t, src, dst); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got := readTree(t, dst)
	want := map[string]string{"shared/log/production.log": "mine", "shared/backup/dump": "mine"}
	if !maps.Equal(got, want) {
		t.Errorf("the folder holds %v, want %v", got, want)
	}
}

// A file where the archive has a folder, or the other way round, is found
// before anything is changed.
func TestFolderRestoreScriptFindsAConflictBeforeAnyChange(t *testing.T) {
	for name, c := range map[string]struct{ src, dst map[string]string }{
		"folder here":  {map[string]string{"shared/x": "a"}, map[string]string{"shared/x/f": "mine"}},
		"file here":    {map[string]string{"shared/x/f": "a"}, map[string]string{"shared/x": "mine"}},
		"file at root": {map[string]string{".env/f": "a"}, map[string]string{".env": "mine"}},
	} {
		src, dst := t.TempDir(), t.TempDir()
		writeTree(t, src, c.src)
		writeTree(t, src, map[string]string{"aaa": "new", "services/new": "new"})
		writeTree(t, dst, c.dst)
		writeTree(t, dst, map[string]string{"services/old": "mine"})
		before := readTree(t, dst)
		out, err := runFolderRestore(t, src, dst)
		if err == nil || !strings.Contains(out, "nothing was changed") {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
		if after := readTree(t, dst); !maps.Equal(after, before) {
			t.Errorf("%s: the folder changed from %v to %v", name, before, after)
		}
	}
}

// A copy that fails in the middle says so, has removed no file yet and
// leaves no temp folder.
func TestFolderRestoreScriptSaysWhenItStoppedHalfWay(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	src, dst := t.TempDir(), t.TempDir()
	writeTree(t, src, map[string]string{"shared/ro/new": "a"})
	writeTree(t, dst, map[string]string{"shared/ro/old": "mine", "services/old": "mine"})
	if err := os.MkdirAll(filepath.Join(dst, "services"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTree(t, src, map[string]string{"services/new": "a"})
	ro := filepath.Join(dst, "shared", "ro")
	if err := os.Chmod(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o755) })
	out, err := runFolderRestore(t, src, dst)
	if err == nil || !strings.Contains(out, "partly restored") {
		t.Errorf("%v\n%s", err, out)
	}
	got := readTree(t, dst)
	for _, kept := range []string{"shared/ro/old", "services/old"} {
		if got[kept] != "mine" {
			t.Errorf("%s was removed although the copy failed", kept)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, ".folder_restore_tmp")); !os.IsNotExist(err) {
		t.Error("the temp folder was left behind")
	}
}

// runFolderRestore packs src and runs the restore script on dst with the
// host's sh.
func runFolderRestore(t *testing.T, src, dst string) (string, error) {
	t.Helper()
	for _, tool := range []string{"sh", "tar"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	archive := filepath.Join(t.TempDir(), "f.tar.gz")
	tarGzOf(t, src, archive)
	out, err := exec.Command("sh", "-c", FolderRestoreScript(), "sh", dst, archive).CombinedOutput()
	return string(out), err
}
