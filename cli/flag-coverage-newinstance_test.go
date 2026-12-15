package cli

import (
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// writeRestoreFiles writes a database dump and a data archive named as a
// snapshot's files, in a new folder, and returns the two paths.
func writeRestoreFiles(t *testing.T) (db, data string) {
	t.Helper()
	dir := t.TempDir()
	stem := filepath.Join(dir, "site-4.0.2-20261201-120000")
	db, data = stem+core.SnapshotDBSuffix, stem+core.SnapshotDataSuffix
	f, err := os.Create(db)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	_, _ = gz.Write([]byte("-- " + core.PgDumpHeader + "\nSELECT 1;\n-- " + core.PgDumpTrailer + "\n"))
	_ = gz.Close()
	_ = f.Close()
	if err := os.WriteFile(data, []byte("data content"), 0o600); err != nil {
		t.Fatal(err)
	}
	return db, data
}

// --adopt-installation makes the first instance restored from another
// installation's snapshot take over that installation's identity; without
// it, quiet mode keeps the installation's own.
func TestFromBackupAdoptInstallationFlag(t *testing.T) {
	for _, adopt := range []bool{false, true} {
		name := map[bool]string{false: "without the flag", true: "with the flag"}[adopt]
		t.Run(name, func(t *testing.T) {
			defer testSetup(t)()
			core.Conf.Set(core.InstancesWord, map[string]any{}) // a work folder without instances
			core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), "")
			core.CurrentInstance = ""
			mine, _, _ := core.NewInstallationKey()
			if err := core.SetInstallation(mine, nil); err != nil {
				t.Fatal(err)
			}
			mineID := core.InstallationID()
			theirs, theirsID, _ := core.NewInstallationKey()
			db, data := writeRestoreFiles(t)
			copyPath := filepath.Join(filepath.Dir(db), "site-4.0.2-20261201-120000"+core.SnapshotInstallationSuffix)
			if err := core.WriteInstallationFile(copyPath, theirs, true); err != nil {
				t.Fatal(err)
			}

			args := []string{"--quiet", "instance", "new", "from-backup", "--name", "restored", "--use", "embedded", "--address", "http://localhost:4001", "--db", db, "--data", data}
			want := mineID
			if adopt {
				args = append(args, "--adopt-installation")
				want = theirsID
			}
			if _, err := runEncCLI(t, args...); err != nil {
				t.Fatal(err)
			}
			if got := core.InstallationID(); got != want {
				t.Errorf("installation id after the restore is %s, want %s", got, want)
			}
		})
	}
}

// --suffix gives the instance the internal name <name>-<suffix>;
// only `instance new from-backup` has the flag.
func TestNewInstanceSuffixFlag(t *testing.T) {
	db, data := writeRestoreFiles(t)
	for name, args := range map[string][]string{
		"from-backup": {"instance", "new", "from-backup", "--db", db, "--data", data},
	} {
		t.Run(name, func(t *testing.T) {
			defer testSetup(t)()
			full := append([]string{"--quiet"}, args...)
			full = append(full, "--name", "suffixed", "--use", "embedded", "--address", "http://localhost:4001", "--suffix", "abcde")
			if _, err := runEncCLI(t, full...); err != nil {
				t.Fatal(err)
			}
			if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "suffixed", "name")); got != "suffixed-abcde" {
				t.Errorf("internal name %q, want suffixed-abcde", got)
			}
			if _, err := os.Stat(core.WorkDir.Join(core.InstancesWord, "suffixed-abcde").String()); err != nil {
				t.Errorf("the instance folder does not carry the suffix: %v", err)
			}
		})
	}
}
