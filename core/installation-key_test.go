package core

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestInstallationIDIsTheTelemetryContract: the id is the lowercase hex of
// the first 16 bytes of the public key's SHA-256, which the telemetry
// receiver checks; it must never change. A new key is a hybrid, its public
// key the ML-DSA-44 and Ed25519 keys concatenated.
func TestInstallationIDIsTheTelemetryContract(t *testing.T) {
	key, id, err := NewInstallationKey()
	if err != nil {
		t.Fatal(err)
	}
	if key.Alg != SignatureAlgMLDSA44Ed25519 {
		t.Errorf("a new key is %q, want %s", key.Alg, SignatureAlgMLDSA44Ed25519)
	}
	signer, id2, err := key.Signer()
	if err != nil || id2 != id || key.ID() != id {
		t.Fatalf("Signer = %q, %v; want %q", id2, err, id)
	}
	sum := sha256.Sum256(signer.PublicKey())
	if want := hex.EncodeToString(sum[:16]); id != want || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(id) {
		t.Errorf("id = %q, want %q", id, want)
	}
	for _, bad := range []InstallationKey{
		{Seed: ""}, {Seed: "not base64!"}, {Seed: "c2hvcnQ="},
		{Alg: "rsa", Seed: key.Seed},
		{Alg: SignatureAlgEd25519, Seed: key.Seed}, // Ed25519 only
		{Seed: key.Seed},                           // no algorithm named
		{Alg: SignatureAlgMLDSA44, Seed: key.Seed}, // a component alone
	} {
		if _, _, err := bad.Signer(); err == nil || bad.ID() != "" {
			t.Errorf("%q was taken as a key", bad.Alg)
		} else if bad.Seed != "" && strings.Contains(err.Error(), bad.Seed) {
			t.Errorf("the error quotes the seed: %v", err)
		}
	}
}

func TestSetInstallationKeepsIDBesideKeyAndPreviousIDs(t *testing.T) {
	coreTestFixture(t)
	if InstallationID() != "" || InstallationLabels() != nil {
		t.Fatalf("no key yet, but id %q", InstallationID())
	}
	seed, id, _ := NewInstallationKey()
	if err := SetInstallation(seed, []string{"bbb", id, "aaa", "bbb", ""}); err != nil {
		t.Fatal(err)
	}
	if InstallationID() != id || Conf.GetString("installation.id") != id {
		t.Errorf("id = %q / %q, want %q", InstallationID(), Conf.GetString("installation.id"), id)
	}
	if got := InstallationPreviousIDs(); !slices.Equal(got, []string{"aaa", "bbb"}) {
		t.Errorf("previous ids = %v", got)
	}
	if got := InstallationIDs(); !slices.Equal(got, []string{id, "aaa", "bbb"}) {
		t.Errorf("ids = %v", got)
	}
	if got := InstallationLabels(); !slices.Equal(got, []string{InstallationLabel + "=" + id}) {
		t.Errorf("labels = %v", got)
	}
	if err := SetInstallation(InstallationKey{Seed: "bad"}, nil); err == nil {
		t.Error("SetInstallation took a bad seed")
	}

	// written and read back, the schema accepts it and the values stay
	Conf.SetConfigFile(WorkPath(DefaultConfigFilepath))
	Conf.Set("version", VersionConfig)
	if err := WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	if err := ValidateConfig(Conf.ConfigFileUsed()); err != nil {
		t.Fatalf("the schema refuses the installation section: %v", err)
	}
	Conf = NewSafeViper()
	Conf.SetConfigFile(WorkPath(DefaultConfigFilepath))
	if err := Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	if InstallationID() != id || !slices.Equal(InstallationPreviousIDs(), []string{"aaa", "bbb"}) || CurrentInstallationKey() != seed {
		t.Errorf("read back: id %q, previous %v", InstallationID(), InstallationPreviousIDs())
	}
	if Conf.GetString("installation.alg") != InstallationKeyAlg {
		t.Errorf("a new key's section: %v", Conf.GetStringMap("installation"))
	}
	for k := range Conf.GetStringMap("installation") {
		if !slices.Contains([]string{"alg", "id", "key", "previous_ids"}, k) {
			t.Errorf("the section has %q", k)
		}
	}
	// an empty list replaces the old one
	if err := SetInstallation(seed, nil); err != nil {
		t.Fatal(err)
	}
	if len(InstallationPreviousIDs()) != 0 {
		t.Errorf("previous ids not cleared: %v", InstallationPreviousIDs())
	}
}

func TestInstallationFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, InstallationFilename)
	seed, id, _ := NewInstallationKey()
	if err := WriteInstallationFile(path, seed, true); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v; want 0600", info.Mode().Perm(), err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "id: "+id) || !strings.Contains(string(data), "alg: "+InstallationKeyAlg) {
		t.Errorf("the file should name the id and the algorithm:\n%s", data)
	}
	gotSeed, gotID, err := ReadInstallationFile(path)
	if err != nil || gotSeed != seed || gotID != id {
		t.Fatalf("ReadInstallationFile = %q, %q, %v", gotSeed, gotID, err)
	}
	if err := WriteInstallationFile(path, seed, true); err == nil {
		t.Error("an exclusive write replaced an existing copy")
	}
	other, _, _ := NewInstallationKey()
	if err := WriteInstallationFile(path, other, false); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := ReadInstallationFile(path); s != other {
		t.Error("a plain write did not replace the copy")
	}

	alg := "alg: " + InstallationKeyAlg + "\n"
	for name, content := range map[string]string{
		"no key":      "id: abc\n",
		"bad key":     "key: nope\n",
		"wrong id":    alg + "id: 0000\nkey: " + seed.Seed + "\n",
		"not yaml":    "\t: [",
		"empty":       "",
		"truncated":   alg + "key: " + seed.Seed[:10] + "\n",
		"unknown alg": "alg: rsa\nkey: " + seed.Seed + "\n",
		// the hybrid's id read as an Ed25519 key's: the id doesn't match
		"alg dropped": "id: " + id + "\nkey: " + seed.Seed + "\n",
	} {
		if _, _, err := ParseInstallationFile([]byte(content)); err == nil {
			t.Errorf("%s: a damaged copy was taken", name)
		}
	}
	if s, i, err := ParseInstallationFile([]byte(alg + "key: " + seed.Seed + "\n")); err != nil || s != seed || i != id {
		t.Errorf("a copy without the id line: %v %q %v", s.Alg, i, err)
	}
	// an Ed25519-only copy, with or without its alg line, is no valid key
	for _, content := range []string{"id: x\nkey: " + seed.Seed + "\n", "alg: ed25519\nkey: " + seed.Seed + "\n"} {
		if _, _, err := ParseInstallationFile([]byte(content)); err == nil {
			t.Errorf("an Ed25519-only copy was taken: %q", content)
		}
	}
	if _, err := InstallationFileContent(InstallationKey{Alg: SignatureAlgEd25519, Seed: seed.Seed}); err == nil {
		t.Error("an Ed25519-only key was written as a copy")
	}
	for _, line := range []string{"alg: x", "id: x", "key: x"} {
		if !InstallationFileLine(line) {
			t.Errorf("%q is not taken as a line of a copy", line)
		}
	}
	if InstallationFileLine("Unable to find image") {
		t.Error("docker's line taken as a line of a copy")
	}
}

// Replacing a copy puts a new file in its place: the old content stays whole
// wherever else it is linked, and is never seen half written.
func TestWriteInstallationFileReplacesTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, InstallationFilename)
	old, _, _ := NewInstallationKey()
	if err := WriteInstallationFile(path, old, true); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(dir, "kept")
	if err := os.Link(path, kept); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	fresh, _, _ := NewInstallationKey()
	if err := WriteInstallationFile(path, fresh, false); err != nil {
		t.Fatal(err)
	}
	if s, _, err := ReadInstallationFile(kept); err != nil || s != old {
		t.Errorf("the old file was rewritten in place: %q, %v", s, err)
	}
	if s, _, _ := ReadInstallationFile(path); s != fresh {
		t.Error("the copy was not replaced")
	}
}
