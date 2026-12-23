package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// After a command that changed the credentials file the user is told to
// keep a copy, with the command that writes one; status, copy and
// acknowledge look after it.
func TestCredentialsCopyAndNotice(t *testing.T) {
	archSetup(t)
	t.Cleanup(core.ResetCredentialsChangedForTest)
	out, err := runArch(t, false, "system", "maintain", "credentials", "status")
	if err != nil || !strings.Contains(out, "no "+core.CredentialsPath()+" yet") && !strings.Contains(out, "There is no") {
		t.Fatalf("status without a file: %v\n%s", err, out)
	}

	coretest.SetArchivePassword(t, "testinst-12345", "pass-never-shown")
	out, err = runArch(t, false, "system", "maintain", "credentials", "status")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "testinst-12345") || !strings.Contains(out, "No copy of this version") || !strings.Contains(out, "system maintain credentials copy --output") {
		t.Errorf("status of an unsaved file:\n%s", out)
	}
	if !strings.Contains(out, core.CredentialsPath()+" changed") {
		t.Errorf("no notice after a change:\n%s", out)
	}
	if strings.Contains(out, "pass-never-shown") {
		t.Error("status shows the password")
	}

	// quiet: copy needs --output
	if _, err = runArch(t, true, "system", "maintain", "credentials", "copy"); err == nil || !strings.Contains(err.Error(), "--output") {
		t.Errorf("quiet copy without --output: %v", err)
	}
	dest := filepath.Join(t.TempDir(), "copy")
	if out, err = runArch(t, false, "system", "maintain", "credentials", "copy", "--output", dest); err != nil {
		t.Fatalf("copy: %v\n%s", err, out)
	}
	want, _ := os.ReadFile(core.CredentialsPath())
	if got, _ := os.ReadFile(dest); !bytes.Equal(got, want) {
		t.Error("the copy differs")
	}
	if strings.Contains(out, core.CredentialsPath()+" changed") {
		t.Errorf("a notice although a copy was saved:\n%s", out)
	}
	if out, _ = runArch(t, false, "system", "maintain", "credentials", "status"); !strings.Contains(out, "A copy of this version was saved") {
		t.Errorf("status after the copy:\n%s", out)
	}

	// a change makes it unsaved again; acknowledge ends that
	coretest.SetArchivePassword(t, "testinst-12345", "another-pass")
	if _, unsaved := core.CredentialsUnsaved(); !unsaved {
		t.Fatal("a change kept the file saved")
	}
	if out, err = runArch(t, true, "system", "maintain", "credentials", "acknowledge"); err != nil {
		t.Fatalf("quiet acknowledge: %v\n%s", err, out)
	}
	if _, unsaved := core.CredentialsUnsaved(); unsaved {
		t.Error("still unsaved after acknowledge")
	}
}

// keptEntries puts two removed instances' entries into the credentials
// file, besides the live instance's.
func keptEntries(t *testing.T) (withPlace, plain string) {
	t.Helper()
	coretest.SetArchivePassword(t, "testinst-12345", "live-pass")
	withPlace, plain = "gone-1111.removed-20261215-101112", "gone-2222.removed-20261216-080000"
	if err := core.UpdateInstanceCredentials(withPlace, "test", func(e *core.InstanceCredentials) error {
		e.ArchivePassword = "restic-secret"
		e.Places = map[string]core.CredentialsPlace{core.BackupKindArchive: {Location: "s3:https://s3.example.org/bucket/gone", Variables: map[string]string{"AWS_SECRET_ACCESS_KEY": "aws-secret"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	coretest.SetArchivePassword(t, plain, "plain-secret")
	core.ResetCredentialsChangedForTest()
	return withPlace, plain
}

func credentialsHave(t *testing.T, key string) bool {
	t.Helper()
	c, err := core.ReadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	_, ok := c.Instances[key]
	return ok
}

// forget drops what a removal kept: by key, or chosen from the list; it
// asks first, shows no secret and leaves an instance's entry alone.
func TestCredentialsForget(t *testing.T) {
	archSetup(t)
	t.Cleanup(core.ResetCredentialsChangedForTest)
	withPlace, plain := keptEntries(t)

	// the choice shows key, kind of place, host and bucket, stamp; no secret
	var shown []string
	prompter = stubPrompter{selectFn: func(options []string) string { shown = options; return options[0] }, confirmFn: func() bool { return false }}
	orig := prompter
	t.Cleanup(func() { prompter = orig })
	if out, err := runArch(t, false, "system", "maintain", "credentials", "forget"); err != nil {
		t.Fatalf("declined: %v\n%s", err, out)
	}
	text := strings.Join(shown, "\n")
	for _, want := range []string{withPlace, plain, "s3.example.org/bucket/gone", "2026-12-15 10:11:12"} {
		if !strings.Contains(text, want) {
			t.Errorf("the list lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "testinst-12345") || strings.Contains(text, "secret") {
		t.Errorf("the list shows an instance's entry or a secret:\n%s", text)
	}
	if !credentialsHave(t, withPlace) || !credentialsHave(t, plain) {
		t.Fatal("declining dropped an entry")
	}

	// chosen and confirmed: dropped, with a warning and the copy notice
	prompter = stubPrompter{selectFn: func(options []string) string {
		for _, o := range options {
			if strings.HasPrefix(o, withPlace) {
				return o
			}
		}
		return core.ColoredExit
	}, confirmFn: func() bool { return true }}
	out, err := runArch(t, false, "system", "maintain", "credentials", "forget")
	if err != nil {
		t.Fatalf("forget: %v\n%s", err, out)
	}
	if credentialsHave(t, withPlace) || !credentialsHave(t, plain) || !credentialsHave(t, "testinst-12345") {
		t.Errorf("wrong entries left:\n%s", out)
	}
	if !strings.Contains(out, withPlace) || !strings.Contains(out, core.CredentialsPath()+" changed") {
		t.Errorf("no word of what was dropped or no copy notice:\n%s", out)
	}
	core.ResetCredentialsChangedForTest()

	// by key: an instance's entry is refused, and so is an unknown key
	if _, err := runArch(t, false, "system", "maintain", "credentials", "forget", "testinst-12345"); err == nil || !strings.Contains(err.Error(), "instance") {
		t.Errorf("an instance's entry: %v", err)
	}
	if _, err := runArch(t, false, "system", "maintain", "credentials", "forget", "nothing-here"); err == nil {
		t.Error("an unknown key was accepted")
	}

	// quiet: needs the key and --force
	if _, err := runArch(t, true, "system", "maintain", "credentials", "forget"); err == nil || !strings.Contains(err.Error(), "key") {
		t.Errorf("quiet without a key: %v", err)
	}
	if _, err := runArch(t, true, "system", "maintain", "credentials", "forget", plain); err == nil || !strings.Contains(err.Error(), "--force") || !credentialsHave(t, plain) {
		t.Errorf("quiet without --force: %v", err)
	}
	if out, err := runArch(t, true, "system", "maintain", "credentials", "forget", plain, "--force"); err != nil || credentialsHave(t, plain) {
		t.Errorf("quiet with --force: %v\n%s", err, out)
	}
	if out, err := runArch(t, false, "system", "maintain", "credentials", "forget"); err != nil || !strings.Contains(out, "nothing to forget") {
		t.Errorf("nothing kept: %v\n%s", err, out)
	}
}

// An entry whose backups are kept in a folder here is refused.
func TestCredentialsForgetRefusesKeptBackups(t *testing.T) {
	archSetup(t)
	t.Cleanup(core.ResetCredentialsChangedForTest)
	withPlace, _ := keptEntries(t)
	if err := os.MkdirAll(core.WorkPath(core.InstancesWord, withPlace, core.InstanceArchiveFolder), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := runArch(t, false, "system", "maintain", "credentials", "forget", withPlace, "--force"); err == nil || !strings.Contains(err.Error(), "folder") || !credentialsHave(t, withPlace) {
		t.Errorf("an entry of kept backups: %v", err)
	}
}
