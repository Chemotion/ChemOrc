//go:build !windows

package backup

import (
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
		"archive/" + core.ResticPasswordFilename:     "secret",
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
