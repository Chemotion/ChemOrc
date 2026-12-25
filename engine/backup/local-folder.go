package backup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// The folder on this computer of each kind of an instance's backups: its
// own folder (backup/, archive/) unless another one is chosen, recorded in
// chem_orc.yml (core.BackupFoldersKey). The chosen folder may be anywhere —
// another disk, a link, an sshfs or NFS mount — but never one that another
// instance, or the other kind, uses, and never inside chemOrc's instance
// folders. Choosing another folder moves the backups there.

// LocalFolder is what may be shown of the folder of one kind of backups.
type LocalFolder struct {
	Kind string `json:"kind"`
	// Folder is where the backups of the kind are kept on this computer,
	// Default the instance's own folder for them; Chosen: Folder is
	// another one, recorded in chem_orc.yml.
	Folder  string `json:"folder"`
	Default string `json:"default"`
	Chosen  bool   `json:"chosen"`
	// Bytes is what the backups in it take, Size the same in words.
	Bytes uint64 `json:"bytes"`
	Size  string `json:"size"`
	// Network names the network file system Folder is on ("" for a local one).
	Network string `json:"network"`
}

// LocalFolderChange is what choosing another folder for a kind does.
type LocalFolderChange struct {
	Kind string `json:"kind"`
	From string `json:"from"`
	To   string `json:"to"`
	// Default: To is the instance's own folder (no folder is recorded).
	Default bool `json:"default"`
	// Unchanged: To is the folder in use already; nothing is done.
	Unchanged bool `json:"unchanged"`
	// Entries is how many files and folders move, Bytes (Size in words)
	// what they take.
	Entries int    `json:"entries"`
	Bytes   uint64 `json:"bytes"`
	Size    string `json:"size"`
	Network string `json:"network"`
	// Warnings are worth reading first; Message says what is done.
	Warnings []string `json:"warnings"`
	Message  string   `json:"message"`
}

// ErrLocalFolderMove: there are backups to move, and the move was not
// confirmed (SetLocalFolder's move). The change says how much moves.
var ErrLocalFolderMove = errors.New("the backups in the folder in use move to the new one; confirm the move")

// LocalFolderRefusedError: the folder can't be chosen (the checks of
// CheckLocalFolder); any other error of SetLocalFolder is a failure of the
// move or of its record.
type LocalFolderRefusedError struct{ Err error }

func (e LocalFolderRefusedError) Error() string { return e.Err.Error() }
func (e LocalFolderRefusedError) Unwrap() error { return e.Err }

// resticRepoEntries are what a restic repository holds; an archive folder
// also keeps chemOrc's files beside them.
var resticRepoEntries = []string{"config", "data", "index", "keys", "locks", "snapshots"}

// LocalFolderOf says where the backups of kind of givenName are kept on
// this computer.
func LocalFolderOf(givenName, kind string) (LocalFolder, error) {
	f := LocalFolder{Kind: kind}
	if err := validKind(kind); err != nil {
		return f, err
	}
	name, err := core.InternalName(givenName)
	if err != nil {
		return f, err
	}
	f.Folder, f.Default = absPath(placeDir(name, kind)), absPath(core.DefaultBackupFolder(name, kind))
	f.Chosen = core.BackupFolderChosen(name, kind)
	f.Bytes, _ = folderBytes(f.Folder)
	f.Size = core.HumanBytes(f.Bytes)
	f.Network = core.NetworkFolderKind(f.Folder)
	return f, nil
}

// CheckLocalFolder says what choosing path ("" for the instance's own
// folder) for the backups of kind of givenName would do, and why it can't
// be chosen: the folder is made if it doesn't exist and tried, written to
// by the user and by a container (as the ELN's backups and restic write
// it), and taken away again. Nothing else is changed.
func CheckLocalFolder(givenName, kind, path string) (LocalFolderChange, error) {
	change, made, err := checkLocalFolder(givenName, kind, path)
	removeMade(made, change.To)
	return change, err
}

// SetLocalFolder makes path ("" for the instance's own folder) the folder
// of the backups of kind of givenName: after the checks of
// CheckLocalFolder, the backups in the folder in use are moved there (by a
// rename, or a copy onto another disk) — only when move confirms it, else
// ErrLocalFolderMove with what would move — and the folder is recorded in
// chem_orc.yml; for snapshots compose.orc.yml mounts it at /backup from
// now on. A move that fails half-way is moved back. A folder the checks
// refuse is a LocalFolderRefusedError.
func SetLocalFolder(givenName, kind, path string, move bool) (change LocalFolderChange, err error) {
	done := core.ActionStart(kind+" folder", givenName)
	defer func() { done(err, recover()) }()
	change, made, err := checkLocalFolder(givenName, kind, path)
	if err != nil {
		removeMade(made, change.To)
		return change, LocalFolderRefusedError{err}
	}
	if change.Unchanged {
		return change, nil
	}
	if change.Entries > 0 && !move {
		removeMade(made, change.To)
		return change, ErrLocalFolderMove
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would move %d entries (%s) from %s to %s and keep the %ss of %s there", change.Entries, change.Size, change.From, change.To, kind, givenName)
		return change, nil
	}
	defer core.HoldInterrupt("the move of the " + kind + "s of " + givenName)(&err)
	name := core.GetInternalName(givenName)
	start := time.Now()
	// restic and the ELN's container write as root: hand those files over,
	// so that they can be copied onto another disk
	core.ClaimFolderContents(change.From)
	back, err := moveFolderEntries(change.From, change.To)
	if err != nil {
		if errBack := back(); errBack != nil {
			return change, core.ToError("could not move the %ss of %s to %s: %w; moving the moved ones back failed too, some are in %s now: %w", kind, givenName, change.To, err, change.To, errBack)
		}
		removeMade(made, change.To) // empty again: the folders made for it go
		return change, core.ToError("could not move the %ss of %s to %s, they are all still in %s: %w", kind, givenName, change.To, change.From, err)
	}
	if errRecord := recordLocalFolder(givenName, kind, change); errRecord != nil {
		if errBack := back(); errBack != nil {
			return change, core.ToError("could not record the new folder of the %ss of %s: %w; moving them back failed, they are in %s: %w", kind, givenName, errRecord, change.To, errBack)
		}
		removeMade(made, change.To)
		return change, core.ToError("could not record the new folder of the %ss of %s, so they were moved back to %s: %w", kind, givenName, change.From, errRecord)
	}
	// the instance's own folder goes, now empty; a chosen one stays (it may
	// be a mount point)
	if absPath(core.DefaultBackupFolder(name, kind)) == change.From {
		_ = os.Remove(change.From)
	}
	if kind == core.BackupKindSnapshot {
		if errCompose := rewriteOrcCompose(givenName, name); errCompose != nil {
			core.LogWarn(errCompose, "Could not write %s of %s again; the next `on` or snapshot writes it with the new folder", core.OrcComposeFilename, givenName)
		}
	}
	core.LogDecision(givenName, kind+" folder").Str("choice", change.To).Str("from", change.From).Bool("default", change.Default).
		Int("entries", change.Entries).Uint64("bytes", change.Bytes).Dur("took", time.Since(start)).Str("network", change.Network).
		Msgf("The %ss of %s are kept in %s from now on; moved %d entries (%s) from %s.", kind, givenName, change.To, change.Entries, change.Size, change.From)
	return change, nil
}

// checkLocalFolder is CheckLocalFolder; made is the first folder it had to
// make on the way to the folder to, "" when to was there (the caller takes
// what was made away again with removeMade when it isn't kept).
func checkLocalFolder(givenName, kind, path string) (change LocalFolderChange, made string, err error) {
	change = LocalFolderChange{Kind: kind, Warnings: []string{}}
	if err := validKind(kind); err != nil {
		return change, "", err
	}
	name, err := core.InternalName(givenName)
	if err != nil {
		return change, "", err
	}
	kinds := kind + "s"
	own := absPath(core.DefaultBackupFolder(name, kind))
	change.From = absPath(placeDir(name, kind))
	if change.To, err = folderPath(path, own); err != nil {
		return change, "", err
	}
	change.Default = change.To == own
	if core.ResolvedPath(change.To) == core.ResolvedPath(change.From) {
		change.Unchanged = true
		change.Message = core.ToSprintf("The %s of %s are kept in %s already.", kinds, givenName, change.To)
		return change, "", nil
	}
	if err := folderPlaceProblem(givenName, name, kind, change.To, change.Default); err != nil {
		return change, "", err
	}
	if err := destinationProblem(name, kind, change.From, change.To); err != nil {
		return change, "", err
	}
	if change.Bytes, err = folderBytes(change.From); err != nil {
		return change, "", core.ToError("could not tell what the %s in %s take: %w", kinds, change.From, err)
	}
	if entries, errRead := os.ReadDir(change.From); errRead == nil {
		change.Entries = len(slices.DeleteFunc(entries, isLostAndFound))
	}
	change.Size = core.HumanBytes(change.Bytes)
	change.Network = core.NetworkFolderKind(change.To)
	if change.Network != "" && kind == core.BackupKindArchive {
		change.Warnings = append(change.Warnings, core.ToSprintf("%s is on a network file system (%s). Archives work there, but restic is faster and more robust when it reaches the other machine itself: consider an SFTP remote place for the archives instead (`instance settings backups archives set`).", change.To, change.Network))
	}
	if kind == core.BackupKindSnapshot {
		// the snapshots use the new folder at once (each runs in a container
		// of its own); the ELN's running container keeps the old one
		if running, errRunning := core.RunningComposeServices(core.WorkPath(core.InstancesWord, name)); errRunning == nil && running[core.PrimaryService] {
			change.Warnings = append(change.Warnings, core.ToSprintf("%s runs: its ELN container keeps the old folder at %s until it is restarted. %s's snapshots use the new one at once; restart it (`%s restart`) when convenient.", givenName, core.BackupMountTarget, core.NameCLI, core.CommandForCLI))
		}
	}
	if !core.DryRun() {
		if made, err = tryLocalFolder(change.To, change.Network); err != nil {
			return change, made, err
		}
	}
	if change.Entries > 0 {
		change.Message = core.ToSprintf("This moves %s (%d files and folders) of the %s of %s from %s to %s.", change.Size, change.Entries, kinds, givenName, change.From, change.To)
	} else {
		change.Message = core.ToSprintf("There are no %s of %s to move; new ones are kept in %s.", kinds, givenName, change.To)
	}
	core.LogDecision(givenName, kind+" folder check").Str("choice", "usable").Str("folder", change.To).Int("entries", change.Entries).
		Uint64("bytes", change.Bytes).Str("network", change.Network).Msgf("%s can hold the %s of %s.", change.To, kinds, givenName)
	return change, made, nil
}

// folderPath is the folder path names: own for "" (the instance's own
// folder), ~ for the home folder; it must be absolute.
func folderPath(path, own string) (string, error) {
	p := strings.TrimSpace(path)
	switch {
	case p == "":
		return own, nil
	case p == "~" || strings.HasPrefix(p, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return "", core.ToError("cannot tell the home folder for %s: %w", p, err)
		}
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	case !filepath.IsAbs(p):
		return "", core.ToError("give the folder as a full path, such as %s (not %s)", core.BackupFolderExample, p)
	}
	if err := FolderPathCharsProblem(p); err != nil {
		return "", err
	}
	return filepath.Clean(p), nil
}

// FolderPathCharsProblem refuses a folder path that a mount can't hold as
// it is: a control character, a $ (compose reads it as a variable) or a :
// (it ends the source of a short mount), but the drive of a Windows path.
func FolderPathCharsProblem(p string) error {
	rest := p
	if len(rest) >= 2 && rest[1] == ':' && (rest[0] >= 'A' && rest[0] <= 'Z' || rest[0] >= 'a' && rest[0] <= 'z') {
		rest = rest[2:]
	}
	bad := strings.IndexFunc(rest, func(r rune) bool { return unicode.IsControl(r) || r == '$' || r == ':' })
	if bad < 0 {
		return nil
	}
	what := core.ToSprintf("%q", rest[bad:bad+1])
	if r := []rune(rest[bad:])[0]; unicode.IsControl(r) {
		what = "a control character"
	}
	return core.ToError("the folder %q can't hold the backups: its path has %s, which a mount can't take; choose a path without $, : or control characters", p, what)
}

// folderPlaceProblem refuses a folder (to) another instance or the other
// kind uses, one that holds them or lies in one of them, one inside the
// work folder (but the instance's own, isDefault) and one that holds the
// work folder.
func folderPlaceProblem(givenName, name, kind, to string, isDefault bool) error {
	if isDefault {
		return nil
	}
	resolved := core.ResolvedPath(to)
	if work := core.ResolvedPath(core.WorkDir); core.PathWithin(work, resolved) {
		return core.ToError("%s holds the %s folder %s; choose a folder of its own for the backups", to, core.NameCLI, work)
	}
	// anything in the work folder is chemOrc's: an uninstall removes it,
	// and the backups stay
	if work := core.ResolvedPath(core.WorkDir); core.PathWithin(resolved, work) {
		core.LogDecision(givenName, kind+" folder check").Str("choice", "refuse").Str("folder", to).Str("reason", "inside the work folder").
			Msg("The folder is inside the work folder.")
		return core.ToError("%s is inside the work folder of %s (%s), which is %s's own; choose a folder outside it (or the instance's own, with no folder given)", to, core.NameCLI, work, core.NameCLI)
	}
	instances, err := core.GetInstances()
	if err != nil {
		return err
	}
	for other, inst := range instances {
		for _, k := range []string{core.BackupKindSnapshot, core.BackupKindArchive} {
			if inst.Name == name && k == kind {
				continue
			}
			used := core.ResolvedPath(placeDir(inst.Name, k))
			if used != resolved && !core.PathWithin(resolved, used) && !core.PathWithin(used, resolved) {
				continue
			}
			whose := core.ToSprintf("the %ss of %s", k, other)
			if other == givenName {
				whose = core.ToSprintf("the %ss of this instance", k)
			}
			core.LogDecision(givenName, kind+" folder check").Str("choice", "refuse").Str("folder", to).Str("used_by", whose).
				Msg("The folder is in use for other backups.")
			if used == resolved {
				return core.ToError("%s is the folder of %s; each kind of backup of each instance needs a folder of its own", to, whose)
			}
			return core.ToError("%s and %s (the folder of %s) lie one inside the other; each kind of backup of each instance needs a folder of its own", to, used, whose)
		}
	}
	return nil
}

// destinationProblem refuses a folder to that holds files the backups of
// kind of the instance (internal name) don't account for, or files of the
// same names as those that move there from from. An empty folder, or one
// with only this instance's backups (a disk of them brought back), is fine.
func destinationProblem(name, kind, from, to string) error {
	entries, err := os.ReadDir(to)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		info, errStat := os.Stat(to)
		if errStat == nil && !info.IsDir() {
			return core.ToError("%s is not a folder", to)
		}
		return core.ToError("cannot read the folder %s: %w", to, err)
	}
	moving := map[string]bool{}
	if fromEntries, err := os.ReadDir(from); err == nil {
		for _, e := range fromEntries {
			moving[e.Name()] = true
		}
	}
	repoThere := core.ExistingFile(filepath.Join(to, "config"))
	var collide, foreign []string
	for _, e := range entries {
		n := e.Name()
		if n == core.LostAndFoundFolder || n == core.BackupFolderCheckFile {
			continue
		}
		if moving[n] {
			collide = append(collide, n)
			continue
		}
		if !belongsInFolder(name, kind, n, repoThere) {
			foreign = append(foreign, n)
		}
	}
	slices.Sort(collide)
	slices.Sort(foreign)
	switch {
	case len(collide) > 0:
		return core.ToError("%s has files of the same names as those that would move there (%s); choose an empty folder", to, firstFew(collide))
	case len(foreign) > 0:
		return core.ToError("%s holds files that are not the %ss of this instance (%s); choose an empty folder", to, kind, firstFew(foreign))
	}
	return nil
}

// belongsInFolder: a file or folder named n may be in the folder of the
// backups of kind of the instance (internal name): its snapshot sets and
// the dumps the ELN's container writes there, or its restic repository
// (repo: the folder is one), and chemOrc's own files beside them; of the
// hidden ones, only those chemOrc writes (and the Finder's).
func belongsInFolder(name, kind, n string, repo bool) bool {
	if n == core.ArchiveKnownHostsFilename || n == core.BackupFolderCheckFile || n == core.FinderInfoFilename {
		return true
	}
	for _, prefix := range []string{core.PartialFilePrefix, core.CopyingFilePrefix, core.MovingPathPrefix, core.ArchiveComposeScratchPrefix} {
		if strings.HasPrefix(n, prefix) {
			return true
		}
	}
	if kind == core.BackupKindArchive {
		return n == core.ArchiveStampFilename || (repo && slices.Contains(resticRepoEntries, n))
	}
	return strings.HasPrefix(n, name+"-") || n == core.BackupVerifyFilename || n == core.SnapshotStampFilename || strings.HasPrefix(n, "backup")
}

// firstFew lists up to three names, and how many more there are.
func firstFew(names []string) string {
	if len(names) <= 3 {
		return strings.Join(names, ", ")
	}
	return core.ToSprintf("%s and %d more", strings.Join(names[:3], ", "), len(names)-3)
}

// removeMade takes away the folders tryLocalFolder made: dir, then each
// parent up to made, the first of them. A folder with anything in it stays.
func removeMade(made, dir string) {
	if made == "" {
		return
	}
	for p := filepath.Clean(dir); os.Remove(p) == nil && p != filepath.Clean(made); p = filepath.Dir(p) {
	}
}

// firstMissing is the first folder on the way to dir that doesn't exist.
func firstMissing(dir string) string {
	missing := dir
	for p := filepath.Dir(dir); p != filepath.Dir(p); p = filepath.Dir(p) {
		if _, err := os.Stat(p); err == nil {
			break
		}
		missing = p
	}
	return missing
}

// tryLocalFolder makes the folder dir when it doesn't exist (made is the
// first folder it made on the way, "" when none) and
// writes a file into it and takes it away again: as the user, and from a
// short container, which writes as Docker's root, as the ELN's backup and
// restic do. A failure names the likely fix for the network file system
// (network) it is on.
func tryLocalFolder(dir, network string) (made string, err error) {
	info, err := os.Stat(dir)
	switch {
	case os.IsNotExist(err):
		first := firstMissing(dir)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			removeMade(first, dir)
			return "", core.ToError("cannot make the folder %s: %w", dir, err)
		}
		made = first
	case err != nil:
		return "", core.ToError("cannot use the folder %s: %w", dir, err)
	case !info.IsDir():
		return "", core.ToError("%s is not a folder", dir)
	}
	probe := filepath.Join(dir, core.BackupFolderCheckFile)
	if err := os.WriteFile(probe, []byte("chemOrc checks that it can write here\n"), 0o600); err != nil {
		return made, core.ToError("you cannot write to %s: %w", dir, err)
	}
	if err := os.Remove(probe); err != nil {
		return made, core.ToError("you cannot remove files in %s: %w", dir, err)
	}
	script := core.ToSprintf("touch /check/%s && rm /check/%s", core.BackupFolderCheckFile, core.BackupFolderCheckFile)
	if err := core.CallVirtualizer(core.HelperRun("-v", dir+":/check", core.ImageBusybox, "sh", "-c", script)); err != nil {
		_ = os.Remove(probe)
		core.LogDecision("", "backup folder check").Str("choice", "refuse").Str("folder", dir).Str("network", network).Err(err).
			Msg("A container cannot write to the folder.")
		return made, core.ToError("a container cannot write to %s, as the ELN's backups and restic must: %s (%w)", dir, containerWriteFix(network), err)
	}
	return made, nil
}

// containerWriteFix says what usually lets a container (Docker's root)
// write to a folder on the network file system network.
func containerWriteFix(network string) string {
	switch network {
	case "sshfs", core.NetworkFileSystems["macfuse"]:
		return "an sshfs mount is closed to everyone but the user who mounted it; mount it with -o allow_other (with user_allow_other in /etc/fuse.conf), so that Docker can use it"
	case "NFS":
		return "an NFS export with root_squash maps Docker's root to nobody; export it with no_root_squash, or give that user the right to write there"
	case "SMB":
		return "mount the share with a uid, gid and file and folder modes that let root write (or with noperm)"
	}
	return "check that the folder is not read-only and that root may write there (mount options, permissions)"
}

// moveFolderEntries moves everything in from into to (which exists), one
// entry at a time (core.MovePath: a rename, or a copy onto another disk);
// back moves what was moved back.
func moveFolderEntries(from, to string) (back func() error, err error) {
	var moved []string
	back = func() error {
		var errs []error
		for _, n := range slices.Backward(moved) {
			if err := core.MovePath(filepath.Join(to, n), filepath.Join(from, n)); err != nil {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return back, err
	}
	entries, err := os.ReadDir(from)
	if os.IsNotExist(err) {
		return back, nil
	}
	if err != nil {
		return back, err
	}
	for _, e := range slices.DeleteFunc(entries, isLostAndFound) {
		if err := core.Interrupted(); err != nil {
			return back, err
		}
		if err := core.MovePath(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
			return back, err
		}
		moved = append(moved, e.Name())
		core.LogDebug("Moved %s from %s to %s", e.Name(), from, to)
	}
	return back, nil
}

// recordLocalFolder records the folder of the change in chem_orc.yml: none
// for the instance's own folder. A failed write leaves the setting as it was.
func recordLocalFolder(givenName, kind string, change LocalFolderChange) error {
	key := core.BackupFolderKey(givenName, kind)
	return core.UpdateConfig(func(c *core.ConfigChange) error {
		if !change.Default {
			return c.Set(key, change.To)
		}
		if err := c.Remove(key); err != nil {
			return err
		}
		section := core.JoinKey(core.InstancesWord, givenName, core.BackupFoldersKey)
		if len(core.Conf.GetStringMap(section)) == 0 {
			return c.Remove(section)
		}
		return nil
	})
}

// rewriteOrcCompose writes compose.orc.yml of the instance again, when it
// has a compose.yml.
func rewriteOrcCompose(givenName, name string) error {
	if !core.ExistingFile(core.WorkPath(core.InstancesWord, name, core.ComposeFilename)) {
		return nil
	}
	inst, err := core.GetInstance(givenName)
	if err != nil {
		return err
	}
	return compose.WriteOverrideCompose(givenName, map[string]string{"name": name, "accessAddress": inst.AccessAddress})
}

// isLostAndFound: the folder of a disk mounted there belongs to the disk, not
// to the backups; it is neither counted (only root may read it) nor moved.
func isLostAndFound(e fs.DirEntry) bool { return e.IsDir() && e.Name() == core.LostAndFoundFolder }

// folderBytes is what the files in dir take (links not followed); 0 for a
// folder that doesn't exist.
func folderBytes(dir string) (uint64, error) {
	var total uint64
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if d != nil && isLostAndFound(d) && filepath.Dir(path) == filepath.Clean(dir) {
			return filepath.SkipDir
		}
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += uint64(info.Size())
			}
		}
		return nil
	})
	return total, err
}

// absPath is p, absolute (as it is, when that can't be told).
func absPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
