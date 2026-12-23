package backup

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// restoreActiveTestSetup wires up a temp WorkDir + fresh Conf with a single
// registered instance "inst1" -> "inst1-123", mirroring the boilerplate used
// throughout the package's other _test.go files. It returns the internal
// name and a cleanup func the caller must defer.
func restoreActiveTestSetup(t *testing.T) (internalName string, instanceDir string) {
	t.Helper()
	coretest.CoreTestFixture(t)
	internalName = "inst1-123"
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), internalName)

	dir := core.WorkPath(core.InstancesWord, internalName)
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}
	return internalName, dir
}

// ---------------------------------------------------------------------
// Traversal-guard tests: pure logic, no seams needed. These must return
// (or would panic reaching GetInternalName, which we treat as a failure)
// before ever touching the filesystem or Conf.
// ---------------------------------------------------------------------

func TestRestoreDB_RejectsMalformedFilenames(t *testing.T) {
	malformed := []string{"", ".", "/", "///", "////"}

	for _, name := range malformed {
		t.Run("name="+name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("RestoreDB panicked (guard did not short-circuit before GetInternalName) for filename %q: %v", name, r)
				}
			}()
			err := RestoreDB("some-unregistered-instance", name)
			if err == nil {
				t.Fatalf("expected error for malformed backup filename %q, got nil", name)
			}
		})
	}
}

// TestRestoreDB_SanitizesTraversalLookingFilename proves that a
// traversal-looking filename never causes the restore to read from outside
// backups/<instance>/: filepath.Base strips any directory components, so
// the eventual lookup path is confined to the backups dir and (since we
// never actually create the sanitized-name file) fails safely: not found,
// rather than restoring an arbitrary file.
func TestRestoreDB_SanitizesTraversalLookingFilename(t *testing.T) {
	restoreActiveTestSetup(t)

	err := RestoreDB("inst1", "../../../etc/passwd")
	if err == nil {
		t.Fatalf("expected error since sanitized filename does not exist as a backup, got nil")
	}
	if !bytesContains(err.Error(), "backup file does not exist") {
		t.Errorf("expected 'backup file does not exist' error (proving traversal path was sanitized down to a base name inside backups/), got: %v", err)
	}
}

func bytesContains(s, substr string) bool {
	return len(s) >= len(substr) && (func() bool {
		for i := 0; i+len(substr) <= len(s); i++ {
			if s[i:i+len(substr)] == substr {
				return true
			}
		}
		return false
	})()
}

// ---------------------------------------------------------------------
// RestoreDB: full happy-path and failure-path mechanics, with
// ExecCommandDir/CallVirtualizerDir stubbed so no real docker/exec happens.
// ---------------------------------------------------------------------

func TestRestoreDB_Success(t *testing.T) {
	name, _ := restoreActiveTestSetup(t)

	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommandDir := core.ExecCommandDir
	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommandDir = origExecCommandDir
	}()

	backupDir := core.WorkPath(core.InstancesWord, name, core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatalf("failed to create backup dir: %v", err)
	}
	backupFile := "inst1-20230101-000000.sql.gz"
	if err := os.WriteFile(core.JoinPath(backupDir, backupFile), coretest.RestoreActiveTestMockGzBytes(coretest.RestoreActiveTestDump), 0644); err != nil {
		t.Fatalf("failed to write mock backup file: %v", err)
	}

	var virtualizerCalls [][]string
	core.CallVirtualizerDir = func(dir string, args []string) error {
		virtualizerCalls = append(virtualizerCalls, args)
		return nil
	}

	pgIsReadyCalls := 0
	var execCalls []string
	core.ExecCommandDir = func(dir string, stdin io.Reader, cmdName string, args ...string) ([]byte, error) {
		joined := ""
		for _, a := range args {
			joined += a + " "
		}
		execCalls = append(execCalls, joined)
		if contains(args, "pg_isready") {
			pgIsReadyCalls++
			return []byte("accepting connections"), nil
		}
		if stdin != nil {
			// This is the final psql restore step reading the gzip stream.
			data, err := io.ReadAll(stdin)
			if err != nil {
				t.Errorf("failed to read stdin during restore: %v", err)
			}
			// The schema reset comes first, in the same psql session (and
			// so the same transaction) as the dump itself.
			if string(data) != "BEGIN;\n"+restoreSchemaResetSQL+"\n"+coretest.RestoreActiveTestDump+"\nCOMMIT;\n" {
				t.Errorf("expected stdin = schema reset + decompressed dump, got: %q", data)
			}
		}
		return []byte("success"), nil
	}

	err := RestoreDB("inst1", backupFile)
	if err != nil {
		t.Fatalf("RestoreDB failed: %v", err)
	}
	if pgIsReadyCalls == 0 {
		t.Errorf("expected at least one pg_isready poll call")
	}
	if len(virtualizerCalls) == 0 {
		t.Errorf("expected CallVirtualizerDir to be invoked to bring up the db container")
	}
}

func contains(args []string, target string) bool {
	return slices.Contains(args, target)
}

func TestRestoreDB_FailsWhenDbContainerFailsToStart(t *testing.T) {
	name, _ := restoreActiveTestSetup(t)

	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommandDir := core.ExecCommandDir
	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommandDir = origExecCommandDir
	}()

	backupDir := core.WorkPath(core.InstancesWord, name, core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatalf("failed to create backup dir: %v", err)
	}
	backupFile := "inst1-20230101-000000.sql.gz"
	if err := os.WriteFile(core.JoinPath(backupDir, backupFile), coretest.RestoreActiveTestMockGzBytes(coretest.RestoreActiveTestDump), 0644); err != nil {
		t.Fatalf("failed to write mock backup file: %v", err)
	}

	core.CallVirtualizerDir = func(dir string, args []string) error {
		return coretest.ErrStubFailed
	}
	core.ExecCommandDir = func(dir string, stdin io.Reader, cmdName string, args ...string) ([]byte, error) {
		// Only the "what is running" query comes before the db start.
		if strings.Contains(strings.Join(args, " "), "ps --status running") {
			return nil, nil
		}
		t.Fatalf("ExecCommandDir should not be called once the db container fails to start: %v", args)
		return nil, nil
	}

	err := RestoreDB("inst1", backupFile)
	if err == nil {
		t.Fatalf("expected error when db container fails to start")
	}
}

func TestRestoreDB_FailsWhenDbNeverReady(t *testing.T) {
	name, _ := restoreActiveTestSetup(t)

	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommandDir := core.ExecCommandDir
	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommandDir = origExecCommandDir
	}()

	backupDir := core.WorkPath(core.InstancesWord, name, core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatalf("failed to create backup dir: %v", err)
	}
	backupFile := "inst1-20230101-000000.sql.gz"
	if err := os.WriteFile(core.JoinPath(backupDir, backupFile), coretest.RestoreActiveTestMockGzBytes(coretest.RestoreActiveTestDump), 0644); err != nil {
		t.Fatalf("failed to write mock backup file: %v", err)
	}

	core.CallVirtualizerDir = func(dir string, args []string) error {
		return nil
	}
	core.ExecCommandDir = func(dir string, stdin io.Reader, cmdName string, args ...string) ([]byte, error) {
		// Always fail pg_isready so the poll loop exhausts its retries.
		return nil, os.ErrDeadlineExceeded
	}

	err := RestoreDB("inst1", backupFile)
	if err == nil {
		t.Fatalf("expected error when db is never ready")
	}
}

func TestRestoreDB_MissingBackupFile(t *testing.T) {
	restoreActiveTestSetup(t)

	err := RestoreDB("inst1", "does-not-exist.sql.gz")
	if err == nil {
		t.Fatalf("expected error for missing backup file")
	}
}

// TestRestoreDB_CorruptBackupNeverDropsSchema proves the backup is opened
// and gzip-validated BEFORE the destructive DROP SCHEMA step - a corrupt or
// truncated backup file must be caught with the existing database left
// completely untouched, not discovered only after it's already been wiped.
func TestRestoreDB_CorruptBackupNeverDropsSchema(t *testing.T) {
	name, _ := restoreActiveTestSetup(t)

	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommandDir := core.ExecCommandDir
	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommandDir = origExecCommandDir
	}()

	backupDir := core.WorkPath(core.InstancesWord, name, core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatalf("failed to create backup dir: %v", err)
	}
	backupFile := "inst1-20230101-000000.sql.gz"
	// Deliberately not valid gzip content.
	if err := os.WriteFile(core.JoinPath(backupDir, backupFile), []byte("this is not a gzip archive"), 0644); err != nil {
		t.Fatalf("failed to write mock backup file: %v", err)
	}

	core.CallVirtualizerDir = func(dir string, args []string) error {
		return nil
	}

	schemaDropped := false
	core.ExecCommandDir = func(dir string, stdin io.Reader, cmdName string, args ...string) ([]byte, error) {
		if contains(args, "pg_isready") {
			return []byte("accepting connections"), nil
		}
		for _, a := range args {
			if strings.Contains(a, "DROP SCHEMA") {
				schemaDropped = true
			}
		}
		return []byte("success"), nil
	}

	err := RestoreDB("inst1", backupFile)
	if err == nil {
		t.Fatalf("expected an error for a corrupt (non-gzip) backup file")
	}
	if schemaDropped {
		t.Errorf("DROP SCHEMA was executed against a corrupt backup file - the database was destroyed before the backup was ever validated")
	}
}

// TestRestoreDB_RejectsUnusableDumpsBeforeAnyDockerCall covers a dump
// cut to half its size, which would still drop the schema and leave empty
// tables. The whole dump is read before anything
// else: not a single docker call (no stop, no db start, no psql) may happen.
func TestRestoreDB_RejectsUnusableDumpsBeforeAnyDockerCall(t *testing.T) {
	full := coretest.RestoreActiveTestMockGzBytes(coretest.RestoreActiveTestDump)
	cases := map[string]struct {
		file    []byte
		wantErr string
	}{
		"truncated gzip":        {full[:len(full)/2], "does not decompress completely"},
		"empty dump":            {coretest.RestoreActiveTestMockGzBytes(""), "empty"},
		"whitespace only":       {coretest.RestoreActiveTestMockGzBytes("\n\n  \n"), "empty"},
		"not a pg dump":         {coretest.RestoreActiveTestMockGzBytes("hello world\n"), "does not look like a PostgreSQL dump"},
		"custom format":         {coretest.RestoreActiveTestMockGzBytes("PGDMP\x01\x0e\x00 binary"), "custom-format"},
		"cut short (no footer)": {coretest.RestoreActiveTestMockGzBytes(coretest.RestoreActiveTestDump[:len(coretest.RestoreActiveTestDump)-45]), "incomplete"},
		"not gzip":              {[]byte("plain text"), "not a gzip file"},
	}
	for label, tc := range cases {
		t.Run(label, func(t *testing.T) {
			name, _ := restoreActiveTestSetup(t)
			origCall, origExec := core.CallVirtualizerDir, core.ExecCommandDir
			t.Cleanup(func() { core.CallVirtualizerDir, core.ExecCommandDir = origCall, origExec })
			core.CallVirtualizerDir = func(dir string, args []string) error {
				t.Errorf("docker call before the dump was verified: %v", args)
				return nil
			}
			core.ExecCommandDir = func(dir string, stdin io.Reader, cmdName string, args ...string) ([]byte, error) {
				t.Errorf("docker call before the dump was verified: %v", args)
				return nil, nil
			}
			backupDir := core.WorkPath(core.InstancesWord, name, core.InstanceBackupFolder)
			if err := core.MkdirAllDefault(backupDir); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(core.JoinPath(backupDir, "b.sql.gz"), tc.file, 0644); err != nil {
				t.Fatal(err)
			}
			err := RestoreDB("inst1", "b.sql.gz")
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(err.Error(), "left untouched") {
				t.Fatalf("want an error with %q and 'left untouched', got %v", tc.wantErr, err)
			}
		})
	}
}

// TestVerifyPgDump_LargeDumpTrailerAcrossWrites checks the probe keeps the
// real end of a dump larger than its window, written in uneven pieces.
func TestVerifyPgDump_LargeDumpTrailerAcrossWrites(t *testing.T) {
	body := "--\n-- PostgreSQL database dump\n--\n" + strings.Repeat("INSERT INTO t VALUES (1);\n", 20000) +
		"--\n-- PostgreSQL database dump complete\n--\n"
	path := t.TempDir() + "/big.sql.gz"
	if err := os.WriteFile(path, coretest.RestoreActiveTestMockGzBytes(body), 0644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPgDump(path); err != nil {
		t.Fatalf("complete large dump rejected: %v", err)
	}
	p := &pgDumpProbe{}
	for i := 0; i < len(body); i += 7 {
		end := min(i+7, len(body))
		_, _ = p.Write([]byte(body[i:end]))
	}
	if string(p.tail) != body[len(body)-pgDumpProbeSize:] || string(p.head) != body[:pgDumpProbeSize] {
		t.Errorf("probe kept the wrong head/tail")
	}
}

// restoreDBScenario runs RestoreDB against stubbed docker calls: `running`
// is what `compose ps --status running --services` reports, dbExists what
// the pg_database query finds, restoreErr what the restoring psql returns.
// It returns the error and the docker calls in order.
func restoreDBScenario(t *testing.T, running string, dbExists bool, restoreOut string, restoreErr error) ([]string, error) {
	t.Helper()
	return restoreDBScenarioRdkit(t, running, dbExists, restoreOut, restoreErr, "", nil)
}

// restoreDBScenarioRdkit is restoreDBScenario with what `chemotion
// rdkit-rebuild` answers: rdkitOut and rdkitErr.
func restoreDBScenarioRdkit(t *testing.T, running string, dbExists bool, restoreOut string, restoreErr error, rdkitOut string, rdkitErr error) ([]string, error) {
	t.Helper()
	name, _ := restoreActiveTestSetup(t)
	origCall, origExec := core.CallVirtualizerDir, core.ExecCommandDir
	t.Cleanup(func() { core.CallVirtualizerDir, core.ExecCommandDir = origCall, origExec })
	var calls []string
	core.CallVirtualizerDir = func(dir string, args []string) error {
		calls = append(calls, strings.Join(args, " "))
		return nil
	}
	core.ExecCommandDir = func(dir string, stdin io.Reader, cmdName string, args ...string) ([]byte, error) {
		cmd := strings.Join(args, " ")
		calls = append(calls, cmd)
		switch {
		case strings.Contains(cmd, "ps --status running --services"):
			return []byte(running), nil
		case strings.Contains(cmd, "pg_isready"):
			return []byte("accepting connections"), nil
		case strings.Contains(cmd, "FROM pg_database"):
			if dbExists {
				return []byte("1\n"), nil
			}
			return []byte("\n"), nil
		case strings.Contains(cmd, "ON_ERROR_STOP=1 -f -"):
			sent, _ := io.ReadAll(stdin)
			restoreStdin = string(sent)
			return []byte(restoreOut), restoreErr
		case strings.Contains(cmd, "chemotion "+core.RdkitRebuildCommand):
			return []byte(rdkitOut), rdkitErr
		}
		return nil, nil
	}
	backupDir := core.WorkPath(core.InstancesWord, name, core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core.JoinPath(backupDir, "b.sql.gz"), coretest.RestoreActiveTestMockGzBytes(coretest.RestoreActiveTestDump), 0644); err != nil {
		t.Fatal(err)
	}
	err := RestoreDB("inst1", "b.sql.gz")
	return calls, err
}

// restoreStdin is what the last restoreDBScenario streamed into psql.
var restoreStdin string

// TestRestoreDB_CommitsOnlyAWholeDump: psql takes the end of its input for
// the end of the dump, also when chemOrc was stopped halfway, and with
// --single-transaction it would then commit half a database. So the
// transaction is part of what is streamed, and its COMMIT comes only after
// the whole dump was read.
func TestRestoreDB_CommitsOnlyAWholeDump(t *testing.T) {
	calls, err := restoreDBScenario(t, "db\n", true, "", nil)
	if err != nil {
		t.Fatalf("RestoreDB: %v", err)
	}
	if i := indexOfCall(calls, "--single-transaction"); i >= 0 {
		t.Errorf("psql would commit a dump that was cut off: %s", calls[i])
	}
	if !strings.HasPrefix(restoreStdin, "BEGIN;\n") {
		t.Errorf("the stream must open the transaction first, starts with %.60q", restoreStdin)
	}
	if !strings.HasSuffix(restoreStdin, "\nCOMMIT;\n") {
		t.Errorf("the stream must commit last, ends with %q", restoreStdin[max(0, len(restoreStdin)-60):])
	}

	cut := io.MultiReader(strings.NewReader("COPY t FROM stdin;\n1\n"), iotest.ErrReader(io.ErrUnexpectedEOF))
	sent, err := io.ReadAll(inOneTransaction(cut))
	if err == nil || strings.Contains(string(sent), "COMMIT") {
		t.Errorf("a dump that can't be read to its end must not be committed: %q, %v", sent, err)
	}
}

func indexOfCall(calls []string, sub string) int {
	for i, c := range calls {
		if strings.Contains(c, sub) {
			return i
		}
	}
	return -1
}

// TestRestoreDB_PausesRunningServicesAndUsesOneTransaction: eln and worker
// were running → stopped before the restore, started after it; db was
// running → left running; the dump runs with ON_ERROR_STOP in one
// transaction and there is no separate DROP SCHEMA call.
func TestRestoreDB_PausesRunningServicesAndUsesOneTransaction(t *testing.T) {
	calls, err := restoreDBScenario(t, "db\neln\nworker\nconverter\n", true, "", nil)
	if err != nil {
		t.Fatalf("RestoreDB: %v", err)
	}
	stop := indexOfCall(calls, "stop --timeout "+core.StopTimeoutSeconds+" eln worker")
	restore := indexOfCall(calls, "-v ON_ERROR_STOP=1 -f -")
	start := indexOfCall(calls, "start eln worker")
	if stop < 0 || restore < 0 || start < 0 || !(stop < restore && restore < start) {
		t.Fatalf("want stop eln worker → restore → start eln worker, got:\n%s", strings.Join(calls, "\n"))
	}
	if indexOfCall(calls, "-c DROP SCHEMA") >= 0 {
		t.Errorf("schema dropped in a separate psql call (outside the restore's transaction):\n%s", strings.Join(calls, "\n"))
	}
	if indexOfCall(calls, "stop --timeout "+core.StopTimeoutSeconds+" db") >= 0 {
		t.Errorf("db was running before and must stay running")
	}
	if indexOfCall(calls, "CREATE DATABASE") >= 0 {
		t.Errorf("database exists, must not be created")
	}
}

// TestRestoreDB_StoppedInstanceStaysStopped: nothing was running → nothing
// to pause, a missing database is created, and db (started for the restore)
// is stopped again (a restore must not leave db running).
func TestRestoreDB_StoppedInstanceStaysStopped(t *testing.T) {
	calls, err := restoreDBScenario(t, "", false, "", nil)
	if err != nil {
		t.Fatalf("RestoreDB: %v", err)
	}
	if indexOfCall(calls, "compose start") >= 0 {
		t.Errorf("nothing was running, nothing may be started:\n%s", strings.Join(calls, "\n"))
	}
	if indexOfCall(calls, "CREATE DATABASE "+core.ElnDatabaseName) < 0 {
		t.Errorf("missing database not created:\n%s", strings.Join(calls, "\n"))
	}
	if i := indexOfCall(calls, "stop --timeout "+core.StopTimeoutSeconds+" db"); i != len(calls)-1 {
		t.Errorf("db must be stopped again as the last step:\n%s", strings.Join(calls, "\n"))
	}
}

// TestRestoreDB_SQLErrorIsReportedAndServicesComeBack covers the SQL-error case (a restore
// must not say "restored successfully", exit 0, leave a table silently empty
// and drop psql's messages): the failure is
// returned with psql's own message, and the paused services are started
// again (the old database is intact after the rollback).
func TestRestoreDB_SQLErrorIsReportedAndServicesComeBack(t *testing.T) {
	psqlOut := "psql:<stdin>:4711: ERROR:  invalid input syntax for type integer: \"garbage\"\nCONTEXT:  COPY molecule_names, line 17"
	calls, err := restoreDBScenario(t, "db\neln\nworker\n", true, psqlOut, os.ErrInvalid)
	if err == nil {
		t.Fatalf("a failing psql must fail the restore")
	}
	for _, want := range []string{"rolled back", "invalid input syntax", "COPY molecule_names"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
	if indexOfCall(calls, "start eln worker") < 0 {
		t.Errorf("eln/worker not started again after the failed restore:\n%s", strings.Join(calls, "\n"))
	}
}

// TestRestoreDB_RebuildsRdkitMols: a dump can't always bring rdkit.mols
// back (CXSMILES rows RDKit won't read fail the table's COPY, structure
// search then finds nothing). After a successful load the image's
// `chemotion rdkit-rebuild` runs in a one-off eln container, while eln is still
// stopped and db is up; images without the command, and a failing rebuild,
// leave the restore successful; a failed load rebuilds nothing.
func TestRestoreDB_RebuildsRdkitMols(t *testing.T) {
	rebuild := "run --rm --no-deps --cap-add DAC_OVERRIDE -T " + core.PrimaryService + " chemotion " + core.RdkitRebuildCommand
	t.Run("supported", func(t *testing.T) {
		calls, err := restoreDBScenarioRdkit(t, "db\neln\nworker\n", true, "", nil, "rdkit.mols rebuilt in 3 s: 10 / 10 samples", nil)
		if err != nil {
			t.Fatalf("RestoreDB: %v", err)
		}
		restore := indexOfCall(calls, "ON_ERROR_STOP=1 -f -")
		rb := indexOfCall(calls, rebuild)
		start := indexOfCall(calls, "start eln worker")
		if restore < 0 || rb < 0 || start < 0 || !(restore < rb && rb < start) {
			t.Fatalf("want restore → rdkit-rebuild → start eln worker, got:\n%s", strings.Join(calls, "\n"))
		}
	})
	t.Run("stopped instance", func(t *testing.T) {
		calls, err := restoreDBScenarioRdkit(t, "", true, "", nil, "", nil)
		if err != nil {
			t.Fatalf("RestoreDB: %v", err)
		}
		rb, stopDB := indexOfCall(calls, rebuild), indexOfCall(calls, "stop --timeout "+core.StopTimeoutSeconds+" db")
		if rb < 0 || stopDB < 0 || rb > stopDB {
			t.Fatalf("the rebuild needs db up: want rdkit-rebuild → stop db, got:\n%s", strings.Join(calls, "\n"))
		}
	})
	t.Run("image without the command", func(t *testing.T) {
		calls, err := restoreDBScenarioRdkit(t, "db\neln\n", true, "", nil, "bash: no job control in this shell\n"+core.RdkitRebuildUnsupportedMarker+"\n", os.ErrInvalid)
		if err != nil {
			t.Fatalf("an image without rdkit-rebuild must not fail the restore: %v", err)
		}
		if indexOfCall(calls, "start eln") < 0 {
			t.Errorf("eln not started again:\n%s", strings.Join(calls, "\n"))
		}
	})
	t.Run("rebuild fails", func(t *testing.T) {
		calls, err := restoreDBScenarioRdkit(t, "db\neln\n", true, "", nil, "Rebuild failed, rdkit.mols left as it was.", os.ErrInvalid)
		if err != nil {
			t.Fatalf("a failed rebuild is a warning, the restore succeeded: %v", err)
		}
		if indexOfCall(calls, "start eln") < 0 {
			t.Errorf("eln not started again:\n%s", strings.Join(calls, "\n"))
		}
	})
	t.Run("restore fails", func(t *testing.T) {
		calls, err := restoreDBScenarioRdkit(t, "db\neln\n", true, "ERROR: boom", os.ErrInvalid, "", nil)
		if err == nil {
			t.Fatalf("a failing psql must fail the restore")
		}
		if indexOfCall(calls, rebuild) >= 0 {
			t.Errorf("rdkit-rebuild ran after a failed restore:\n%s", strings.Join(calls, "\n"))
		}
	})
}

// TestRestoreDB_DryRunWritesNothing: RestoreDB under dry-run rewrote the
// instance's compose.orc.yml path (WriteOverrideCompose) and ran the whole docker
// sequence through the exec seams. Now it verifies the dump and stops there.
func TestRestoreDB_DryRunWritesNothing(t *testing.T) {
	name, instanceDir := restoreActiveTestSetup(t)
	if err := core.WriteFileDefault(core.JoinPath(instanceDir, core.ComposeFilename), []byte("services:\n  db:\n    image: postgres:15\n  eln:\n    image: eln\n")); err != nil {
		t.Fatal(err)
	}
	servicesKey := core.JoinKey(core.InstancesWord, "inst1", "services")
	core.Conf.Set(servicesKey, map[string]any{"ketchersvc": map[string]any{"enabled": true}})
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	origCall, origExec := core.CallVirtualizerDir, core.ExecCommandDir
	t.Cleanup(func() { core.CallVirtualizerDir, core.ExecCommandDir = origCall, origExec })
	core.CallVirtualizerDir = func(dir string, args []string) error { t.Errorf("docker call under dry-run: %v", args); return nil }
	core.ExecCommandDir = func(dir string, stdin io.Reader, cmdName string, args ...string) ([]byte, error) {
		t.Errorf("docker call under dry-run: %v", args)
		return nil, nil
	}
	backupDir := core.WorkPath(core.InstancesWord, name, core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core.JoinPath(backupDir, "b.sql.gz"), coretest.RestoreActiveTestMockGzBytes(coretest.RestoreActiveTestDump), 0644); err != nil {
		t.Fatal(err)
	}
	if err := RestoreDB("inst1", "b.sql.gz"); err != nil {
		t.Fatalf("dry-run RestoreDB: %v", err)
	}
	entries, err := os.ReadDir(instanceDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 { // compose.yml and the backup folder the test made
		t.Errorf("dry-run wrote into the instance folder: %v", entries)
	}
	if _, ok := core.Conf.GetStringMap(servicesKey)["ketchersvc"]; !ok {
		t.Errorf("dry-run changed the instance's services in the config")
	}
	// A damaged dump is still refused under dry-run (verifying only reads).
	if err := os.WriteFile(core.JoinPath(backupDir, "bad.sql.gz"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := RestoreDB("inst1", "bad.sql.gz"); err == nil {
		t.Errorf("dry-run accepted a damaged dump")
	}
}

// ---------------------------------------------------------------------
// ListBackupFiles: pure filesystem + suffix filter, no docker involved.
// ---------------------------------------------------------------------

// RestoreDB loads a dump of the instance's backup folder through
// RestoreDBFromFile, which a restore by replacement loads every dump with.
func RestoreDB(givenName, backupFilename string) error {
	backupFilename = filepath.Base(backupFilename)
	if backupFilename == "." || backupFilename == "/" {
		return fmt.Errorf("invalid backup filename")
	}
	name := core.GetInternalName(givenName)
	if name == "" {
		return fmt.Errorf("instance name is invalid")
	}
	path := filepath.Join(core.InstanceBackupDir(name), backupFilename)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return fmt.Errorf("backup file does not exist: %s", path)
	}
	return RestoreDBFromFile(givenName, path)
}

// A dump whose rdkit.mols rows RDKit can't read restores on an ELN that
// rebuilds the table: the rows are not sent to psql, the rebuild follows. An
// ELN without the rebuild gets the dump as it is.
func TestRestoreDB_LeavesOutRdkitMolsWhenRebuilt(t *testing.T) {
	name, _ := restoreActiveTestSetup(t)
	dump := "--\n-- PostgreSQL database dump\n--\nSET x = 1;\nCOPY rdkit.mols (id, m) FROM stdin;\n1\tbroken\n\\.\nSELECT 1;\n--\n-- PostgreSQL database dump complete\n--\n"
	backupDir := core.WorkPath(core.InstancesWord, name, core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatal(err)
	}
	backupFile := "inst1-20230101-000000.sql.gz"
	if err := os.WriteFile(core.JoinPath(backupDir, backupFile), coretest.RestoreActiveTestMockGzBytes(dump), 0644); err != nil {
		t.Fatal(err)
	}
	origCall, origExec := core.CallVirtualizerDir, core.ExecCommandDir
	t.Cleanup(func() { core.CallVirtualizerDir, core.ExecCommandDir = origCall, origExec })
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	for version, wantRows := range map[string]bool{"4.0.2": false, "4.0.1": true} {
		core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "image"), "complat/chemotion:eln-"+version)
		sent := ""
		core.ExecCommandDir = func(_ string, stdin io.Reader, _ string, args ...string) ([]byte, error) {
			if contains(args, "pg_isready") {
				return []byte("accepting connections"), nil
			}
			if contains(args, "--version") {
				return []byte("psql (PostgreSQL) 16.10"), nil
			}
			if stdin != nil {
				b, _ := io.ReadAll(stdin)
				sent = string(b)
			}
			return []byte("ok"), nil
		}
		if err := RestoreDB("inst1", backupFile); err != nil {
			t.Fatalf("ELN %s: %v", version, err)
		}
		if got := strings.Contains(sent, "broken"); got != wantRows {
			t.Errorf("ELN %s: rdkit.mols rows sent = %v, want %v:\n%s", version, got, wantRows, sent)
		}
		if !strings.Contains(sent, "SELECT 1;") {
			t.Errorf("ELN %s: the rest of the dump is missing:\n%s", version, sent)
		}
	}
}
