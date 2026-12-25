package core

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"go.yaml.in/yaml/v3"
)

// The credentials file (CredentialsFilename) holds the secrets of the alerts
// (AlertCredentials) and everything that opens the
// backups of this installation, by the name of the instance folder they
// belong to (instances/<folder>: an instance's internal name, or the folder
// a removed instance's backups were kept aside in). It is read from disk on
// every use and changed only by UpdateCredentials: a read-modify-write of
// the whole file under its own lock (SidecarLockPath, as chem_orc.yml has),
// written atomically (WriteFileAtomic) and owner-only. No process keeps a
// copy in memory, so, unlike chem_orc.yml, a scheduled job may change it
// while the dashboard runs: neither undoes the other's change.

// CredentialsPlace is the remote place of one kind of backup: a restic
// location, the logins restic gets as variables, the content of a key file,
// and whether the kind is kept on this computer too (Local).
type CredentialsPlace struct {
	Location  string            `yaml:"location"`
	Variables map[string]string `yaml:"variables,omitempty"`
	KeyFile   string            `yaml:"key_file,omitempty"`
	Local     bool              `yaml:"local,omitempty"`
}

// InstanceCredentials are the secrets of one instance folder's backups: the
// password of every restic repository of the instance (its archives here and
// at their remote place, and the remote place of its snapshots), its remote
// places by kind (BackupKindSnapshot, BackupKindArchive) and the age
// identities that open its encrypted snapshots, by key id.
type InstanceCredentials struct {
	ArchivePassword string                      `yaml:"archive_password,omitempty"`
	Places          map[string]CredentialsPlace `yaml:"places,omitempty"`
	BackupKeys      map[string]string           `yaml:"backup_keys,omitempty"`
}

// Empty reports whether c holds nothing.
func (c InstanceCredentials) Empty() bool {
	return c.ArchivePassword == "" && len(c.Places) == 0 && len(c.BackupKeys) == 0
}

// Credentials is the whole credentials file.
type Credentials struct {
	Version   int                            `yaml:"version"`
	Instances map[string]InstanceCredentials `yaml:"instances,omitempty"`
	Alerts    AlertCredentials               `yaml:"alerts,omitempty"`
}

// AlertCredentials are the secrets of the alerts about failed scheduled jobs
// (engine/alerts): the password of the mail account, and the webhook's
// address, which is all it takes to post there.
type AlertCredentials struct {
	MailPassword string `yaml:"mail_password,omitempty"`
	WebhookURL   string `yaml:"webhook_url,omitempty"`
}

// Of is the entry of the instance folder folder (zero when it has none).
func (c Credentials) Of(folder string) InstanceCredentials {
	return c.Instances[folder]
}

// CredentialsPath is the credentials file of this work folder.
func CredentialsPath() string {
	return WorkPath(CredentialsFilename)
}

// yamlLine finds the line a YAML error is about: the error itself may quote
// a value of the file, which is never repeated.
var yamlLine = regexp.MustCompile(`line ([0-9]+)`)

// ParseCredentials reads the content of a credentials file; empty content is
// an empty file. An error names the line at most, never what is on it.
func ParseCredentials(content []byte) (Credentials, error) {
	var c Credentials
	if len(bytes.TrimSpace(content)) == 0 {
		return Credentials{Version: CredentialsFileVersion}, nil
	}
	if err := yaml.Unmarshal(content, &c); err != nil {
		where := ""
		if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
			where = " (line " + m[1] + ")"
		}
		return Credentials{}, ToError("it is not a credentials file of %s%s", NameCLI, where)
	}
	if c.Version == 0 {
		return Credentials{}, ToError("it is not a credentials file of %s (it has no version)", NameCLI)
	}
	return c, nil
}

// ReadCredentialsFile reads the credentials file at path: a missing file is
// an empty one.
func ReadCredentialsFile(path string) (Credentials, error) {
	content, err := ReadGivenFile(path)
	if os.IsNotExist(err) {
		return Credentials{Version: CredentialsFileVersion}, nil
	}
	if err != nil {
		return Credentials{}, ToError("cannot read %s: %w", path, err)
	}
	c, err := ParseCredentials(content)
	if err != nil {
		return Credentials{}, ToError("%s can't be read: %w", path, err)
	}
	return c, nil
}

// ReadCredentials reads this work folder's credentials file.
func ReadCredentials() (Credentials, error) {
	return ReadCredentialsFile(CredentialsPath())
}

// credentialsHeader starts every credentials file chemOrc writes.
func credentialsHeader() string {
	var sb strings.Builder
	sb.WriteString("# " + CredentialsFilename + ": what opens the backups of this " + NameCLI + " installation\n")
	sb.WriteString("# (archive passwords, logins of the remote places, keys of encrypted snapshots),\n")
	sb.WriteString("# and the secrets of its alerts.\n")
	sb.WriteString("# " + NameCLI + " rewrites it whole on every change; do not edit it.\n#\n")
	line := "#"
	for word := range strings.FieldsSeq(CredentialsLossWarning) {
		if len(line)+1+len(word) > 78 {
			sb.WriteString(line + "\n")
			line = "#"
		}
		line += " " + word
	}
	sb.WriteString(line + "\n")
	return sb.String()
}

// marshalCredentials is the content of the file that holds c.
func marshalCredentials(c Credentials) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(credentialsHeader())
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(c); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// credentialsChanged is set once this process changed the credentials file
// (see CredentialsChangedThisRun).
var credentialsChanged atomic.Bool

// CredentialsChangedThisRun reports whether this process changed the
// credentials file: the command line then tells the user to save a copy.
func CredentialsChangedThisRun() bool {
	return credentialsChanged.Load()
}

// ResetCredentialsChangedForTest forgets that the file was changed.
func ResetCredentialsChangedForTest() {
	credentialsChanged.Store(false)
}

// UpdateCredentials changes this work folder's credentials file: change gets
// what is in it now and changes that; the result replaces the file whole,
// owner-only. what says the change in the log (never a secret). Nothing is
// written when change fails or changes nothing, under --dry-run, or when
// the file can't be read (it is never written over: a copy repairs it).
// Entries left empty go.
func UpdateCredentials(what string, change func(*Credentials) error) (err error) {
	path := CredentialsPath()
	if DryRun() {
		LogInfo("[DRY-RUN] would change %s: %s", path, what)
		return nil
	}
	lockFile, err := OpenLockFile(SidecarLockPath(path), os.O_CREATE|os.O_WRONLY)
	if err != nil {
		return ToError("cannot open the lock of %s: %w", path, err)
	}
	defer lockFile.Close()
	if err := LockFileBlocking(lockFile); err != nil {
		return ToError("cannot lock %s: %w", path, err)
	}
	defer func() { _ = UnlockFile(lockFile) }()

	before, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return ToError("cannot read %s, so it was not changed: %w", path, err)
	}
	c, err := ParseCredentials(before)
	if err != nil {
		return ToError("%s can't be read, so it was not changed (%s); put your copy of it back: %w", path, what, err)
	}
	if c.Version > CredentialsFileVersion {
		return ToError("%s was written by a newer %s (version %d), so it was not changed; update %s", path, NameCLI, c.Version, NameCLI)
	}
	c.Version = CredentialsFileVersion
	if c.Instances == nil {
		c.Instances = map[string]InstanceCredentials{}
	}
	if err := change(&c); err != nil {
		return err
	}
	maps.DeleteFunc(c.Instances, func(_ string, entry InstanceCredentials) bool { return entry.Empty() })
	if len(before) == 0 && len(c.Instances) == 0 && c.Alerts == (AlertCredentials{}) {
		return nil // nothing to keep, and no file to change
	}
	content, err := marshalCredentials(c)
	if err != nil {
		return ToError("cannot write %s: %w", path, err)
	}
	if bytes.Equal(content, before) {
		return nil
	}
	if err := WriteFileAtomic(path, content, CredentialsFileMode); err != nil {
		return ToError("cannot write %s (%s): %w", path, what, err)
	}
	credentialsChanged.Store(true)
	ZLog.Info().Str("file", path).Str("version", ShortCredentialsVersion(credentialsVersionOf(content))).Str("change", what).
		Msgf("Changed %s: %s. A new copy of it should be kept.", CredentialsFilename, what)
	return nil
}

// UpdateInstanceCredentials changes the entry of the instance folder folder
// (see UpdateCredentials).
func UpdateInstanceCredentials(folder, what string, change func(*InstanceCredentials) error) error {
	return UpdateCredentials(what+" of "+folder, func(c *Credentials) error {
		entry := c.Instances[folder]
		if err := change(&entry); err != nil {
			return err
		}
		c.Instances[folder] = entry
		return nil
	})
}

// MergeInstanceCredentials adds src to dst: what dst lacks comes from src,
// and the backup keys of both are kept. A password or place both have and
// that differ are an error: an instance has one of each.
func MergeInstanceCredentials(dst, src InstanceCredentials) (InstanceCredentials, error) {
	switch {
	case src.ArchivePassword == "":
	case dst.ArchivePassword == "":
		dst.ArchivePassword = src.ArchivePassword
	case dst.ArchivePassword != src.ArchivePassword:
		return dst, ToError("it has another archive password already")
	}
	for _, kind := range slices.Sorted(maps.Keys(src.Places)) {
		place := src.Places[kind]
		if have, ok := dst.Places[kind]; ok && (have.Location != place.Location || !maps.Equal(have.Variables, place.Variables) || have.KeyFile != place.KeyFile) {
			return dst, ToError("it has another remote place of its %ss already (%s)", kind, have.Location)
		}
		if dst.Places == nil {
			dst.Places = map[string]CredentialsPlace{}
		}
		dst.Places[kind] = place
	}
	for id, key := range src.BackupKeys {
		if dst.BackupKeys == nil {
			dst.BackupKeys = map[string]string{}
		}
		dst.BackupKeys[id] = key
	}
	return dst, nil
}

// MoveCredentials moves the entry of the instance folder from to the folder
// to, as its backups move there (merged with what to has: see
// MergeInstanceCredentials). Nothing when from has none.
func MoveCredentials(from, to string) error {
	if from == to {
		return nil
	}
	return UpdateCredentials("moved from "+from+" to "+to, func(c *Credentials) error {
		src, ok := c.Instances[from]
		if !ok {
			return nil
		}
		merged, err := MergeInstanceCredentials(c.Instances[to], src)
		if err != nil {
			return ToError("the credentials of %s can't go to %s: %w", from, to, err)
		}
		c.Instances[to] = merged
		delete(c.Instances, from)
		return nil
	})
}

// credentialsVersionOf is the version of a file of content: the hex SHA-256.
func credentialsVersionOf(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// CredentialsVersion is the version of this work folder's credentials file
// (the hex SHA-256 of its content); exists is false when there is none.
func CredentialsVersion() (version string, exists bool) {
	content, err := os.ReadFile(CredentialsPath())
	if err != nil {
		return "", false
	}
	return credentialsVersionOf(content), true
}

// ShortCredentialsVersion is a version as it is shown.
func ShortCredentialsVersion(version string) string {
	return version[:min(len(version), CredentialsVersionLength)]
}

// CredentialsSavedPath is the file that records the version of the
// credentials file a copy was last saved of (CredentialsSavedFilename).
func CredentialsSavedPath() string { return WorkPath(CredentialsSavedFilename) }

// CredentialsSavedVersion is the version a copy was last saved of ("" none).
// The record is replaced as a whole, so it is read without a lock.
func CredentialsSavedVersion() string {
	content, err := os.ReadFile(CredentialsSavedPath())
	if err != nil {
		if !os.IsNotExist(err) {
			LogDebugErr(err, "Could not read %s", CredentialsSavedFilename)
		}
		return ""
	}
	return strings.TrimSpace(string(content))
}

// credentialsSavedMu: two downloads of the dashboard may record at once.
var credentialsSavedMu sync.Mutex

// MarkCredentialsSaved records that a copy of version was saved, in its
// own private file: never in chem_orc.yml, so that it may be recorded
// while an operation holds that.
func MarkCredentialsSaved(version string, how string) error {
	credentialsSavedMu.Lock()
	defer credentialsSavedMu.Unlock()
	if DryRun() {
		LogInfo("[DRY-RUN] would record that a copy of %s (version %s) was saved", CredentialsFilename, ShortCredentialsVersion(version))
		return nil
	}
	err := WriteFileAtomic(CredentialsSavedPath(), []byte(version+"\n"), PrivateFileMode)
	if err == nil {
		hideDotFile(CredentialsSavedPath())
	}
	if err != nil {
		return ToError("could not record the saved copy of %s: %w", CredentialsFilename, err)
	}
	LogDecision("", "credentials copy").Str("choice", "saved").Str("version", ShortCredentialsVersion(version)).Str("reason", how).
		Msgf("A copy of %s (version %s) was saved: %s.", CredentialsFilename, ShortCredentialsVersion(version), how)
	return nil
}

// CredentialsUnsaved says whether the credentials file is a version no copy
// was saved of, and which.
func CredentialsUnsaved() (version string, unsaved bool) {
	version, exists := CredentialsVersion()
	return version, exists && version != CredentialsSavedVersion()
}

// CredentialsContent is this work folder's credentials file as it is, and
// its version; an error when there is none.
func CredentialsContent() (content []byte, version string, err error) {
	content, err = os.ReadFile(CredentialsPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", ToError("there is no %s yet: no instance has a remote place, an archive password or a backup key", CredentialsFilename)
	}
	if err != nil {
		return nil, "", err
	}
	return content, credentialsVersionOf(content), nil
}

// CopyCredentials writes a copy of this work folder's credentials file to
// dest, readable only by the user and never over a file that is there, and
// records its version as saved.
func CopyCredentials(dest string) (version string, err error) {
	content, version, err := CredentialsContent()
	if err != nil {
		return "", err
	}
	if DryRun() {
		LogInfo("[DRY-RUN] would write a copy of %s (version %s) to %s", CredentialsFilename, ShortCredentialsVersion(version), dest)
		return version, nil
	}
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, CredentialsFileMode)
	if err != nil {
		return "", ToError("could not write the copy %s: %w", dest, err)
	}
	if _, err = f.Write(content); err == nil {
		err = f.Sync()
	}
	if errClose := f.Close(); err == nil {
		err = errClose
	}
	if err != nil {
		_ = os.Remove(dest)
		return "", ToError("could not write the copy %s: %w", dest, err)
	}
	return version, MarkCredentialsSaved(version, "copied to "+dest)
}
