package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"filippo.io/age"
	"github.com/Chemotion/chemOrc/core"
	"gopkg.in/yaml.v3"
)

// Encryption of snapshot sets: the constants and the
// layout are described in core (BackupEncryption*). This file holds the
// keys, the per-instance record, the manifest and the streaming encryption
// and decryption of a set's files. No key material is ever logged: log
// lines name a key by its id only.

// EncryptionSettings is an instance's record of backup encryption in
// chem_orc.yml (core.BackupEncryptionKey): whether new sets are
// encrypted, and to which recipient (a public key; only it is needed to
// make a set).
type EncryptionSettings struct {
	Enabled   bool   `json:"enabled"`
	Algorithm string `json:"algorithm"`
	Recipient string `json:"recipient"`
	KeyID     string `json:"keyId"`
}

// SetManifest is the plain manifest of an encrypted set
// (core.BackupManifestSuffix): enough to tell which key opens it
// without opening it.
type SetManifest struct {
	Instance   string `yaml:"instance"`
	Stamp      string `yaml:"stamp"`
	ELNVersion string `yaml:"eln_version"`
	Encrypted  bool   `yaml:"encrypted"`
	Format     string `yaml:"format"`
	Algorithm  string `yaml:"algorithm"`
	Recipient  string `yaml:"recipient"`
	KeyID      string `yaml:"key_id"`
}

// MissingKeyError: a set's file is encrypted with a key that is neither in
// the work folder's keys folder nor given for this run. Nothing was changed.
type MissingKeyError struct {
	KeyID string
	File  string
}

func (e *MissingKeyError) Error() string {
	id := e.KeyID
	if id == "" {
		id = "(unknown: the set has no manifest)"
	}
	return core.ToSprintf("%s is encrypted with the backup key %s, which is not here (%s); give its key file", filepath.Base(e.File), id, BackupKeysDir())
}

// WrongKeyError: the key given for a set's key id does not open its file.
type WrongKeyError struct {
	KeyID string
	File  string
}

func (e *WrongKeyError) Error() string {
	return core.ToSprintf("the backup key %s does not open %s: it was encrypted with another key", e.KeyID, filepath.Base(e.File))
}

// encryptionConfKey is the instance's record in chem_orc.yml.
func encryptionConfKey(givenName string) string {
	return core.JoinKey(core.InstancesWord, givenName, core.BackupEncryptionKey)
}

// EncryptionOf is the backup encryption record of givenName (zero: never
// switched on).
func EncryptionOf(givenName string) EncryptionSettings {
	key := encryptionConfKey(givenName)
	return EncryptionSettings{
		Enabled:   core.Conf.GetBool(core.JoinKey(key, "enabled")),
		Algorithm: core.Conf.GetString(core.JoinKey(key, "algorithm")),
		Recipient: core.Conf.GetString(core.JoinKey(key, "recipient")),
		KeyID:     core.Conf.GetString(core.JoinKey(key, "key_id")),
	}
}

// EncryptionRecord is s as chem_orc.yml holds it.
func EncryptionRecord(s EncryptionSettings) map[string]any {
	return map[string]any{"enabled": s.Enabled, "algorithm": s.Algorithm, "recipient": s.Recipient, "key_id": s.KeyID}
}

// setEncryption records s for givenName and writes chem_orc.yml.
func setEncryption(givenName string, s EncryptionSettings) error {
	return core.ReplaceAndWrite(encryptionConfKey(givenName), EncryptionRecord(s))
}

// KeyIDFor is the key id of an age recipient (core.BackupKeyIDLength
// hex digits of its SHA-256).
func KeyIDFor(recipient string) string {
	sum := sha256.Sum256([]byte(recipient))
	return hex.EncodeToString(sum[:])[:core.BackupKeyIDLength]
}

// BackupKeysDir is the work folder's keys folder.
func BackupKeysDir() string {
	return core.WorkDir.Join(core.BackupKeysFolder).String()
}

// parseRecipient reads the hybrid post-quantum recipient of an instance.
func parseRecipient(recipient string) (age.Recipient, error) {
	return age.ParseHybridRecipient(recipient)
}

// recipientOf is the public recipient of a hybrid identity, "" for any
// other kind (no instance's backups are encrypted to one).
func recipientOf(id age.Identity) string {
	if k, ok := id.(*age.HybridIdentity); ok {
		return k.Recipient().String()
	}
	return ""
}

// newIdentity makes a new hybrid post-quantum identity: its recipient and
// the content of its key file, as age-keygen writes one.
func newIdentity(now time.Time) (recipient string, keyFile []byte, err error) {
	k, err := age.GenerateHybridIdentity()
	if err != nil {
		return "", nil, err
	}
	recipient, secret := k.Recipient().String(), k.String()
	content := core.ToSprintf("# created: %s\n# public key: %s\n%s\n", now.Format(time.RFC3339), recipient, secret)
	return recipient, []byte(content), nil
}

// The keys given for this run (--key-file, or asked for), by key id, and
// further folders to look for key files in (a scanned work folder's).
var (
	keyringMu      sync.Mutex
	givenKeys      = map[string]age.Identity{}
	extraKeyFolder []string
)

// parseKeyFile reads an age identity file: its identities by key id.
func parseKeyFile(path string) (map[string]age.Identity, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ids, err := age.ParseIdentities(f)
	if err != nil {
		// age's errors name no key material
		return nil, core.ToError("%s is not an age key file: %w", path, err)
	}
	byID := map[string]age.Identity{}
	for _, id := range ids {
		if r := recipientOf(id); r != "" {
			byID[KeyIDFor(r)] = id
		}
	}
	if len(byID) == 0 {
		return nil, core.ToError("%s holds no key of a known type", path)
	}
	return byID, nil
}

// AddKeyFile reads a key file given for this run (it is not stored) and
// returns the key ids it holds.
func AddKeyFile(path string) ([]string, error) {
	byID, err := parseKeyFile(path)
	if err != nil {
		return nil, err
	}
	keyringMu.Lock()
	defer keyringMu.Unlock()
	var ids []string
	for id, k := range byID {
		givenKeys[id] = k
		ids = append(ids, id)
	}
	sort.Strings(ids)
	core.LogDecision("", "backup key").Str("choice", "given").Strs("key_ids", ids).Str("file", path).
		Msgf("Using the backup key(s) %s from %s for this run.", strings.Join(ids, ", "), path)
	return ids, nil
}

// AddKeyFolder makes the key files in dir (a scanned copy of a work
// folder's keys folder) usable for this run.
func AddKeyFolder(dir string) {
	if !core.ExistingDir(dir) {
		return
	}
	keyringMu.Lock()
	defer keyringMu.Unlock()
	for _, d := range extraKeyFolder {
		if d == dir {
			return
		}
	}
	extraKeyFolder = append(extraKeyFolder, dir)
}

// ResetKeyringForTest forgets the keys and folders given for this run.
func ResetKeyringForTest() {
	keyringMu.Lock()
	defer keyringMu.Unlock()
	givenKeys = map[string]age.Identity{}
	extraKeyFolder = nil
}

// storedKeyFiles are the key files in folder, by key id (read, not just
// named: a renamed file still counts).
func storedKeyFiles(folder string) map[string]string {
	files := map[string]string{}
	matches, _ := filepath.Glob(filepath.Join(folder, "*"+core.BackupKeyFileSuffix))
	for _, m := range matches {
		byID, err := parseKeyFile(m)
		if err != nil {
			core.LogDebugErr(err, "Skipping the key file %s", m)
			continue
		}
		for id := range byID {
			if _, seen := files[id]; !seen {
				files[id] = m
			}
		}
	}
	return files
}

// StoredKeyPath is the key file of keyID in the work folder's keys folder,
// "" when it is not there.
func StoredKeyPath(keyID string) string {
	return storedKeyFiles(BackupKeysDir())[keyID]
}

// findIdentity finds the key of keyID: given for this run, in the work
// folder's keys folder or in a folder added for this run.
func findIdentity(keyID string) (age.Identity, bool) {
	keyringMu.Lock()
	k, ok := givenKeys[keyID]
	folders := append([]string{BackupKeysDir()}, extraKeyFolder...)
	keyringMu.Unlock()
	if ok {
		return k, true
	}
	for _, folder := range folders {
		if path := storedKeyFiles(folder)[keyID]; path != "" {
			if byID, err := parseKeyFile(path); err == nil {
				return byID[keyID], true
			}
		}
	}
	return nil, false
}

// allIdentities are every key known for this run (for a set without a
// manifest).
func allIdentities() []age.Identity {
	keyringMu.Lock()
	var ids []age.Identity
	for _, k := range givenKeys {
		ids = append(ids, k)
	}
	folders := append([]string{BackupKeysDir()}, extraKeyFolder...)
	keyringMu.Unlock()
	for _, folder := range folders {
		for _, path := range storedKeyFiles(folder) {
			if byID, err := parseKeyFile(path); err == nil {
				for _, k := range byID {
					ids = append(ids, k)
				}
			}
		}
	}
	return ids
}

// HaveKey reports whether the key of keyID is known for this run.
func HaveKey(keyID string) bool {
	_, ok := findIdentity(keyID)
	return ok
}

// storeKey writes keyFile as the key of keyID for the instance internal
// into the work folder's keys folder (private), unless a file there holds
// it already; it returns the path.
func storeKey(internal, keyID string, keyFile []byte) (string, error) {
	dir := BackupKeysDir()
	if existing := storedKeyFiles(dir)[keyID]; existing != "" {
		return existing, nil
	}
	if err := os.MkdirAll(dir, core.BackupKeysFolderMode); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, core.BackupKeysFolderMode); err != nil {
		return "", err
	}
	writeKeysReadme(dir)
	path := filepath.Join(dir, internal+"."+keyID+core.BackupKeyFileSuffix)
	if err := writeNewPrivateFile(path, keyFile); err != nil {
		return "", err
	}
	// read-only: removing it needs `rm -f` (`del /F` on Windows)
	if err := os.Chmod(path, core.BackupKeyFileMode); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

// removeKeyFile removes a key file chemOrc wrote: writable first, as it is
// read-only (on Windows the read-only attribute refuses the removal).
func removeKeyFile(path string) error {
	if err := os.Chmod(path, core.PrivateFileMode); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// KeysReadme is the note in the keys folder.
func KeysReadme() string {
	return core.ToSprintf("These are the keys of %s's encrypted backups (age identity files, one per key; the key id is in the name).\n\n"+
		"%s\n\n"+
		"The files are deliberately read-only, so that they are not deleted by mistake: removing one needs `rm -f` (`del /F` on Windows).\n"+
		"Without %s, a set can be decrypted with `age -d -i <key file> <file>.age > <file>` (age %s or newer).\n",
		core.NameCLI, core.BackupKeyLossWarning, core.NameCLI, core.BackupAgeMinVersion)
}

// writeKeysReadme writes the note into the keys folder dir when it has
// none; a failure is only logged.
func writeKeysReadme(dir string) {
	path := filepath.Join(dir, core.BackupKeysReadmeFilename)
	if core.ExistingFile(path) {
		return
	}
	if err := os.WriteFile(path, []byte(KeysReadme()), 0o644); err != nil {
		core.LogWarn(err, "Could not write the note %s", path)
	}
}

// KeepScannedKey copies the key of keyID from a folder added for this run
// (a scanned work folder's keys folder) into this work folder's keys
// folder, for the instance internal whose backups were copied in. A key
// given by hand (AddKeyFile) is not stored; nothing when the key is here
// already or was not in a scanned folder.
func KeepScannedKey(internal, keyID string) error {
	if StoredKeyPath(keyID) != "" {
		return nil
	}
	keyringMu.Lock()
	folders := append([]string{}, extraKeyFolder...)
	keyringMu.Unlock()
	for _, folder := range folders {
		path := storedKeyFiles(folder)[keyID]
		if path == "" {
			continue
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		stored, err := storeKey(internal, keyID, content)
		if err != nil {
			return err
		}
		core.LogDecision("", "backup key").Str("choice", "copied").Str("key_id", keyID).Str("file", stored).
			Msgf("Kept the backup key %s of the copied backups in %s.", keyID, stored)
		return nil
	}
	return nil
}

// --- the names of a set's files

// IsEncryptedFile reports whether path is an encrypted file of a set.
func IsEncryptedFile(path string) bool {
	return strings.HasSuffix(path, core.BackupEncryptedSuffix)
}

// PlainName is path without core.BackupEncryptedSuffix.
func PlainName(path string) string {
	return strings.TrimSuffix(path, core.BackupEncryptedSuffix)
}

// SetFilePrefix is a set file's path without its suffix (and without
// BackupEncryptedSuffix): what every file of its set starts with. ok is
// false when the name is not one of a set's.
func SetFilePrefix(file string) (prefix string, ok bool) {
	plain := PlainName(file)
	for _, suffix := range setSuffixes {
		if strings.HasSuffix(plain, suffix) {
			return strings.TrimSuffix(plain, suffix), true
		}
	}
	return "", false
}

// SetFileFor is the file with suffix of the set of file (any file of the
// set), plain or encrypted, that exists; "" when there is none.
func SetFileFor(file, suffix string) string {
	prefix, ok := SetFilePrefix(file)
	if !ok {
		return ""
	}
	for _, p := range []string{prefix + suffix, prefix + suffix + core.BackupEncryptedSuffix} {
		if core.ExistingFile(p) {
			return p
		}
	}
	return ""
}

// ManifestFor reads the manifest of the set of file; ok is false when the
// set has none (a plain set, or one from before manifests).
func ManifestFor(file string) (m SetManifest, ok bool) {
	prefix, isSet := SetFilePrefix(file)
	if !isSet {
		return m, false
	}
	m, err := ReadManifest(prefix + core.BackupManifestSuffix)
	return m, err == nil
}

// ReadManifest reads a set's manifest.
func ReadManifest(path string) (SetManifest, error) {
	var m SetManifest
	content, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	if err := yaml.Unmarshal(content, &m); err != nil {
		return m, core.ToError("%s is damaged: %w", filepath.Base(path), err)
	}
	return m, nil
}

// SetManifestInstance records internal as the instance of the manifest at
// path, after its set's files were renamed to that internal name (a
// restore that moves the backups, a recovery that copies them). The file
// is replaced through a temporary file beside it, keeping its mode.
func SetManifestInstance(path, internal string) error {
	m, err := ReadManifest(path)
	if err != nil {
		return err
	}
	if m.Instance == internal {
		return nil
	}
	m.Instance = internal
	content, err := yaml.Marshal(m)
	if err != nil {
		return err
	}
	mode := os.FileMode(0600)
	if info, errStat := os.Stat(path); errStat == nil {
		mode = info.Mode().Perm()
	}
	tmp := path + ".partial"
	if err := os.WriteFile(tmp, content, mode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ManifestOwner is the internal name a manifest file belongs to, from its
// file name (<internal>-<eln_version>-<stamp>.manifest.yml, read with the
// manifest's version and stamp), else the manifest's own instance field;
// "" when neither says.
func ManifestOwner(path string, m SetManifest) string {
	base := strings.TrimSuffix(filepath.Base(path), core.BackupManifestSuffix)
	if m.Stamp != "" {
		tail := "-" + m.Stamp
		if m.ELNVersion != "" {
			tail = "-" + m.ELNVersion + tail
		}
		if owner, ok := strings.CutSuffix(base, tail); ok && owner != "" {
			return owner
		}
	}
	if strings.HasPrefix(base, m.Instance+"-") {
		return m.Instance
	}
	return ""
}

// keyIDOfFile is the key id the manifest of file's set names ("" none).
func keyIDOfFile(file string) string {
	m, _ := ManifestFor(file)
	return m.KeyID
}

// --- decryption

// authReader names the file when age's authentication fails part-way
// (a file cut short or changed).
type authReader struct {
	r    io.Reader
	path string
}

func (a authReader) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	if err != nil && err != io.EOF {
		err = core.ToError("%s is damaged or cut short (its encryption's integrity check failed): %w", filepath.Base(a.path), err)
	}
	return n, err
}

type readCloser struct {
	io.Reader
	io.Closer
}

// decryptor opens the age file at path with the key its set's manifest
// names (every known key when it has none).
func decryptor(path string, src io.Reader) (io.Reader, error) {
	keyID := keyIDOfFile(path)
	var ids []age.Identity
	if keyID != "" {
		k, ok := findIdentity(keyID)
		if !ok {
			return nil, &MissingKeyError{KeyID: keyID, File: path}
		}
		ids = []age.Identity{k}
	} else if ids = allIdentities(); len(ids) == 0 {
		return nil, &MissingKeyError{File: path}
	}
	r, err := age.Decrypt(src, ids...)
	var noMatch *age.NoIdentityMatchError
	switch {
	case errors.As(err, &noMatch) && keyID == "":
		return nil, &MissingKeyError{File: path}
	case errors.As(err, &noMatch):
		return nil, &WrongKeyError{KeyID: keyID, File: path}
	case err != nil:
		return nil, core.ToError("%s is not a readable encrypted file (damaged or cut short): %w", filepath.Base(path), err)
	}
	return authReader{r: r, path: path}, nil
}

// OpenSetFile opens a file of a set for reading: a plain one as it is, an
// encrypted one (IsEncryptedFile) decrypted while it is read — no plain
// copy is written. A missing key is a *MissingKeyError, a wrong one a
// *WrongKeyError; a damaged or cut-short file fails when read.
func OpenSetFile(path string) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if !IsEncryptedFile(path) {
		return f, nil
	}
	r, err := decryptor(path, f)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return readCloser{Reader: r, Closer: f}, nil
}

// ReadSetFile reads a whole (small) file of a set, decrypting it.
func ReadSetFile(path string) ([]byte, error) {
	r, err := OpenSetFile(path)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

// DecryptSetFileTo writes the plain content of the set file src to dest,
// a new file of mode, streamed; on failure dest is removed. For a plain src
// it copies.
func DecryptSetFileTo(src, dest string, mode os.FileMode) (err error) {
	r, err := OpenSetFile(src)
	if err != nil {
		return err
	}
	defer r.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() {
		if errClose := out.Close(); err == nil {
			err = errClose
		}
		if err != nil {
			_ = os.Remove(dest)
		}
	}()
	_, err = io.Copy(out, r)
	return err
}

// RequireKeys checks, before anything is changed, that every encrypted
// file among files can be opened: its key is here (else *MissingKeyError)
// and is the right one (else *WrongKeyError). Only the headers are read;
// damage further in is found when the files are verified.
func RequireKeys(files ...string) error {
	for _, f := range files {
		if f == "" || !IsEncryptedFile(f) || !core.ExistingFile(f) {
			continue
		}
		r, err := OpenSetFile(f)
		if err != nil {
			return err
		}
		_ = r.Close()
	}
	return nil
}

// VerifyEncryptedFiles reads every encrypted file among files to its end,
// decrypting it into nowhere (no plain copy is written), so that age's
// authentication finds a cut-short or altered file. The first damaged file
// is an error naming it. Plain files and empty paths are skipped. Call it
// after RequireKeys and before anything is changed.
func VerifyEncryptedFiles(files ...string) error {
	start := time.Now()
	var checked []string
	for _, f := range files {
		if f == "" || !IsEncryptedFile(f) || !core.ExistingFile(f) {
			continue
		}
		fileStart := time.Now()
		r, err := OpenSetFile(f)
		if err != nil {
			return err
		}
		_, err = io.Copy(io.Discard, r)
		_ = r.Close()
		if err != nil {
			core.LogInfo("Encrypted file %s failed its check after %s: %v", filepath.Base(f), time.Since(fileStart).Round(time.Millisecond), err)
			return err
		}
		core.LogDebug("Encrypted file %s checked in full in %s", filepath.Base(f), time.Since(fileStart).Round(time.Millisecond))
		checked = append(checked, filepath.Base(f))
	}
	if len(checked) > 0 {
		core.LogInfo("Checked %d encrypted file(s) in full in %s: %s", len(checked), time.Since(start).Round(time.Millisecond), strings.Join(checked, ", "))
	}
	return nil
}

// MissingKeyIDs are the key ids of the encrypted files among files whose
// key is not here, sorted, each once.
func MissingKeyIDs(files ...string) []string {
	seen := map[string]bool{}
	var missing []string
	for _, f := range files {
		if f == "" || !IsEncryptedFile(f) {
			continue
		}
		id := keyIDOfFile(f)
		if id == "" || seen[id] || HaveKey(id) {
			continue
		}
		seen[id] = true
		missing = append(missing, id)
	}
	sort.Strings(missing)
	return missing
}

// --- encryption

// encryptFileInPlace encrypts the set file path to r as path +
// BackupEncryptedSuffix, streamed through a partial file renamed into
// place; then the plain file goes. It returns the new path.
func encryptFileInPlace(path string, r age.Recipient) (dest string, err error) {
	dest = path + core.BackupEncryptedSuffix
	tmp := partialPath(dest)
	src, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer src.Close()
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, core.SnapshotFileMode)
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			_ = out.Close()
			_ = os.Remove(tmp)
		}
	}()
	w, err := age.Encrypt(out, r)
	if err != nil {
		return "", err
	}
	if _, err = io.Copy(w, src); err != nil {
		return "", err
	}
	if err = w.Close(); err != nil {
		return "", err
	}
	if err = out.Sync(); err != nil {
		return "", err
	}
	if err = out.Close(); err != nil {
		return "", err
	}
	if err = os.Rename(tmp, dest); err != nil {
		return "", err
	}
	if errRemove := os.Remove(path); errRemove != nil {
		_ = os.Remove(dest)
		return "", core.ToError("could not remove the plain %s after encrypting it: %w", filepath.Base(path), errRemove)
	}
	return dest, nil
}

// encryptSet encrypts every file of set to the instance's recipient (enc)
// and writes its plain manifest. set's paths are updated as each file is
// done, so that a failure cleans up what exists.
func encryptSet(givenName string, set *SnapshotSet, prefix, version string, enc EncryptionSettings) error {
	r, err := parseRecipient(enc.Recipient)
	if err != nil {
		return core.ToError("the backup encryption recipient of %s in %s is damaged: %w", givenName, core.DefaultConfigFilepath, err)
	}
	timed := core.TimeStep(givenName, "snapshot encryption")
	for _, p := range set.parts() {
		if *p == "" || IsEncryptedFile(*p) {
			continue
		}
		dest, errEnc := encryptFileInPlace(*p, r)
		if errEnc != nil {
			timed(errEnc)
			return core.ToError("could not encrypt %s: %w", filepath.Base(*p), errEnc)
		}
		*p = dest
	}
	manifest := SetManifest{
		Instance: core.GetInternalName(givenName), Stamp: set.Stamp, ELNVersion: version, Encrypted: true,
		Format: core.BackupEncryptionFormat, Algorithm: core.BackupEncryptionAlg, Recipient: enc.Recipient, KeyID: KeyIDFor(enc.Recipient),
	}
	content, err := yaml.Marshal(manifest)
	if err != nil {
		timed(err)
		return err
	}
	dest := prefix + core.BackupManifestSuffix
	if err := writeNewPrivateFile(dest, content); err != nil {
		timed(err)
		return core.ToError("could not write the manifest %s: %w", dest, err)
	}
	set.Manifest = dest
	timed(nil)
	core.LogDecision(givenName, "snapshot encryption").Str("choice", "encrypted").Str("format", core.BackupEncryptionFormat).
		Str("algorithm", manifest.Algorithm).Str("key_id", manifest.KeyID).
		Msgf("Encrypted snapshot %s of %s with %s (%s, key %s).", set.Stamp, givenName, core.BackupEncryptionFormat, manifest.Algorithm, manifest.KeyID)
	if !HaveKey(manifest.KeyID) {
		core.LogWarn(nil, "The key %s of the backups of %s is not in %s: snapshot %s can only be restored with a copy of it.", manifest.KeyID, givenName, BackupKeysDir(), set.Stamp)
	}
	return nil
}

// encryptStoredSet encrypts the plain set of stamp in the backup folder of
// givenName (one made from an archive); on failure the set is removed, as
// a failed snapshot leaves none.
func encryptStoredSet(givenName, stamp string, enc EncryptionSettings) error {
	name := core.GetInternalName(givenName)
	dir := core.InstanceBackupDir(name)
	sets, err := SnapshotsIn(dir, name)
	if err != nil {
		return err
	}
	for _, s := range sets {
		if s.TimestampStr != stamp {
			continue
		}
		set := SnapshotSetIn(dir, s)
		prefix, _ := SetFilePrefix(set.DB)
		if err := encryptSet(givenName, &set, prefix, s.ELNVersion, enc); err != nil {
			for _, f := range set.files() {
				if f != "" {
					_ = os.Remove(f)
				}
			}
			return err
		}
		return nil
	}
	return core.ToError("snapshot %s of %s is not in %s", stamp, givenName, dir)
}

// --- the switch

// EncryptionStatus is the state of an instance's backup encryption, as
// `instance backup encryption status` and the dashboard show it.
type EncryptionStatus struct {
	EncryptionSettings
	// KeyStored: the key of KeyID is in the work folder's keys folder
	// (KeyPath).
	KeyStored bool   `json:"keyStored"`
	KeyPath   string `json:"keyPath"`
	Format    string `json:"format"`
	Warning   string `json:"warning"`
}

// GetEncryptionStatus is the backup encryption state of givenName.
func GetEncryptionStatus(givenName string) EncryptionStatus {
	s := EncryptionStatus{EncryptionSettings: EncryptionOf(givenName), Format: core.BackupEncryptionFormat, Warning: core.BackupKeyLossWarning}
	if s.KeyID != "" {
		s.KeyPath = StoredKeyPath(s.KeyID)
		s.KeyStored = s.KeyPath != ""
	}
	return s
}

// EncryptionOn switches backup encryption of givenName on: new snapshot
// sets are encrypted. With newKey, or when the instance has no key yet, a
// new key is made (core.BackupEncryptionAlg) and stored; otherwise the
// key it had is used again. Sets made before are not touched: each keeps
// the key it was made with. It returns the state and whether a key was
// made. Under --dry-run nothing changes.
func EncryptionOn(givenName string, newKey bool) (status EncryptionStatus, made bool, err error) {
	done := core.ActionStart("backup encryption on", givenName)
	defer func() { done(err, recover()) }()
	internal := core.InternalNameOrEmpty(givenName)
	if internal == "" {
		return status, false, core.ToError("there is no instance %s", givenName)
	}
	current := EncryptionOf(givenName)
	reuse := !newKey && current.Recipient != ""
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would switch backup encryption of %s on (%s; a new key: %v)", givenName, core.BackupEncryptionFormat, !reuse)
		return GetEncryptionStatus(givenName), false, nil
	}
	next := EncryptionSettings{Enabled: true, Algorithm: current.Algorithm, Recipient: current.Recipient, KeyID: current.KeyID}
	if reuse {
		if _, errParse := parseRecipient(current.Recipient); errParse != nil {
			return status, false, core.ToError("the recorded backup key of %s is damaged; switch on with a new key: %w", givenName, errParse)
		}
		core.LogDecision(givenName, "backup encryption").Str("choice", "on").Str("key", "kept").Str("key_id", current.KeyID).Str("algorithm", current.Algorithm).
			Msgf("Backup encryption of %s is on, with the key %s it had (%s).", givenName, current.KeyID, current.Algorithm)
	} else {
		recipient, keyFile, errGen := newIdentity(time.Now())
		if errGen != nil {
			return status, false, core.ToError("could not make a backup key: %w", errGen)
		}
		next.Recipient, next.Algorithm, next.KeyID = recipient, core.BackupEncryptionAlg, KeyIDFor(recipient)
		path, errStore := storeKey(internal, next.KeyID, keyFile)
		if errStore != nil {
			return status, false, core.ToError("could not store the new backup key in %s: %w", BackupKeysDir(), errStore)
		}
		made = true
		reason := "the instance had no key"
		if current.Recipient != "" {
			reason = "a new key was asked for; older sets keep the key " + current.KeyID
		}
		core.LogDecision(givenName, "backup encryption").Str("choice", "on").Str("key", "new").Str("key_id", next.KeyID).Str("previous_key_id", current.KeyID).
			Str("algorithm", next.Algorithm).Str("format", core.BackupEncryptionFormat).Str("reason", reason).
			Msgf("Backup encryption of %s is on, with the new key %s (%s, %s), stored in %s (%s).", givenName, next.KeyID, core.BackupEncryptionFormat, next.Algorithm, path, reason)
	}
	if err := setEncryption(givenName, next); err != nil {
		if made {
			// the new key opens nothing yet: it goes again
			if errRemove := removeKeyFile(StoredKeyPath(next.KeyID)); errRemove != nil {
				core.LogWarn(errRemove, "Could not remove the unused new backup key %s", next.KeyID)
			}
		}
		return status, made, core.ToError("could not record the backup encryption of %s: %w", givenName, err)
	}
	status = GetEncryptionStatus(givenName)
	if !status.KeyStored {
		core.LogWarn(nil, "The key %s of the backups of %s is not in %s: put a copy there, or give it with --key-file to every restore.", status.KeyID, givenName, BackupKeysDir())
	}
	return status, made, nil
}

// EncryptionOff switches backup encryption of givenName off: new sets are
// plain. The key stays recorded and stored: the sets made with it stay
// restorable, and `on` uses it again. Under --dry-run nothing changes.
func EncryptionOff(givenName string) (err error) {
	done := core.ActionStart("backup encryption off", givenName)
	defer func() { done(err, recover()) }()
	if core.InternalNameOrEmpty(givenName) == "" {
		return core.ToError("there is no instance %s", givenName)
	}
	current := EncryptionOf(givenName)
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would switch backup encryption of %s off", givenName)
		return nil
	}
	if !current.Enabled {
		core.LogDecision(givenName, "backup encryption").Str("choice", "off").Str("reason", "was off").Msgf("Backup encryption of %s is off (it was).", givenName)
		return nil
	}
	current.Enabled = false
	if err := setEncryption(givenName, current); err != nil {
		return core.ToError("could not record the backup encryption of %s: %w", givenName, err)
	}
	core.LogDecision(givenName, "backup encryption").Str("choice", "off").Str("key_id", current.KeyID).
		Msgf("Backup encryption of %s is off: new snapshots are not encrypted; the sets encrypted with the key %s stay restorable with it.", givenName, current.KeyID)
	return nil
}

// ExportKey is the content of the key file of keyID (default: the
// instance's current key), from the work folder's keys folder.
func ExportKey(givenName, keyID string) (content []byte, id string, err error) {
	if keyID == "" {
		keyID = EncryptionOf(givenName).KeyID
	}
	if keyID == "" {
		return nil, "", core.ToError("%s has no backup key: switch encryption on first", givenName)
	}
	path := StoredKeyPath(keyID)
	if path == "" {
		return nil, keyID, core.ToError("the backup key %s is not in %s", keyID, BackupKeysDir())
	}
	content, err = os.ReadFile(path)
	if err != nil {
		return nil, keyID, err
	}
	core.LogDecision(givenName, "backup key").Str("choice", "export").Str("key_id", keyID).
		Msgf("The backup key %s was exported (its content is not logged).", keyID)
	return content, keyID, nil
}
