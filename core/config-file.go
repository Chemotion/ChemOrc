package core

import (
	"bytes"
	"errors"
	"go.yaml.in/yaml/v3"
	"os"
	"strings"
	"sync"
)

// guardConfigWrite takes what a write of chem_orc.yml needs and returns what
// puts it back.
//
// Never write while another chemOrc process holds chem_orc.lock (most
// likely the dashboard): it keeps its own copy of the configuration and
// would write it back over this change, or this write would undo one of
// its own. A command that holds the lock writes as usual; one that
// doesn't (a scheduled backup running beside the dashboard) takes it just
// for the write when it's free, and gets ErrConfigLocked when it isn't.
func guardConfigWrite() (release func(), err error) {
	if Conf.ConfigFileUsed() == "" {
		// Without a file the lock files would be created in the current folder.
		return nil, ToError("no configuration file is set to write")
	}
	var unlockGUI func()
	if !HoldsConfigLock() {
		held, errHeld := AcquireGUILock()
		if errHeld != nil {
			return nil, ToError("%w: not writing %s", ErrConfigLocked, Conf.ConfigFileUsed())
		}
		unlockGUI = held.Unlock
		// It may have been written by another process that is done: then
		// what is in memory here is old, and would undo that.
		if Conf.ChangedOnDisk() {
			unlockGUI()
			return nil, ToError("%w: %s has been changed since it was read here", ErrConfigLocked, Conf.ConfigFileUsed())
		}
	}
	// Acquire lock file to prevent concurrent writes from different processes
	lockFileObj, errLock := OpenLockFile(SidecarLockPath(Conf.ConfigFileUsed()), os.O_CREATE|os.O_WRONLY)
	if errLock != nil {
		if unlockGUI != nil {
			unlockGUI()
		}
		return nil, ToError("failed to open lock file: %w", errLock)
	}
	if errAcquire := LockFileBlocking(lockFileObj); errAcquire != nil {
		_ = lockFileObj.Close()
		if unlockGUI != nil {
			unlockGUI()
		}
		return nil, ToError("failed to acquire configuration write lock: %w", errAcquire)
	}
	return func() {
		_ = UnlockFile(lockFileObj)
		_ = lockFileObj.Close()
		if unlockGUI != nil {
			unlockGUI()
		}
	}, nil
}

// WriteConfig updates/creates the configuration file
func WriteConfig(firstRun bool) (err error) {
	if DryRun() {
		LogInfo("[DRY-RUN] WriteConfig would persist configuration to %s", Conf.ConfigFileUsed())
		return nil
	}
	release, errGuard := guardConfigWrite()
	if errGuard != nil {
		return errGuard
	}
	defer release()

	// quiet and debug are per-run flags: the file always keeps the stored
	// value (false on a first run), while this run keeps what it was started
	// with. They are written in place of the held values, which stay as they
	// are: other goroutines read them meanwhile.
	keysToPreserve := []string{JoinKey(StateWord, "quiet"), JoinKey(StateWord, "debug")}
	stored := make(map[string]any, len(keysToPreserve))
	if firstRun {
		// only an instance of the configuration is stored as the selection: a
		// mistyped -i on a first run must not stop every later run. One that
		// is still marked as being created counts: this write ends its creation.
		selected := CurrentInstance
		instances, _ := GetInstances()
		if _, exists := instances[selected]; !exists {
			selected = ""
		}
		Conf.Set(JoinKey(StateWord, SelectorWord), selected)
		Conf.Set(JoinKey(StateWord, "version"), VersionCLI)
		Conf.Set(JoinKey(StateWord, "first_port"), FirstInstancePort)
		for _, key := range keysToPreserve {
			stored[key] = false
		}
	} else { // the stored values
		oldConf, err := ReadYAML(Conf.ConfigFileUsed())
		if err != nil {
			LogFatal(err, "Unable to read the existing configuration file. To avoid data loss, the configuration was not overwritten.")
		}
		for _, key := range keysToPreserve {
			stored[key] = oldConf.GetBool(key)
		}
	}
	Conf.Set("version", VersionConfig)
	// write to file
	if err = Conf.WriteConfigWith(stored); err == nil {
		ZLog.Info().Str("file", Conf.ConfigFileUsed()).Msg("Wrote the configuration file")
	} else {
		LogWarn(err, "Failed to update the configuration file.")
	}
	return
}

// The process-wide hold on chem_orc.lock for commands that may change
// chem_orc.yml (see AcquireConfigLock).
var (
	configLockMu sync.Mutex
	configLock   *LockFile
)

// ErrConfigLocked is returned by AcquireConfigLock when another process holds
// chem_orc.lock.
var ErrConfigLocked = errors.New("another chemOrc process that can change the configuration is running in this folder")

// AcquireConfigLock takes chem_orc.lock for the rest of this process, unless
// it already holds it. It's the same lock the dashboard (gui, gui headless)
// holds while it runs: the dashboard loads chem_orc.yml once and writes its
// whole in-memory copy back on every change, so a CLI command changing the
// file meanwhile would be silently undone. Holding the lock makes the two
// mutually exclusive: a config-changing command refuses while the dashboard
// runs, and the dashboard refuses to start while such a command is running.
// Taking it again in the same process (an interactive menu re-dispatching a
// command) is a no-op — a second flock on a new file descriptor would
// conflict with the first.
func AcquireConfigLock() error {
	configLockMu.Lock()
	defer configLockMu.Unlock()
	if configLock != nil {
		return nil
	}
	lock, err := AcquireGUILock()
	if err != nil {
		return ToError("%w (%w)", ErrConfigLocked, err)
	}
	configLock = lock
	return nil
}

// RefreshConfig reads the configuration again when another chemOrc process
// changed it since this one read it: called once the locks are held, because
// until then (a menu left open, a scheduled backup that waited for a restore
// to finish) an instance's name may have come to mean another folder. What
// was Set here and not written is dropped, so it comes before the work.
func RefreshConfig() (changed bool, err error) {
	if !Conf.ChangedOnDisk() {
		return false, nil
	}
	if err := ValidateConfig(Conf.ConfigFileUsed()); err != nil {
		return true, ToError("%s was changed meanwhile and does not pass validation now: %w", Conf.ConfigFileUsed(), err)
	}
	if err := Conf.Reload(); err != nil {
		return true, ToError("%s was changed meanwhile and can't be read again: %w", Conf.ConfigFileUsed(), err)
	}
	LogInfo("%s was changed by another chemOrc process meanwhile; it was read again.", Conf.ConfigFileUsed())
	return true, nil
}

// ReleaseConfigLock releases what AcquireConfigLock took; a no-op otherwise.
func ReleaseConfigLock() {
	configLockMu.Lock()
	defer configLockMu.Unlock()
	if configLock != nil {
		configLock.Unlock()
		configLock = nil
	}
}

// HoldsConfigLock reports whether this process holds chem_orc.lock via
// AcquireConfigLock.
func HoldsConfigLock() bool {
	configLockMu.Lock()
	defer configLockMu.Unlock()
	return configLock != nil
}

// WriteConfigIfUnlocked persists the config for code that runs in every
// command, read-only ones included (AutoCheckUpdate's bookkeeping). With the
// lock held, or free, it writes; while another process (the dashboard) holds
// it, it skips the write rather than undo that process's changes — the
// skipped values are only bookkeeping, recomputed next time.
func WriteConfigIfUnlocked(what string) {
	if DryRun() {
		return
	}
	if err := WriteConfig(false); errors.Is(err, ErrConfigLocked) {
		LogDebug("Not saving %s: another chemOrc process (most likely the dashboard) holds the configuration.", what)
	}
}

// DeleteConfigKey removes the key at path (its top-level section first) from
// the configuration file, under the same locks WriteConfig takes (ErrConfigLocked
// while another chemOrc process holds the configuration, or has changed the
// file since this one read it); a missing file or key is not an error.
// Viper can't drop a key it has read (WriteConfig would write it back), so
// this edits the file itself and drops the key from Conf too.
func DeleteConfigKey(path ...string) error {
	cfgPath := Conf.ConfigFileUsed()
	what := strings.Join(path, ".")
	if !ExistingFile(cfgPath) || len(path) == 0 {
		return nil
	}
	if DryRun() {
		LogInfo("[DRY-RUN] would remove %s from %s", what, cfgPath)
		return nil
	}
	release, errGuard := guardConfigWrite()
	if errGuard != nil {
		return errGuard
	}
	defer release()

	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return ToError("failed to read the configuration to remove %s: %w", what, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return ToError("failed to parse the configuration to remove %s: %w", what, err)
	}
	if len(doc.Content) == 0 {
		return nil
	}
	parent := doc.Content[0]
	for _, key := range path[:len(path)-1] {
		if parent = FindMapValue(parent, key); parent == nil || parent.Kind != yaml.MappingNode {
			return nil
		}
	}
	DeleteMapKey(parent, path[len(path)-1])

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return ToError("failed to remove %s from the configuration: %w", what, err)
	}
	if err := enc.Close(); err != nil {
		return ToError("failed to remove %s from the configuration: %w", what, err)
	}
	if err := WriteFileAtomic(cfgPath, buf.Bytes(), PrivateFileMode); err != nil {
		return err
	}
	// the file was checked to be what this process read, so what it holds
	// now is that, less the key
	if err := Conf.Replace(strings.Join(path, "."), nil); err != nil {
		LogDebugErr(err, "Could not drop %s from the configuration in memory", what)
	}
	Conf.Saw(buf.Bytes())
	return nil
}

// ReplaceAndWrite sets key to value (nil removes it) and writes chem_orc.yml.
// When the write fails, key gets its former value back in memory too, so a
// long-running process (the dashboard) doesn't go on with a setting that
// was never saved.
func ReplaceAndWrite(key string, value any) error {
	var before any
	if Conf.IsSet(key) {
		before = Conf.Get(key)
	}
	if err := Conf.Replace(key, value); err != nil {
		return err
	}
	if err := WriteConfig(false); err != nil {
		if errBack := Conf.Replace(key, before); errBack != nil {
			LogWarn(errBack, "Could not put %s back in memory after the failed write", key)
		}
		return err
	}
	return nil
}
