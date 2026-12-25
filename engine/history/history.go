package history

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/Chemotion/chemOrc/core"
	vercompare "github.com/hashicorp/go-version"
	"go.yaml.in/yaml/v3"
)

// History of chemOrc's own files: a local git repository (no remote) in
// <work folder>/.chemorc/history.git whose work tree is the work folder.
// Only the files in HistoryAllowlist are ever committed. Every git call goes
// through historyRepo.run, which takes the git binary by absolute path and
// shuts the user's git configuration out (identity, signing, hooks,
// credential helpers, line endings): see historyEnv and historyConfigArgs.
//
// Recording never fails an action: HistoryBeforeAction and HistoryRecord
// log a warning and carry on.

// GitError says the history can't use git here. Found is the version of a
// git that is too old, empty when git is missing (or its version can't be
// read). Its text is the message shown to the user; Cause is for the log.
type GitError struct {
	Found string
	Cause error
}

func (e *GitError) Error() string {
	if e.Found == "" {
		return core.HistoryGitMissingMsg
	}
	return fmt.Sprintf(core.HistoryGitOldMsg, strings.TrimSuffix(core.HistoryMinGitVersion, ".0"), e.Found)
}

func (e *GitError) Unwrap() error { return e.Cause }

// HistoryGitProblem is the message to show when git can't serve the
// history here, "" when it can.
func HistoryGitProblem() string {
	if err := HistoryGitCheck(); err != nil {
		return err.Error()
	}
	return ""
}

// historyLookPath finds the git binary; a variable so tests can take it away.
var historyLookPath = exec.LookPath

var (
	// historyMu serialises every history operation of this process.
	historyMu sync.Mutex
	// historyGitPath/historyGitErr: the git binary, looked up once per process.
	historyGitOnce sync.Once
	historyGitPath string
	historyGitErr  error
	// historyMissingWarned: "git is missing" is said once per process.
	historyMissingWarned bool
	// historyWarnedBig: allowlisted files over HistoryMaxFileSize, warned about once.
	historyWarnedBig = map[string]bool{}
	// historyNote is the summary the running action gave for its commit.
	historyNote string
)

// resetHistoryState forgets what this process found out about git; for tests.
func resetHistoryState() {
	historyGitOnce = sync.Once{}
	historyGitPath, historyGitErr = "", nil
	historyMissingWarned = false
	historyWarnedBig = map[string]bool{}
	historyNote = ""
}

// HistoryEnabled reports whether history.enabled is on in chem_orc.yml.
func HistoryEnabled() bool {
	key := core.JoinKey(core.HistoryWord, "enabled")
	if !core.Conf.IsSet(key) {
		return core.HistoryEnabledDefault
	}
	return core.Conf.GetBool(key)
}

// historyGitDir is the repository, below the work folder.
func historyGitDir() string {
	return core.WorkPath(core.HistoryDirName, core.HistoryGitDirName)
}

// HistoryRepoExists reports whether the history repository exists.
func HistoryRepoExists() bool {
	info, err := os.Stat(historyGitDir())
	return err == nil && info.IsDir()
}

// historyGit returns the absolute path of a git binary that is new enough,
// looked up once per process.
func historyGit() (string, error) {
	historyGitOnce.Do(func() {
		path, err := historyLookPath("git")
		if err != nil {
			historyGitErr = &GitError{Cause: err}
			core.LogDebug("The history has no git: %v", err)
			return
		}
		if path, err = filepath.Abs(path); err != nil {
			historyGitErr = core.ToError("cannot resolve the path of git: %w", err)
			return
		}
		repo := historyRepo{git: path}
		out, err := repo.runIn("", "version")
		if err != nil {
			historyGitErr = &GitError{Cause: err}
			core.LogDebug("The history cannot run git: %v", err)
			return
		}
		if err := historyCheckGitVersion(string(out)); err != nil {
			historyGitErr = err
			return
		}
		historyGitPath = path
	})
	return historyGitPath, historyGitErr
}

// HistoryGitCheck says why the history can't be turned on here (no git, or
// one too old), nil when it can.
func HistoryGitCheck() error {
	_, err := historyGit()
	return err
}

// historyCheckGitVersion checks the output of `git version`.
func historyCheckGitVersion(output string) error {
	fields := strings.Fields(output) // "git version 2.43.0" (maybe ".windows.1" after it)
	if len(fields) < 3 {
		return &GitError{Cause: core.ToError("cannot read the version of git from %q", strings.TrimSpace(output))}
	}
	number := fields[2]
	if parts := strings.SplitN(number, ".", 4); len(parts) > 3 {
		number = strings.Join(parts[:3], ".")
	}
	have, err := vercompare.NewVersion(number)
	if err != nil {
		return &GitError{Cause: core.ToError("cannot read the version of git from %q: %w", strings.TrimSpace(output), err)}
	}
	if have.LessThan(vercompare.Must(vercompare.NewVersion(core.HistoryMinGitVersion))) {
		return &GitError{Found: number, Cause: core.ToError("git %s is older than %s", number, core.HistoryMinGitVersion)}
	}
	return nil
}

// historyRepo runs git on the history repository.
type historyRepo struct {
	git      string // absolute path of the git binary
	gitDir   string // absolute
	workTree string // absolute
}

// openHistoryRepo returns the repository of the current work folder.
func openHistoryRepo() (historyRepo, error) {
	git, err := historyGit()
	if err != nil {
		return historyRepo{}, err
	}
	workTree, err := filepath.Abs(core.WorkDir)
	if err != nil {
		return historyRepo{}, core.ToError("cannot resolve the work folder: %w", err)
	}
	return historyRepo{git: git, gitDir: filepath.Join(workTree, core.HistoryDirName, core.HistoryGitDirName), workTree: workTree}, nil
}

// historyEnv is the environment of every git call: this process's, minus
// every GIT_* variable (a GIT_DIR or GIT_INDEX_FILE of the user's would
// redirect git), plus settings that keep the system and global git
// configuration out, stop any prompt, and fix the identity.
func historyEnv() []string {
	var env []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(entry), "GIT_") {
			env = append(env, entry)
		}
	}
	return append(env,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_LITERAL_PATHSPECS=1",
		"GIT_AUTHOR_NAME="+core.HistoryAuthorName,
		"GIT_AUTHOR_EMAIL="+core.HistoryAuthorEmail,
		"GIT_COMMITTER_NAME="+core.HistoryAuthorName,
		"GIT_COMMITTER_EMAIL="+core.HistoryAuthorEmail,
	)
}

// historyConfigArgs override what a repository's own config could set:
// no signing, no hooks, no line-ending conversion, no fsmonitor daemon and
// no automatic gc or maintenance (gc runs only in HistoryPrune).
func historyConfigArgs() []string {
	return []string{
		"-c", "commit.gpgsign=false",
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.autocrlf=false",
		"-c", "core.fsmonitor=false",
		"-c", "gc.auto=0",
		"-c", "maintenance.auto=false",
		"-c", "user.name=" + core.HistoryAuthorName,
		"-c", "user.email=" + core.HistoryAuthorEmail,
	}
}

// run runs git with args on the repository and returns its standard output.
// An error is an *OpError: the git command, its exit code and what git said
// on standard error (also in the message, so a failed history command says
// why).
func (r historyRepo) run(args ...string) ([]byte, error) {
	full := append([]string{"--git-dir=" + r.gitDir, "--work-tree=" + r.workTree}, historyConfigArgs()...)
	return r.runIn(r.workTree, append(full, args...)...)
}

// runIn runs git with exactly args, in dir: with a timeout, no stdin and
// the environment of historyEnv.
func (r historyRepo) runIn(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), core.HistoryGitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.git, args...)
	cmd.Dir = dir
	cmd.Env = historyEnv()
	cmd.Stdin = nil
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	shown := historyShowArgs(args)
	core.ZLog.Debug().Msgf("history: git %s", strings.Join(shown, " "))
	if ctx.Err() != nil {
		err = core.ToError("timed out after %s: %w", core.HistoryGitTimeout, ctx.Err())
	} else if err != nil {
		if said := core.RedactSecrets(core.OutputExcerpt(stderr.Bytes())); said != "" {
			err = core.ToError("%w: %s", err, said)
		}
	}
	if err != nil {
		return stdout.Bytes(), core.NewCommandError(core.CommandOp("git", shown), "", append([]string{"git"}, shown...), stderr.Bytes(), err)
	}
	return stdout.Bytes(), nil
}

// historyShowArgs is args for messages, without the fixed prefix of run.
func historyShowArgs(args []string) []string {
	shown := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		switch {
		case strings.HasPrefix(args[i], "--git-dir=") || strings.HasPrefix(args[i], "--work-tree="):
		case args[i] == "-c" && i+1 < len(args):
			i++
		default:
			shown = append(shown, args[i])
		}
	}
	return shown
}

// historyExitCode is git's exit code in err, or -1.
func historyExitCode(err error) int {
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode()
	}
	return -1
}

// excludePath is the repository's info/exclude: the allowlist.
func (r historyRepo) excludePath() string {
	return filepath.Join(r.gitDir, "info", "exclude")
}

// historyExcludeContent turns the allowlist into gitignore rules: ignore
// everything, re-include the folders on the way to each allowed file and
// the file itself, then exclude HistoryNeverTrack again.
func historyExcludeContent() string {
	var b strings.Builder
	b.WriteString("# Written by chemOrc: the allowlist of its history (core.HistoryAllowlist and the companions' files).\n*\n")
	seen := map[string]bool{}
	for _, pattern := range core.HistoryPatterns() {
		parts := strings.Split(pattern, "/")
		for i := 1; i < len(parts); i++ {
			dir := "!/" + strings.Join(parts[:i], "/") + "/"
			if !seen[dir] {
				seen[dir] = true
				b.WriteString(dir + "\n")
			}
		}
		b.WriteString("!/" + pattern + "\n")
	}
	for _, pattern := range core.HistoryNeverTrack {
		b.WriteString(pattern + "\n")
	}
	return b.String()
}

// writeExclude (re)writes info/exclude, so a new allowlist applies at once.
func (r historyRepo) writeExclude() error {
	if err := os.MkdirAll(filepath.Dir(r.excludePath()), 0700); err != nil {
		return core.ToError("cannot create %s: %w", filepath.Dir(r.excludePath()), err)
	}
	if err := os.WriteFile(r.excludePath(), []byte(historyExcludeContent()), core.PrivateFileMode); err != nil {
		return core.ToError("cannot write %s: %w", r.excludePath(), err)
	}
	return nil
}

// historyNeverTracked reports whether a HistoryNeverTrack pattern matches
// the file name of path (a second guard besides info/exclude).
func historyNeverTracked(path string) bool {
	base := filepath.Base(path)
	for _, pattern := range core.HistoryNeverTrack {
		if ok, _ := filepath.Match(pattern, base); ok {
			return true
		}
	}
	return false
}

// stage makes the index hold exactly the allowlisted files that exist now
// (regular files up to HistoryMaxFileSize), and returns them.
func (r historyRepo) stage() ([]string, error) {
	if err := r.writeExclude(); err != nil {
		return nil, err
	}
	if _, err := r.run("read-tree", "--empty"); err != nil {
		return nil, err
	}
	// Only our rules: no .gitignore of the user's, no global excludes.
	out, err := r.run("ls-files", "-z", "--others", "--exclude-from="+r.excludePath())
	if err != nil {
		return nil, err
	}
	var files []string
	for name := range strings.SplitSeq(string(out), "\x00") {
		if name == "" || strings.HasSuffix(name, "/") || historyNeverTracked(name) {
			continue
		}
		info, errStat := os.Lstat(filepath.Join(r.workTree, filepath.FromSlash(name)))
		if errStat != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.Size() > core.HistoryMaxFileSize {
			if !historyWarnedBig[name] {
				historyWarnedBig[name] = true
				core.LogWarn(nil, "History: %s is larger than %d KiB and is not recorded.", name, core.HistoryMaxFileSize/1024)
			}
			continue
		}
		files = append(files, name)
	}
	slices.Sort(files)
	if len(files) > 0 {
		// -f: our own rules chose them; a .gitignore of the user's must not veto.
		if _, err := r.run(append([]string{"add", "-f", "--"}, files...)...); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// hasHead reports whether the repository has a commit yet.
func (r historyRepo) hasHead() bool {
	_, err := r.run("rev-parse", "--verify", "--quiet", "HEAD")
	return err == nil
}

// stagedChanges stages the current files and returns the paths that differ
// from the last commit (every staged file when there is none yet).
func (r historyRepo) stagedChanges() ([]string, error) {
	files, err := r.stage()
	if err != nil {
		return nil, err
	}
	if !r.hasHead() {
		return files, nil
	}
	out, err := r.run("diff", "--cached", "--name-only", "-z", "--no-renames", "HEAD", "--")
	if err != nil {
		return nil, err
	}
	var changed []string
	for name := range strings.SplitSeq(string(out), "\x00") {
		if name != "" {
			changed = append(changed, name)
		}
	}
	return changed, nil
}

// historyTrailers are the trailers of every commit.
func historyTrailers(iface string) string {
	return core.ToSprintf("Chemorc-Version: %s\nChemorc-Run: %s\nChemorc-Iface: %s", core.VersionCLI, core.RunID(), iface)
}

// commitIfChanged commits the current files if they differ from the last
// commit (no empty commits). subject gets the changed paths.
func (r historyRepo) commitIfChanged(iface string, subject func(changed []string) string) (bool, error) {
	changed, err := r.stagedChanges()
	if err != nil {
		return false, err
	}
	if len(changed) == 0 {
		return false, nil
	}
	if _, err := r.run("commit", "--quiet", "--no-verify", "-m", subject(changed), "-m", historyTrailers(iface)); err != nil {
		return false, err
	}
	return true, nil
}

// init creates the repository: .chemorc/ and everything below it readable
// by the owner only (core.sharedRepository=0600 keeps new objects that way).
func (r historyRepo) init() error {
	parent := filepath.Dir(r.gitDir)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return core.ToError("cannot create %s: %w", parent, err)
	}
	if err := os.Chmod(parent, 0700); err != nil {
		return core.ToError("cannot restrict %s to its owner: %w", parent, err)
	}
	if _, err := r.run("init", "--quiet", "--template=", "--shared=0600"); err != nil {
		return err
	}
	if _, err := r.run("symbolic-ref", "HEAD", "refs/heads/"+core.HistoryBranch); err != nil {
		return err
	}
	return r.restrictModes()
}

// restrictModes makes everything in .chemorc/ the owner's only.
func (r historyRepo) restrictModes() error {
	root := filepath.Dir(r.gitDir)
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		mode := os.FileMode(0600)
		if entry.IsDir() {
			mode = 0700
		}
		info, errInfo := entry.Info()
		if errInfo != nil {
			return errInfo
		}
		if info.Mode().Perm()&^mode != 0 {
			return os.Chmod(path, info.Mode().Perm()&mode)
		}
		return nil
	})
}

// historyActive returns the repository when history is on, there is one,
// git works and this is no dry run; ok=false otherwise. A missing git is
// warned about once per process.
func historyActive() (historyRepo, bool) {
	if !HistoryEnabled() || core.DryRun() {
		return historyRepo{}, false
	}
	repo, err := openHistoryRepo()
	if err != nil {
		if !historyMissingWarned {
			historyMissingWarned = true
			core.LogWarn(err, "History of chemOrc's files is on, but git is not usable; nothing is recorded. Install git, or turn the history off with `%s system history disable`", core.CommandForCLI)
		}
		return historyRepo{}, false
	}
	if !HistoryRepoExists() {
		if !historyMissingWarned {
			historyMissingWarned = true
			core.LogWarn(nil, "History of chemOrc's files is on, but %s is missing; nothing is recorded. Turn it off and on again (`system history disable`, then `enable`) to start a new one.", repo.gitDir)
		}
		return historyRepo{}, false
	}
	return repo, true
}

// historyFailed reports a recording failure: a warning, never an error.
func historyFailed(err error) {
	core.LogWarn(err, "Could not record this change in chemOrc's history; the action itself is not affected")
}

// HistoryNote sets the summary of the running action's commit (e.g.
// "ELN 3.1.5 → 4.0.2"); without one, the commit names the changed files.
func HistoryNote(summary string) {
	historyMu.Lock()
	defer historyMu.Unlock()
	historyNote = summary
}

// HistoryBeforeAction commits hand edits made since the last commit as
// HistoryMsgOutside, so the action's own commit shows only its effect.
// Call it before an action that may change chemOrc's files.
func HistoryBeforeAction(iface string) {
	historyMu.Lock()
	defer historyMu.Unlock()
	historyNote = ""
	repo, ok := historyActive()
	if !ok {
		return
	}
	if _, err := repo.commitIfChanged(iface, func([]string) string { return core.HistoryMsgOutside }); err != nil {
		historyFailed(err)
	}
}

// HistoryRecord commits what action changed, if anything: subject
// "<action> <instance>: <summary>". failed marks an action that ended with
// an error (whatever it changed is still recorded, so the next action's
// commit doesn't carry it).
func HistoryRecord(action, iface string, failed bool) {
	historyMu.Lock()
	defer historyMu.Unlock()
	note := historyNote
	historyNote = ""
	repo, ok := historyActive()
	if !ok {
		return
	}
	_, err := repo.commitIfChanged(iface, func(changed []string) string {
		return historySubject(action, changed, note, failed)
	})
	if err != nil {
		historyFailed(err)
	}
}

// historySubject builds "<action> <instances>: <summary>".
func historySubject(action string, changed []string, note string, failed bool) string {
	subject := action
	if names := historyInstancesOf(changed); len(names) > 0 {
		subject += " " + strings.Join(names, ",")
	}
	summary := note
	if summary == "" {
		const shown = 3
		summary = strings.Join(changed[:min(shown, len(changed))], ", ")
		if len(changed) > shown {
			summary += core.ToSprintf(" and %d more", len(changed)-shown)
		}
	}
	subject += ": " + summary
	if failed {
		subject += " (failed)"
	}
	return subject
}

// historyInstancesOf names the instances whose folders changed paths are in.
func historyInstancesOf(changed []string) []string {
	byFolder := map[string]string{}
	if instances, err := core.GetInstances(); err == nil {
		for name, inst := range instances {
			byFolder[inst.Name] = name
		}
	}
	seen := map[string]bool{}
	var names []string
	for _, path := range changed {
		parts := strings.SplitN(path, "/", 3)
		if len(parts) < 3 || parts[0] != core.InstancesWord {
			continue
		}
		name := parts[1]
		if given, ok := byFolder[name]; ok {
			name = given
		}
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// HistoryEnable turns the history on: checks for git, creates the
// repository (or reuses the one kept by an earlier `disable`), saves
// history.enabled and commits the current state.
func HistoryEnable(iface string) error {
	historyMu.Lock()
	defer historyMu.Unlock()
	if !core.ExistingFile(core.Conf.ConfigFileUsed()) {
		return core.ToError("there is no %s in this folder yet; create an instance first", core.DefaultConfigFilepath)
	}
	repo, err := openHistoryRepo()
	if err != nil {
		return err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would turn on the history of chemOrc's files in %s.", repo.gitDir)
		return nil
	}
	existed, wasOn := HistoryRepoExists(), HistoryEnabled()
	if !existed {
		if err := repo.init(); err != nil {
			return core.ToError("cannot create the history repository: %w", err)
		}
	}
	if !wasOn {
		if err := core.ReplaceAndWrite(core.JoinKey(core.HistoryWord, "enabled"), true); err != nil {
			return core.ToError("cannot save %s: %w", core.JoinKey(core.HistoryWord, "enabled"), err)
		}
	}
	committed, err := repo.commitIfChanged(iface, func([]string) string { return core.HistoryMsgEnabled })
	if err != nil {
		return core.ToError("the history is on, but the first record failed: %w", err)
	}
	if errModes := repo.restrictModes(); errModes != nil {
		core.LogWarn(errModes, "Could not make %s readable by its owner only", filepath.Dir(repo.gitDir))
	}
	switch {
	case wasOn && existed:
		core.LogInfo("The history of chemOrc's files is already on, in %s.", filepath.Dir(repo.gitDir))
	case !existed:
		core.LogInfo("The history of chemOrc's files is on, in %s.", filepath.Dir(repo.gitDir))
	case committed:
		core.LogInfo("The history of chemOrc's files is on again; the changes since it was turned off are recorded.")
	default:
		core.LogInfo("The history of chemOrc's files is on again.")
	}
	return nil
}

// HistoryDisable turns the history off. The repository stays unless
// deleteRepo: deleting it is how the secrets in it are dropped.
func HistoryDisable(deleteRepo bool) error {
	historyMu.Lock()
	defer historyMu.Unlock()
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would turn off the history of chemOrc's files (delete the repository: %t).", deleteRepo)
		return nil
	}
	if HistoryEnabled() {
		if err := core.ReplaceAndWrite(core.JoinKey(core.HistoryWord, "enabled"), false); err != nil {
			return core.ToError("cannot save %s: %w", core.JoinKey(core.HistoryWord, "enabled"), err)
		}
	}
	dir := core.WorkPath(core.HistoryDirName)
	if deleteRepo {
		if err := os.RemoveAll(historyGitDir()); err != nil {
			return core.ToError("the history is off, but %s could not be deleted: %w", historyGitDir(), err)
		}
		_ = os.Remove(dir) // only if empty
		core.LogInfo("The history of chemOrc's files is off, and its repository is deleted.")
		return nil
	}
	if HistoryRepoExists() {
		core.LogInfo("The history of chemOrc's files is off. Its repository stays in %s (it holds secrets: delete it with `%s system history disable --delete`).", dir, core.CommandForCLI)
	} else {
		core.LogInfo("The history of chemOrc's files is off.")
	}
	return nil
}

// RemoveAtUninstall deletes the history, which holds the secrets of the
// installation and of its instances, and records nothing more in this run.
func RemoveAtUninstall() {
	historyMu.Lock()
	defer historyMu.Unlock()
	if !HistoryRepoExists() {
		return
	}
	core.Conf.Set(core.JoinKey(core.HistoryWord, "enabled"), false)
	if err := os.RemoveAll(historyGitDir()); err != nil {
		core.LogWarn(err, "Could not delete %s: delete it yourself, it holds secrets", historyGitDir())
		return
	}
	_ = os.Remove(core.WorkPath(core.HistoryDirName)) // only if empty
	core.LogInfo("Deleted the history of chemOrc's files, which held secrets.")
}

// HistoryEntry is one record of the history.
type HistoryEntry struct {
	ID      string // short commit id
	Date    string // local time, "2006-01-02 15:04:05"
	Subject string
}

// historyValidID: commit ids as `system history list` shows them; never
// anything git could read as an option or a revision expression.
var historyValidID = regexp.MustCompile(`^[0-9a-fA-F]{4,40}$`)

// historyForReading returns the repository for list/show/diff/restore/prune:
// the history must be on and exist, and git must work.
func historyForReading() (historyRepo, error) {
	if !HistoryEnabled() {
		return historyRepo{}, core.ToError("the history of chemOrc's files is off; turn it on with `%s system history enable`", core.CommandForCLI)
	}
	repo, err := openHistoryRepo()
	if err != nil {
		return historyRepo{}, err
	}
	if !HistoryRepoExists() || !repo.hasHead() {
		return historyRepo{}, core.ToError("the history of chemOrc's files is on, but %s has no records; turn it off and on again to start a new one", repo.gitDir)
	}
	return repo, nil
}

// resolve turns an id from `list` into a full commit id.
func (r historyRepo) resolve(id string) (string, error) {
	if !historyValidID.MatchString(id) {
		return "", core.ToError("%q is not an id from `%s system history list`", id, core.CommandForCLI)
	}
	out, err := r.run("rev-parse", "--verify", "--quiet", id+"^{commit}")
	if err != nil && historyExitCode(err) == 1 { // --quiet: 1 is "no such commit"
		return "", core.ToError("there is no entry %s in the history (see `%s system history list`)", id, core.CommandForCLI)
	}
	if err != nil {
		return "", core.ToError("cannot look up the entry %s in the history: %w", id, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// historyDateFormat: dates in local time, as list and show print them.
const historyDateFormat = "--date=format-local:%Y-%m-%d %H:%M:%S"

// HistoryList returns the records, newest first.
func HistoryList() ([]HistoryEntry, error) {
	historyMu.Lock()
	defer historyMu.Unlock()
	repo, err := historyForReading()
	if err != nil {
		return nil, err
	}
	out, err := repo.run("log", "--no-color", historyDateFormat, "--format=%h%x1f%ad%x1f%s", "HEAD", "--")
	if err != nil {
		return nil, err
	}
	var entries []HistoryEntry
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if parts := strings.SplitN(line, "\x1f", 3); len(parts) == 3 {
			entries = append(entries, HistoryEntry{ID: parts[0], Date: parts[1], Subject: parts[2]})
		}
	}
	return entries, nil
}

// HistoryShow describes one record: its message and the files it changed.
func HistoryShow(id string) (string, error) {
	historyMu.Lock()
	defer historyMu.Unlock()
	repo, err := historyForReading()
	if err != nil {
		return "", err
	}
	full, err := repo.resolve(id)
	if err != nil {
		return "", err
	}
	out, err := repo.run("show", "--no-color", "--no-renames", "--name-status", historyDateFormat, "--format=%h  %ad%n%n%B", full, "--")
	return string(out), err
}

// HistoryDiff shows the changes of one record (only from given), or
// between two (from, then to). chemOrc's configuration files (they hold the
// installation's key and passwords) are compared with their secrets
// replaced, as the file explorer and the support bundle show them.
func HistoryDiff(from, to string) (string, error) {
	historyMu.Lock()
	defer historyMu.Unlock()
	repo, err := historyForReading()
	if err != nil {
		return "", err
	}
	fullFrom, err := repo.resolve(from)
	if err != nil {
		return "", err
	}
	plain := []string{"--no-color", "--no-ext-diff", "--no-textconv", "--no-renames"}
	older, newer := fullFrom+"^", fullFrom
	var args []string
	if to == "" {
		args = append(append([]string{"show"}, plain...), "--format=", "--patch", fullFrom, "--")
		if _, errParent := repo.run("rev-parse", "--verify", "--quiet", older); errParent != nil {
			older = "" // the first record: everything is new
		}
	} else {
		fullTo, errTo := repo.resolve(to)
		if errTo != nil {
			return "", errTo
		}
		older, newer = fullFrom, fullTo
		args = append(append([]string{"diff"}, plain...), fullFrom, fullTo, "--")
	}
	out, err := repo.run(args...)
	if err != nil {
		return "", err
	}
	var text strings.Builder
	text.WriteString(withoutFiles(string(out), historyRedactedFiles))
	for _, name := range historyRedactedFiles {
		part, errPart := repo.redactedDiff(name, older, newer)
		if errPart != nil {
			return "", errPart
		}
		text.WriteString(part)
	}
	return text.String(), nil
}

// withoutFiles is a git patch without the sections of the files names.
func withoutFiles(patch string, names []string) string {
	var kept strings.Builder
	skip := false
	for _, line := range strings.SplitAfter(patch, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			skip = false
			for _, name := range names {
				if strings.HasPrefix(line, "diff --git a/"+name+" b/"+name) {
					skip = true
				}
			}
		}
		if !skip {
			kept.WriteString(line)
		}
	}
	return kept.String()
}

// historyRedactedFiles are compared with their secrets replaced.
var historyRedactedFiles = []string{core.DefaultConfigFilepath, core.DebugConfigFilename}

// redactedDiff is the diff of name between the records older and newer
// ("" for none), both sides with their secrets replaced; "" when it didn't
// change.
func (r historyRepo) redactedDiff(name, older, newer string) (string, error) {
	side := func(rev string) []byte {
		if rev == "" {
			return nil
		}
		content, err := r.run("show", rev+":"+name)
		if err != nil {
			return nil // not in that record
		}
		return core.RedactYAML(content)
	}
	a, b := side(older), side(newer)
	if bytes.Equal(a, b) {
		return "", nil
	}
	dir, err := os.MkdirTemp("", "chemorc-history-diff-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	pathA, pathB := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(pathA, a, 0o600); err != nil {
		return "", err
	}
	if err := os.WriteFile(pathB, b, 0o600); err != nil {
		return "", err
	}
	out, err := r.runIn(dir, "diff", "--no-index", "--no-color", "--no-ext-diff", "--no-textconv", "a", "b")
	if err != nil && len(out) == 0 {
		return "", err // --no-index exits 1 when the files differ, with the diff
	}
	text := string(out)
	text = strings.Replace(text, "diff --git a/a b/b", "diff --git a/"+name+" b/"+name, 1)
	text = strings.Replace(text, "--- a/a", "--- a/"+name, 1)
	text = strings.Replace(text, "+++ b/b", "+++ b/"+name, 1)
	return text, nil
}

// historyInstanceRunning reports whether an instance is running; a variable
// so tests need no Docker.
var historyInstanceRunning = func(givenName string) bool {
	return core.InstanceStatus(givenName) == core.StatusUp
}

// HistoryRestoreResult is what HistoryRestore did.
type HistoryRestoreResult struct {
	ID       string   // the entry restored to
	Restored []string // files put back as they were in ID
	Kept     []string // files that didn't exist in ID, left as they are
	// ComposeRestored: instances whose compose.yml was put back. Its ELN
	// version may predate the database's (roll back with `instance backup restore`).
	ComposeRestored []string
}

// historyConfigInstances parses the instances section of a chem_orc.yml.
func historyConfigInstances(content []byte) map[string]any {
	var parsed map[string]any
	if yaml.Unmarshal(content, &parsed) != nil {
		return nil
	}
	instances, _ := core.LowercaseKeys(parsed[core.InstancesWord]).(map[string]any)
	return instances
}

// historyAffectedInstances names the instances (as in chem_orc.yml) that a
// restore of changed paths touches: their folder changes, or their entry in
// chem_orc.yml does.
func historyAffectedInstances(repo historyRepo, target string, changed []string) []string {
	current, _ := os.ReadFile(filepath.Join(repo.workTree, core.DefaultConfigFilepath))
	currentInstances := historyConfigInstances(current)
	var targetInstances map[string]any
	if old, err := repo.run("cat-file", "blob", target+":"+core.DefaultConfigFilepath); err == nil {
		targetInstances = historyConfigInstances(old)
	}
	byFolder := map[string]string{}
	for _, instances := range []map[string]any{targetInstances, currentInstances} {
		for name, entry := range instances {
			if fields, ok := entry.(map[string]any); ok {
				if folder, ok := fields["name"].(string); ok {
					byFolder[folder] = name
				}
			}
		}
	}
	affected := map[string]bool{}
	for _, path := range changed {
		if path == core.DefaultConfigFilepath {
			for name := range currentInstances {
				if !reflect.DeepEqual(currentInstances[name], targetInstances[name]) {
					affected[name] = true
				}
			}
			continue
		}
		if parts := strings.SplitN(path, "/", 3); len(parts) == 3 && parts[0] == core.InstancesWord {
			if name, ok := byFolder[parts[1]]; ok {
				affected[name] = true
			}
		}
	}
	names := make([]string, 0, len(affected))
	for name := range affected {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// HistoryRestore puts chemOrc's files back as they were in the entry id,
// and records that as a new entry. Files only: volumes, images and
// containers stay as they are, so it refuses while an instance the restore
// touches is running. Files that didn't exist in id are left alone.
// Afterwards chem_orc.yml is read again.
func HistoryRestore(id, iface string) (HistoryRestoreResult, error) {
	historyMu.Lock()
	defer historyMu.Unlock()
	result := HistoryRestoreResult{ID: id}
	repo, err := historyForReading()
	if err != nil {
		return result, err
	}
	target, err := repo.resolve(id)
	if err != nil {
		return result, err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would put chemOrc's files back as they were in %s.", id)
		return result, nil
	}
	if _, err := repo.commitIfChanged(iface, func([]string) string { return core.HistoryMsgOutside }); err != nil {
		return result, core.ToError("cannot record the current state before the restore: %w", err)
	}
	out, err := repo.run("diff", "--name-only", "-z", "--no-renames", target, "HEAD", "--")
	if err != nil {
		return result, err
	}
	var changed []string
	for name := range strings.SplitSeq(string(out), "\x00") {
		if name != "" {
			changed = append(changed, name)
		}
	}
	if len(changed) == 0 {
		core.LogInfo("chemOrc's files are already as they were in %s.", id)
		return result, nil
	}
	var running []string
	for _, name := range historyAffectedInstances(repo, target, changed) {
		if core.InstanceValidate(name) == nil && historyInstanceRunning(name) {
			running = append(running, name)
		}
	}
	if len(running) > 0 {
		return result, core.ToError("the restore changes the files of %s, which is running; turn it off first (`%s off -i <name>`): a restore puts back files only, not containers or data", strings.Join(running, ", "), core.CommandForCLI)
	}
	out, err = repo.run("ls-tree", "-r", "-z", "--name-only", target, "--")
	if err != nil {
		return result, err
	}
	inTarget := map[string]bool{}
	for name := range strings.SplitSeq(string(out), "\x00") {
		inTarget[name] = name != ""
	}
	for _, path := range changed {
		if !inTarget[path] {
			result.Kept = append(result.Kept, path)
			continue
		}
		if err := repo.restoreFile(target, path); err != nil {
			// What was put back already stays: record it, so the next
			// action isn't blamed for it.
			if len(result.Restored) > 0 {
				if _, errRecord := repo.commitIfChanged(iface, func([]string) string { return core.ToSprintf(core.HistoryMsgRestore, id) }); errRecord != nil {
					core.LogWarn(errRecord, "Could not record the files the failed restore had put back")
				}
			}
			return result, core.ToError("the restore stopped at %s; %d file(s) were put back before it (recorded in the history): %w", path, len(result.Restored), err)
		}
		result.Restored = append(result.Restored, path)
		if parts := strings.SplitN(path, "/", 3); len(parts) == 3 && parts[0] == core.InstancesWord && parts[2] == core.ComposeFilename {
			result.ComposeRestored = append(result.ComposeRestored, parts[1])
		}
	}
	// Read the restored configuration again; record the restore either way,
	// so its files aren't blamed on the next action.
	var errReload error
	if slices.Contains(result.Restored, core.DefaultConfigFilepath) {
		errReload = historyReloadConfig()
	}
	short := id
	if len(short) > 12 {
		short = short[:12]
	}
	if _, err := repo.commitIfChanged(iface, func([]string) string { return core.ToSprintf(core.HistoryMsgRestore, short) }); err != nil {
		return result, core.ToError("the files are restored, but recording that failed: %w", err)
	}
	return result, errReload
}

// HistoryPrune restarts the history at the current state: one new entry
// with no past, and every older object garbage-collected. It is the way to
// drop the secrets of removed instances (and old keys) from the history.
func HistoryPrune(iface string) error {
	historyMu.Lock()
	defer historyMu.Unlock()
	repo, err := historyForReading()
	if err != nil {
		return err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would prune the history of chemOrc's files to the current state.")
		return nil
	}
	if _, err := repo.stage(); err != nil {
		return err
	}
	tree, err := repo.run("write-tree")
	if err != nil {
		return err
	}
	commit, err := repo.run("commit-tree", strings.TrimSpace(string(tree)), "-m", core.HistoryMsgPruned, "-m", historyTrailers(iface))
	if err != nil {
		return err
	}
	if _, err := repo.run("update-ref", "HEAD", strings.TrimSpace(string(commit))); err != nil {
		return err
	}
	if _, err := repo.run("reflog", "expire", "--expire=now", "--all"); err != nil {
		return err
	}
	if _, err := repo.run("gc", "--quiet", "--prune=now"); err != nil {
		return err
	}
	if err := repo.restrictModes(); err != nil {
		core.LogWarn(err, "Could not make %s readable by its owner only", filepath.Dir(repo.gitDir))
	}
	core.LogInfo("The history of chemOrc's files now starts at the current state; older entries and the secrets in them are gone.")
	return nil
}

// restoreFile writes path as it was in commit target, keeping the mode of
// the file it replaces (the owner's only for a file that is new).
func (r historyRepo) restoreFile(target, path string) error {
	if filepath.IsAbs(path) || slices.Contains(strings.Split(path, "/"), "..") {
		return core.ToError("refusing to restore %q: not a path below the work folder", path)
	}
	content, err := r.run("cat-file", "blob", target+":"+path)
	if err != nil {
		return err
	}
	dest := filepath.Join(r.workTree, filepath.FromSlash(path))
	// an instance's containers may write to some of its folders
	if parts := strings.SplitN(path, "/", 3); len(parts) == 3 && parts[0] == core.InstancesWord {
		if err := core.RefuseLinks(filepath.Join(r.workTree, parts[0], parts[1]), filepath.FromSlash(parts[2])); err != nil {
			return core.ToError("refusing to restore %s: %w", path, err)
		}
	}
	mode := core.PrivateFileMode
	if info, errStat := os.Lstat(dest); errStat == nil {
		if !info.Mode().IsRegular() {
			return core.ToError("refusing to restore %s: it is not a regular file now", path)
		}
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return core.ToError("cannot restore %s: %w", path, err)
	}
	f, err := os.CreateTemp(filepath.Dir(dest), ".chemorc-restore-*")
	if err != nil {
		return core.ToError("cannot restore %s: %w", path, err)
	}
	tmp := f.Name()
	_, err = f.Write(content)
	if errClose := f.Close(); err == nil {
		err = errClose
	}
	if err != nil {
		_ = os.Remove(tmp)
		return core.ToError("cannot restore %s: %w", path, err)
	}
	if err := os.Chmod(tmp, mode); err != nil {
		_ = os.Remove(tmp)
		return core.ToError("cannot restore %s: %w", path, err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return core.ToError("cannot restore %s: %w", path, err)
	}
	return nil
}

// historyReloadConfig reads the restored chem_orc.yml again. The history
// stays on, whatever the restored file says.
func historyReloadConfig() error {
	if err := core.ValidateConfig(core.Conf.ConfigFileUsed()); err != nil {
		return core.ToError("the restored %s does not pass validation; fix it, or restore another entry: %w", core.DefaultConfigFilepath, err)
	}
	if err := core.Conf.Reload(); err != nil {
		return core.ToError("cannot read the restored %s: %w", core.DefaultConfigFilepath, err)
	}
	core.SetCurrentInstance(core.Conf.GetString(core.JoinKey(core.StateWord, core.SelectorWord)))
	if !HistoryEnabled() {
		core.Conf.Set(core.JoinKey(core.HistoryWord, "enabled"), true)
		if err := core.WriteConfig(false); err != nil {
			return core.ToError("cannot keep the history on in the restored %s: %w", core.DefaultConfigFilepath, err)
		}
	}
	return nil
}

// StubLookup replaces how the history finds its binary (and forgets what it
// found); the returned function puts everything back. For tests of other
// packages.
func StubLookup(lookup func(string) (string, error)) (restore func()) {
	orig := historyLookPath
	historyLookPath = lookup
	resetHistoryState()
	return func() { historyLookPath = orig; resetHistoryState() }
}
