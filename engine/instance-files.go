package engine

import (
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// CopyIntoInstance copies a file or directory from the host system into the instance folder
func CopyIntoInstance(givenName, hostSrcPath, instanceDestRelPath string) error {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return core.ToError("invalid instance name")
	}

	// Validate instance destination path
	cleanDest := filepath.ToSlash(filepath.Clean(instanceDestRelPath))
	if strings.HasPrefix(cleanDest, "..") || filepath.IsAbs(cleanDest) {
		return core.ToError("destination path must be relative to the instance directory and cannot escape it")
	}

	// Get absolute path of host source
	absSrc, err := filepath.Abs(hostSrcPath)
	if err != nil {
		return core.ToError("invalid host source path: %w", err)
	}

	srcDir := filepath.Dir(absSrc)
	srcName := filepath.Base(absSrc)
	instanceDir := core.WorkDir.Join(core.InstancesWord, name).String()

	// Use busybox helper container to bypass permission constraints
	argv := []string{
		"run", "--rm",
		"-v", srcDir + ":/src",
		"-v", instanceDir + ":/dest",
		core.ImageBusybox, "sh", "-c", core.CopyScript, "sh",
		"/dest/" + cleanDest, "/src/" + srcName,
	}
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
	instanceDir := core.WorkDir.Join(core.InstancesWord, name).String()

	// Use busybox helper container to bypass permission constraints
	argv := []string{
		"run", "--rm",
		"-v", instanceDir + ":/src",
		"-v", destDir + ":/dest",
		core.ImageBusybox, "sh", "-c", core.CopyScript, "sh",
		"/dest/" + destName, "/src/" + cleanSrc,
	}
	if err := core.CallVirtualizer(argv); err != nil {
		return core.ToError("failed to copy file out of instance: %w", err)
	}
	return nil
}
