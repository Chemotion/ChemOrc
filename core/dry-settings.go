package core

import (
	"slices"
	"strings"
)

// drySetting is a setting changed inside a RunDry, as it is for everything
// outside it.
type drySetting struct {
	run    *dryRun
	key    string
	before any // nil when it is not set
}

// noteChangeLocked is called before key is set to value. Inside a RunDry
// (run) it keeps what the key holds, for the end of the run and for every
// write until then; outside one, a real change goes into what is kept, or
// the end of the dry run would undo it.
func (c *SafeViper) noteChangeLocked(run *dryRun, key string, value any) {
	if run != nil {
		c.dry = append(c.dry, drySetting{run, key, c.settingAtLocked(key)})
		return
	}
	changed := strings.Split(strings.ToLower(key), ".")
	for i := range c.dry {
		kept := strings.Split(strings.ToLower(c.dry[i].key), ".")
		switch {
		case len(changed) <= len(kept) && slices.Equal(changed, kept[:len(changed)]):
			c.dry[i].before = valueInTree(value, kept[len(changed):])
		case len(changed) > len(kept) && slices.Equal(kept, changed[:len(kept)]):
			tree, ok := c.dry[i].before.(map[string]any)
			switch {
			case value != nil && !ok:
				tree = map[string]any{}
				c.dry[i].before = tree
				setInTree(tree, changed[len(kept):], value)
			case value != nil:
				setInTree(tree, changed[len(kept):], value)
			case ok:
				deleteInTree(tree, changed[len(kept):])
			}
		}
	}
}

// withoutDryLocked takes what running dry runs have changed out of
// settings, the last change first.
func (c *SafeViper) withoutDryLocked(settings map[string]any) {
	for _, s := range slices.Backward(c.dry) {
		path := strings.Split(strings.ToLower(s.key), ".")
		if s.before == nil {
			deleteInTree(settings, path)
		} else {
			setInTree(settings, path, s.before)
		}
	}
}

// undoDry puts back what run changed.
func (c *SafeViper) undoDry(run *dryRun) {
	failed := map[string]error{}
	defer func() { // without the lock: logging reads settings
		for key, err := range failed {
			LogWarn(err, "The setting %s was not put back after a dry run", key)
		}
	}()
	c.rmu.Lock()
	defer c.rmu.Unlock()
	var others []drySetting
	for _, s := range slices.Backward(c.dry) {
		if s.run != run {
			others = append(others, s)
			continue
		}
		if err := c.replaceLocked(s.key, s.before); err != nil {
			failed[s.key] = err
		}
	}
	slices.Reverse(others)
	c.dry = others
}
