package patch

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/patchfeed"
)

// instance settings patch wraps `chemotion patch` of the eln image (ELN 4.x; the
// bakery's /embed/scripts/patch.sh). The image keeps the patches as git
// commits on top of the release tag in the app volume (/chemotion/app), so
// the image is the only record of them: chemOrc stores none. Changes take
// effect at the next start of eln and worker, which run the migrations and
// recompile the assets then.
//
// The command runs in the running eln container (`compose exec`), or, when
// eln is not running, in a one-off eln container (`compose run`): it
// has the same image and the same app volume and /shared mount, and it
// starts nothing else (--no-deps), so patching a stopped instance does not
// start it.

// ErrPatchUnsupported: the instance's image has no `chemotion patch`.
var ErrPatchUnsupported = errors.New("this image has no `chemotion patch` (it came with ELN 4.0); upgrade the instance to patch it")

var (
	// patchRemoteRepo: the remote git addresses a patch may be fetched
	// from, with no space or control character (ASCII 0-32 and 127) in them. A path inside the
	// container (/etc, ./repo), file: and transport helpers (ext::) are not.
	patchRemoteRepo = regexp.MustCompile(`^(?:(?:https|ssh|git)://[^\x00-\x20\x7f/@:?#-][^\x00-\x20\x7f]*|[A-Za-z0-9_][A-Za-z0-9._-]*@[A-Za-z0-9][A-Za-z0-9.-]*:[^\x00-\x20\x7f:][^\x00-\x20\x7f]*)$`)
	patchFullSHA    = regexp.MustCompile(`^[0-9a-f]{40}$`)
	patchSHA        = regexp.MustCompile(`^[0-9a-f]{4,40}$`)
	patchEntryLine  = regexp.MustCompile(`^\s{2}([0-9a-f]{4,40}) (\d{4}-\d{2}-\d{2}) (.*)$`)
	patchFromLine   = regexp.MustCompile(`^\s+from:\s?(.*)$`)
	patchOnTopOf    = regexp.MustCompile(`patches on top of (\S+)`)
	patchNoPatches  = regexp.MustCompile(`no patches: .* is the (\S+) release tree`)
)

// PatchEntry is one patch on top of the release, as `chemotion patch list`
// shows it. A revert made with `chemotion patch revert` is not an entry of
// its own: it marks the patch it reverts (Reverted, RevertedBy).
type PatchEntry struct {
	SHA        string `json:"sha"`
	Date       string `json:"date"`
	Subject    string `json:"subject"`
	Source     string `json:"source"`
	Reverted   bool   `json:"reverted"`
	RevertedBy string `json:"revertedBy,omitempty"`
}

// PatchList is the state of an instance's app volume: the release tag and
// the patches on top of it, oldest first.
type PatchList struct {
	Release string       `json:"release"`
	Patches []PatchEntry `json:"patches"`
}

// Applied counts the patches that are not reverted.
func (l PatchList) Applied() int {
	n := 0
	for _, p := range l.Patches {
		if !p.Reverted {
			n++
		}
	}
	return n
}

// patchInstanceDir is the instance folder, or an error for an unknown name
// (GetInternalName would end the process instead).
func patchInstanceDir(givenName string) (string, error) {
	inst, err := core.GetInstance(givenName)
	if err != nil || inst.Name == "" {
		return "", core.ToError("no such instance: %s", givenName)
	}
	return core.WorkPath(core.InstancesWord, inst.Name), nil
}

// ELNRunning reports whether the instance's eln container runs, i.e.
// whether a patch change needs a restart to take effect now.
func ELNRunning(givenName string) (bool, error) {
	dir, err := patchInstanceDir(givenName)
	if err != nil {
		return false, err
	}
	running, err := core.RunningComposeServices(dir)
	if err != nil {
		return false, err
	}
	return running[core.PrimaryService], nil
}

// runChemotionPatch runs `chemotion patch <args>` for the instance and
// returns its output without bash's job-control noise.
func runChemotionPatch(givenName string, args ...string) (string, error) {
	dir, err := patchInstanceDir(givenName)
	if err != nil {
		return "", err
	}
	running, err := core.RunningComposeServices(dir)
	if err != nil {
		return "", err
	}
	var argv []string
	if running[core.PrimaryService] {
		argv = []string{"compose", "exec", "-T", core.PrimaryService}
	} else {
		argv = compose.ElnOneOffArgv([]string{"-T"})
	}
	argv = append(argv, "chemotion", "patch")
	argv = append(argv, args...)
	out, errExec := core.ExecCommandDir(dir, nil, core.Virtualizer, argv...)
	text := core.CleanPatchOutput(string(out))
	if strings.Contains(text, core.PatchUnsupportedMarker) {
		return text, core.ToError("%s: %w", givenName, ErrPatchUnsupported)
	}
	if errExec != nil {
		return text, core.ToError("`chemotion patch %s` failed: %s", strings.Join(args, " "), patchFailure(text, errExec))
	}
	return text, nil
}

// patchFailure picks the image's own error lines out of its output.
func patchFailure(text string, err error) string {
	var msgs []string
	for line := range strings.SplitSeq(text, "\n") {
		if _, after, ok := strings.Cut(line, "[patch] ERROR: "); ok {
			msgs = append(msgs, after)
		}
	}
	if len(msgs) > 0 {
		return strings.Join(msgs, "; ")
	}
	if text != "" {
		lines := strings.Split(text, "\n")
		if len(lines) > 3 {
			lines = lines[len(lines)-3:]
		}
		return strings.Join(lines, "; ")
	}
	return err.Error()
}

// ListPatches asks the image which patches its app volume holds. It fails
// with ErrPatchUnsupported on images without the command, so it is also
// the support check before every change.
func ListPatches(givenName string) (PatchList, error) {
	out, err := runChemotionPatch(givenName, "list")
	if err != nil {
		return PatchList{}, err
	}
	if core.DryRun() {
		return PatchList{}, nil
	}
	return parsePatchList(out)
}

// parsePatchList reads the output of `chemotion patch list`:
//
//	[patch] patches on top of v4.0.2 (git describe: ...):
//	  989d489 2026-11-10 Fix the README
//	        from: 0001-Fix-the-README.patch <sha>
//	  1a2b3c4 2026-11-10 Revert "Fix the README"
//	        from:
func parsePatchList(out string) (PatchList, error) {
	var list PatchList
	var all []PatchEntry
	header := false
	skipFrom := false // the "from:" line after a repeated entry belongs to the first one
	for line := range strings.SplitSeq(out, "\n") {
		if m := patchNoPatches.FindStringSubmatch(line); m != nil {
			return PatchList{Release: m[1]}, nil
		}
		if m := patchOnTopOf.FindStringSubmatch(line); m != nil {
			list.Release, header = m[1], true
			continue
		}
		if !header {
			continue
		}
		if m := patchEntryLine.FindStringSubmatch(line); m != nil {
			subject, marked := strings.CutSuffix(m[3], " (reverted)")
			if i := repeatedPatch(all, m[1]); i >= 0 {
				// listed again (applied, then reverted): one row
				if marked {
					all[i].Reverted = true
				}
				skipFrom = true
				core.ZLog.Debug().Str("sha", m[1]).Msg("The patch list names a patch twice; folded into one row")
				continue
			}
			all = append(all, PatchEntry{SHA: m[1], Date: m[2], Subject: subject, Reverted: marked})
			skipFrom = false
		} else if m := patchFromLine.FindStringSubmatch(line); m != nil && len(all) > 0 && !skipFrom {
			all[len(all)-1].Source = strings.TrimSpace(m[1])
		}
	}
	if !header {
		return PatchList{}, core.ToError("could not read the output of `chemotion patch list`: %s", out)
	}
	list.Patches = foldReverts(all)
	return list, nil
}

// repeatedPatch is the index in all of the entry sha names again (one SHA
// may be the other's abbreviation), or -1.
func repeatedPatch(all []PatchEntry, sha string) int {
	for i, e := range all {
		if strings.HasPrefix(e.SHA, sha) || strings.HasPrefix(sha, e.SHA) {
			return i
		}
	}
	return -1
}

// revertedSubject is the subject of the commit that a revert (git's
// `Revert "<subject>"`) or a revert of a revert (`Reapply "<subject>"` in
// newer git) undoes.
func revertedSubject(subject string) (string, bool) {
	if inner, ok := strings.CutPrefix(subject, `Revert "`); ok && strings.HasSuffix(inner, `"`) {
		return strings.TrimSuffix(inner, `"`), true
	}
	if inner, ok := strings.CutPrefix(subject, `Reapply "`); ok && strings.HasSuffix(inner, `"`) {
		return `Revert "` + inner, true
	}
	return "", false
}

// foldReverts folds the revert commits into the patches they undo: the
// image lists `patch revert` as an entry of its own. A patch is reverted
// when its revert is in effect (a revert can itself be reverted). A revert
// whose patch isn't in the list stays an entry.
func foldReverts(all []PatchEntry) []PatchEntry {
	reverts := make([]int, len(all))    // index of the entry this one reverts, or -1
	revertedBy := make([]int, len(all)) // index of the entry that reverts this one, or -1
	for i := range all {
		reverts[i], revertedBy[i] = -1, -1
	}
	for i := range all {
		subject, ok := revertedSubject(all[i].Subject)
		if !ok {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if revertedBy[j] == -1 && all[j].Subject == subject {
				revertedBy[j], reverts[i] = i, j
				break
			}
		}
	}
	var inEffect func(i int) bool
	inEffect = func(i int) bool { return revertedBy[i] == -1 || !inEffect(revertedBy[i]) }
	out := []PatchEntry{}
	for i, e := range all {
		if reverts[i] != -1 {
			continue
		}
		if !inEffect(i) {
			e.Reverted, e.RevertedBy = true, all[revertedBy[i]].SHA
		}
		out = append(out, e)
	}
	return out
}

// PatchSnapshot is the snapshot before a patch change (a seam for tests).
var PatchSnapshot = backup.InstanceSnapshot

// beforePatchChange checks that the image can patch, runs check on its
// patch list (nil: none), and snapshots the instance: a patch's migrations
// change the database, which a reset or revert of the patch does not
// undo.
func beforePatchChange(givenName string, check func(PatchList) error) (PatchList, error) {
	list, err := ListPatches(givenName)
	if err != nil {
		return list, err
	}
	if check != nil {
		if err := check(list); err != nil {
			return list, err
		}
	}
	core.LogInfo("Taking a snapshot of %s before changing its patches...", givenName)
	if err := PatchSnapshot(givenName, core.PortionFull); err != nil {
		return list, core.ToError("the snapshot before patching failed, nothing was patched: %w", err)
	}
	return list, nil
}

// feedPatchesCheck refuses a local patch on an instance with feed patches
// applied, unless the admin has checked that they fit together
// (feedChecked): chemOrc does not.
func feedPatchesCheck(givenName string, feedChecked bool) func(PatchList) error {
	return func(list PatchList) error {
		applied := FeedPatches(list)
		if len(applied) == 0 {
			return nil
		}
		var items []string
		for id, v := range applied {
			items = append(items, core.ToSprintf("%s v%d", id, v))
		}
		slices.Sort(items)
		if !feedChecked {
			return &ConfirmationNeeded{Kind: ConfirmFeedPatches, Flag: "local-patches-checked", Items: items,
				Message: "This instance has feed patches. A local patch goes on top of them, and " + LocalPatchesWarning}
		}
		core.LogDecision(givenName, "local patch").Str("choice", "agreed").Strs("feed_patches", items).
			Str("reason", "the admin checked the local patch against the feed patches").Msg("Adding a local patch next to feed patches")
		return nil
	}
}

// AddPatchFromRepo applies commits of a chemotion_ELN repository (full
// SHAs). The container fetches them, so it is refused when air-gapped.
// feedChecked says the admin made sure they fit with the feed patches the
// instance has (ConfirmationNeeded otherwise).
func AddPatchFromRepo(givenName, repoURL string, shas []string, feedChecked bool) (_ string, err error) {
	done := core.ActionStart("patch add", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("patching of " + givenName)(&err)
	if core.Airgapped() {
		return "", core.ToError("this installation is air-gapped, and adding patches from a repository makes the container fetch them from the network; add `git format-patch` files instead")
	}
	if repoURL == "" || strings.HasPrefix(repoURL, "-") {
		return "", core.ToError("%q is not a repository URL", repoURL)
	}
	if !patchRemoteRepo.MatchString(repoURL) {
		return "", core.ToError("%q is not a repository address the container may fetch from: use an https:// or ssh:// address, or user@host:path", repoURL)
	}
	if len(shas) == 0 {
		return "", core.ToError("give the full SHA of at least one commit of %s", repoURL)
	}
	for i, sha := range shas {
		shas[i] = strings.ToLower(sha)
		if !patchFullSHA.MatchString(shas[i]) {
			return "", core.ToError("%q is not a full 40-character commit SHA", sha)
		}
	}
	before, err := beforePatchChange(givenName, func(list PatchList) (err error) {
		if shas, err = notYetApplied(givenName, list, shas, func(sha string) string { return sha }); err != nil {
			return err
		}
		return feedPatchesCheck(givenName, feedChecked)(list)
	})
	if err != nil {
		return "", err
	}
	out, err := runChemotionPatch(givenName, append([]string{"add", repoURL}, shas...)...)
	if err == nil {
		saveTraceAfterChange(givenName, before, true)
	}
	return out, err
}

// patchFilesAt lists the patch files a host path stands for: the file
// itself, or the *.patch files directly in a folder (what the image takes
// from a folder), sorted. Each must be `git format-patch` output.
func patchFilesAt(hostPath string) (files []string, single bool, err error) {
	info, err := os.Stat(hostPath)
	if err != nil {
		return nil, false, core.ToError("cannot read %s: %w", hostPath, err)
	}
	if info.IsDir() {
		entries, err := os.ReadDir(hostPath)
		if err != nil {
			return nil, false, core.ToError("cannot read the folder %s: %w", hostPath, err)
		}
		for _, e := range entries {
			if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".patch") {
				files = append(files, filepath.Join(hostPath, e.Name()))
			}
		}
		if len(files) == 0 {
			return nil, false, core.ToError("there are no *.patch files in %s", hostPath)
		}
		slices.Sort(files)
	} else if info.Mode().IsRegular() {
		files, single = []string{hostPath}, true
	} else {
		return nil, false, core.ToError("%s is neither a file nor a folder", hostPath)
	}
	for _, f := range files {
		content, err := os.ReadFile(f)
		if err != nil {
			return nil, false, core.ToError("cannot read %s: %w", f, err)
		}
		if !strings.Contains(string(content), "\ndiff --git a/") {
			return nil, false, core.ToError("%s is not a `git format-patch` file", f)
		}
	}
	return files, single, nil
}

// AddPatchFromPath applies `git format-patch` files: one file, or the
// *.patch files in a folder, in name order. Works air-gapped. feedChecked
// as for AddPatchFromRepo.
func AddPatchFromPath(givenName, hostPath string, feedChecked bool) (_ string, err error) {
	done := core.ActionStart("patch add", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("patching of " + givenName)(&err)
	if _, err := patchInstanceDir(givenName); err != nil {
		return "", err
	}
	files, single, err := patchFilesAt(hostPath)
	if err != nil {
		return "", err
	}
	staged := make([]stagedFile, 0, len(files))
	for _, f := range files {
		content, err := os.ReadFile(f)
		if err != nil {
			return "", core.ToError("cannot read %s: %w", f, err)
		}
		staged = append(staged, stagedFile{name: filepath.Base(f), content: content})
	}
	before, err := beforePatchChange(givenName, func(list PatchList) (err error) {
		if staged, err = notYetApplied(givenName, list, staged, stagedFile.origin); err != nil {
			return err
		}
		return feedPatchesCheck(givenName, feedChecked)(list)
	})
	if err != nil {
		return "", err
	}
	out, err := addStaged(givenName, staged, single)
	if err == nil {
		saveTraceAfterChange(givenName, before, true)
	}
	return out, err
}

// stagedFile is a patch file to stage for the container.
type stagedFile struct {
	name    string
	content []byte
}

// patchOriginLine is the first line of `git format-patch` output, with the
// commit the patch was made from.
var patchOriginLine = regexp.MustCompile(`^From ([0-9a-f]{40}) `)

// origin is the commit a patch file was made from, "" when it doesn't say
// (`git format-patch --zero-commit` writes zeros).
func (f stagedFile) origin() string {
	m := patchOriginLine.FindSubmatch(f.content)
	if m == nil || strings.Trim(string(m[1]), "0") == "" {
		return ""
	}
	return string(m[1])
}

// notYetApplied leaves out the patches that are applied already, by the
// commit they come from, and refuses when none is left. git adds nothing for
// such a patch, but the image then writes its origin into the newest patch,
// which may be another one. A reverted patch can be added again.
func notYetApplied[T any](givenName string, list PatchList, patches []T, origin func(T) string) (left []T, err error) {
	var applied []string
next:
	for _, p := range patches {
		if o := strings.ToLower(origin(p)); o != "" {
			for _, e := range list.Patches {
				if !e.Reverted && slices.Contains(strings.FieldsFunc(e.Source, func(r rune) bool { return r == ' ' || r == ',' }), o) {
					applied = append(applied, core.ToSprintf("%s (%s)", e.SHA, e.Subject))
					continue next
				}
			}
		}
		left = append(left, p)
	}
	if len(applied) == 0 {
		return left, nil
	}
	names := strings.Join(applied, ", ")
	if len(left) == 0 {
		return nil, core.ToError("%s already has this: %s; nothing was changed", givenName, names)
	}
	core.LogDecision(givenName, "patch add").Str("choice", "skipped").Strs("applied", applied).Msg("Leaving out patches that are applied already")
	core.LogInfo("%s already has %s; adding the others.", givenName, names)
	return left, nil
}

// addStaged stages the files where the container sees them, runs
// `chemotion patch add` on the file (single) or the folder, and removes
// them again: eln copies shared/pullin into its app folder at every start.
func addStaged(givenName string, files []stagedFile, single bool) (string, error) {
	dir, err := patchInstanceDir(givenName)
	if err != nil {
		return "", err
	}
	stagingRoot := filepath.Join(dir, filepath.FromSlash(core.PatchStagingFolder))
	var stage string
	if core.DryRun() {
		stage = filepath.Join(stagingRoot, "add-dry-run")
		core.LogInfo("[DRY-RUN] would stage %d patch file(s) in %s", len(files), stage)
	} else {
		if err := os.MkdirAll(stagingRoot, 0755); err != nil {
			return "", core.ToError("cannot create %s: %w", stagingRoot, err)
		}
		if stage, err = os.MkdirTemp(stagingRoot, "add-"); err != nil {
			return "", core.ToError("cannot stage the patch files in %s: %w", stagingRoot, err)
		}
		defer func() {
			if errRm := os.RemoveAll(stage); errRm != nil {
				core.LogWarn(errRm, "Could not remove the staged patch files in %s; remove them by hand (eln copies %s into its app folder at every start).", stage, "shared/pullin")
			}
			_ = os.Remove(stagingRoot) // only if empty
		}()
		// The container may run as another user: let it read the files.
		if err := os.Chmod(stage, 0755); err != nil {
			return "", core.ToError("cannot stage the patch files in %s: %w", stage, err)
		}
		for _, f := range files {
			if err := os.WriteFile(filepath.Join(stage, f.name), f.content, 0644); err != nil {
				return "", core.ToError("cannot stage %s: %w", f.name, err)
			}
		}
	}
	target := path.Join(core.PatchContainerFolder, filepath.Base(stage))
	if single {
		target = path.Join(target, files[0].name)
	}
	return runChemotionPatch(givenName, "add", target)
}

// RevertPatch reverts one patch (a new commit in the app volume).
func RevertPatch(givenName, sha string) (_ string, err error) {
	done := core.ActionStart("patch revert", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("patching of " + givenName)(&err)
	sha = strings.ToLower(strings.TrimSpace(sha))
	if !patchSHA.MatchString(sha) {
		return "", core.ToError("%q is not a commit SHA (see instance settings patch list)", sha)
	}
	list, err := ListPatches(givenName)
	if err != nil {
		return "", err
	}
	found := false
	for _, p := range list.Patches {
		if !strings.HasPrefix(p.SHA, sha) && !strings.HasPrefix(sha, p.SHA) {
			continue
		}
		if p.Reverted {
			return "", core.ToError("patch %s (%s) is already reverted by %s", p.SHA, p.Subject, p.RevertedBy)
		}
		found = true
		if err := revertGuard(givenName, p, list); err != nil {
			return "", err
		}
	}
	// Checked before the snapshot: a SHA from an older list (adding a patch
	// again gives it a new SHA) would cost a full snapshot before the
	// image refused it.
	if !found && !core.DryRun() {
		return "", core.ToError("%s is not a patch of %s (see instance settings patch list)", sha, givenName)
	}
	if _, err := beforePatchChange(givenName, nil); err != nil {
		return "", err
	}
	out, err := runChemotionPatch(givenName, "revert", sha)
	if err == nil {
		saveTraceAfterChange(givenName, list, false)
	}
	return out, err
}

// revertGuard refuses to revert a feed patch while an applied feed patch
// requires it, and names those patches. Without a cached index it cannot
// tell, and says so in the log.
func revertGuard(givenName string, target PatchEntry, list PatchList) error {
	id, v, _, ok := patchfeed.ParseSubject(target.Subject)
	if !ok {
		return nil
	}
	deps, known := dependantsOf(id, FeedPatches(list))
	if !known {
		core.LogDecision(givenName, "patch revert").Str("choice", "allow").Str("patch", id).
			Str("reason", "no patch index cached: the patches that require it are unknown").Msgf("Reverting %s without knowing which patches require it", id)
		return nil
	}
	if len(deps) > 0 {
		slices.Sort(deps)
		core.LogDecision(givenName, "patch revert").Str("choice", "refuse").Str("patch", id).Strs("required_by", deps).
			Msgf("Refusing to revert %s v%d of %s: applied patches require it", id, v, givenName)
		return core.ToError("%s v%d cannot be reverted while %s require it; revert those first", id, v, strings.Join(deps, ", "))
	}
	return nil
}

// ResetPatches takes the app volume back to the release tree. A patch's
// migrations stay applied in the database.
func ResetPatches(givenName string) (_ string, err error) {
	done := core.ActionStart("patch reset", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("patching of " + givenName)(&err)
	list, err := ListPatches(givenName)
	if err != nil {
		return "", err
	}
	if !core.DryRun() && len(list.Patches) == 0 {
		msg := core.ToSprintf("%s has no patches; it is the %s release tree.", givenName, list.Release)
		core.LogInfo("%s", msg)
		return msg, nil
	}
	if _, err := beforePatchChange(givenName, nil); err != nil {
		return "", err
	}
	out, err := runChemotionPatch(givenName, "reset")
	if err == nil && !core.DryRun() {
		if len(LocalPatches(givenName)) > 0 {
			core.LogDecision(givenName, "local patches").Str("choice", "clear").Str("reason", "patch reset removed every patch").
				Msgf("Cleared the record of the local patches of %s", givenName)
			setLocalPatches(givenName, nil)
			if errWrite := core.WriteConfig(false); errWrite != nil {
				core.LogWarn(errWrite, "Could not save the record of the local patches of %s", givenName)
			}
		}
		refreshInstanceState(givenName, PatchList{Release: list.Release})
	}
	return out, err
}

// RestartAfterPatch restarts eln and worker (those that run), so that a
// patch change takes effect: the start runs migrations and recompiles the
// assets. It waits until the ELN answers and says what it does meanwhile. A
// stopped instance is left alone; its next start applies it.
func RestartAfterPatch(givenName string) (err error) {
	done := core.ActionStart("patch restart", givenName)
	defer func() { done(err, recover()) }()
	dir, err := patchInstanceDir(givenName)
	if err != nil {
		return err
	}
	running, err := core.RunningComposeServices(dir)
	if err != nil {
		return err
	}
	var services []string
	for _, s := range []string{core.PrimaryService, core.ServiceWorker} {
		if running[s] {
			services = append(services, s)
		}
	}
	if len(services) == 0 {
		core.LogInfo("%s is not running; its next start applies the patches.", givenName)
		return nil
	}
	argv := append([]string{"compose", "restart", "--timeout", core.StopTimeoutSeconds}, services...)
	if err := core.CallVirtualizerDir(dir, argv); err != nil {
		return core.ToError("could not restart %s of %s: %w", strings.Join(services, " and "), givenName, err)
	}
	if !running[core.PrimaryService] {
		core.LogInfo("Restarted %s of %s.", strings.Join(services, " and "), givenName)
		return nil
	}
	if core.DryRun() {
		return nil
	}
	core.LogInfo("Restarted %s of %s. While it starts, the ELN runs the patches' migrations and recompiles its assets if they need it; that can take several minutes. Waiting until it answers.", strings.Join(services, " and "), givenName)
	if err := compose.WaitForELN(givenName); err != nil {
		return core.ToError("%s restarted with the change, but the ELN does not answer yet: %w. Look at its logs (`instance check logs`); if the patch is the cause, revert it", givenName, err)
	}
	core.LogInfo("%s answers again; the change is in effect.", givenName)
	return nil
}
