package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
)

func TestSnapshotsPlaceSetShowBothLocal(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	creds := archCreds(t)
	const loc = "s3:https://s3.example.org/bucket/testinst-snapshots"

	out, err := runArch(t, true, "instance", "settings", "backups", "snapshots", "set", "-n", "testinst", "--location", loc, "--storage-logins-file", creds, "--keep-local")
	if err != nil {
		t.Fatalf("set: %v\n%s", err, out)
	}
	noSecretsLeaked(t, out, archSecretKey, archAccessID)
	p, _ := backup.PlaceOf("testinst", core.BackupKindSnapshot)
	if p.Location != loc || !p.Local {
		t.Fatalf("snapshot place: %+v", p)
	}
	if a, _ := backup.PlaceOf("testinst", core.BackupKindArchive); a.Location != "" {
		t.Errorf("the archives moved too: %+v", a)
	}

	out, err = runArch(t, false, "instance", "settings", "backups", "snapshots", "show", "-n", "testinst")
	if err != nil || !strings.Contains(out, "on this computer") || !strings.Contains(out, loc) {
		t.Errorf("show, both: %v\n%s", err, out)
	}

	if _, err = runArch(t, true, "instance", "settings", "backups", "snapshots", "remote-only", "-n", "testinst"); err != nil {
		t.Fatal(err)
	}
	if p, _ = backup.PlaceOf("testinst", core.BackupKindSnapshot); p.Local {
		t.Errorf("still kept here: %+v", p)
	}
	out, _ = runArch(t, false, "instance", "settings", "backups", "snapshots", "show", "-n", "testinst")
	if !strings.Contains(out, "kept only at") {
		t.Errorf("show, only there:\n%s", out)
	}
	// set again keeps the choice
	if _, err = runArch(t, true, "instance", "settings", "backups", "snapshots", "set", "-n", "testinst", "--location", loc, "--storage-logins-file", creds, "--archive-password-file", archFile(t, "pw", f.password, 0o600)); err != nil {
		t.Fatal(err)
	}
	if p, _ = backup.PlaceOf("testinst", core.BackupKindSnapshot); p.Local {
		t.Errorf("set again changed the choice: %+v", p)
	}
	if _, err = runArch(t, true, "instance", "settings", "backups", "snapshots", "both", "-n", "testinst"); err != nil {
		t.Fatal(err)
	}
	if p, _ = backup.PlaceOf("testinst", core.BackupKindSnapshot); !p.Local {
		t.Errorf("not kept here: %+v", p)
	}

	if _, err = runArch(t, true, "instance", "settings", "backups", "snapshots", "local", "-n", "testinst"); err != nil {
		t.Fatal(err)
	}
	if p, _ = backup.PlaceOf("testinst", core.BackupKindSnapshot); p.Location != "" {
		t.Errorf("still at %s", p.Location)
	}
	if _, err = runArch(t, true, "instance", "settings", "backups", "snapshots", "both", "-n", "testinst"); err == nil {
		t.Error("both without a place was accepted")
	}
}

func TestPlaceCommandsChangeNothingInADryRun(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false) })
	if _, err := runArch(t, true, "instance", "settings", "backups", "snapshots", "set", "-n", "testinst", "--location", archLocation, "--storage-logins-file", archCreds(t), "--keep-local"); err != nil {
		t.Fatal(err)
	}
	if p, _ := backup.PlaceOf("testinst", core.BackupKindSnapshot); p.Location != "" || f.wrote() {
		t.Errorf("a dry run stored or wrote something: %+v %v", p, f.calls)
	}
}

// Kept only at the remote place, the backups there are the only copies:
// `local` says so and that their logins stay in the credentials file under
// a kept key, which forget drops, and quiet mode needs --force for it. The
// logins are kept, and the run names the key.
func TestPlaceLocalWarnsWhenKeptOnlyThere(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	const loc = "s3:https://s3.example.org/bucket/testinst-snapshots"
	if _, err := runArch(t, true, "instance", "settings", "backups", "snapshots", "set", "-n", "testinst", "--location", loc, "--storage-logins-file", archCreds(t)); err != nil {
		t.Fatal(err)
	}
	var questions []string
	prompter = &recordingPrompter{asked: &questions, answers: []bool{false}}
	if _, err := runArch(t, false, "instance", "settings", "backups", "snapshots", "local", "-n", "testinst"); err != nil {
		t.Fatal(err)
	}
	asked := strings.Join(questions, "\n")
	if !strings.Contains(asked, "only copies") || !strings.Contains(asked, "logins that reach them stay") || !strings.Contains(asked, "credentials forget") {
		t.Errorf("the question: %q", asked)
	}
	if p, _ := backup.PlaceOf("testinst", core.BackupKindSnapshot); p.Location != loc {
		t.Fatalf("declined, yet at %q", p.Location)
	}
	if _, err := runArch(t, true, "instance", "settings", "backups", "snapshots", "local", "-n", "testinst"); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("quiet without --force: %v", err)
	}
	if p, _ := backup.PlaceOf("testinst", core.BackupKindSnapshot); p.Location != loc {
		t.Fatalf("quiet without --force, yet at %q", p.Location)
	}
	prompter = &recordingPrompter{asked: &questions, answers: []bool{true}}
	out, err := runArch(t, false, "instance", "settings", "backups", "snapshots", "local", "-n", "testinst")
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := backup.PlaceOf("testinst", core.BackupKindSnapshot); p.Location != "" {
		t.Errorf("confirmed, still at %q", p.Location)
	}
	kept, _ := core.KeptCredentials()
	if len(kept) != 1 || len(kept[0].Places) != 1 || kept[0].Places[0].Location != loc {
		t.Fatalf("the logins were not kept: %+v", kept)
	}
	if !strings.Contains(out, "credentials forget "+kept[0].Key) {
		t.Errorf("the run does not name the kept key: %q", out)
	}
}

// Quiet mode with --force goes back to this computer and keeps the logins.
func TestPlaceLocalForcedKeepsTheLogins(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	const loc = "s3:https://s3.example.org/bucket/testinst-snapshots"
	if _, err := runArch(t, true, "instance", "settings", "backups", "snapshots", "set", "-n", "testinst", "--location", loc, "--storage-logins-file", archCreds(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := runArch(t, true, "instance", "settings", "backups", "snapshots", "local", "-n", "testinst", "--force"); err != nil {
		t.Fatal(err)
	}
	if p, _ := backup.PlaceOf("testinst", core.BackupKindSnapshot); p.Location != "" {
		t.Errorf("--force, still at %q", p.Location)
	}
	if kept, _ := core.KeptCredentials(); len(kept) != 1 {
		t.Errorf("the logins were not kept: %+v", kept)
	}
}
