package backup

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// placeScratchEnv and placeScratchKey are the kinds of file that let a restic
// container in at a remote place: its variables, and its key file.
const (
	placeScratchEnv = "env"
	placeScratchKey = "key"
)

// secretScratchPrefixes are the names, up to their random part, of the files
// that hold a secret only while a container or a copy needs it.
var secretScratchPrefixes = []string{
	core.ResticPasswordScratchPrefix,
	core.PlaceScratchPrefix + placeScratchEnv + "-",
	core.PlaceScratchPrefix + placeScratchKey + "-",
	core.BackupKeyScratchPrefix,
}

// removeSecretLeftovers removes from the work folder the secret files that a
// killed run left behind: regular files with one of the names, older than
// core.SecretScratchAge, so never one that a running command still needs.
// Best effort: what can't be removed is logged.
func removeSecretLeftovers() {
	entries, err := os.ReadDir(core.WorkPath())
	if err != nil {
		core.LogWarn(err, "Could not look for secret files left behind by a killed run")
		return
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !hasSecretScratchName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < core.SecretScratchAge {
			continue // gone meanwhile, or perhaps in use
		}
		if err := os.Remove(core.WorkPath(e.Name())); os.IsNotExist(err) {
			continue // another run was faster
		} else if err != nil {
			core.LogWarn(err, "Could not remove the leftover %s", e.Name())
			continue
		}
		core.ZLog.Info().Str("file", e.Name()).Str("reason", "left behind by a killed run").Msg("Removed a secret file")
	}
}

// removeOldScratchFolders removes the folders in dir whose names start with
// prefix and that a killed run left behind (older than core.SecretScratchAge):
// they hold keys, or a decrypted copy.
func removeOldScratchFolders(dir, prefix string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !e.IsDir() || !strings.HasPrefix(e.Name(), prefix) || time.Since(info.ModTime()) < core.SecretScratchAge {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			core.LogWarn(err, "Could not remove the leftover %s", e.Name())
			continue
		}
		core.ZLog.Info().Str("folder", e.Name()).Str("reason", "left behind by a killed run").Msg("Removed a folder with secrets")
	}
}

func hasSecretScratchName(name string) bool {
	for _, prefix := range secretScratchPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}
