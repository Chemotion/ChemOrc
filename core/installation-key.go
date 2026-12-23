package core

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// The installation's identity: one signature key per work folder (see
// InstallationWord and the "Signatures" constants in constants.go). This file
// holds what every package needs: the key and id as chem_orc.yml has them,
// the label chemOrc puts on what it creates, and the format of the key's
// copies (InstallationFilename and the snapshot sets'
// SnapshotInstallationSuffix files). Making, checking and healing the copies
// is core's (engine/installation-check.go).

// installationConfKey is the key of name in the installation section.
func installationConfKey(name string) string { return JoinKey(InstallationWord, name) }

// InstallationIDFor is the id of a public key: the lowercase hex of the
// first InstallationIDBytes bytes of its SHA-256. The telemetry receiver
// checks install_id against exactly this.
func InstallationIDFor(pub []byte) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:InstallationIDBytes])
}

// InstallationKey is the installation's key as chem_orc.yml and every copy
// hold it. The seed is the secret; the algorithm says what key it makes,
// and must be InstallationKeyAlg.
type InstallationKey struct {
	Alg  string // its signature algorithm
	Seed string // base64 of SignatureSeedBytes
}

// Signer is the key's signer and its id, the id of its whole public key;
// an error when the key is not a valid one. The error never quotes the
// seed.
func (k InstallationKey) Signer() (*Signer, string, error) {
	raw, err := base64.StdEncoding.DecodeString(k.Seed)
	if err != nil || len(raw) != SignatureSeedBytes {
		return nil, "", ToError("not a valid installation key")
	}
	if k.Alg != InstallationKeyAlg {
		return nil, "", ToError("not a valid installation key: its algorithm is %q, not %s", k.Alg, InstallationKeyAlg)
	}
	signer, err := NewSigner(k.Alg, raw)
	if err != nil {
		return nil, "", err
	}
	return signer, InstallationIDFor(signer.pub), nil
}

// ID is the key's id, "" when it is not a valid key.
func (k InstallationKey) ID() string {
	_, id, err := k.Signer()
	if err != nil {
		return ""
	}
	return id
}

// NewInstallationKey makes a key of InstallationKeyAlg and returns it and
// its id.
func NewInstallationKey() (InstallationKey, string, error) {
	raw := make([]byte, SignatureSeedBytes)
	if _, err := rand.Read(raw); err != nil {
		return InstallationKey{}, "", err
	}
	k := InstallationKey{Alg: InstallationKeyAlg, Seed: base64.StdEncoding.EncodeToString(raw)}
	_, id, err := k.Signer()
	return k, id, err
}

// CurrentInstallationKey is the key chem_orc.yml holds; its Seed is ""
// without one.
func CurrentInstallationKey() InstallationKey {
	return InstallationKey{
		Alg:  Conf.GetString(installationConfKey("alg")),
		Seed: Conf.GetString(installationConfKey("key")),
	}
}

// InstallationID is this installation's id, "" while chem_orc.yml holds no
// valid key. It is computed from the key; the id written beside it is only
// for people reading the file.
func InstallationID() string { return CurrentInstallationKey().ID() }

// InstallationPreviousIDs are the ids this installation had before its key
// was lost and made anew: what still carries them is its own too.
func InstallationPreviousIDs() []string {
	return Conf.GetStringSlice(installationConfKey("previous_ids"))
}

// InstallationIDs are the current id and the previous ones, without
// duplicates or empty entries.
func InstallationIDs() []string {
	var ids []string
	for _, id := range append([]string{InstallationID()}, InstallationPreviousIDs()...) {
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// InstallationSection is the installation section of chem_orc.yml for a
// key, with its id beside it and the previous ids (sorted, without the
// current one or duplicates); an error when the key is not a valid one.
func InstallationSection(k InstallationKey, previous []string) (map[string]any, error) {
	_, id, err := k.Signer()
	if err != nil {
		return nil, err
	}
	prev := []string{} // written even when empty: a key left out would keep the file's old list
	for _, p := range previous {
		if p != "" && p != id && !slices.Contains(prev, p) {
			prev = append(prev, p)
		}
	}
	slices.Sort(prev)
	return map[string]any{"alg": k.Alg, "id": id, "key": k.Seed, "previous_ids": prev}, nil
}

// SetInstallation puts a key into the configuration in memory
// (InstallationSection). The caller writes chem_orc.yml.
func SetInstallation(k InstallationKey, previous []string) error {
	section, err := InstallationSection(k, previous)
	if err != nil {
		return err
	}
	Conf.Set(InstallationWord, section)
	return nil
}

// InstallationLabelValue is "<InstallationLabel>=<id>", "" without a key.
func InstallationLabelValue() string {
	if id := InstallationID(); id != "" {
		return InstallationLabel + "=" + id
	}
	return ""
}

// InstallationLabels is the label every container, volume and network
// chemOrc creates carries, as a list for a compose file; nil without a key.
func InstallationLabels() []string {
	if label := InstallationLabelValue(); label != "" {
		return []string{label}
	}
	return nil
}

// InstallationFilePath is the copy of the key in the work folder.
func InstallationFilePath() string { return WorkPath(InstallationFilename) }

// installationFile is the format of the key's copies.
type installationFile struct {
	Alg string `yaml:"alg"`
	ID  string `yaml:"id"`
	Key string `yaml:"key"`
}

// installationFileFields are the fields of a copy, as its lines start.
var installationFileFields = []string{"alg:", "id:", "key:"}

// InstallationFileLine reports whether a line belongs to a copy of the key
// (for reading a copy out of other output, such as restic's).
func InstallationFileLine(line string) bool {
	for _, field := range installationFileFields {
		if strings.HasPrefix(line, field) {
			return true
		}
	}
	return false
}

// InstallationFileContent is what a copy of the key holds.
func InstallationFileContent(k InstallationKey) ([]byte, error) {
	_, id, err := k.Signer()
	if err != nil {
		return nil, err
	}
	body, err := yaml.Marshal(installationFile{Alg: k.Alg, ID: id, Key: k.Seed})
	if err != nil {
		return nil, err
	}
	header := "# " + NameCLI + ": this installation's identity key, a copy of the `" + InstallationWord + "` section of " +
		DefaultConfigFilepath + ".\n# Keep this file private. " + NameCLI + " restores either copy from the other.\n"
	return append([]byte(header), body...), nil
}

// ParseInstallationFile reads a copy of the key: the key and its id. An
// error when it holds no valid key (a key that is Ed25519 only included), or an id
// that isn't the key's.
func ParseInstallationFile(data []byte) (k InstallationKey, id string, err error) {
	var f installationFile
	if err := yaml.Unmarshal(data, &f); err != nil {
		return k, "", ToError("not a copy of an installation key: %w", err)
	}
	k = InstallationKey{Alg: f.Alg, Seed: f.Key}
	if _, id, err = k.Signer(); err != nil {
		return InstallationKey{}, "", err
	}
	if f.ID != "" && f.ID != id {
		return InstallationKey{}, "", ToError("its id %s is not its key's (%s)", f.ID, id)
	}
	return k, id, nil
}

// ReadInstallationFile reads the copy of the key at path.
func ReadInstallationFile(path string) (k InstallationKey, id string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return k, "", err
	}
	if k, id, err = ParseInstallationFile(data); err != nil {
		return k, "", ToError("%s: %w", path, err)
	}
	return k, id, nil
}

// WriteInstallationFile writes a copy of the key to path, readable by its
// owner only. With exclusive, path must not exist yet (a snapshot set's
// copy); otherwise it is replaced.
func WriteInstallationFile(path string, k InstallationKey, exclusive bool) error {
	content, err := InstallationFileContent(k)
	if err != nil {
		return err
	}
	if exclusive {
		err = writeNewPrivateFile(path, content)
	} else {
		// the new copy is complete before it takes the old one's place
		err = WriteFileAtomic(path, content, PrivateFileMode)
	}
	if err != nil {
		return err
	}
	hideDotFile(path)
	return nil
}

// writeNewPrivateFile creates path, which must not exist (the check and the
// creation are one step), private to its owner before anything is in it.
func writeNewPrivateFile(path string, content []byte) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, PrivateFileMode)
	if err != nil {
		return err
	}
	defer func() {
		if errClose := f.Close(); err == nil {
			err = errClose
		}
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	if err = f.Chmod(PrivateFileMode); err != nil { // whatever the umask took
		return err
	}
	_, err = f.Write(content)
	return err
}
