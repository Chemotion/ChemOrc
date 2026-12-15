package core

import (
	"io/fs"
	"os"
	"path/filepath"
)

// ClaimFolder makes dir, and everything in it, the current user's when it
// isn't: chemCLI 0.2 let Docker create an instance's shared/backup, so on a
// migrated site it belongs to root. chemOrc then can't put a restore's file
// into it, nor remove the links the image's backup script leaves there
// ("Could not remove the dangling link ... permission denied"). Changing
// the owner needs root, so it runs in a throwaway busybox container, as
// claimFiles does for single files. Best effort: a failure is logged, and
// the operation that needed the folder reports its own error. Does nothing
// for a missing folder, one that already is the user's (also under rootless
// Docker and Docker Desktop), on Windows, and in a dry run.
func ClaimFolder(dir string) {
	_ = ClaimFolderErr(dir)
}

// ClaimFolderErr is ClaimFolder, returning its failure (already logged) for
// a caller that can't go on without the folder: the takeover of a chemCLI
// 0.2 folder.
func ClaimFolderErr(dir string) error {
	if DryRun() || os.Getuid() < 0 {
		return nil
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil
	}
	owned, err := OwnedByCurrentUser(dir)
	if err != nil || owned {
		return nil
	}
	abs, err := claimFolder(dir)
	if err != nil {
		return err
	}
	LogInfo("Made %s, which belonged to another user, the current user's.", abs)
	return nil
}

// ClaimFolderContents hands everything in dir to the current user when
// something in it isn't theirs: restic has to run as root, to read the ELN's
// data, so the repository files it writes are root's, and their owner could
// neither copy nor delete them. It is ClaimFolder in all else.
func ClaimFolderContents(dir string) {
	if DryRun() || os.Getuid() < 0 || !holdsForeignFiles(dir) {
		return
	}
	if abs, err := claimFolder(dir); err == nil {
		LogDecision("", "folder owner").Str("folder", abs).Str("choice", "current user").Msg("Handed the files a container wrote to the current user.")
	}
}

// holdsForeignFiles: something in dir isn't the current user's. It stops at
// the first such file, and never looks into a folder that isn't theirs.
func holdsForeignFiles(dir string) bool {
	foreign := false
	_ = filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return nil // gone meanwhile, or not readable: its folder's owner was looked at
		}
		if owned, errOwner := OwnedByCurrentUser(path); errOwner == nil && !owned {
			foreign = true
			return filepath.SkipAll
		}
		return nil
	})
	return foreign
}

// claimFolder is the chown of ClaimFolder; it returns dir's absolute path.
func claimFolder(dir string) (abs string, err error) {
	if abs, err = filepath.Abs(dir); err != nil {
		abs = dir
	}
	parent, base := filepath.Dir(abs), filepath.Base(abs)
	script := ToSprintf("chown -Rh %d:%d /claim/%s", os.Getuid(), os.Getgid(), ShellQuoteArg(base))
	if out, err := ExecCommand(nil, Virtualizer, "run", "--rm", "-v", parent+":/claim", ImageBusybox, "sh", "-c", script); err != nil {
		LogWarn(err, "Could not make %s the current user's (it belongs to another user, e.g. root after a chemCLI 0.2 install): %s", abs, LastLines(out, 3))
		return abs, ToError("could not make %s yours: %w", abs, err)
	}
	return abs, nil
}
