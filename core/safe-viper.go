package core

import (
	"bytes"
	"crypto/sha256"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// SafeViper wraps *viper.Viper with a sync.RWMutex. Viper itself has no
// internal locking, and core.Conf is a single package-global instance shared
// across every HTTP request goroutine in the GUI server — a write (Set,
// WriteConfig, ...) racing a concurrent read (Get*, UnmarshalKey, ...) is a
// real data race (observed in production as a spurious "instance not found"
// panic; in the worst case an unrecoverable "concurrent map read and write"
// crash).
//
// Reads take a shared (RLock) so any number of them run concurrently without
// blocking each other; only a write needs exclusive access. This is
// deliberately narrower than serializing whole HTTP requests: a slow read
// that doesn't touch Conf for most of its duration (e.g. a `rails runner`
// call that takes several seconds to boot Rails) only holds the lock for the
// brief instant it actually reads Conf, not for its entire duration — so it
// does not block unrelated requests (holding a lock for a whole request
// would make the dashboard report "connection lost").
//
// Every method here mirrors the *viper.Viper method of the same name/signature
// used anywhere in this codebase (engine/cli/api) — call sites are unchanged.
type SafeViper struct {
	v   *viper.Viper
	rmu sync.RWMutex

	// boundFlags remembers BindPFlag keys, so Set knows which subtrees it
	// must not pin in the override layer.
	boundFlags map[string]*pflag.Flag
	// pinned remembers the values Set under a flag-bound subtree (leaf by
	// leaf, in the override layer, where they win over the flags), so
	// Replace can pin them again in the Viper it builds.
	pinned map[string]any

	// dry are the settings that running dry runs have changed, oldest first.
	dry []drySetting

	// seen is the checksum of the configuration file as it was last read or
	// written here; nil before that.
	seen *[sha256.Size]byte
}

// NewSafeViper constructs an empty, ready-to-use SafeViper.
func NewSafeViper() *SafeViper {
	return &SafeViper{v: viper.New()}
}

// WithReadLock runs fn with the read lock held, exposing the underlying
// *viper.Viper for APIs SafeViper doesn't itself wrap (e.g. passing it to a
// helper that expects a raw *viper.Viper, like GetSubHeadings). Callers must
// not retain or write through the passed pointer after fn returns.
func (c *SafeViper) WithReadLock(fn func(*viper.Viper)) {
	c.rmu.RLock()
	defer c.rmu.RUnlock()
	fn(c.v)
}

func (c *SafeViper) Get(key string) any {
	c.rmu.RLock()
	defer c.rmu.RUnlock()
	return c.v.Get(key)
}

func (c *SafeViper) GetString(key string) string {
	c.rmu.RLock()
	defer c.rmu.RUnlock()
	return c.v.GetString(key)
}

func (c *SafeViper) GetBool(key string) bool {
	c.rmu.RLock()
	defer c.rmu.RUnlock()
	return c.v.GetBool(key)
}

func (c *SafeViper) GetInt(key string) int {
	c.rmu.RLock()
	defer c.rmu.RUnlock()
	return c.v.GetInt(key)
}

func (c *SafeViper) GetTime(key string) time.Time {
	c.rmu.RLock()
	defer c.rmu.RUnlock()
	return c.v.GetTime(key)
}

func (c *SafeViper) GetStringSlice(key string) []string {
	c.rmu.RLock()
	defer c.rmu.RUnlock()
	return c.v.GetStringSlice(key)
}

func (c *SafeViper) GetStringMap(key string) map[string]any {
	c.rmu.RLock()
	defer c.rmu.RUnlock()
	return c.v.GetStringMap(key)
}

func (c *SafeViper) IsSet(key string) bool {
	c.rmu.RLock()
	defer c.rmu.RUnlock()
	return c.v.IsSet(key)
}

func (c *SafeViper) UnmarshalKey(key string, rawVal any, opts ...viper.DecoderConfigOption) error {
	c.rmu.RLock()
	defer c.rmu.RUnlock()
	return c.v.UnmarshalKey(key, rawVal, opts...)
}

func (c *SafeViper) ConfigFileUsed() string {
	c.rmu.RLock()
	defer c.rmu.RUnlock()
	return c.v.ConfigFileUsed()
}

// Set stores value at key in Viper's override layer, like viper.Set - with
// one difference for nested keys. Viper looks up an intermediate node
// ("instances", "instances.beta") in the override layer first and returns
// that partial map as-is, so after Set("instances.beta.image", ...) every
// other key loaded from chem_orc.yml under "instances" seems to vanish:
// GetInstance("beta") returns an empty name and GetInstances drops the
// instance, until the process restarts. (Writes were never affected:
// WriteConfig merges all layers per leaf.) So a nested Set takes the whole
// top-level subtree as currently resolved, replaces the node at key with
// value - exactly, so setting a smaller map still removes keys - and puts the
// result into the override layer; reads then see complete data. Subtrees
// that contain flag-bound keys (cli_state.quiet/debug/dry-run) are left
// alone, because pinning them would freeze the flags' values; they're only
// read leaf by leaf, where this problem doesn't occur.
func (c *SafeViper) Set(key string, value any) {
	run := currentDryRun()
	c.rmu.Lock()
	defer c.rmu.Unlock()
	c.noteChangeLocked(run, key, value)
	path := strings.Split(strings.ToLower(key), ".")
	if len(path) == 1 || c.hasBoundFlagUnderLocked(path[0]) {
		c.v.Set(key, value)
		if c.hasBoundFlagUnderLocked(path[0]) {
			if c.pinned == nil {
				c.pinned = map[string]any{}
			}
			c.pinned[strings.ToLower(key)] = value
		}
		return
	}
	subtree, _ := c.v.AllSettings()[path[0]].(map[string]any)
	if subtree == nil {
		subtree = map[string]any{}
	}
	setInTree(subtree, path[1:], value)
	c.v.Set(path[0], subtree)
}

// Replace sets key to value, or with a nil value removes it, in every
// layer. Viper has no delete, and setting a smaller map doesn't reliably
// remove what the configuration file had: once something under the section
// was Set before (or the file read again), the entry left out comes back in
// the next write (a restore's undo left the retired name of the old instance
// beside its own, both pointing at one folder). Replace builds a new
// Viper whose file layer is the current settings with the change made, binds
// the flags again and pins again what was Set under them.
func (c *SafeViper) Replace(key string, value any) error {
	run := currentDryRun()
	c.rmu.Lock()
	defer c.rmu.Unlock()
	c.noteChangeLocked(run, key, value)
	return c.replaceLocked(key, value)
}

func (c *SafeViper) replaceLocked(key string, value any) error {
	path := strings.Split(strings.ToLower(key), ".")
	settings := c.v.AllSettings()
	if value == nil {
		deleteInTree(settings, path)
	} else {
		setInTree(settings, path, value)
	}
	fresh := viper.New()
	if file := c.v.ConfigFileUsed(); file != "" {
		fresh.SetConfigFile(file)
	}
	if err := fresh.MergeConfigMap(settings); err != nil {
		return err // nothing changed
	}
	for bound, flag := range c.boundFlags {
		_ = fresh.BindPFlag(bound, flag) // bound before: can't fail
	}
	whole := strings.Join(path, ".")
	for pinnedKey, v := range c.pinned {
		// an older pinned value would win over the one given now
		if pinnedKey == whole || strings.HasPrefix(pinnedKey, whole+".") {
			delete(c.pinned, pinnedKey)
			continue
		}
		fresh.Set(pinnedKey, v)
	}
	if value != nil && len(path) > 1 && c.hasBoundFlagUnderLocked(path[0]) {
		if c.pinned == nil {
			c.pinned = map[string]any{}
		}
		c.pinned[whole] = value
		fresh.Set(whole, value)
	}
	c.v = fresh
	return nil
}

// settingAt is the value of key, a section as a map of its own; nil when it
// is not set.
func (c *SafeViper) settingAt(key string) any {
	c.rmu.RLock()
	defer c.rmu.RUnlock()
	return c.settingAtLocked(key)
}

func (c *SafeViper) settingAtLocked(key string) any {
	return valueInTree(c.v.AllSettings(), strings.Split(strings.ToLower(key), "."))
}

// valueInTree is tree[path...], nil when it is not there.
func valueInTree(value any, path []string) any {
	for _, seg := range path {
		tree, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = tree[seg]
	}
	return value
}

// deleteInTree removes tree[path...], if there.
func deleteInTree(tree map[string]any, path []string) {
	for _, seg := range path[:len(path)-1] {
		next, ok := tree[seg].(map[string]any)
		if !ok {
			return
		}
		tree = next
	}
	delete(tree, path[len(path)-1])
}

// hasBoundFlagUnderLocked reports whether a BindPFlag key lives under top.
func (c *SafeViper) hasBoundFlagUnderLocked(top string) bool {
	for bound := range c.boundFlags {
		if strings.HasPrefix(strings.ToLower(bound), top+".") {
			return true
		}
	}
	return false
}

// setInTree sets tree[path...] = value, creating or replacing intermediate
// maps as needed.
func setInTree(tree map[string]any, path []string, value any) {
	for _, seg := range path[:len(path)-1] {
		next, ok := tree[seg].(map[string]any)
		if !ok {
			next = map[string]any{}
			tree[seg] = next
		}
		tree = next
	}
	tree[path[len(path)-1]] = value
}

// WriteConfig writes the settings to the configuration file, which is
// replaced whole (WriteFileAtomic), readable by its owner only, and indented
// by 2 like every YAML file here (Viper's own indent is 4).
func (c *SafeViper) WriteConfig() error {
	return c.WriteConfigWith(nil)
}

// WriteConfigWith is WriteConfig with the values of overrides (key to value)
// written in place of the ones held: what is held, and what other goroutines
// read meanwhile, stays as it is.
func (c *SafeViper) WriteConfigWith(overrides map[string]any) error {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	source := c.v
	if len(overrides) > 0 || len(c.dry) > 0 {
		settings := c.v.AllSettings()
		c.withoutDryLocked(settings)
		for key, value := range overrides {
			setInTree(settings, strings.Split(strings.ToLower(key), "."), value)
		}
		source = viper.New()
		source.SetConfigFile(c.v.ConfigFileUsed())
		source.SetConfigType("yaml")
		if err := source.MergeConfigMap(settings); err != nil {
			return err
		}
	}
	var buf bytes.Buffer
	if err := source.WriteConfigTo(&buf); err != nil {
		return err
	}
	content, err := EvaluateYamlExpression(buf.String())
	if err != nil {
		return err
	}
	if err := WriteFileAtomic(c.v.ConfigFileUsed(), []byte(content), PrivateFileMode); err != nil {
		return err
	}
	c.sawLocked([]byte(content))
	return nil
}

// sawLocked remembers content as that of the configuration file.
func (c *SafeViper) sawLocked(content []byte) {
	sum := sha256.Sum256(content)
	c.seen = &sum
}

// Saw tells that this process itself wrote content to the configuration
// file, past WriteConfig.
func (c *SafeViper) Saw(content []byte) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	c.sawLocked(content)
}

// ChangedOnDisk reports whether the configuration file is another one than
// this process last read or wrote: another chemOrc process has written it
// since. False before the first read, and for a file that isn't there.
func (c *SafeViper) ChangedOnDisk() bool {
	c.rmu.RLock()
	defer c.rmu.RUnlock()
	if c.seen == nil {
		return false
	}
	content, err := os.ReadFile(c.v.ConfigFileUsed())
	return err == nil && sha256.Sum256(content) != *c.seen
}

// readLocked reads v's file into v and remembers what it read: the very
// bytes, so a change after the reading is noticed.
func (c *SafeViper) readLocked(v *viper.Viper) error {
	content, err := os.ReadFile(v.ConfigFileUsed())
	if err != nil {
		return err
	}
	if err := v.ReadConfig(bytes.NewReader(content)); err != nil {
		return err
	}
	c.sawLocked(content)
	return nil
}

func (c *SafeViper) WriteConfigAs(filename string) error {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	return c.v.WriteConfigAs(filename)
}

func (c *SafeViper) SetConfigFile(in string) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	c.v.SetConfigFile(in)
}

func (c *SafeViper) SetConfigType(in string) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	c.v.SetConfigType(in)
}

func (c *SafeViper) ReadInConfig() error {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	return c.readLocked(c.v)
}

// Reload reads the configuration file again from scratch: values Set in
// this process are dropped (ReadInConfig alone keeps them, in Viper's
// override layer, over the file's). Flag bindings stay. For a file that
// was replaced on disk (a restore from the history of chemOrc's files).
func (c *SafeViper) Reload() error {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	fresh := viper.New()
	fresh.SetConfigFile(c.v.ConfigFileUsed())
	for key, flag := range c.boundFlags {
		if err := fresh.BindPFlag(key, flag); err != nil {
			return err
		}
	}
	if err := c.readLocked(fresh); err != nil {
		return err
	}
	c.v = fresh
	c.pinned = nil
	return nil
}

func (c *SafeViper) ReadConfig(in io.Reader) error {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	return c.v.ReadConfig(in)
}

func (c *SafeViper) BindPFlag(key string, flag *pflag.Flag) error {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	if err := c.v.BindPFlag(key, flag); err != nil {
		return err
	}
	if c.boundFlags == nil {
		c.boundFlags = map[string]*pflag.Flag{}
	}
	c.boundFlags[key] = flag
	return nil
}
