package core

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// WorkspaceResolve says whether rel (relative to the work folder) is a file
// the file explorers (dashboard and command line) may show or change: a log
// at the top, one of chemOrc's own log files in the log folder, one of
// topLevel (chemOrc's configuration files) at the top, or a file below
// instances/ that holds no credentials (IsSecretFile). No part of it may
// lead out of the work folder through a link: a link at its end is refused,
// and the folders on its way are resolved and must stay inside and allowed.
// It also says where the path really is: rel with every link on its way
// resolved, slash-separated and relative to the work folder. The allowed
// names (and the files that need care, like the configuration) are judged on
// that, so a folder that is a link back to the work folder gains nothing. ok
// is false for a path that may not be used.
func WorkspaceResolve(rel string, topLevel ...string) (string, bool) {
	return resolveWorkspace(rel, func(name string) bool { return workspaceShapeAllowed(name, topLevel) })
}

// WorkspaceSecretResolve is the same for the file a hint may be given about:
// an existing regular file of chemOrc's credentials (the credentials file,
// or one below instances/), reached
// without a link on its way out of the folder. The result is where it really is.
func WorkspaceSecretResolve(rel string) (string, bool) {
	within, ok := resolveWorkspace(rel, func(name string) bool {
		return name == CredentialsFilename || strings.HasPrefix(name, InstancesWord+"/") && IsSecretFile(name)
	})
	if !ok {
		return "", false
	}
	if info, err := os.Lstat(WorkPath(filepath.FromSlash(within))); err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return within, true
}

// resolveWorkspace resolves rel as WorkspaceResolve does, judging the name
// it has before and after the resolving with shapeOK.
func resolveWorkspace(rel string, shapeOK func(string) bool) (string, bool) {
	if !shapeOK(filepath.ToSlash(filepath.Clean(rel))) {
		return "", false
	}
	work, err := filepath.Abs(WorkDir)
	if err != nil {
		return "", false
	}
	if resolved, errEval := filepath.EvalSymlinks(work); errEval == nil {
		work = resolved
	}
	abs, err := filepath.Abs(filepath.Join(work, filepath.Clean(rel)))
	if err != nil {
		return "", false
	}
	// A link is never read or written through: it could lead out of the
	// work folder, a broken one even to a file that doesn't exist yet.
	if info, err := os.Lstat(abs); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", false
	}
	// the nearest part that exists, with every link on its way resolved,
	// and what is left of the path below it
	evalPath, rest := abs, ""
	for {
		if _, err := os.Lstat(evalPath); err == nil {
			resolved, err := filepath.EvalSymlinks(evalPath)
			if err != nil {
				return "", false
			}
			evalPath = resolved
			break
		}
		parent := filepath.Dir(evalPath)
		if parent == evalPath {
			break
		}
		rest = filepath.Join(filepath.Base(evalPath), rest)
		evalPath = parent
	}
	within, err := filepath.Rel(work, filepath.Join(evalPath, rest))
	if err != nil {
		return "", false
	}
	within = filepath.ToSlash(within)
	if within == "." || within == ".." || strings.HasPrefix(within, "../") {
		return "", false
	}
	if !shapeOK(within) {
		return "", false
	}
	return within, true
}

// workspaceShapeAllowed checks rel by its name alone.
func workspaceShapeAllowed(rel string, topLevel []string) bool {
	clean := filepath.ToSlash(filepath.Clean(rel))
	if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) || clean == "." {
		return false
	}
	parts := strings.Split(clean, "/")
	if len(parts) == 1 {
		name := parts[0]
		if strings.HasSuffix(name, ".log") {
			return true
		}
		return slices.Contains(topLevel, name)
	}
	if parts[0] == LogFolder {
		return IsWorkspaceLogFile(clean)
	}
	return parts[0] == InstancesWord && !IsSecretFile(clean)
}

// IsWorkspaceActiveLog reports whether rel (relative to the work folder) is a
// file the logger writes to or an older layout's top-level log: shown by the
// explorers, never saved over.
func IsWorkspaceActiveLog(rel string) bool {
	clean := filepath.ToSlash(filepath.Clean(rel))
	if !strings.Contains(clean, "/") {
		return strings.HasSuffix(clean, ".log")
	}
	return IsWorkspaceLogFile(clean)
}

// IsWorkspaceLogFile reports whether rel (slash-separated, relative to the
// work folder) is a file of chemOrc's own log in the log folder: the logs
// and their rotated files that are plain text, not the compressed ones nor
// the lock file.
func IsWorkspaceLogFile(rel string) bool {
	dir, name, ok := strings.Cut(filepath.ToSlash(filepath.Clean(rel)), "/")
	return ok && dir == LogFolder && !strings.HasSuffix(name, LogGzipSuffix) && slices.Contains(LogFileNames(), name)
}
