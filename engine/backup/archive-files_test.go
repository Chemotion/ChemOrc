package backup

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// adminTestCompose is an admin file with a tag that must survive as it is.
const adminTestCompose = "services:\n  eln:\n    ports: !override\n      - \"8080:4000\"\n"

// stubComposeConfig makes `docker compose config --output <file>` write
// config into the file (or fail with failErr), and answers every other
// query as DuplicateTestSetup does.
func stubComposeConfig(t *testing.T, config string, failErr error) {
	t.Helper()
	inner := core.ExecCommandDir
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		for i, a := range args {
			if a == "--output" && i+1 < len(args) && strings.Contains(strings.Join(args, " "), "compose config") {
				if failErr != nil {
					return []byte("service \"eln\" refers to undefined network"), failErr
				}
				return nil, os.WriteFile(args[i+1], []byte(config), 0644)
			}
		}
		return inner(dir, stdin, name, args...)
	}
}

// Every snapshot set holds the instance's three compose files, as they are,
// and Compose's own view of them, in one private file of the set.
func TestTakeSnapshot_StoresComposeFiles(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "snapcompose")
	instanceDir := core.WorkDir.Join(core.InstancesWord, internal).String()
	if err := os.WriteFile(filepath.Join(instanceDir, core.AdminComposeFilename), []byte(adminTestCompose), 0600); err != nil {
		t.Fatal(err)
	}
	stubComposeConfig(t, "name: snapcompose-123\nservices: {}\n", nil)

	for _, portion := range []string{core.PortionFull, core.PortionDB} {
		set, err := TakeSnapshot("snapcompose", portion)
		if err != nil {
			t.Fatalf("TakeSnapshot(%s): %v", portion, err)
		}
		if !strings.HasSuffix(set.Compose, core.SnapshotComposeSuffix) || !strings.Contains(filepath.Base(set.Compose), set.Stamp) {
			t.Fatalf("%s: compose archive %q, want the set's %s", portion, set.Compose, core.SnapshotComposeSuffix)
		}
		if info, err := os.Stat(set.Compose); err != nil || info.Mode().Perm() != core.SnapshotFileMode {
			t.Fatalf("%s: compose archive %v, mode %v; want %o", portion, err, info, core.SnapshotFileMode)
		}
		members, err := ReadComposeArchive(set.Compose)
		if err != nil {
			t.Fatal(err)
		}
		if string(members[core.AdminComposeFilename]) != adminTestCompose {
			t.Errorf("%s: the admin file is not stored as it is: %q", portion, members[core.AdminComposeFilename])
		}
		for _, file := range []string{core.ComposeFilename, core.OrcComposeFilename} {
			want, _ := os.ReadFile(filepath.Join(instanceDir, file))
			if string(members[file]) != string(want) {
				t.Errorf("%s: %s stored as %q, want %q", portion, file, members[file], want)
			}
		}
		if !strings.Contains(string(members[core.ComposeConfigFilename]), "snapcompose-123") {
			t.Errorf("%s: compose config not stored: %q", portion, members[core.ComposeConfigFilename])
		}
	}
	// no scratch folder of the config capture is left behind
	leftovers, _ := filepath.Glob(filepath.Join(core.WorkDir.Join(core.InstancesWord, internal, core.InstanceBackupFolder).String(), ".*"))
	if len(leftovers) != 0 {
		t.Errorf("left behind: %v", leftovers)
	}
}

// A failing `docker compose config` doesn't fail the snapshot: it is logged
// with its reason, and the archive holds the files without it.
func TestTakeSnapshot_ComposeConfigFailureIsLoggedOnly(t *testing.T) {
	coretest.DuplicateTestSetup(t, "snapcfgfail")
	buf, _ := coretest.CaptureLog(t)
	stubComposeConfig(t, "", coretest.ErrStubFailed)

	set, err := TakeSnapshot("snapcfgfail", core.PortionDB)
	if err != nil {
		t.Fatalf("a failing compose config failed the snapshot: %v", err)
	}
	members, err := ReadComposeArchive(set.Compose)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := members[core.ComposeConfigFilename]; ok {
		t.Error("the archive holds a compose config although `config` failed")
	}
	if members[core.ComposeFilename] == nil {
		t.Error("the archive lacks compose.yml")
	}
	logged := false
	for _, line := range coretest.LogLines(t, buf) {
		if line["level"] == "warn" && strings.Contains(line["message"].(string), "compose config") && line["error"] != nil {
			logged = true
		}
	}
	if !logged {
		t.Errorf("the failure of compose config was not logged with its reason:\n%s", buf.String())
	}
}

func TestSetFilePrefix(t *testing.T) {
	for in, want := range map[string]string{
		"/b/x-4.0.2-20261206-101500.sql.gz":              "/b/x-4.0.2-20261206-101500",
		"/b/x-4.0.2-20261206-101500.data.tar.gz":         "/b/x-4.0.2-20261206-101500",
		"/b/x-4.0.2-20261206-101500.data.data.tar.gz":    "/b/x-4.0.2-20261206-101500",
		"/b/x-4.0.2-20261206-101500.folder.tar.gz":       "/b/x-4.0.2-20261206-101500",
		"/b/x-4.0.2-20261206-101500.settings.yml":        "/b/x-4.0.2-20261206-101500",
		"/b/x-4.0.2-20261206-101500.restic-password.txt": "/b/x-4.0.2-20261206-101500",
		"/b/x-4.0.2-20261206-101500.compose.tar.gz":      "/b/x-4.0.2-20261206-101500",
		"/b/x-4.0.2-20261206-101500.installation.yml":    "/b/x-4.0.2-20261206-101500",
		"/b/x-4.0.2-20261206-101500.manifest.yml":        "/b/x-4.0.2-20261206-101500",
		"/b/x-4.0.2-20261206-101500.sql.gz.age":          "/b/x-4.0.2-20261206-101500",
		"/b/x-4.0.2-20261206-101500.data.tar.gz.age":     "/b/x-4.0.2-20261206-101500",
		"/b/notes.txt": "",
	} {
		if got, _ := SetFilePrefix(in); got != want {
			t.Errorf("SetFilePrefix(%s) = %q, want %q", in, got, want)
		}
	}
}

// ComposeArchiveForFile finds the set's compose archive, plain or
// encrypted, and nothing when there is none.
func TestComposeArchiveForFile(t *testing.T) {
	dir := t.TempDir()
	plain, encrypted := filepath.Join(dir, "x-4.0.2-20261206-101500"), filepath.Join(dir, "x-4.0.2-20261206-101501")
	for _, f := range []string{plain + ".compose.tar.gz", encrypted + ".compose.tar.gz.age"} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for in, want := range map[string]string{
		plain + ".sql.gz":                                    plain + ".compose.tar.gz",
		plain + ".data.tar.gz":                               plain + ".compose.tar.gz",
		encrypted + ".sql.gz.age":                            encrypted + ".compose.tar.gz.age",
		encrypted + ".settings.yml.age":                      encrypted + ".compose.tar.gz.age",
		filepath.Join(dir, "y-4.0.2-20261206-101500.sql.gz"): "",
		filepath.Join(dir, "notes.txt"):                      "",
	} {
		if got := ComposeArchiveForFile(in); got != want {
			t.Errorf("ComposeArchiveForFile(%s) = %q, want %q", in, got, want)
		}
	}
}

// The compose archive is part of its set: listed with it, pruned with it;
// and a set without one (older snapshots) is just as complete.
func TestSnapshotSetsCarryTheComposeArchive(t *testing.T) {
	coretest.CoreTestFixture(t)
	instName, internal := "setcompose", "setcompose-123"
	core.Conf.Set(core.JoinKey(core.InstancesWord, instName, "name"), internal)
	backupDir := core.WorkDir.Join(core.InstancesWord, internal, core.InstanceBackupFolder)
	if err := backupDir.MkdirAll(); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	withCompose := now.Add(-time.Hour).Format(core.FileStampLayout)
	without := now.Add(-2 * time.Hour).Format(core.FileStampLayout)
	// one is kept of a calendar month: the older of these two is pruned
	older := time.Date(now.Year(), now.Month(), now.Day()-45, 12, 0, 0, 0, time.Local)
	pruned := older.Format(core.FileStampLayout)
	kept := older.Add(time.Hour).Format(core.FileStampLayout)
	for _, stamp := range []string{withCompose, without, pruned, kept} {
		for _, suffix := range []string{core.SnapshotDBSuffix, core.SnapshotDataSuffix, core.SnapshotFolderSuffix, core.SnapshotSettingsSuffix} {
			_ = backupDir.Join(internal + "-4.0.2-" + stamp + suffix).WriteFile([]byte("x"))
		}
		if stamp != without {
			_ = backupDir.Join(internal + "-4.0.2-" + stamp + core.SnapshotComposeSuffix).WriteFile([]byte("x"))
		}
	}

	list, err := RestorableSnapshots(instName)
	if err != nil || len(list) != 4 {
		t.Fatalf("RestorableSnapshots = %d sets, %v; want 4 (a set without a compose archive is complete)", len(list), err)
	}
	for _, s := range list {
		set := SnapshotSetOf(instName, s)
		if s.TimestampStr == without {
			if set.Compose != "" || s.DataFile == "" {
				t.Errorf("the older set: %+v", s)
			}
			continue
		}
		if set.Compose != backupDir.Join(internal+"-4.0.2-"+s.TimestampStr+core.SnapshotComposeSuffix).String() {
			t.Errorf("set %s: compose archive %q", s.TimestampStr, set.Compose)
		}
		if strings.HasSuffix(s.DataFile, core.SnapshotComposeSuffix) {
			t.Errorf("set %s: the compose archive was taken for the data archive", s.TimestampStr)
		}
	}

	if _, err := PruneSnapshots(instName); err != nil {
		t.Fatal(err)
	}
	if core.ExistingFile(backupDir.Join(internal + "-4.0.2-" + pruned + core.SnapshotComposeSuffix).String()) {
		t.Error("pruning a set left its compose archive")
	}
	if !core.ExistingFile(backupDir.Join(internal + "-4.0.2-" + kept + core.SnapshotComposeSuffix).String()) {
		t.Error("pruning removed the compose archive of a kept set")
	}
}

// Every snapshot set holds the last ContainerLogTail lines of each
// container's log, redacted, in one private file the
// set's listing groups with it; an instance without containers gets none.
func TestTakeSnapshot_StoresContainerLogs(t *testing.T) {
	coretest.DuplicateTestSetup(t, "snaplogs")
	stubComposeConfig(t, "services: {}\n", nil)
	containers := "eln\tc1\nworker\tc2\n"
	inner := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = inner })
	var tails []string
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		switch {
		case len(args) > 1 && args[0] == "ps" && strings.Contains(strings.Join(args, " "), core.LabelComposeService):
			return []byte(containers), nil
		case len(args) > 0 && args[0] == "logs":
			tails = append(tails, args[2])
			return []byte("2026-12-08T10:00:00Z log of " + args[len(args)-1] + " password=hunter22\n"), nil
		}
		return inner(stdin, name, args...)
	}
	set, err := TakeSnapshot("snaplogs", core.PortionFull)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(set.Logs, core.SnapshotLogsSuffix) || !strings.Contains(filepath.Base(set.Logs), set.Stamp) {
		t.Fatalf("logs archive %q", set.Logs)
	}
	if info, err := os.Stat(set.Logs); err != nil || info.Mode().Perm() != core.SnapshotFileMode {
		t.Fatalf("logs archive %v, mode %v", err, info)
	}
	members, err := ReadComposeArchive(set.Logs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(members["eln.log"]), "log of c1") || !strings.Contains(string(members["worker.log"]), "log of c2") {
		t.Errorf("members %v", members)
	}
	if strings.Contains(string(members["eln.log"]), "hunter22") {
		t.Errorf("not redacted: %s", members["eln.log"])
	}
	if len(tails) != 2 || tails[0] != "500" {
		t.Errorf("tails %v, want 2 × %d", tails, core.ContainerLogTail)
	}
	listed, err := GetSnapshotsInfo("snaplogs")
	if err != nil || len(listed) == 0 || listed[0].LogsFile != filepath.Base(set.Logs) {
		t.Errorf("not listed with its set: %+v %v", listed, err)
	}

	containers = ""
	time.Sleep(1100 * time.Millisecond) // a new stamp
	set, err = TakeSnapshot("snaplogs", core.PortionFull)
	if err != nil || set.Logs != "" {
		t.Errorf("no containers: logs %q, %v", set.Logs, err)
	}
}
