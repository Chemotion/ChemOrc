package coretest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
)

// FakeContainerClock numbers the files FakeSnapshotContainers writes, so
// each run's names differ (like a container clock that is never the host's).
var FakeContainerClock atomic.Int64

// FakeSnapshotContainers stands in for the containers a snapshot runs and
// fails (errStubFailed) unless args was one of them: the executor's
// `chemotion backup` (run in dir, an instance folder) writes backup-<its own stamp>.sql.gz
// and/or .data.tar.gz to the folder compose.orc.yml mounts at /backup (the
// instance's backup folder, or the snapshot folder chosen for it), as the
// image's script does, and the busybox external tar writes its archive to
// the /out mount.
func FakeSnapshotContainers(dir string, args []string) error {
	joined := strings.Join(args, " ")
	switch {
	case strings.Contains(joined, "eln chemotion backup"):
		backupDir := core.BackupMountSourceOf(filepath.Base(dir))
		if !filepath.IsAbs(backupDir) {
			backupDir = filepath.Join(dir, backupDir)
		}
		_ = os.MkdirAll(backupDir, 0755)
		stamp := core.ToSprintf("010101-%06d", FakeContainerClock.Add(1))
		if !strings.Contains(joined, "BACKUP_WHAT=data") {
			_ = os.WriteFile(filepath.Join(backupDir, "backup-"+stamp+core.SnapshotDBSuffix), FakeDumpGz(), 0644)
		}
		if !strings.Contains(joined, "BACKUP_WHAT=db") {
			_ = os.WriteFile(filepath.Join(backupDir, "backup-"+stamp+core.SnapshotDataSuffix), FakeTarGz("data.txt"), 0644)
		}
		return nil
	case strings.Contains(joined, core.ImageBusybox) && strings.Contains(joined, "-czf /out/"):
		outDir := ""
		for i, a := range args {
			if i > 0 && args[i-1] == "-v" && strings.HasSuffix(a, ":/out") {
				outDir = strings.TrimSuffix(a, ":/out")
			}
		}
		file, _, _ := strings.Cut(strings.SplitN(joined, "-czf /out/", 2)[1], " ")
		_ = os.WriteFile(filepath.Join(outDir, strings.Trim(file, "'")), FakeTarGz("shared/pullin/x.yml"), 0644)
		return nil
	}
	return ErrStubFailed
}

// WriteFullSetParts writes the parts besides the dump and the data archive
// that make the set at prefix (a path without suffix) full: its folder
// archive and its settings.
func WriteFullSetParts(t *testing.T, prefix string) {
	t.Helper()
	if err := os.WriteFile(prefix+core.SnapshotFolderSuffix, FakeTarGz("shared/pullin/x.yml"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prefix+core.SnapshotSettingsSuffix, []byte("name: x\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

// FakeDumpGz is a gzipped dump that passes VerifyBackupFile.
func FakeDumpGz() []byte {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	_, _ = gw.Write([]byte("--\n-- " + core.PgDumpHeader + "\n--\nSELECT 1;\n--\n-- " + core.PgDumpTrailer + "\n--\n"))
	_ = gw.Close()
	return buf.Bytes()
}

// FakeTarGz is a gzipped tar with one small file.
func FakeTarGz(name string) []byte {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: 2})
	_, _ = tw.Write([]byte("x\n"))
	_ = tw.Close()
	_ = gw.Close()
	return buf.Bytes()
}

// DuplicateTestSetup creates a source instance srcGiven (internal
// srcGiven+"-123") with compose and override files and mocks Docker: the
// snapshot containers write their files (FakeSnapshotContainers), every
// other call succeeds. It returns the internal name.
func DuplicateTestSetup(t *testing.T, srcGiven string) string {
	t.Helper()
	CoreTestFixture(t)
	origCallVirtualizer, origCallVirtualizerDir := core.CallVirtualizer, core.CallVirtualizerDir
	origExecCommand, origExecCommandDir := core.ExecCommand, core.ExecCommandDir
	origZBoth := core.ZBoth
	t.Cleanup(func() {
		core.CallVirtualizer, core.CallVirtualizerDir = origCallVirtualizer, origCallVirtualizerDir
		core.ExecCommand, core.ExecCommandDir = origExecCommand, origExecCommandDir
		core.ZBoth = origZBoth
	})
	core.ZBoth = zerolog.New(os.Stderr).With().Timestamp().Logger()

	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatalf("failed to write initial config: %v", err)
	}
	internal := srcGiven + "-123"
	core.Conf.Set(core.JoinKey(core.InstancesWord, srcGiven, "name"), internal)
	core.Conf.Set(core.JoinKey(core.InstancesWord, srcGiven, "accessAddress"), "http://localhost:4000")
	core.Conf.Set(core.JoinKey(core.InstancesWord, srcGiven, "image"), "eln-test:4.0")
	_ = core.WriteConfig(false)

	srcDir := core.WorkPath(core.InstancesWord, internal)
	if err := core.MkdirAllDefault(core.JoinPath(srcDir, "backup")); err != nil {
		t.Fatalf("failed to create source dir: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(srcDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: eln-test:4.0\n    ports:\n      - \"4000:4000\"\n")); err != nil {
		t.Fatalf("failed to write source compose file: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(srcDir, core.OrcComposeFilename), []byte("services:\n  eln:\n    environment:\n      - PUBLIC_URL=http://localhost:4000\n")); err != nil {
		t.Fatalf("failed to write source cli compose: %v", err)
	}

	core.CallVirtualizerDir = func(dir string, args []string) error {
		FakeSnapshotContainers(dir, args)
		return nil
	}
	core.CallVirtualizer = func(args []string) error {
		FakeSnapshotContainers("", args)
		return nil
	}
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "pg_isready") {
			return []byte("accepting connections"), nil
		}
		if strings.Contains(argsStr, "volumes") {
			return []byte("testinst-12345_chemotion_app"), nil
		}
		return []byte("success"), nil
	}
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return core.ExecCommand(stdin, name, args...)
	}
	return internal
}

// RestoreActiveTestDump is the shape of a plain-format pg_dump: header
// comment first, completion comment last - what verifyPgDump looks for.
const RestoreActiveTestDump = "--\n-- PostgreSQL database dump\n--\n\nSET statement_timeout = 0;\n" +
	"CREATE TABLE public.samples (id integer);\n" +
	"--\n-- PostgreSQL database dump complete\n--\n\n"

// RestoreActiveTestMockGzBytes returns the gzip-compressed payload.
func RestoreActiveTestMockGzBytes(payload string) []byte {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	_, _ = gw.Write([]byte(payload))
	_ = gw.Close()
	return buf.Bytes()
}

// SecretsTestCompose has a converter, so overrides keep its section.
const SecretsTestCompose = "services:\n  eln:\n    image: eln-test:4.0\n    ports:\n      - \"4000:4000\"\n  converter:\n    image: conv:1\n"
