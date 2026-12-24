package engine

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/rs/zerolog"
)

// restoreTestFixture sets up mocked virtualizer/exec calls sufficient to
// drive InstanceRestore's DB/data path to success, and returns db/data
// backup file paths plus a local compose file path ("use") ready to pass in.
func restoreTestFixture(t *testing.T) (dbPath, dataPath, usePath string) {
	t.Helper()
	coretest.AllPortsFree(t)
	coretest.CoreTestFixture(t)
	origCallVirtualizer := core.CallVirtualizer
	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommand := core.ExecCommand
	origExecCommandDir := core.ExecCommandDir
	origZBoth := core.ZBoth
	t.Cleanup(func() {
		core.CallVirtualizer = origCallVirtualizer
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommand = origExecCommand
		core.ExecCommandDir = origExecCommandDir
		core.ZBoth = origZBoth
	})

	core.ZBoth = zerolog.New(os.Stderr).With().Timestamp().Logger()
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatalf("failed to write initial config: %v", err)
	}

	core.CallVirtualizer = func(args []string) error { return nil }
	core.CallVirtualizerDir = func(dir string, args []string) error { return nil }
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "pg_isready") {
			return []byte("accepting connections"), nil
		}
		return []byte("success"), nil
	}
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return core.ExecCommand(stdin, name, args...)
	}

	dbFile := core.JoinPath(core.WorkDir, "mock.sql.gz")
	fDb, err := os.Create(dbFile)
	if err != nil {
		t.Fatalf("failed to create mock db file: %v", err)
	}
	gwDb := gzip.NewWriter(fDb)
	_, _ = gwDb.Write([]byte("--\n-- " + core.PgDumpHeader + "\n--\nSELECT 1;\n--\n-- " + core.PgDumpTrailer + "\n--\n"))
	_ = gwDb.Close()
	_ = fDb.Close()

	dataFile := core.JoinPath(core.WorkDir, "mock.data.tar.gz")
	if err := core.WriteFileDefault(dataFile, coretest.FakeTarGz("data.txt")); err != nil {
		t.Fatalf("failed to write mock data file: %v", err)
	}

	composeMock := core.JoinPath(core.WorkDir, "compose-mock.yml")
	if err := core.WriteFileDefault(composeMock, []byte("services:\n  eln:\n    image: eln-test:4.0\n    ports:\n      - \"4000:4000\"\n")); err != nil {
		t.Fatalf("failed to write mock compose file: %v", err)
	}

	return dbFile, dataFile, composeMock
}

// TestInstanceRestore_CorruptDBNeverDropsSchema proves the DB backup is
// opened and gzip-validated before the destructive DROP SCHEMA step runs -
// mirrors TestRestoreDB_CorruptBackupNeverDropsSchema for the separate
// inline DB-restore block InstanceRestore uses when creating a brand-new
// instance from a backup.
func TestInstanceRestore_CorruptDBNeverDropsSchema(t *testing.T) {
	_, data, use := restoreTestFixture(t)

	corruptDB := core.JoinPath(core.WorkDir, "corrupt.sql.gz")
	if err := core.WriteFileDefault(corruptDB, []byte("not a gzip archive")); err != nil {
		t.Fatalf("failed to write corrupt db file: %v", err)
	}

	schemaDropped := false
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "pg_isready") {
			return []byte("accepting connections"), nil
		}
		if strings.Contains(argsStr, "DROP SCHEMA") {
			schemaDropped = true
		}
		return []byte("success"), nil
	}
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return core.ExecCommand(stdin, name, args...)
	}

	details := map[string]string{
		"givenName":     "corruptinst",
		"name":          "corruptinst-1",
		"accessAddress": "http://localhost:4011",
		"use":           use,
	}
	if err := InstanceRestore(details, corruptDB, data, ""); err == nil {
		t.Fatalf("expected an error for a corrupt (non-gzip) database backup file")
	}
	if schemaDropped {
		t.Errorf("DROP SCHEMA was executed against a corrupt backup file - the fresh instance's database was destroyed before the backup was ever validated")
	}
}

func TestInstanceRestore_ExternalEmptyIsSkipped(t *testing.T) {
	db, data, use := restoreTestFixture(t)

	details := map[string]string{
		"givenName":     "restoredinst",
		"name":          "restoredinst-1",
		"accessAddress": "http://localhost:4010",
		"use":           use,
	}
	if err := InstanceRestore(details, db, data, ""); err != nil {
		t.Fatalf("InstanceRestore with no external path failed: %v", err)
	}

	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "restoredinst-1")
	if exists, _ := core.PathExists(core.JoinPath(instDir, "external.tar.gz")); exists {
		t.Error("expected no external.tar.gz to be created when external path is empty")
	}
}

func TestInstanceRestore_ExternalSuccess(t *testing.T) {
	db, data, use := restoreTestFixture(t)

	externalFile := core.JoinPath(core.WorkDir, "mock-external.tar.gz")
	writeFolderArchive(t, externalFile, tar.Header{Name: "./.env", Typeflag: tar.TypeReg})

	details := map[string]string{
		"givenName":     "restoredinst2",
		"name":          "restoredinst2-1",
		"accessAddress": "http://localhost:4011",
		"use":           use,
	}
	var restoreCall string
	core.CallVirtualizer = func(args []string) error {
		if j := strings.Join(args, " "); strings.Contains(j, ":/archive:ro") {
			restoreCall = j
		}
		return nil
	}
	if err := InstanceRestore(details, db, data, externalFile); err != nil {
		t.Fatalf("InstanceRestore with a valid external path failed: %v", err)
	}

	// restored straight from the archive, mounted read-only — no copy is
	// left in the instance folder
	if !strings.Contains(restoreCall, core.WorkDir+":/archive:ro") || !strings.HasSuffix(restoreCall, " /archive/mock-external.tar.gz") {
		t.Errorf("expected the external restore to read the archive in place, got %q", restoreCall)
	}
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "restoredinst2-1")
	if exists, _ := core.PathExists(core.JoinPath(instDir, "external.tar.gz")); exists {
		t.Error("the external archive was copied into the instance dir")
	}
	if exists, _ := core.PathExists(core.JoinPath(instDir, "backup", restoreStagingName)); exists {
		t.Error("the staged data archive was left in the new instance")
	}
}

// writeFolderArchive writes a folder archive with these (empty) entries.
func writeFolderArchive(t *testing.T, path string, entries ...tar.Header) {
	t.Helper()
	var content bytes.Buffer
	gz := gzip.NewWriter(&content)
	tw := tar.NewWriter(gz)
	for _, h := range entries {
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(path, content.Bytes()); err != nil {
		t.Fatal(err)
	}
}

// A folder archive that reaches outside the folder is refused before an
// instance is created for it.
func TestInstanceRestore_HostileFolderArchiveCreatesNoInstance(t *testing.T) {
	db, data, use := restoreTestFixture(t)
	folder := core.JoinPath(core.WorkDir, "hostile.folder.tar.gz")
	writeFolderArchive(t, folder, tar.Header{Name: "../out", Typeflag: tar.TypeReg})
	core.CallVirtualizer = func(args []string) error {
		t.Errorf("a container ran: %v", args)
		return nil
	}
	core.CallVirtualizerDir = func(dir string, args []string) error {
		t.Errorf("compose ran: %v", args)
		return nil
	}
	details := map[string]string{
		"givenName":     "hostileinst",
		"name":          "hostileinst-1",
		"accessAddress": "http://localhost:4014",
		"use":           use,
	}
	err := InstanceRestore(details, db, data, folder)
	if err == nil || !strings.Contains(err.Error(), "../out") {
		t.Fatalf("a hostile folder archive: %v", err)
	}
	if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, core.InstancesWord, "hostileinst-1")); exists {
		t.Error("an instance folder was made")
	}
}

// A failure after the instance was created (here: the data extraction)
// removes the instance again.
func TestInstanceRestore_LateFailureRemovesInstance(t *testing.T) {
	db, data, use := restoreTestFixture(t)
	core.CallVirtualizerDir = func(dir string, args []string) error {
		return stubResult(!strings.Contains(strings.Join(args, " "), "tar xz"))
	}
	details := map[string]string{
		"givenName":     "restoredinst4",
		"name":          "restoredinst4-1",
		"accessAddress": "http://localhost:4013",
		"use":           use,
	}
	if err := InstanceRestore(details, db, data, ""); err == nil {
		t.Fatal("expected InstanceRestore to fail when the data extraction fails")
	}
	if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, core.InstancesWord, "restoredinst4-1")); exists {
		t.Error("the partially-restored instance was left behind")
	}
	if core.Conf.IsSet(core.JoinKey(core.InstancesWord, "restoredinst4")) {
		t.Error("the partially-restored instance is still configured")
	}
}

func TestInstanceRestore_ExternalFailureIsFatal(t *testing.T) {
	db, data, use := restoreTestFixture(t)

	// A path that doesn't exist: the copy step must fail.
	bogusExternal := core.WorkPath("does-not-exist-external.tar.gz")

	details := map[string]string{
		"givenName":     "restoredinst3",
		"name":          "restoredinst3-1",
		"accessAddress": "http://localhost:4012",
		"use":           use,
	}
	err := InstanceRestore(details, db, data, bogusExternal)
	if err == nil {
		t.Fatal("expected InstanceRestore to fail when the external backup file can't be copied")
	}

	// The partially-created instance must have been torn down, same as a
	// DB/data failure would - not left half-configured.
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "restoredinst3-1")
	if exists, _ := core.PathExists(instDir); exists {
		t.Error("expected the partially-restored instance directory to be removed after an external-restore failure")
	}
}

// InstanceRestore takes the keys from the dump's own set (or details
// ["secrets"]) into the new instance; keys already in details win.
func TestInstanceRestore_UsesBackupSecrets(t *testing.T) {
	db, data, use := restoreTestFixture(t)
	_ = os.WriteFile(use, []byte(coretest.SecretsTestCompose), 0644)
	if err := backup.WriteSecretsFile(strings.TrimSuffix(db, core.SnapshotDBSuffix)+core.SnapshotSecretsSuffix, map[string]string{backup.SecretKeyBase: "base123", backup.SecretOTPKey: "OTPKEY234", backup.SecretConverterKey: "conv345"}); err != nil {
		t.Fatal(err)
	}
	details := map[string]string{
		"givenName": "keysinst", "name": "keysinst-1", "accessAddress": "http://localhost:4030", "use": use,
		"secret_key_base": "callerbase",
	}
	if err := InstanceRestore(details, db, data, ""); err != nil {
		t.Fatalf("InstanceRestore failed: %v", err)
	}
	got, err := backup.InstanceSecrets("keysinst")
	if err != nil {
		t.Fatal(err)
	}
	if got[backup.SecretOTPKey] != "OTPKEY234" || got[backup.SecretConverterKey] != "conv345" || got[backup.SecretKeyBase] != "callerbase" {
		t.Errorf("new instance's keys = %v", got)
	}

	// an explicit secrets file anywhere (what a remote duplicate ships)
	other := filepath.Join(t.TempDir(), "keys.env")
	if err := backup.WriteSecretsFile(other, map[string]string{backup.SecretOTPKey: "OTHEROTP"}); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(strings.TrimSuffix(db, core.SnapshotDBSuffix) + core.SnapshotSecretsSuffix)
	details = map[string]string{"givenName": "keysinst2", "name": "keysinst2-1", "accessAddress": "http://localhost:4031", "use": use, "secrets": other}
	if err := InstanceRestore(details, db, data, ""); err != nil {
		t.Fatalf("InstanceRestore failed: %v", err)
	}
	if got, _ := backup.InstanceSecrets("keysinst2"); got[backup.SecretOTPKey] != "OTHEROTP" {
		t.Errorf("OTP_SECRET_KEY = %q, want the one from --secrets", got[backup.SecretOTPKey])
	}
}
