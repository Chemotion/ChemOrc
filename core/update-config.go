package core

import (
	"errors"
	"io/fs"
	"os"
)

// ConfigChange is one change of chem_orc.yml, and of files that go with it,
// that UpdateConfig makes whole or not at all.
type ConfigChange struct {
	keys  []changedKey
	files []changedFile
}

type changedKey struct {
	key    string
	before any // nil when it was not set
}

type changedFile struct {
	path    string
	before  []byte
	mode    fs.FileMode
	existed bool
}

// UpdateConfig runs change and writes chem_orc.yml. When change or the write
// fails, or change ends in a panic, every setting and file changed through
// its ConfigChange is what it was before, in memory and on disk, and the error
// (or the panic) goes on to the caller. Only what the change touched is
// undone, so what another request set meanwhile stays.
//
// In a dry run the settings hold for the run (for one operation's, until
// RunDry puts them back), as with WriteConfig, and no file is written.
func UpdateConfig(change func(c *ConfigChange) error) (err error) {
	c := &ConfigChange{}
	done := false
	defer func() {
		if !done {
			err = errors.Join(err, c.undo())
		}
	}()
	if err := change(c); err != nil {
		return err
	}
	if err := WriteConfig(false); err != nil {
		return err
	}
	done = true
	return nil
}

// KeepSetting notes a setting that the change is about to have set or removed
// by other code (SetServiceModel, say), so that it is put back too.
func (c *ConfigChange) KeepSetting(key string) {
	c.keys = append(c.keys, changedKey{key, Conf.settingAt(key)})
}

// Set sets key to value; a map as value is what the key holds then, no more.
func (c *ConfigChange) Set(key string, value any) error {
	c.KeepSetting(key)
	return Conf.Replace(key, value)
}

// Remove removes key and everything below it.
func (c *ConfigChange) Remove(key string) error {
	return c.Set(key, nil)
}

// WriteFile writes a file that goes with the settings.
func (c *ConfigChange) WriteFile(path string, content []byte, mode fs.FileMode) error {
	if DryRun() {
		LogInfo("[DRY-RUN] would write %s", path)
		return nil
	}
	if err := c.KeepFile(path); err != nil {
		return err
	}
	return WriteFileAtomic(path, content, mode)
}

// RemoveFile removes a file that goes with the settings; one that is not
// there is no error.
func (c *ConfigChange) RemoveFile(path string) error {
	if DryRun() {
		LogInfo("[DRY-RUN] would remove %s", path)
		return nil
	}
	if err := c.KeepFile(path); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// KeepFile notes a file that the change is about to have written or removed
// by other code (a compose file, say), so that it is put back too.
func (c *ConfigChange) KeepFile(path string) error {
	if DryRun() {
		return nil // no file is written, so none is put back
	}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		c.files = append(c.files, changedFile{path: path})
		return nil
	}
	if err != nil {
		return err
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	c.files = append(c.files, changedFile{path: path, before: content, mode: info.Mode().Perm(), existed: true})
	return nil
}

// undo puts everything back, the last change first; what can't be is named.
func (c *ConfigChange) undo() error {
	var failed []error
	for i := len(c.files) - 1; i >= 0; i-- {
		f := c.files[i]
		var err error
		if f.existed {
			err = WriteFileAtomic(f.path, f.before, f.mode)
		} else if err = os.Remove(f.path); errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		if err != nil {
			failed = append(failed, ToError("could not put %s back: %w", f.path, err))
		}
	}
	for i := len(c.keys) - 1; i >= 0; i-- {
		if err := Conf.Replace(c.keys[i].key, c.keys[i].before); err != nil {
			failed = append(failed, ToError("could not put the setting %s back: %w", c.keys[i].key, err))
		}
	}
	err := errors.Join(failed...)
	if err != nil {
		LogWarn(err, "A failed change of the configuration was not undone completely")
	}
	return err
}
