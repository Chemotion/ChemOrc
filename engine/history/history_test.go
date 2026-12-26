package history

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// requireGit skips a test that needs a real git binary when there is none.
func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed; skipping a test of the history of chemOrc's files")
	}
}

// historyNotes collects what NotifyUI is told during a test.
type historyNotes struct {
	mu   sync.Mutex
	list []string
}

func (n *historyNotes) count(level, part string) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := 0
	for _, entry := range n.list {
		if strings.HasPrefix(entry, level+":") && strings.Contains(entry, part) {
			c++
		}
	}
	return c
}

const historyTestConfig = "version: \"3.0\"\ncli_state:\n  version: 3.0.0\n  selected: alpha\ninstances:\n  alpha:\n    name: alpha-x1\n    port: 4000\n"

// historyFixture is a work folder with a chem_orc.yml and one instance
// folder, in a hostile git environment: a global config that signs, runs a
// failing hook, converts line endings and has an identity, plus GIT_DIR and
// GIT_WORK_TREE pointing at a decoy repository. None of it may apply.
func historyFixture(t *testing.T) (*historyNotes, string) {
	t.Helper()
	requireGit(t)
	coretest.CoreTestFixture(t)
	resetHistoryState()
	t.Cleanup(resetHistoryState)
	notes := &historyNotes{}
	origNotify := core.NotifyUI
	core.NotifyUI = func(level, message string) {
		notes.mu.Lock()
		notes.list = append(notes.list, level+": "+message)
		notes.mu.Unlock()
	}
	t.Cleanup(func() { core.NotifyUI = origNotify })

	work := core.WorkDir
	core.Conf.SetConfigFile(filepath.Join(work, core.DefaultConfigFilepath))
	writeTestFile(t, filepath.Join(work, core.DefaultConfigFilepath), historyTestConfig)
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(work, core.InstancesWord, "alpha-x1", core.ComposeFilename), "services: {}\n")

	hostile := t.TempDir()
	hook := filepath.Join(hostile, "hooks")
	writeTestFile(t, filepath.Join(hook, "pre-commit"), "#!/bin/sh\nexit 1\n")
	_ = os.Chmod(filepath.Join(hook, "pre-commit"), 0755)
	globalConfig := filepath.Join(hostile, ".gitconfig")
	writeTestFile(t, globalConfig, "[user]\n\tname = Real Person\n\temail = person@example.org\n[commit]\n\tgpgsign = true\n[gpg]\n\tprogram = /bin/false\n[engine]\n\thooksPath = "+hook+"\n\tautocrlf = true\n")
	decoy := filepath.Join(hostile, "decoy.git")
	t.Setenv("HOME", hostile)
	t.Setenv("XDG_CONFIG_HOME", hostile)
	t.Setenv("GIT_CONFIG_GLOBAL", globalConfig)
	t.Setenv("GIT_DIR", decoy)
	t.Setenv("GIT_WORK_TREE", hostile)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(hostile, "index"))
	return notes, work
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

// historyGitOut runs a plain git command on the test's history repository
// (explicit --git-dir/--work-tree, clean environment).
func historyGitOut(t *testing.T, args ...string) string {
	t.Helper()
	repo, err := openHistoryRepo()
	if err != nil {
		t.Fatal(err)
	}
	out, err := repo.run(args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

func historyCommitCount(t *testing.T) int {
	t.Helper()
	if !HistoryRepoExists() {
		return 0
	}
	repo, _ := openHistoryRepo()
	if !repo.hasHead() {
		return 0
	}
	return len(strings.Fields(historyGitOut(t, "rev-list", "HEAD")))
}

func historyTracked(t *testing.T) []string {
	t.Helper()
	return strings.Fields(historyGitOut(t, "ls-tree", "-r", "--name-only", "HEAD"))
}

func TestHistoryOffByDefault(t *testing.T) {
	_, work := historyFixture(t)
	called := false
	orig := historyLookPath
	historyLookPath = func(string) (string, error) { called = true; return orig("git") }
	t.Cleanup(func() { historyLookPath = orig })

	if HistoryEnabled() {
		t.Fatal("history must be off by default")
	}
	HistoryBeforeAction("cli")
	writeTestFile(t, filepath.Join(work, core.InstancesWord, "alpha-x1", core.OrcComposeFilename), "x: 1\n")
	HistoryRecord("manage config", "cli", false)
	if _, err := os.Stat(filepath.Join(work, core.HistoryDirName)); !os.IsNotExist(err) {
		t.Errorf("history is off, yet %s exists (%v)", core.HistoryDirName, err)
	}
	if called {
		t.Error("history is off, yet git was looked up")
	}
}

func TestHistoryEnableCreatesRepoAndOneCommit(t *testing.T) {
	_, work := historyFixture(t)
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	if !HistoryEnabled() {
		t.Error("history.enabled not set")
	}
	data, _ := os.ReadFile(filepath.Join(work, core.DefaultConfigFilepath))
	if !strings.Contains(string(data), "enabled: true") {
		t.Errorf("history.enabled not saved in chem_orc.yml:\n%s", data)
	}
	if err := core.ValidateConfig(filepath.Join(work, core.DefaultConfigFilepath)); err != nil {
		t.Errorf("chem_orc.yml with history.enabled fails the schema: %v", err)
	}
	if n := historyCommitCount(t); n != 1 {
		t.Fatalf("want 1 commit after enable, got %d", n)
	}
	log := historyGitOut(t, "log", "-1", "--format=%an <%ae>|%cn <%ce>|%s|%b|%G?")
	for _, want := range []string{"chemOrc <chemorc@localhost>|chemOrc <chemorc@localhost>", core.HistoryMsgEnabled, "Chemorc-Version: " + core.VersionCLI, "Chemorc-Run: " + core.RunID(), "Chemorc-Iface: cli", "|N"} {
		if !strings.Contains(log, want) {
			t.Errorf("commit lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "Real Person") {
		t.Errorf("the user's git identity leaked into the commit:\n%s", log)
	}
	if _, err := os.Stat(filepath.Join(work, ".git")); !os.IsNotExist(err) {
		t.Error("a top-level .git was created")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), "decoy.git")); !os.IsNotExist(err) {
		t.Error("GIT_DIR from the environment was used")
	}
	// .chemorc/ and everything below it: the owner's only.
	_ = filepath.Walk(filepath.Join(work, core.HistoryDirName), func(path string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().Perm()&0077 != 0 {
			t.Errorf("%s has mode %v; want no group/other access", path, info.Mode().Perm())
		}
		return nil
	})
}

func TestHistoryEnableRefusesWithoutGit(t *testing.T) {
	_, work := historyFixture(t)
	orig := historyLookPath
	historyLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	t.Cleanup(func() { historyLookPath = orig })
	err := HistoryEnable("cli")
	if err == nil || !strings.Contains(err.Error(), "git") {
		t.Fatalf("want a refusal naming git, got %v", err)
	}
	if HistoryEnabled() {
		t.Error("history turned on without git")
	}
	if _, errStat := os.Stat(filepath.Join(work, core.HistoryDirName)); !os.IsNotExist(errStat) {
		t.Error("repository created without git")
	}
}

func TestHistoryGitMissingWarnsOnceAndCarriesOn(t *testing.T) {
	notes, work := historyFixture(t)
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	resetHistoryState()
	orig := historyLookPath
	historyLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	t.Cleanup(func() { historyLookPath = orig })
	for range 3 {
		HistoryBeforeAction("cli")
		writeTestFile(t, filepath.Join(work, core.InstancesWord, "alpha-x1", core.ComposeFilename), "services: {a: 1}\n")
		HistoryRecord("manage config", "cli", false)
	}
	if c := notes.count("warn", "git is not usable"); c != 1 {
		t.Errorf("want exactly one warning about git, got %d: %v", c, notes.list)
	}
}

func TestHistoryRecordsOneCommitPerAction(t *testing.T) {
	_, work := historyFixture(t)
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	HistoryBeforeAction("cli")
	HistoryNote("ELN 3.1.5 → 4.0.2")
	writeTestFile(t, filepath.Join(work, core.InstancesWord, "alpha-x1", core.ComposeFilename), "services: {eln: {}}\n")
	HistoryRecord("manage upgrade", "cli", false)
	if n := historyCommitCount(t); n != 2 {
		t.Fatalf("want 2 commits, got %d", n)
	}
	subject := strings.TrimSpace(historyGitOut(t, "log", "-1", "--format=%s"))
	if subject != "manage upgrade alpha: ELN 3.1.5 → 4.0.2" {
		t.Errorf("subject = %q", subject)
	}
	// Nothing changed: no empty commit.
	HistoryBeforeAction("cli")
	HistoryRecord("on", "cli", false)
	if n := historyCommitCount(t); n != 2 {
		t.Errorf("an action that changed nothing made a commit (%d commits)", n)
	}
	// A failed action's changes are recorded and marked.
	HistoryBeforeAction("gui")
	writeTestFile(t, filepath.Join(work, core.InstancesWord, "alpha-x1", core.OrcComposeFilename), "y: 2\n")
	HistoryRecord("POST /api/instances/alpha/start", "gui", true)
	log := historyGitOut(t, "log", "-1", "--format=%s|%b")
	if !strings.Contains(log, "POST /api/instances/alpha/start alpha: instances/alpha-x1/compose.orc.yml (failed)") || !strings.Contains(log, "Chemorc-Iface: gui") {
		t.Errorf("unexpected commit: %s", log)
	}
}

func TestHistoryCommitsHandEditsFirst(t *testing.T) {
	_, work := historyFixture(t)
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(work, core.InstancesWord, "alpha-x1", core.ComposeFilename), "services: {hand: 1}\n")
	HistoryBeforeAction("cli")
	writeTestFile(t, filepath.Join(work, core.InstancesWord, "alpha-x1", core.OrcComposeFilename), "z: 3\n")
	HistoryRecord("manage config", "cli", false)
	subjects := strings.Split(strings.TrimSpace(historyGitOut(t, "log", "--format=%s")), "\n")
	if len(subjects) != 3 || subjects[1] != core.HistoryMsgOutside || !strings.HasPrefix(subjects[0], "manage config alpha:") {
		t.Errorf("want [action, outside, enabled], got %q", subjects)
	}
	files := strings.Fields(historyGitOut(t, "show", "--name-only", "--format=", "HEAD"))
	if len(files) != 1 || files[0] != "instances/alpha-x1/compose.orc.yml" {
		t.Errorf("the action's commit holds %v, want only its own change", files)
	}
}

func TestHistoryAllowlist(t *testing.T) {
	notes, work := historyFixture(t)
	allowed := []string{
		core.DefaultConfigFilepath,
		"instances/alpha-x1/compose.yml",
		"instances/alpha-x1/compose.orc.yml",
		"instances/alpha-x1/old.240101120000.compose.yml",
		"instances/alpha-x1/compose.override.yml",
		"instances/alpha-x1/shared/pullin/datacollectors.yml",
		"instances/alpha-x1/shared/pullin/config/spectra.yml",
		"instances/alpha-x1/shared/pullin/.env",
		"instances/alpha-x1/shared/pullin/public/welcome-message.md",
		"proxy/compose.yml",
		"proxy/nginx.conf",
		"proxy/traefik_dynamic/dynamic.yml",
		"dozzle/compose.yml",
	}
	for _, f := range allowed[1:] {
		writeTestFile(t, filepath.Join(work, f), "a: 1\n")
	}
	never := []string{
		"instances/alpha-x1/backup/alpha-x1-4.0.2-20240101-120000.sql.gz",
		"instances/alpha-x1/archive/config",
		"instances/alpha-x1/archive/restic-password.txt",
		core.CredentialsFilename,
		"." + core.CredentialsFilename + ".lock",
		"instances/alpha-x1.removed-20261207-103000/backup/alpha-x1-4.0.2-20240101-120000.secrets.env",
		"instances/alpha-x1/shared/backup/dump.sql",
		"instances/alpha-x1/shared/log/production.log",
		"instances/alpha-x1/shared/pullin/patches/fix.yml",
		"instances/alpha-x1/external.tar.gz",
		"logs/x.log",
		"proxy/ssl/key.pem",
		"proxy/ssl/cert.pem",
		"proxy/server.key",
		"proxy/acme.json",
		"proxy/certbot/conf/live/x/privkey.pem",
		"chem_orc.lock",
		".chem_orc.lock",
		".chem_orc.yml.lock",
		".chem_orc.log.lock",
		".chem_orc.ops.lock",
		"chem_orc.ops.lock",
		"chem_orc.log",
		"chem_orc.debug.yml",
		"parcel.tar",
		".env",
	}
	// An unknown file and a too-big file in every directory.
	dirs := map[string]bool{".": true}
	for _, f := range append(append([]string{}, allowed...), never...) {
		for d := filepath.Dir(f); d != "."; d = filepath.Dir(d) {
			dirs[d] = true
		}
	}
	for d := range dirs {
		writeTestFile(t, filepath.Join(work, d, "unknown.txt"), "u\n")
		writeTestFile(t, filepath.Join(work, d, "big-compose.yml"), strings.Repeat("x", core.HistoryMaxFileSize+1))
		if d != "." {
			never = append(never, filepath.ToSlash(filepath.Join(d, "unknown.txt")))
		}
	}
	for _, f := range never {
		writeTestFile(t, filepath.Join(work, f), "secret\n")
	}
	// An allowlisted file over the size cap is skipped, with a warning.
	writeTestFile(t, filepath.Join(work, "instances/alpha-x1/shared/pullin/huge.yml"), strings.Repeat("y", core.HistoryMaxFileSize+1))

	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	tracked := historyTracked(t)
	got := map[string]bool{}
	for _, f := range tracked {
		got[f] = true
	}
	for _, f := range allowed {
		if !got[f] {
			t.Errorf("allowlisted %s not tracked", f)
		}
	}
	for _, f := range tracked {
		ok := false
		for _, a := range allowed {
			ok = ok || a == f
		}
		if !ok {
			t.Errorf("%s is tracked but not allowlisted", f)
		}
	}
	if notes.count("warn", "huge.yml") != 1 {
		t.Errorf("want one warning about the oversized allowlisted file: %v", notes.list)
	}
}

func TestHistoryUserGitignoreCannotHideFiles(t *testing.T) {
	_, work := historyFixture(t)
	writeTestFile(t, filepath.Join(work, ".gitignore"), "*.yml\n")
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	tracked := strings.Join(historyTracked(t), " ")
	if !strings.Contains(tracked, "instances/alpha-x1/compose.yml") || !strings.Contains(tracked, core.DefaultConfigFilepath) {
		t.Errorf("a .gitignore in the work folder hid allowlisted files: %s", tracked)
	}
}

func TestHistoryUserRepositoryUntouched(t *testing.T) {
	_, work := historyFixture(t)
	userGit := filepath.Join(work, ".git")
	writeTestFile(t, filepath.Join(userGit, "HEAD"), "ref: refs/heads/mine\n")
	before, _ := os.ReadFile(filepath.Join(userGit, "HEAD"))
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(userGit)
	after, _ := os.ReadFile(filepath.Join(userGit, "HEAD"))
	if len(entries) != 1 || string(before) != string(after) {
		t.Errorf("the user's own .git changed: %v", entries)
	}
}

func TestHistoryDryRunRecordsNothing(t *testing.T) {
	_, work := historyFixture(t)
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false) })
	writeTestFile(t, filepath.Join(work, core.InstancesWord, "alpha-x1", core.ComposeFilename), "services: {dry: 1}\n")
	HistoryBeforeAction("cli")
	HistoryRecord("manage config", "cli", false)
	if n := historyCommitCount(t); n != 1 {
		t.Errorf("a dry run recorded something (%d commits)", n)
	}
}

func TestHistoryDisable(t *testing.T) {
	_, work := historyFixture(t)
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	if err := HistoryDisable(false); err != nil {
		t.Fatal(err)
	}
	if HistoryEnabled() || !HistoryRepoExists() {
		t.Fatal("disable must turn recording off and keep the repository")
	}
	writeTestFile(t, filepath.Join(work, core.InstancesWord, "alpha-x1", core.ComposeFilename), "services: {off: 1}\n")
	HistoryBeforeAction("cli")
	HistoryRecord("manage config", "cli", false)
	if n := historyCommitCount(t); n != 1 {
		t.Errorf("recorded while off (%d commits)", n)
	}
	// On again: the changes made meanwhile are recorded in one commit.
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	if n := historyCommitCount(t); n != 2 {
		t.Errorf("want 2 commits after enabling again, got %d", n)
	}
	if err := HistoryDisable(true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(work, core.HistoryDirName)); !os.IsNotExist(err) {
		t.Error("disable --delete left the repository")
	}
}

func TestHistoryFailureDoesNotFailTheAction(t *testing.T) {
	notes, work := historyFixture(t)
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	// Break the repository: recording fails, with a warning, and no panic.
	if err := os.WriteFile(filepath.Join(work, core.HistoryDirName, core.HistoryGitDirName, "HEAD"), []byte("garbage"), 0600); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(work, core.InstancesWord, "alpha-x1", core.ComposeFilename), "services: {broken: 1}\n")
	HistoryRecord("manage config", "cli", false)
	if notes.count("warn", "Could not record") != 1 {
		t.Errorf("want one warning about the failed record: %v", notes.list)
	}
}

func TestHistoryCheckGitVersion(t *testing.T) {
	for out, ok := range map[string]bool{
		"git version 2.43.0\n":           true,
		"git version 2.32.0.windows.1\n": true,
		"git version 2.31.1\n":           false,
		"something else":                 false,
	} {
		if err := historyCheckGitVersion(out); (err == nil) != ok {
			t.Errorf("%q: err = %v, want ok=%t", out, err, ok)
		}
	}
}

func TestHistoryRunErrorCarriesCommandAndOutput(t *testing.T) {
	_, _ = historyFixture(t)
	repo, err := openHistoryRepo()
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.run("rev-parse", "--verify", "no-such-ref")
	if err == nil || !strings.Contains(err.Error(), "git rev-parse failed") || historyExitCode(err) <= 0 {
		t.Errorf("error should name the command and keep the exit code: %v", err)
	}
	var opErr *core.OpError
	if !errors.As(err, &opErr) || opErr.Cmd != "git rev-parse --verify no-such-ref" || opErr.ExitCode <= 0 || opErr.Output == "" {
		t.Errorf("error should be an OpError with the command, exit code and git's output: %#v", opErr)
	}
	if opErr != nil && !strings.Contains(err.Error(), opErr.Output) {
		t.Errorf("the message should say what git said (%q): %v", opErr.Output, err)
	}
	if _, ok := errors.AsType[*exec.ExitError](err); !ok {
		t.Error("the git error is not wrapped with %w")
	}
}

func TestHistoryListShowDiff(t *testing.T) {
	_, work := historyFixture(t)
	if _, err := HistoryList(); err == nil || !strings.Contains(err.Error(), "off") {
		t.Errorf("list while off: want an error saying so, got %v", err)
	}
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	HistoryBeforeAction("cli")
	writeTestFile(t, filepath.Join(work, core.InstancesWord, "alpha-x1", core.ComposeFilename), "services: {eln: {image: new}}\n")
	HistoryRecord("manage upgrade", "cli", false)

	entries, err := HistoryList()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[1].Subject != core.HistoryMsgEnabled || !strings.HasPrefix(entries[0].Subject, "manage upgrade alpha:") || len(entries[0].Date) != len("2006-01-02 15:04:05") {
		t.Fatalf("entries = %+v", entries)
	}
	shown, err := HistoryShow(entries[0].ID)
	if err != nil || !strings.Contains(shown, "M\tinstances/alpha-x1/compose.yml") || !strings.Contains(shown, "Chemorc-Iface: cli") {
		t.Errorf("show: %v\n%s", err, shown)
	}
	diff, err := HistoryDiff(entries[0].ID, "")
	if err != nil || !strings.Contains(diff, "-services: {}") || !strings.Contains(diff, "+services: {eln: {image: new}}") {
		t.Errorf("diff of one record: %v\n%s", err, diff)
	}
	diff, err = HistoryDiff(entries[1].ID, entries[0].ID)
	if err != nil || !strings.Contains(diff, "+services: {eln: {image: new}}") {
		t.Errorf("diff between two: %v\n%s", err, diff)
	}
	if diff, err = HistoryDiff(entries[1].ID, ""); err != nil || !strings.Contains(diff, "+services: {}") {
		t.Errorf("diff of the first record: %v\n%s", err, diff)
	}
	for _, bad := range []string{"--output=/tmp/x", "HEAD~1", "main", "abc", "0000000000"} {
		if _, err := HistoryShow(bad); err == nil {
			t.Errorf("show %q: want an error", bad)
		}
	}
	if _, err := HistoryShow("0000000000"); err == nil || !strings.Contains(err.Error(), "there is no entry 0000000000") {
		t.Errorf("show of an unknown id: want \"there is no entry\", got %v", err)
	}
}

func TestHistoryRestore(t *testing.T) {
	_, work := historyFixture(t)
	running := map[string]bool{}
	orig := historyInstanceRunning
	historyInstanceRunning = func(name string) bool { return running[name] }
	t.Cleanup(func() { historyInstanceRunning = orig })

	override := filepath.Join(work, core.InstancesWord, "alpha-x1", core.OrcComposeFilename)
	writeTestFile(t, override, "secret: old\n")
	if err := os.Chmod(override, 0600); err != nil {
		t.Fatal(err)
	}
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	first, _ := HistoryList()
	id := first[0].ID

	// An upgrade-like action changes the compose and override files and
	// adds a file; chem_orc.yml changes too.
	HistoryBeforeAction("cli")
	writeTestFile(t, filepath.Join(work, core.InstancesWord, "alpha-x1", core.ComposeFilename), "services: {eln: {image: new}}\n")
	if err := os.WriteFile(override, []byte("secret: new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(work, core.InstancesWord, "alpha-x1", "old.240101.compose.yml"), "services: {}\n")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "port"), 4100)
	if err := core.WriteConfig(false); err != nil {
		t.Fatal(err)
	}
	HistoryRecord("manage upgrade", "cli", false)

	// Refused while the instance is running; nothing changes.
	running["alpha"] = true
	if _, err := HistoryRestore(id, "cli"); err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatalf("restore of a running instance: want a refusal, got %v", err)
	}
	if data, _ := os.ReadFile(override); string(data) != "secret: new\n" {
		t.Errorf("a refused restore changed files: %q", data)
	}
	running["alpha"] = false

	result, err := HistoryRestore(id, "cli")
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(override); string(data) != "secret: old\n" {
		t.Errorf("override not restored: %q", data)
	}
	if info, _ := os.Stat(override); info.Mode().Perm() != 0600 {
		t.Errorf("restored override has mode %v; want 0600 kept", info.Mode().Perm())
	}
	if data, _ := os.ReadFile(filepath.Join(work, core.InstancesWord, "alpha-x1", core.ComposeFilename)); string(data) != "services: {}\n" {
		t.Errorf("compose not restored: %q", data)
	}
	if _, err := os.Stat(filepath.Join(work, core.InstancesWord, "alpha-x1", "old.240101.compose.yml")); err != nil {
		t.Error("a file added since the entry was deleted")
	}
	if len(result.Kept) != 1 || len(result.ComposeRestored) != 1 || result.ComposeRestored[0] != "alpha-x1" {
		t.Errorf("result = %+v", result)
	}
	if core.Conf.GetInt(core.JoinKey(core.InstancesWord, "alpha", "port")) != 4000 {
		t.Errorf("chem_orc.yml not read again: port %d", core.Conf.GetInt(core.JoinKey(core.InstancesWord, "alpha", "port")))
	}
	if !HistoryEnabled() {
		t.Error("the restore turned the history off")
	}
	entries, _ := HistoryList()
	if len(entries) != 3 || entries[0].Subject != core.ToSprintf(core.HistoryMsgRestore, id) {
		t.Errorf("want a new entry %q, got %+v", core.ToSprintf(core.HistoryMsgRestore, id), entries)
	}
	// Restoring again changes nothing and records nothing.
	if _, err := HistoryRestore(id, "cli"); err != nil {
		t.Fatal(err)
	}
	if entries, _ := HistoryList(); len(entries) != 3 {
		t.Errorf("a restore that changed nothing recorded something: %+v", entries)
	}
	// Dry run: nothing.
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	_, err = HistoryRestore(entries[1].ID, "cli")
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(override); string(data) != "secret: old\n" {
		t.Error("a dry-run restore changed files")
	}
}

func TestHistoryPrune(t *testing.T) {
	_, work := historyFixture(t)
	override := filepath.Join(work, core.InstancesWord, "alpha-x1", core.OrcComposeFilename)
	writeTestFile(t, override, "OTP_SECRET_KEY: very-secret-old-key\n")
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	HistoryBeforeAction("cli")
	writeTestFile(t, override, "OTP_SECRET_KEY: current-key\n")
	HistoryRecord("manage config", "cli", false)
	oldBlob := strings.TrimSpace(historyGitOut(t, "rev-parse", "HEAD~1:instances/alpha-x1/compose.orc.yml"))
	oldCommit := strings.TrimSpace(historyGitOut(t, "rev-parse", "HEAD~1"))

	if err := HistoryPrune("cli"); err != nil {
		t.Fatal(err)
	}
	entries, err := HistoryList()
	if err != nil || len(entries) != 1 || entries[0].Subject != core.HistoryMsgPruned {
		t.Fatalf("after prune: %v %+v", err, entries)
	}
	repo, _ := openHistoryRepo()
	for _, object := range []string{oldBlob, oldCommit} {
		if _, err := repo.run("cat-file", "-e", object); err == nil {
			t.Errorf("object %s survived the prune", object)
		}
	}
	if tracked := strings.Join(historyTracked(t), " "); !strings.Contains(tracked, "compose.orc.yml") {
		t.Errorf("the current state is not kept: %s", tracked)
	}
	// Recording goes on from the new root.
	HistoryBeforeAction("cli")
	writeTestFile(t, override, "OTP_SECRET_KEY: newer-key\n")
	HistoryRecord("manage config", "cli", false)
	if n := historyCommitCount(t); n != 2 {
		t.Errorf("want 2 commits after prune + action, got %d", n)
	}
}

func TestRunIDStable(t *testing.T) {
	first, second := core.RunID(), core.RunID()
	if first == "" || first != second || len(first) != 8 {
		t.Errorf("RunID = %q, then %q", first, second)
	}
}

// A missing git, or one too old, is said plainly, with the version found
// for the old one.
func TestHistoryGitProblemMessages(t *testing.T) {
	historyFixture(t)
	orig := historyLookPath
	historyLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	t.Cleanup(func() { historyLookPath = orig })
	if got := HistoryGitProblem(); got != "git must be installed and available in PATH for this feature to work." {
		t.Errorf("missing git: %q", got)
	}
	if err := HistoryEnable("cli"); err == nil || err.Error() != HistoryGitProblem() {
		t.Errorf("enable must refuse with the same message: %v", err)
	}
	err := historyCheckGitVersion("git version 2.25.1\n")
	if err == nil || err.Error() != "git 2.32 or newer must be installed and available in PATH for this feature to work (found 2.25.1)." {
		t.Errorf("old git: %v", err)
	}
}

// The settings that keep a repository's own config out are git's own keys:
// git ignores a key it doesn't know, so a misspelt one would silently let
// hooks, line-ending conversion or the fsmonitor daemon back in.
func TestHistoryConfigArgsUseGitsKeys(t *testing.T) {
	got := strings.Join(historyConfigArgs(), " ")
	for _, want := range []string{"-c commit.gpgsign=false", "-c core.hooksPath=", "-c core.autocrlf=false", "-c core.fsmonitor=false", "-c gc.auto=0"} {
		if !strings.Contains(got, want) {
			t.Errorf("historyConfigArgs() = %q, want it to contain %q", got, want)
		}
	}
}

// chem_orc.yml holds the installation's private key and passwords: its diff
// shows them replaced, as the file explorer and the support bundle do, while
// a change of any other key stays visible.
func TestHistoryDiffRedactsTheConfiguration(t *testing.T) {
	_, work := historyFixture(t)
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(work, core.DefaultConfigFilepath)
	HistoryBeforeAction("cli")
	writeTestFile(t, conf, "version: \"3.0\"\ncli_state:\n  installation:\n    key: OLDSECRETVALUE\n  gui:\n    token: OLDTOKEN\n  quiet: false\n")
	HistoryRecord("first", "cli", false)
	HistoryBeforeAction("cli")
	writeTestFile(t, conf, "version: \"3.0\"\ncli_state:\n  installation:\n    key: NEWSECRETVALUE\n  gui:\n    token: NEWTOKEN\n  quiet: true\n")
	HistoryRecord("second", "cli", false)
	entries, err := HistoryList()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []struct{ from, to string }{{entries[0].ID, ""}, {entries[1].ID, entries[0].ID}} {
		diff, err := HistoryDiff(d.from, d.to)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"OLDSECRETVALUE", "NEWSECRETVALUE", "OLDTOKEN", "NEWTOKEN"} {
			if strings.Contains(diff, secret) {
				t.Errorf("the diff shows %s:\n%s", secret, diff)
				break
			}
		}
		if !strings.Contains(diff, "+  quiet: true") || !strings.Contains(diff, core.DefaultConfigFilepath) {
			t.Errorf("the diff lost the visible change:\n%s", diff)
		}
	}
}

// A restore that fails half way records the files it did put back, so the
// next action isn't blamed for them.
func TestHistoryRestoreFailingHalfWayRecordsWhatWasRestored(t *testing.T) {
	_, work := historyFixture(t)
	orig := historyInstanceRunning
	historyInstanceRunning = func(string) bool { return false }
	t.Cleanup(func() { historyInstanceRunning = orig })
	override := filepath.Join(work, core.InstancesWord, "alpha-x1", core.OrcComposeFilename)
	compose := filepath.Join(work, core.InstancesWord, "alpha-x1", core.ComposeFilename)
	writeTestFile(t, override, "secret: old\n")
	writeTestFile(t, compose, "services: {}\n")
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	first, _ := HistoryList()
	HistoryBeforeAction("cli")
	if err := os.WriteFile(override, []byte("secret: new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(compose); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(override, compose); err != nil { // a link is not restored over
		t.Skip("no links here:", err)
	}
	HistoryRecord("manage upgrade", "cli", false)
	before, _ := HistoryList()

	if _, err := HistoryRestore(first[0].ID, "cli"); err == nil || !strings.Contains(err.Error(), "stopped at") {
		t.Fatalf("want the restore to stop with an error, got %v", err)
	}
	if data, _ := os.ReadFile(override); string(data) != "secret: old\n" {
		t.Errorf("the first file was not put back: %q", data)
	}
	after, _ := HistoryList()
	if len(after) != len(before)+1 {
		t.Errorf("the files put back were not recorded: %d entries before, %d after", len(before), len(after))
	}
}
