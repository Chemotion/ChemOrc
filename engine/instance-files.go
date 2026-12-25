package engine

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// ErrInstanceDestination: the path to copy to inside an instance's folder is
// not one a copy may go to.
var ErrInstanceDestination = errors.New("nothing can be copied there")

// checkInstanceDestination refuses a destination outside the instance's folder
// and, as the copy or as the name srcName gets in a folder, the files chemOrc
// keeps there itself: what is copied in is readable by everybody.
func checkInstanceDestination(cleanDest, srcName string) error {
	if cleanDest == ".." || strings.HasPrefix(cleanDest, "../") || filepath.IsAbs(cleanDest) || strings.HasPrefix(cleanDest, "/") {
		return core.ToError("%w: the destination path must be relative to the instance directory and cannot escape it", ErrInstanceDestination)
	}
	for _, path := range []string{cleanDest, cleanDest + "/" + srcName} {
		if core.IsSecretFile(path) || strings.EqualFold(filepath.Clean(path), core.OrcComposeFilename) {
			return core.ToError("%w: %s is a file %s keeps itself, with secrets in it", ErrInstanceDestination, filepath.Clean(path), core.NameCLI)
		}
	}
	return nil
}

// CopyIntoInstance copies a file or directory from the host system into the instance folder
func CopyIntoInstance(givenName, hostSrcPath, instanceDestRelPath string) error {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return core.ToError("invalid instance name")
	}

	// Validate instance destination path
	cleanDest := filepath.ToSlash(filepath.Clean(instanceDestRelPath))

	// Get absolute path of host source
	absSrc, err := filepath.Abs(hostSrcPath)
	if err != nil {
		return core.ToError("invalid host source path: %w", err)
	}

	srcDir := filepath.Dir(absSrc)
	srcName := filepath.Base(absSrc)
	if err := checkInstanceDestination(cleanDest, srcName); err != nil {
		return err
	}
	instanceDir := core.WorkPath(core.InstancesWord, name)

	// Use busybox helper container to bypass permission constraints
	argv := core.HelperRun(
		"-v", srcDir+":/src",
		"-v", instanceDir+":/dest",
		core.ImageBusybox, "sh", "-c", core.CopyScript, "sh",
		"/dest/"+cleanDest, "/src/"+srcName,
	)
	if err := core.CallVirtualizer(argv); err != nil {
		return core.ToError("failed to copy file into instance: %w", err)
	}
	return nil
}

// CopyOutInstance copies a file or directory from the instance folder to the host system
func CopyOutInstance(givenName, instanceSrcRelPath, hostDestPath string) error {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return core.ToError("invalid instance name")
	}

	// Validate instance source path
	cleanSrc := filepath.ToSlash(filepath.Clean(instanceSrcRelPath))
	if strings.HasPrefix(cleanSrc, "..") || filepath.IsAbs(cleanSrc) {
		return core.ToError("source path must be relative to the instance directory and cannot escape it")
	}

	// Get absolute path of host destination
	absDest, err := filepath.Abs(hostDestPath)
	if err != nil {
		return core.ToError("invalid host destination path: %w", err)
	}

	destDir := filepath.Dir(absDest)
	destName := filepath.Base(absDest)
	if destDir == absDest || destName == "." || destName == ".." {
		return core.ToError("the destination %s is not a file or folder to copy to", hostDestPath)
	}
	instanceDir := core.WorkPath(core.InstancesWord, name)

	// Use busybox helper container to bypass permission constraints
	argv := core.HelperRun(
		"-v", instanceDir+":/src",
		"-v", destDir+":/dest",
		core.ImageBusybox, "sh", "-c", core.CopyScript, "sh",
		"/dest/"+destName, "/src/"+cleanSrc,
	)
	if err := core.CallVirtualizer(argv); err != nil {
		return core.ToError("failed to copy file out of instance: %w", err)
	}
	return nil
}
