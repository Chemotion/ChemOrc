package backup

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
)

func gzipOf(t *testing.T, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func tarGzBytes(t *testing.T) []byte {
	t.Helper()
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	body := bytes.Repeat([]byte("chemotion "), 500)
	if err := tw.WriteHeader(&tar.Header{Name: "a.txt", Size: int64(len(body)), Mode: 0644}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return gzipOf(t, raw.Bytes())
}

// writeValidSet writes a complete plain snapshot set of stamp for the
// instance: a real dump, three real tar.gz files and the small files.
func writeValidSet(t *testing.T, internal, stamp string) (dir string) {
	t.Helper()
	dir = core.InstanceBackupDir(internal)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	dump := core.PgDumpHeader + "\nCREATE TABLE t();\n" + core.PgDumpTrailer + "\n"
	files := map[string][]byte{
		".sql.gz":         gzipOf(t, []byte(dump)),
		".data.tar.gz":    tarGzBytes(t),
		".folder.tar.gz":  tarGzBytes(t),
		".compose.tar.gz": tarGzBytes(t),
		".settings.yml":   []byte("a: b\n"),
	}
	for suffix, content := range files {
		if err := os.WriteFile(filepath.Join(dir, internal+"-4.0.2-"+stamp+suffix), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func realVerification(t *testing.T) {
	t.Helper()
	orig := BypassBackupVerificationInTests
	BypassBackupVerificationInTests = false
	t.Cleanup(func() { BypassBackupVerificationInTests = orig })
}

// Verifying reads every file of a set through: an intact set passes, the
// newest set is the default, a damaged file fails with its name, and each
// result is recorded and shown with the set.
func TestVerifySnapshot(t *testing.T) {
	realVerification(t)
	internal := coretest.DuplicateTestSetup(t, "verif")
	older, newer := "20261201-020000", "20261202-020000"
	writeValidSet(t, internal, older)
	dir := writeValidSet(t, internal, newer)

	res, err := VerifyBackup("verif", "") // the newest
	if err != nil || !res.OK || res.Target != newer || res.Files != 5 {
		t.Fatalf("newest intact set: %+v, %v", res, err)
	}
	listed, _ := GetSnapshotsInfo("verif")
	if listed[0].Verified == nil || !listed[0].Verified.OK || listed[1].Verified != nil {
		t.Errorf("the listing shows %+v / %+v, want only the newest verified", listed[0].Verified, listed[1].Verified)
	}

	// a unique start of the older stamp
	if res, err = VerifyBackup("verif", "20261201"); err != nil || !res.OK || res.Target != older {
		t.Fatalf("prefix: %+v, %v", res, err)
	}

	// cut the newest set's data archive short
	data := filepath.Join(dir, internal+"-4.0.2-"+newer+".data.tar.gz")
	full, _ := os.ReadFile(data)
	if err := os.WriteFile(data, full[:len(full)/2], 0600); err != nil {
		t.Fatal(err)
	}
	res, err = VerifyBackup("verif", newer)
	if err != nil || res.OK || !strings.Contains(res.Reason, ".data.tar.gz") {
		t.Fatalf("a cut-short archive: %+v, %v", res, err)
	}
	if got := VerifyRecords("verif")["snapshot:"+newer]; got.OK || got.Time.IsZero() || got.Reason == "" {
		t.Errorf("the failure is not recorded: %+v", got)
	}

	// a dump without pg_dump's closing line
	sql := filepath.Join(dir, internal+"-4.0.2-"+older+".sql.gz")
	if err := os.WriteFile(sql, gzipOf(t, []byte(core.PgDumpHeader+"\n")), 0600); err != nil {
		t.Fatal(err)
	}
	if res, _ = VerifyBackup("verif", older); res.OK || !strings.Contains(res.Reason, ".sql.gz") {
		t.Errorf("an incomplete dump: %+v", res)
	}

	// nothing to verify, and an unknown target
	if _, err := VerifyBackup("verif", "nonsense"); err == nil {
		t.Error("an unknown target must be an error")
	}

	// a set that is pruned takes its record along
	for _, e := range mustList(t, dir) {
		if strings.Contains(e, older) {
			_ = os.Remove(filepath.Join(dir, e))
		}
	}
	if _, err := VerifyBackup("verif", newer); err != nil {
		t.Fatal(err)
	}
	if _, kept := VerifyRecords("verif")["snapshot:"+older]; kept {
		t.Error("the record of a removed set is kept")
	}
}

func mustList(t *testing.T, dir string) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// An encrypted set whose key is not here fails with that as the reason,
// and an incomplete set fails too.
func TestVerifySnapshotMissingKeyAndIncomplete(t *testing.T) {
	realVerification(t)
	set, keyID := encryptedSnapshot(t, "verkey")
	takeKeyAway(t, keyID)
	ResetKeyringForTest()
	res, err := VerifyBackup("verkey", set.Stamp)
	if err != nil || res.OK || !strings.Contains(strings.ToLower(res.Reason), "key") {
		t.Fatalf("missing key: %+v, %v", res, err)
	}

	internal := core.GetInternalName("verkey")
	dir := core.InstanceBackupDir(internal)
	partial := "20270101-020000"
	if err := os.WriteFile(filepath.Join(dir, internal+"-4.0.2-"+partial+".folder.tar.gz"), tarGzBytes(t), 0600); err != nil {
		t.Fatal(err)
	}
	res, err = VerifyBackup("verkey", partial)
	if err != nil || res.OK || !strings.Contains(res.Reason, "incomplete") {
		t.Errorf("incomplete set: %+v, %v", res, err)
	}
}

// A scheduled snapshot with --verify fails when its own set is damaged;
// the set stays and shows the failure.
func TestInstanceSnapshotVerified(t *testing.T) {
	realVerification(t)
	coretest.DuplicateTestSetup(t, "snapver")
	// with the bypass on, the snapshot passes its own check although the fake
	// containers write files that are not real gzip; the bypass is then
	// lifted for the verification, which finds them
	err := InstanceSnapshotVerified("snapver", core.PortionDB)
	if err != nil {
		t.Fatalf("the bypassed snapshot and its verification: %v", err)
	}
	if listed, _ := GetSnapshotsInfo("snapver"); len(listed) != 1 || listed[0].Verified == nil || !listed[0].Verified.OK {
		t.Fatalf("the bypassed verification should record a pass: %+v", listed)
	}
}

// The archive check runs `restic check`; with an id, that archive must
// exist; a failing check is a failed result, recorded for the archive.
func TestVerifyArchive(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	const snapshots = `[{"id":"aaa111bbb","time":"2026-01-01T10:00:00Z","paths":["/data"],"hostname":"h","username":"u"}]`
	fail := false
	var ran []string
	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, " snapshots --json"):
			return []byte(snapshots), nil
		case strings.HasSuffix(joined, " check"):
			ran = append(ran, joined)
			if fail {
				return []byte("error: pack abc: ciphertext verification failed\n"), core.ToError("exit status 1")
			}
			return []byte("no errors were found\n"), nil
		}
		return nil, nil
	})()

	res, err := VerifyBackup("inst1", "") // no snapshot: the archive
	if err != nil || !res.OK || res.Kind != VerifyKindArchive || len(ran) != 1 {
		t.Fatalf("archive check: %+v, %v, ran %v", res, err, ran)
	}
	if got := ArchiveVerifyResult("inst1"); got == nil || !got.OK {
		t.Errorf("not recorded: %+v", got)
	}
	if _, err := VerifyBackup("inst1", "aaa1"); err != nil {
		t.Errorf("a known archive id: %v", err)
	}
	if _, err := VerifyBackup("inst1", "zzz"); err == nil {
		t.Error("an unknown id must be an error")
	}
	fail = true
	res, err = VerifyBackup("inst1", "aaa111bbb")
	if err != nil || res.OK || !strings.Contains(res.Reason, "ciphertext verification failed") {
		t.Errorf("a failing check: %+v, %v", res, err)
	}
	if got := ArchiveVerifyResult("inst1"); got == nil || got.OK {
		t.Errorf("the failure is not recorded: %+v", got)
	}
}

// A set found damaged right after it was taken fails the snapshot command
// (so a scheduled run is recorded as failed), and the set is kept.
func TestInstanceSnapshotVerifiedFailsOnDamage(t *testing.T) {
	coretest.DuplicateTestSetup(t, "snapbad")
	orig := verifySnapshot
	t.Cleanup(func() { verifySnapshot = orig })
	verifySnapshot = func(givenName, stamp string) (VerifyResult, error) {
		return VerifyResult{Kind: VerifyKindSnapshot, Target: stamp, Reason: "x.data.tar.gz: unexpected EOF"}, nil
	}
	err := InstanceSnapshotVerified("snapbad", core.PortionDB)
	if err == nil || !strings.Contains(err.Error(), "failed its verification") || !strings.Contains(err.Error(), "unexpected EOF") {
		t.Fatalf("got %v", err)
	}
	if listed, _ := GetSnapshotsInfo("snapbad"); len(listed) != 1 {
		t.Errorf("the damaged set must be kept: %+v", listed)
	}
}

// A database dump is opened once to be verified (an encrypted one is
// decrypted once).
func TestVerifyBackupFileOpensADumpOnce(t *testing.T) {
	realVerification(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "x-4.0.2-20261201-020000.sql.gz")
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	_, _ = gw.Write([]byte(core.PgDumpHeader + "\nSELECT 1;\n" + core.PgDumpTrailer + "\n"))
	_ = gw.Close()
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	orig, opens := openSetFile, 0
	t.Cleanup(func() { openSetFile = orig })
	openSetFile = func(p string) (io.ReadCloser, error) { opens++; return orig(p) }
	if err := VerifyBackupFile(path); err != nil {
		t.Fatal(err)
	}
	if opens != 1 {
		t.Errorf("the dump was opened %d times, want 1", opens)
	}
}
