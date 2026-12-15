package backup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// encryptedSnapshot switches encryption on for a test instance and takes a
// full snapshot of it: the set and the instance's key id.
func encryptedSnapshot(t *testing.T, given string) (SnapshotSet, string) {
	t.Helper()
	coretest.DuplicateTestSetup(t, given)
	t.Cleanup(ResetKeyringForTest)
	status, made, err := EncryptionOn(given, false)
	if err != nil || !made {
		t.Fatalf("EncryptionOn: made %v, %v", made, err)
	}
	set, err := TakeSnapshot(given, core.PortionFull)
	if err != nil {
		t.Fatalf("TakeSnapshot failed: %v", err)
	}
	return set, status.KeyID
}

// Switched on, a snapshot's every file is an age file, a plain manifest
// names the key, the key is private outside backup/, and every file reads
// back: the dump, the settings, the compose archive, the data archive.
func TestBackupEncryption_RoundTrip(t *testing.T) {
	set, keyID := encryptedSnapshot(t, "encround")

	enc := EncryptionOf("encround")
	if !enc.Enabled || enc.Algorithm != core.BackupEncryptionAlg || enc.KeyID != keyID || KeyIDFor(enc.Recipient) != keyID || !strings.HasPrefix(enc.Recipient, "age1pq1") {
		t.Fatalf("recorded: %+v", enc)
	}
	keyPath := StoredKeyPath(keyID)
	if keyPath == "" || filepath.Dir(keyPath) != BackupKeysDir() || strings.Contains(keyPath, core.InstanceBackupFolder+string(os.PathSeparator)) {
		t.Fatalf("key stored at %q", keyPath)
	}
	if info, _ := os.Stat(keyPath); info.Mode().Perm() != 0o400 {
		t.Errorf("key file mode %o, want read-only 0400", info.Mode().Perm())
	}
	if filepath.Base(BackupKeysDir()) != "backup-keys" {
		t.Errorf("the keys folder is %s, want a visible backup-keys", BackupKeysDir())
	}
	if readme, err := os.ReadFile(filepath.Join(BackupKeysDir(), core.BackupKeysReadmeFilename)); err != nil ||
		!strings.Contains(string(readme), core.BackupKeyLossWarning) || !strings.Contains(string(readme), "read-only") {
		t.Errorf("the note in the keys folder: %v", err)
	}
	if info, _ := os.Stat(BackupKeysDir()); info.Mode().Perm() != core.BackupKeysFolderMode {
		t.Errorf("keys folder mode %o", info.Mode().Perm())
	}
	content, _ := os.ReadFile(keyPath)
	if !strings.Contains(string(content), "# public key: "+enc.Recipient) || !strings.Contains(string(content), "AGE-SECRET-KEY-PQ-1") {
		t.Errorf("the key file is not an age identity file as age-keygen writes it")
	}

	for _, f := range []string{set.DB, set.Data, set.Folder, set.Settings, set.Compose} {
		if !IsEncryptedFile(f) {
			t.Errorf("%s is not encrypted", f)
		}
	}
	entries, _ := os.ReadDir(set.Dir)
	for _, e := range entries {
		if !e.IsDir() && !IsEncryptedFile(e.Name()) && !strings.HasSuffix(e.Name(), core.BackupManifestSuffix) {
			t.Errorf("a plain file is left in the backup folder: %s", e.Name())
		}
	}
	m, err := ReadManifest(set.Manifest)
	if err != nil || !m.Encrypted || m.KeyID != keyID || m.Format != core.BackupEncryptionFormat || m.Recipient != enc.Recipient || m.Stamp != set.Stamp || m.Instance != "encround-123" || m.ELNVersion == "" {
		t.Fatalf("manifest %+v, %v", m, err)
	}

	sets, err := GetSnapshotsInfo("encround")
	if err != nil || len(sets) != 1 || !sets[0].Full || !sets[0].Encrypted || sets[0].KeyID != keyID || !sets[0].KeyPresent || sets[0].ManifestFile == "" {
		t.Fatalf("listed: %+v, %v", sets, err)
	}
	if got := SnapshotSetOf("encround", sets[0]); got.DB != set.DB || got.Manifest != set.Manifest {
		t.Errorf("SnapshotSetOf = %+v", got)
	}

	if err := VerifyPgDump(set.DB); err != nil {
		t.Errorf("the encrypted dump does not verify: %v", err)
	}
	if settings, err := ReadSettingsFile(set.Settings); err != nil || settings["name"] != "encround-123" {
		t.Errorf("settings: %v, %v", settings, err)
	}
	if members, err := ReadComposeArchive(set.Compose); err != nil || members[core.ComposeFilename] == nil {
		t.Errorf("compose archive: %v", err)
	}
	if got := SecretsPathForDump(set.DB); got != set.Secrets {
		t.Errorf("SecretsPathForDump = %q, want %q", got, set.Secrets)
	}
	plain := filepath.Join(t.TempDir(), "data.tar.gz")
	if err := DecryptSetFileTo(set.Data, plain, core.SnapshotFileMode); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(plain); string(got) != string(coretest.FakeTarGz("data.txt")) {
		t.Errorf("the data archive does not decrypt to what was encrypted")
	}
}

// The key a set's manifest names is the one used; another key under that
// id (a wrong key file) is refused with a clear error, nothing read.
func TestBackupEncryption_WrongKeyRefused(t *testing.T) {
	set, keyID := encryptedSnapshot(t, "encwrong")
	other, _, err := EncryptionOn("encwrong", true)
	if err != nil {
		t.Fatal(err)
	}
	// the manifest now claims the other key
	m, _ := ReadManifest(set.Manifest)
	m.KeyID = other.KeyID
	writeManifestForTest(t, set.Manifest, m)
	err = RequireKeys(set.DB)
	var wrong *WrongKeyError
	if !errors.As(err, &wrong) || wrong.KeyID != other.KeyID || !strings.Contains(err.Error(), "does not open") {
		t.Fatalf("a wrong key: %v", err)
	}
	if err := VerifyPgDump(set.DB); err == nil {
		t.Error("the dump verified with a wrong key")
	}
	_ = keyID
}

// A set whose key is not here fails with the key id named, before
// anything is read; given the key file for the run, it opens. A given key
// is not stored.
func TestBackupEncryption_MissingKeyThenKeyFile(t *testing.T) {
	set, keyID := encryptedSnapshot(t, "encmiss")
	away := filepath.Join(t.TempDir(), "kept-elsewhere.txt")
	if err := os.Rename(StoredKeyPath(keyID), away); err != nil {
		t.Fatal(err)
	}
	err := RequireKeys(set.DB, set.Data, set.Folder)
	var missing *MissingKeyError
	if !errors.As(err, &missing) || missing.KeyID != keyID || !strings.Contains(err.Error(), keyID) {
		t.Fatalf("missing key: %v", err)
	}
	if got := MissingKeyIDs(set.DB, set.Data, set.Settings); len(got) != 1 || got[0] != keyID {
		t.Errorf("MissingKeyIDs = %v", got)
	}
	if sets, _ := GetSnapshotsInfo("encmiss"); len(sets) != 1 || sets[0].KeyPresent {
		t.Errorf("listed as having its key: %+v", sets)
	}
	ids, err := AddKeyFile(away)
	if err != nil || len(ids) != 1 || ids[0] != keyID {
		t.Fatalf("AddKeyFile: %v, %v", ids, err)
	}
	if err := RequireKeys(set.DB, set.Data, set.Folder); err != nil {
		t.Fatalf("with the key given: %v", err)
	}
	if err := VerifyPgDump(set.DB); err != nil {
		t.Errorf("with the key given: %v", err)
	}
	if StoredKeyPath(keyID) != "" {
		t.Error("a key given for the run was stored")
	}
	if _, err := AddKeyFile(set.Settings); err == nil {
		t.Error("an encrypted settings file was taken for a key file")
	}
}

// A cut-short or changed file is found by age's authentication, with the
// file named.
func TestBackupEncryption_TruncatedOrTamperedDetected(t *testing.T) {
	set, _ := encryptedSnapshot(t, "enctrunc")
	content, err := os.ReadFile(set.DB)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(set.DB, content[:len(content)-20], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPgDump(set.DB); err == nil || !strings.Contains(err.Error(), "damaged or cut short") {
		t.Errorf("a truncated dump: %v", err)
	}
	tampered := append([]byte{}, content...)
	tampered[len(tampered)-30] ^= 0xff
	if err := os.WriteFile(set.DB, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPgDump(set.DB); err == nil || !strings.Contains(err.Error(), "damaged or cut short") {
		t.Errorf("a tampered dump: %v", err)
	}
}

// Off: new sets are plain, the old encrypted ones stay listed and
// restorable; on again reuses the key, a new key leaves the old sets with
// theirs. Prune removes an encrypted set's every file, manifest included.
func TestBackupEncryption_OffReKeyAndMixedSets(t *testing.T) {
	first, firstKey := encryptedSnapshot(t, "encmix")
	if err := EncryptionOff("encmix"); err != nil {
		t.Fatal(err)
	}
	if enc := EncryptionOf("encmix"); enc.Enabled || enc.KeyID != firstKey {
		t.Fatalf("off: %+v", enc)
	}
	plain, err := TakeSnapshot("encmix", core.PortionFull)
	if err != nil {
		t.Fatal(err)
	}
	if IsEncryptedFile(plain.DB) || plain.Manifest != "" {
		t.Errorf("a set made with encryption off is encrypted: %+v", plain)
	}
	status, made, err := EncryptionOn("encmix", false)
	if err != nil || made || status.KeyID != firstKey {
		t.Fatalf("on again: %+v made %v %v", status, made, err)
	}
	status, made, err = EncryptionOn("encmix", true)
	if err != nil || !made || status.KeyID == firstKey {
		t.Fatalf("a new key: %+v made %v %v", status, made, err)
	}
	third, err := TakeSnapshot("encmix", core.PortionFull)
	if err != nil {
		t.Fatal(err)
	}
	sets, err := GetSnapshotsInfo("encmix")
	if err != nil || len(sets) != 3 {
		t.Fatalf("listed %d sets: %v", len(sets), err)
	}
	byStamp := map[string]SnapshotInfo{}
	for _, s := range sets {
		byStamp[s.TimestampStr] = s
		if !s.Full {
			t.Errorf("set %s is not full: %+v", s.TimestampStr, s)
		}
	}
	if s := byStamp[first.Stamp]; !s.Encrypted || s.KeyID != firstKey {
		t.Errorf("the first set: %+v", s)
	}
	if s := byStamp[plain.Stamp]; s.Encrypted || s.KeyID != "" {
		t.Errorf("the plain set: %+v", s)
	}
	if s := byStamp[third.Stamp]; !s.Encrypted || s.KeyID != status.KeyID {
		t.Errorf("the re-keyed set: %+v", s)
	}
	for _, f := range []string{first.DB, plain.DB, third.DB} {
		if err := VerifyPgDump(f); err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
		}
	}
	if StoredKeyPath(firstKey) == "" {
		t.Error("the old key was removed by re-keying")
	}

	// prune: the encrypted first set is past its retention
	dir := first.Dir
	old := "20010101-000001"
	for _, f := range first.files() {
		if f == "" {
			continue
		}
		if err := os.Rename(f, filepath.Join(dir, strings.Replace(filepath.Base(f), first.Stamp, old, 1))); err != nil {
			t.Fatal(err)
		}
	}
	older := "20010102-000001"
	for _, f := range plain.files() {
		if f == "" {
			continue
		}
		if err := os.Rename(f, filepath.Join(dir, strings.Replace(filepath.Base(f), plain.Stamp, older, 1))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := PruneSnapshots("encmix"); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), old) {
			t.Errorf("prune left %s", e.Name())
		}
	}
	if sets, _ := GetSnapshotsInfo("encmix"); len(sets) != 2 {
		t.Errorf("after the prune: %d sets, want 2 (the monthly one and the new one)", len(sets))
	}
}

// --dry-run makes no key, records nothing, encrypts nothing.
func TestBackupEncryption_DryRunChangesNothing(t *testing.T) {
	coretest.DuplicateTestSetup(t, "encdry")
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	if _, made, err := EncryptionOn("encdry", false); err != nil || made {
		t.Fatalf("dry-run on: made %v, %v", made, err)
	}
	if core.ExistingDir(BackupKeysDir()) || EncryptionOf("encdry").Enabled {
		t.Error("dry-run made a key or recorded encryption")
	}
	if err := EncryptionOff("encdry"); err != nil {
		t.Fatal(err)
	}
}

// No log line carries key material: the secret key, in any form.
func TestBackupEncryption_KeyNeverLogged(t *testing.T) {
	coretest.DuplicateTestSetup(t, "enclog")
	t.Cleanup(ResetKeyringForTest)
	buf, _ := coretest.CaptureLog(t)
	status, _, err := EncryptionOn("enclog", false)
	if err != nil {
		t.Fatal(err)
	}
	set, err := TakeSnapshot("enclog", core.PortionFull)
	if err != nil {
		t.Fatal(err)
	}
	content, _, err := ExportKey("enclog", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AddKeyFile(StoredKeyPath(status.KeyID)); err != nil {
		t.Fatal(err)
	}
	_ = VerifyPgDump(set.DB)
	var secret string
	for _, line := range strings.Split(string(content), "\n") {
		if strings.HasPrefix(line, "AGE-SECRET-KEY-") {
			secret = line
		}
	}
	if secret == "" {
		t.Fatal("no secret key in the export")
	}
	log := buf.String()
	if !strings.Contains(log, status.KeyID) {
		t.Fatalf("the flows did not log the key id:\n%s", log)
	}
	for _, needle := range []string{secret, secret[:40], strings.ToLower(secret[20:60])} {
		if strings.Contains(log, needle) {
			t.Errorf("key material reached the log")
		}
	}
}

func writeManifestForTest(t *testing.T, path string, m SetManifest) {
	t.Helper()
	content := core.ToSprintf("instance: %s\nstamp: %q\neln_version: %q\nencrypted: %v\nformat: %s\nalgorithm: %s\nrecipient: %s\nkey_id: %q\n",
		m.Instance, m.Stamp, m.ELNVersion, m.Encrypted, m.Format, m.Algorithm, m.Recipient, m.KeyID)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// chemOrc's own removal of a key file works although the file is
// read-only.
func TestBackupEncryption_RemoveKeyFile(t *testing.T) {
	_, keyID := encryptedSnapshot(t, "encrm")
	path := StoredKeyPath(keyID)
	if err := removeKeyFile(path); err != nil {
		t.Fatal(err)
	}
	if core.ExistingFile(path) || HaveKey(keyID) {
		t.Error("the key file is still there")
	}
	if err := removeKeyFile(path); err != nil {
		t.Errorf("removing a missing key file: %v", err)
	}
}

// A plain set in the backup folder (one made from an archive) is encrypted
// in place: every part becomes an age file and a manifest names the key. A
// set that fails midway is removed whole, the plain parts not yet reached
// included, so no plain file of a set that was to be encrypted is left.
func TestEncryptStoredSet(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "encstored")
	t.Cleanup(ResetKeyringForTest)
	if _, _, err := EncryptionOn("encstored", false); err != nil {
		t.Fatal(err)
	}
	enc := EncryptionOf("encstored")
	setFiles := func(dir string) (names []string) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return names
	}

	dir := writeValidSet(t, internal, "20261201-000000")
	if err := encryptStoredSet("encstored", "20261201-000000", enc); err != nil {
		t.Fatal(err)
	}
	var manifests int
	for _, name := range setFiles(dir) {
		if strings.HasSuffix(name, core.BackupManifestSuffix) {
			manifests++
			continue
		}
		if !strings.HasSuffix(name, core.BackupEncryptedSuffix) {
			t.Errorf("a plain file stayed: %s", name)
		}
	}
	if manifests != 1 || len(setFiles(dir)) != 6 {
		t.Errorf("the set after encrypting: %v", setFiles(dir))
	}

	// a second set whose compose part cannot be encrypted: the partial file
	// of its encrypted form is in the way
	writeValidSet(t, internal, "20261202-000000")
	blocked := partialPath(filepath.Join(dir, internal+"-4.0.2-20261202-000000.compose.tar.gz"+core.BackupEncryptedSuffix))
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := encryptStoredSet("encstored", "20261202-000000", enc); err == nil {
		t.Fatal("the encryption of a blocked part succeeded")
	}
	for _, name := range setFiles(dir) {
		if strings.Contains(name, "20261202-000000") && name != filepath.Base(blocked) {
			t.Errorf("a file of the failed set is left: %s", name)
		}
	}
	if err := encryptStoredSet("encstored", "20261203-000000", enc); err == nil {
		t.Error("a set that is not there was encrypted")
	}
}

// A recovery that scanned a copy of a work folder finds the key of the
// copied backups in that folder's keys folder, reads them with it, and
// keeps it in this work folder's keys folder (once; a key given by hand is
// not kept).
func TestBackupEncryption_KeyOfAScannedFolder(t *testing.T) {
	set, keyID := encryptedSnapshot(t, "encscan")
	scanned := filepath.Join(t.TempDir(), "backup-keys")
	if err := os.MkdirAll(scanned, 0o700); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(StoredKeyPath(keyID))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scanned, "copied"+core.BackupKeyFileSuffix), content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(StoredKeyPath(keyID)); err != nil {
		t.Fatal(err)
	}
	if err := RequireKeys(set.DB, set.Data); err == nil {
		t.Fatal("the backups read without their key")
	}

	AddKeyFolder(filepath.Join(t.TempDir(), "no-such-folder")) // a folder that is not there is ignored
	AddKeyFolder(scanned)
	AddKeyFolder(scanned) // and one is listed once
	if err := RequireKeys(set.DB, set.Data); err != nil {
		t.Fatalf("with the scanned folder: %v", err)
	}
	if err := VerifyPgDump(set.DB); err != nil {
		t.Errorf("reading with the scanned folder's key: %v", err)
	}
	if StoredKeyPath(keyID) != "" {
		t.Fatal("reading kept the key")
	}
	if err := KeepScannedKey("encscan-123", keyID); err != nil {
		t.Fatal(err)
	}
	kept := StoredKeyPath(keyID)
	if kept == "" || filepath.Dir(kept) != BackupKeysDir() {
		t.Fatalf("the key was not kept in the keys folder: %q", kept)
	}
	if err := KeepScannedKey("encscan-123", keyID); err != nil || StoredKeyPath(keyID) != kept {
		t.Errorf("a second keeping changed something: %v", err)
	}
	if err := KeepScannedKey("encscan-123", "nosuchkey"); err != nil {
		t.Errorf("a key that is in no scanned folder changed something: %v", err)
	}
}
