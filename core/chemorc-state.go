package core

import (
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// ChemOrcStateFilename is the well-known per-user state file that headless
// service commands (GUI, Dozzle, GoAccess, ...) write connection details
// into, so a remote `connect` can resolve them over SSH with a fixed `cat` —
// no pgrep/pwdx process discovery (fragile, Linux-only, and matching any
// process with a given word in its arguments). Every service gets its own
// top-level YAML section (gui_state, dozzle_state, goaccess_state, ...)
// inside this ONE file, rather than one dotfile per service cluttering the
// home directory.
const ChemOrcStateFilename = ".chemorc_state"

// ChemOrcStateFilePath returns the state file location in the user's home
// directory (falling back to the working directory if home is unknown).
func ChemOrcStateFilePath() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ChemOrcStateFilename)
	}
	return WorkPath(ChemOrcStateFilename)
}

// ReadStateSections loads the shared state file as a generic section map; a
// missing or unparsable file is treated as empty rather than an error, since
// callers only ever add/replace/remove one section of it at a time. Does not
// itself lock - callers that only read (e.g. a status check) don't need to
// serialize against each other; WriteStateSection/RemoveStateSection hold
// the lock across their own read-modify-write instead.
func ReadStateSections() map[string]any {
	sections := map[string]any{}
	if b, err := os.ReadFile(ChemOrcStateFilePath()); err == nil {
		_ = yaml.Unmarshal(b, &sections)
	}
	if sections == nil {
		sections = map[string]any{}
	}
	return sections
}

// lockStateFile acquires the same kind of sidecar-file lock WriteConfig uses
// for chem_orc.yml (core/config-file.go), scoped to the state file instead.
// WriteStateSection/RemoveStateSection must not do an unlocked
// read-modify-write: two concurrent writers (e.g. a GUI headless start
// racing a Dozzle configure) could lose one section's update.
func lockStateFile() (*LockFile, error) {
	lockFileObj, err := OpenLockFile(SidecarLockPath(ChemOrcStateFilePath()), os.O_CREATE|os.O_WRONLY)
	if err != nil {
		return nil, err
	}
	if err := LockFileBlocking(lockFileObj); err != nil {
		_ = lockFileObj.Close()
		return nil, err
	}
	return &LockFile{file: lockFileObj}, nil
}

// WriteStateSection replaces (or inserts) one top-level section of the
// shared state file, leaving every other service's section untouched. Mode
// 0600: some sections (e.g. GUI's) carry a secret token.
func WriteStateSection(section string, value any) error {
	if DryRun() {
		LogInfo("[DRY-RUN] would update section %s of %s", section, ChemOrcStateFilePath())
		return nil
	}
	lock, err := lockStateFile()
	if err != nil {
		return ToError("failed to acquire state file lock: %w", err)
	}
	defer lock.Unlock()

	existing, errRead := os.ReadFile(ChemOrcStateFilePath())
	if errRead != nil && !os.IsNotExist(errRead) {
		return ToError("failed to read the state file before changing it: %w", errRead) // writing now would drop the other sections
	}
	if len(existing) > 0 {
		var probe map[string]any
		if errParse := yaml.Unmarshal(existing, &probe); errParse != nil {
			// Rewriting would silently drop whatever the file held; keep it.
			corrupt := ChemOrcStateFilePath() + CorruptStateSuffix
			if errKeep := WriteFileAtomic(corrupt, existing, PrivateFileMode); errKeep != nil {
				return ToError("the state file is unreadable and could not be kept as %s: %w", corrupt, errKeep)
			}
			LogWarn(errParse, "State file %s is unreadable; kept a copy as %s and starting a new one", ChemOrcStateFilePath(), corrupt)
		}
	}
	sections := ReadStateSections()
	sections[section] = value
	b, err := yaml.Marshal(sections)
	if err != nil {
		return err
	}
	return WriteFileAtomic(ChemOrcStateFilePath(), b, PrivateFileMode)
}

// RemoveStateSection removes one top-level section from the shared state
// file; a missing file or missing section is not an error.
func RemoveStateSection(section string) {
	if DryRun() {
		LogInfo("[DRY-RUN] would remove section %s from %s", section, ChemOrcStateFilePath())
		return
	}
	lock, err := lockStateFile()
	if err != nil {
		LogWarn(err, "Failed to acquire state file lock for %s", ChemOrcStateFilePath())
		return
	}
	defer lock.Unlock()

	sections := ReadStateSections()
	if _, ok := sections[section]; !ok {
		return
	}
	delete(sections, section)
	b, err := yaml.Marshal(sections)
	if err != nil {
		LogWarn(err, "Failed to marshal shared state file %s", ChemOrcStateFilePath())
		return
	}
	if err := WriteFileAtomic(ChemOrcStateFilePath(), b, PrivateFileMode); err != nil {
		LogWarn(err, "Failed to update shared state file %s", ChemOrcStateFilePath())
	}
}
