package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
)

const (
	archOldPass   = "OLD-ARCHIVE-PASS-9"
	archSecretKey = "SECRET-KEY-VALUE-1234"
	archAccessID  = "ACCESS-ID-VALUE-5678"
	archKeyText   = "-----BEGIN KEY-----\nPRIVATE-KEY-BODY\n-----END KEY-----\n"
	archLocation  = "s3:https://s3.example.org/bucket/testinst"
	archOneSnap   = `[{"id":"abcdef0123456789","time":"2026-01-02T10:00:00Z","paths":["/archive"],"hostname":"chemorc-%s"}]`
)

// archStorage plays the storage behind a location: what restic calls find
// there, and which calls were made.
type archStorage struct {
	password  string // "" = no repository yet
	snapshots string
	calls     []string
}

func (f *archStorage) install(t *testing.T) {
	t.Helper()
	orig := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = orig })
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if !strings.Contains(strings.Join(args, " "), core.ImageRestic) {
			return orig(dir, stdin, name, args...)
		}
		given := ""
		for _, a := range args {
			if path, ok := strings.CutSuffix(a, ":"+core.ResticPasswordMount+":ro"); ok {
				b, _ := os.ReadFile(path)
				given = strings.TrimSpace(string(b))
			}
		}
		line := strings.Join(args, " ")
		f.calls = append(f.calls, line)
		switch {
		case strings.HasSuffix(line, " init"):
			f.password, f.snapshots = given, "[]"
			return nil, nil
		case f.password == "":
			return []byte(`{"message_type":"exit_error","code":10,"message":"Fatal: repository does not exist"}`), errors.New("exit status 10")
		case given != f.password:
			return []byte(`{"message_type":"exit_error","code":12,"message":"Fatal: wrong password or no key found"}`), errors.New("exit status 12")
		}
		return []byte(f.snapshots), nil
	}
}

func (f *archStorage) wrote() bool {
	for _, c := range f.calls {
		if strings.HasSuffix(c, " init") || strings.Contains(c, " backup ") || strings.Contains(c, " forget ") {
			return true
		}
	}
	return false
}

// runArch runs a command and returns what it printed (the log file's
// content is added: it must not hold more than the output).
func runArch(t *testing.T, quiet bool, args ...string) (string, error) {
	t.Helper()
	resetCommandFlagsRecursively(rootCmd)
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), quiet)
	var err error
	out := captureOutput(func() {
		rootCmd.SetArgs(args)
		err = Execute()
	})
	resetCommandFlagsRecursively(rootCmd)
	return out, err
}

func archFile(t *testing.T, name, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func archCreds(t *testing.T) string {
	return archFile(t, "s3.env", "# the logins\n\nAWS_ACCESS_KEY_ID="+archAccessID+"\nAWS_SECRET_ACCESS_KEY="+archSecretKey+"\n", 0o600)
}

// noSecretsLeaked fails when a secret is in the output or in the log.
func noSecretsLeaked(t *testing.T, out string, secrets ...string) {
	t.Helper()
	log, _ := os.ReadFile(core.LogFilename)
	for _, s := range secrets {
		if strings.Contains(out, s) {
			t.Errorf("%q is in the output", s)
		}
		if strings.Contains(string(log), s) {
			t.Errorf("%q is in %s", s, core.LogFilename)
		}
	}
}

func archSetup(t *testing.T) {
	t.Helper()
	t.Cleanup(testSetup(t))
	t.Cleanup(backup.ResetKeyringForTest)
}

func TestArchivesQuietSetShowTestLocal(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	creds := archCreds(t)

	if _, err := runArch(t, true, "instance", "settings", "archives", "set", "-n", "testinst"); err == nil || !strings.Contains(err.Error(), "--location") {
		t.Fatalf("without --location: %v", err)
	}
	if _, err := runArch(t, true, "instance", "settings", "archives", "set", "-n", "testinst", "--location", archLocation); err == nil || !strings.Contains(err.Error(), "--credentials-file") || !strings.Contains(err.Error(), "AWS_ACCESS_KEY_ID") {
		t.Fatalf("without the logins: %v", err)
	}
	if p, _ := backup.ArchivePlaceOf("testinst"); p.Location != "" || f.wrote() {
		t.Fatalf("something was stored or written after refusals: %+v %v", p, f.calls)
	}

	// test changes nothing, here or there
	out, err := runArch(t, true, "instance", "settings", "archives", "test", "-n", "testinst", "--location", archLocation, "--credentials-file", creds)
	if err != nil {
		t.Fatalf("test: %v", err)
	}
	if p, _ := backup.ArchivePlaceOf("testinst"); p.Location != "" || f.wrote() {
		t.Errorf("test changed something: %+v %v", p, f.calls)
	}
	noSecretsLeaked(t, out, archSecretKey, archAccessID)

	out, err = runArch(t, true, "instance", "settings", "archives", "set", "-n", "testinst", "--location", archLocation, "--credentials-file", creds)
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	noSecretsLeaked(t, out, archSecretKey, archAccessID)
	p, _ := backup.ArchivePlaceOf("testinst")
	if p.Location != archLocation || len(p.Set) != 2 {
		t.Fatalf("place: %+v", p)
	}
	if !f.wrote() || f.password == "" {
		t.Errorf("no repository was made: %v", f.calls)
	}

	// show: names, never values
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	out, err = runArch(t, false, "instance", "settings", "archives", "show", "-n", "testinst")
	if err != nil || !strings.Contains(out, archLocation) || !strings.Contains(out, "AWS_SECRET_ACCESS_KEY") {
		t.Errorf("show: %v\n%s", err, out)
	}
	noSecretsLeaked(t, out, archSecretKey, archAccessID)

	// test without input flags tries the stored place with the stored logins
	n := len(f.calls)
	if _, err = runArch(t, false, "instance", "settings", "archives", "test", "-n", "testinst"); err != nil || len(f.calls) == n {
		t.Fatalf("test of the stored place: %v %v", err, f.calls[n:])
	}

	// local
	prompter = stubPrompter{confirmFn: func() bool { return true }}
	out, err = runArch(t, false, "instance", "settings", "archives", "local", "-n", "testinst")
	if err != nil || !strings.Contains(out, "no longer lists or prunes") {
		t.Errorf("local: %v\n%s", err, out)
	}
	if p, _ = backup.ArchivePlaceOf("testinst"); p.Location != "" {
		t.Errorf("still at %s", p.Location)
	}
	out, _ = runArch(t, false, "instance", "settings", "archives", "show", "-n", "testinst")
	if !strings.Contains(out, "kept in its folder") {
		t.Errorf("show after local:\n%s", out)
	}
}

func TestArchivesLocalAsksAndCanBeDeclined(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	if _, err := runArch(t, true, "instance", "settings", "archives", "set", "-n", "testinst", "--location", archLocation, "--credentials-file", archCreds(t)); err != nil {
		t.Fatal(err)
	}
	prompter = stubPrompter{confirmFn: func() bool { return false }}
	if _, err := runArch(t, false, "instance", "settings", "archives", "local", "-n", "testinst"); err != nil {
		t.Fatal(err)
	}
	if p, _ := backup.ArchivePlaceOf("testinst"); p.Location != archLocation {
		t.Errorf("declined, yet at %q", p.Location)
	}
}

func TestArchivesInteractiveSetHidesSecrets(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "debug"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "debug"), false) })

	var selected []string
	var strings_, hidden []string
	// string prompts, in order: the location, the access key, the region
	answers := []string{archLocation, archAccessID, ""}
	prompter = stubPrompter{
		selectFn:   func(options []string) string { selected = options; return options[0] },
		stringFn:   func() string { a := answers[0]; answers = answers[1:]; strings_ = append(strings_, a); return a },
		passwordFn: func() string { hidden = append(hidden, archSecretKey); return archSecretKey },
	}
	out, err := runArch(t, false, "instance", "settings", "archives", "set", "-n", "testinst")
	if err != nil {
		t.Fatalf("set: %v\n%s", err, out)
	}
	if len(selected) != len(core.ArchiveBackends) || len(hidden) != 1 || len(strings_) != 3 {
		t.Errorf("prompts: %d storages, %d hidden, %v", len(selected), len(hidden), strings_)
	}
	if p, _ := backup.ArchivePlaceOf("testinst"); p.Location != archLocation || len(p.Set) != 2 {
		t.Errorf("place: %+v", p)
	}
	for _, want := range []string{"stay in the instance's folder", "archive password"} {
		if !strings.Contains(out, want) {
			t.Errorf("the closing notes lack %q:\n%s", want, out)
		}
	}
	noSecretsLeaked(t, out, archSecretKey, archAccessID)
	if log, _ := os.ReadFile(core.LogFilename); !strings.Contains(string(log), "archive location") {
		t.Errorf("the log has no entry of the action (so the check above proves nothing)")
	}
}

// The answers to the prompts for logins are kept out of the debug log.
func TestStorageLoginAnswersStayOutOfTheLog(t *testing.T) {
	if !unloggedAnswer(storageLoginPrompt + "Access key (AWS_ACCESS_KEY_ID):") {
		t.Error("a login answer would be logged")
	}
	if unloggedAnswer("Please name the instance") {
		t.Error("every answer is hidden")
	}
}

func TestArchivesTakeOver(t *testing.T) {
	archSetup(t)
	f := &archStorage{password: archOldPass, snapshots: fmt.Sprintf(archOneSnap, "other-1234")}
	f.install(t)
	creds := archCreds(t)
	pw := archFile(t, "pw.txt", archOldPass+"\nsecond line\n", 0o600)
	args := []string{"instance", "settings", "archives", "set", "-n", "testinst", "--location", archLocation, "--credentials-file", creds, "--archive-password-file", pw}

	if _, err := runArch(t, true, "instance", "settings", "archives", "test", "-n", "testinst", "--location", archLocation, "--credentials-file", creds); !errors.Is(err, backup.ErrArchivePassword) {
		t.Fatalf("quiet test without the password: %v", err)
	}
	if _, err := runArch(t, true, args...); !errors.Is(err, backup.ErrArchivesOfOthers) || !strings.Contains(err.Error(), "--take-over") {
		t.Fatalf("quiet without --take-over: %v", err)
	}
	if p, _ := backup.ArchivePlaceOf("testinst"); p.Location != "" {
		t.Fatal("stored although refused")
	}
	prompter = stubPrompter{confirmFn: func() bool { return false }}
	if _, err := runArch(t, false, args...); err != nil {
		t.Fatalf("declined: %v", err)
	}
	if p, _ := backup.ArchivePlaceOf("testinst"); p.Location != "" {
		t.Fatal("stored although declined")
	}
	if _, err := runArch(t, true, append(args, "--take-over")...); err != nil {
		t.Fatalf("with --take-over: %v", err)
	}
	if p, _ := backup.ArchivePlaceOf("testinst"); p.Location != archLocation {
		t.Fatalf("not stored: %+v", p)
	}
	if backup.ArchivePassword("testinst") != archOldPass {
		t.Errorf("the archive password is not the one of the archives")
	}
}

func TestArchivesAsksForThePasswordOfExistingArchives(t *testing.T) {
	archSetup(t)
	f := &archStorage{password: archOldPass, snapshots: fmt.Sprintf(archOneSnap, "testinst-123")}
	f.install(t)
	asked := 0
	prompter = stubPrompter{passwordFn: func() string { asked++; return archOldPass }, confirmFn: func() bool { return true }}
	out, err := runArch(t, false, "instance", "settings", "archives", "set", "-n", "testinst", "--location", archLocation, "--credentials-file", archCreds(t))
	if err != nil || asked != 1 {
		t.Fatalf("asked %d times: %v\n%s", asked, err, out)
	}
	noSecretsLeaked(t, out, archOldPass, archSecretKey)
}

func TestArchivesKeyFileAndFileChecks(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	sftp := "sftp://backup@server.example.org:22//backups/testinst"
	if _, err := runArch(t, true, "instance", "settings", "archives", "set", "-n", "testinst", "--location", sftp); err == nil || !strings.Contains(err.Error(), "--storage-key-file") {
		t.Fatalf("without a key file: %v", err)
	}
	key := archFile(t, "key", archKeyText, 0o644) // readable by others: warned, used
	out, err := runArch(t, true, "instance", "settings", "archives", "set", "-n", "testinst", "--location", sftp, "--storage-key-file", key)
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	if !strings.Contains(out, "can be read by other users") {
		t.Errorf("no warning for a readable key file:\n%s", out)
	}
	if p, _ := backup.ArchivePlaceOf("testinst"); !p.HasKeyFile {
		t.Errorf("the key file is not stored: %+v", p)
	}
	noSecretsLeaked(t, out, "PRIVATE-KEY-BODY")
	// the content is stored, not the path
	stored, _ := os.ReadFile(filepath.Join(core.InstanceArchiveDir(core.GetInternalName("testinst")), core.ArchiveLocationFilename))
	if !strings.Contains(string(stored), "PRIVATE-KEY-BODY") || strings.Contains(string(stored), key) {
		t.Errorf("stored: %s", stored)
	}
	// a bad line names its number, never its content
	bad := archFile(t, "bad.env", "AWS_ACCESS_KEY_ID=x\nTHISISSECRET\n", 0o600)
	if _, err := runArch(t, true, "instance", "settings", "archives", "test", "-n", "testinst", "--location", archLocation, "--credentials-file", bad); err == nil || !strings.Contains(err.Error(), "line 2") || strings.Contains(err.Error(), "THISISSECRET") {
		t.Errorf("bad credentials file: %v", err)
	}
	if _, err := runArch(t, true, "instance", "settings", "archives", "test", "-n", "testinst", "--location", archLocation, "--credentials-file", "/no/such/file"); err == nil {
		t.Error("a missing credentials file was accepted")
	}
}

func TestArchivesRecoveryAtALocation(t *testing.T) {
	archSetup(t)
	origAt, origPrepare, origRecover := recoverySourcesAt, prepareRecovery, recoverInstance
	t.Cleanup(func() { recoverySourcesAt, prepareRecovery, recoverInstance = origAt, origPrepare, origRecover })
	var gotLocation backup.ArchiveLocation
	var gotPassword string
	recoverySourcesAt = func(l backup.ArchiveLocation, password string) ([]engine.RecoverySource, error) {
		gotLocation, gotPassword = l, password
		return []engine.RecoverySource{{GivenName: "main", Internal: "main-1a2b3c4d", ArchiveLocation: l.Location, ArchiveDir: "/x/archive", HasArchivePassword: true}}, nil
	}
	prepareRecovery = func(s engine.RecoverySource, stamp string) (engine.PreparedRecovery, error) {
		return engine.PreparedRecovery{Source: s, From: "archive abcdef01"}, nil
	}
	var opts engine.RecoverOptions
	recoverInstance = func(p engine.PreparedRecovery, o engine.RecoverOptions) (engine.RecoverResult, error) {
		opts = o
		return engine.RecoverResult{GivenName: p.Source.GivenName, From: p.From, Address: "http://localhost:4000", BackupsCopied: o.CopyBackups}, nil
	}
	pw := archFile(t, "pw.txt", archOldPass+"\n", 0o600)
	base := []string{"instance", "new", "from-backup", "--archive-location", archLocation, "--credentials-file", archCreds(t), "--archive-password-file", pw}

	if _, err := runArch(t, true, append(base, "--instances", "main")...); err == nil || !strings.Contains(err.Error(), "--copy-backups or --leave-backups") {
		t.Fatalf("quiet without the answer: %v", err)
	}
	if _, err := runArch(t, true, "instance", "new", "from-backup", "--archive-location", archLocation, "--credentials-file", archCreds(t), "--instances", "main"); err == nil || !strings.Contains(err.Error(), "--archive-password-file") {
		t.Fatalf("quiet without the password: %v", err)
	}
	out, err := runArch(t, false, append(base, "--instances", "main", "--copy-backups")...)
	if err != nil {
		t.Fatalf("recovery: %v\n%s", err, out)
	}
	if gotLocation.Location != archLocation || gotLocation.Variables["AWS_SECRET_ACCESS_KEY"] != archSecretKey || gotPassword != archOldPass || !opts.CopyBackups {
		t.Errorf("got %+v %q %+v", gotLocation.Location, gotPassword, opts)
	}
	if !strings.Contains(out, "its archives stay at "+archLocation) || strings.Contains(out, "copied in") {
		t.Errorf("summary:\n%s", out)
	}
	noSecretsLeaked(t, out, archSecretKey, archAccessID, archOldPass)

	// interactive: the question says the archives stay
	var asked []string
	prompter = stubPrompter{confirmFn: func() bool { return true }, passwordFn: func() string { return archOldPass },
		multiFn: func(options []string, selected []bool) []int { return []int{0} }}
	_ = asked
	if out, err = runArch(t, false, "instance", "new", "from-backup", "--archive-location", archLocation, "--credentials-file", archCreds(t)); err != nil {
		t.Fatalf("interactive recovery: %v\n%s", err, out)
	}
	if !opts.CopyBackups {
		t.Error("the default is to go on using the archives at their location")
	}

	// the flag conflicts
	if _, err := runArch(t, true, append(base, "--scan", t.TempDir())...); err == nil || !strings.Contains(err.Error(), "give one") {
		t.Errorf("--scan with --archive-location: %v", err)
	}
	if _, err := runArch(t, true, append(base, "--db", "x.sql.gz")...); err == nil || !strings.Contains(err.Error(), "from its own files") {
		t.Errorf("--db with --archive-location: %v", err)
	}
	if _, err := runArch(t, true, "instance", "new", "from-backup", "--scan", t.TempDir(), "--credentials-file", archCreds(t), "--instances", "x"); err == nil {
		t.Log("--scan with a credentials file is ignored")
	}
}

func TestArchivesWordingForALocation(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	if _, err := runArch(t, true, "instance", "settings", "archives", "set", "-n", "testinst", "--location", archLocation, "--credentials-file", archCreds(t)); err != nil {
		t.Fatal(err)
	}
	f.snapshots = fmt.Sprintf(archOneSnap, core.GetInternalName("testinst"))
	out, err := runArch(t, false, "instance", "backup", "list", "-n", "testinst", "--type", "archive")
	if err != nil || !strings.Contains(out, "archives in instance testinst at "+archLocation) {
		t.Errorf("list: %v\n%s", err, out)
	}
	noSecretsLeaked(t, out, archSecretKey)
}
