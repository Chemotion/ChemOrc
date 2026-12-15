package core

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// TestSafeViper_ConcurrentReadsDontBlock proves the core fix for the
// dashboard's "connection lost": many concurrent reads run truly in parallel
// (shared RLock), so one slow reader never delays another. Without this,
// serializing reads (as a gate over every request at the HTTP layer would) means
// a single multi-second read blocks every other request for its entire
// duration.
func TestSafeViper_ConcurrentReadsDontBlock(t *testing.T) {
	c := NewSafeViper()
	c.Set("key", "value")

	const readers = 20
	const readDelay = 50 * time.Millisecond

	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < readers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.WithReadLock(func(v *viper.Viper) {
				_ = v.GetString("key")
				time.Sleep(readDelay)
			})
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)

	// If reads were serialized, 20 readers x 50ms would take ~1s. Running
	// truly concurrently, it should take roughly one readDelay, not N of them.
	if elapsed > readDelay*5 {
		t.Errorf("reads appear to be serialized: %d concurrent %v-sleeping readers took %v (expected close to %v)",
			readers, readDelay, elapsed, readDelay)
	}
}

// TestSafeViper_WriteExcludesReadsAndWrites proves the other half of the
// invariant: a write has exclusive access — no read or other write executes
// concurrently with it. This is what closes the original race (a GET
// observing "instance not found" mid-Set, or worse, Go's runtime-fatal
// "concurrent map read and write").
//
// The ground truth here is Go's race detector: run as
// `go test ./engine/ -run TestSafeViper_WriteExcludesReadsAndWrites -race`.
// Without SafeViper's locking, hammering Set/GetString on the same
// underlying viper.Viper from many goroutines reliably trips -race (or, with
// worse luck, crashes the process outright with a runtime "concurrent map
// read and write" fatal error — the exact failure mode this type exists to
// prevent). A wall-clock "did two critical sections overlap" check was
// deliberately NOT used here: instrumenting around (rather than inside) the
// locked calls measures a wider window than the actual critical section and
// reports false positives from ordinary goroutine scheduling jitter.
func TestSafeViper_WriteExcludesReadsAndWrites(t *testing.T) {
	c := NewSafeViper()

	const iterations = 500
	var wg sync.WaitGroup
	for i := 0; i < iterations; i++ {
		wg.Add(2)
		go func(n int) {
			defer wg.Done()
			c.Set("key", n)
		}(i)
		go func() {
			defer wg.Done()
			_ = c.GetString("key")
		}()
	}
	wg.Wait()

	// Sanity: the final value must be a real, uncorrupted write, not garbage
	// from an interleaved/torn map access.
	got := c.Get("key")
	if n, ok := got.(int); !ok || n < 0 || n >= iterations {
		t.Errorf("final value looks corrupted after concurrent access: %#v", got)
	}
}

// TestSafeViper_WithReadLock covers the escape hatch used for
// GetSubHeadings, which needs a raw *viper.Viper rather than a SafeViper method.
func TestSafeViper_WithReadLock(t *testing.T) {
	c := NewSafeViper()
	c.Set(JoinKey(InstancesWord, "one", "name"), "one-123")
	c.Set(JoinKey(InstancesWord, "two", "name"), "two-456")

	var names []string
	c.WithReadLock(func(v *viper.Viper) {
		names = GetSubHeadings(v, InstancesWord)
	})
	if len(names) != 2 {
		t.Errorf("expected 2 subheadings, got %d: %v", len(names), names)
	}
}

// safeViperFromFile loads a two-instance config the way InitConf does
// (SetConfigFile + ReadInConfig), so its data sits in Viper's config layer —
// the situation of every real install. Fixtures that build the config with
// Set instead never see the nested-Set shadowing these tests guard against.
func safeViperFromFile(t *testing.T) *SafeViper {
	t.Helper()
	path := filepath.Join(t.TempDir(), "chem_orc.yml")
	yml := `version: "3.0"
instances:
  alpha:
    name: alpha-a1b2c3
    port: 4000
  beta:
    name: beta-d4e5f6
    port: 4001
    config:
      spectra:
        url: http://spectra
        keep: me
`
	if err := os.WriteFile(path, []byte(yml), 0600); err != nil {
		t.Fatal(err)
	}
	c := NewSafeViper()
	c.SetConfigFile(path)
	if err := c.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	return c
}

// A nested Set must not hide the rest of its parent from reads: before the
// fix, Set("instances.beta.image", ...) on a file-loaded config made
// "instances.beta" resolve to just {image: ...} — the instance lost its name
// (GetInstance -> "No such instance") and "instances" lost alpha.
func TestSafeViperNestedSetKeepsSiblings(t *testing.T) {
	for _, tc := range []struct {
		name  string
		key   string
		value any
	}{
		{"leaf bool", "instances.beta.services.spectra", false},
		{"leaf string", "instances.beta.image", "eln:9.9.9"},
		{"map", "instances.beta.config.nmrium", map[string]any{"url": "x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := safeViperFromFile(t)
			c.Set(tc.key, tc.value)

			if got := c.GetString("instances.beta.name"); got != "beta-d4e5f6" {
				t.Errorf("instances.beta.name = %q after Set(%q)", got, tc.key)
			}
			var beta struct{ Name string }
			if err := c.UnmarshalKey("instances.beta", &beta); err != nil || beta.Name != "beta-d4e5f6" {
				t.Errorf("UnmarshalKey(instances.beta).Name = %q (err %v)", beta.Name, err)
			}
			if n := len(c.GetStringMap("instances")); n != 2 {
				t.Errorf("instances has %d entries, want 2", n)
			}
			if got := c.Get(tc.key); got == nil {
				t.Errorf("the value just set at %q reads back as nil", tc.key)
			}
		})
	}
}

// Setting a node to a smaller map is how keys get deleted (structured config
// delete); the node must be replaced exactly, not merged with what the file
// had under it.
func TestSafeViperNestedSetReplacesNodeExactly(t *testing.T) {
	c := safeViperFromFile(t)
	c.Set("instances.beta.config.spectra", map[string]any{"keep": "me"})

	spectra := c.GetStringMap("instances.beta.config.spectra")
	if _, resurrected := spectra["url"]; resurrected {
		t.Errorf("deleted key came back from the file layer: %v", spectra)
	}
	if spectra["keep"] != "me" {
		t.Errorf("kept key lost: %v", spectra)
	}
	if got := c.GetString("instances.beta.name"); got != "beta-d4e5f6" {
		t.Errorf("sibling lost: instances.beta.name = %q", got)
	}
}

// Subtrees holding flag-bound keys stay leaf-level Sets, so a flag the user
// passes later still wins over values pinned earlier.
func TestSafeViperNestedSetLeavesFlagBoundSubtreeAlone(t *testing.T) {
	c := safeViperFromFile(t)
	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	flags.Bool("quiet", false, "")
	if err := c.BindPFlag("cli_state.quiet", flags.Lookup("quiet")); err != nil {
		t.Fatal(err)
	}

	c.Set("cli_state.airgap", true)
	if err := flags.Set("quiet", "true"); err != nil {
		t.Fatal(err)
	}

	if !c.GetBool("cli_state.quiet") {
		t.Error("cli_state.quiet: the bound flag set after Set(cli_state.airgap) was ignored")
	}
	if !c.GetBool("cli_state.airgap") {
		t.Error("cli_state.airgap lost")
	}
}

// Set can't remove what the file had: a section left out of a smaller map
// comes back in every write (Viper's writes fall through to the file layer).
// Replace removes or renames it for good, and keeps the rest and the flags.
func TestSafeViperReplaceRemovesFromTheFileLayer(t *testing.T) {
	c := safeViperFromFile(t)
	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	flags.Bool("quiet", false, "")
	if err := c.BindPFlag("cli_state.quiet", flags.Lookup("quiet")); err != nil {
		t.Fatal(err)
	}
	c.Set("cli_state.debug", true) // pinned under a flag-bound subtree

	beta := c.Get("instances.beta")
	if err := c.Replace("instances.beta", nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Replace("instances.gamma", beta); err != nil {
		t.Fatal(err)
	}
	if err := c.Replace("instances.alpha.port", nil); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteConfig(); err != nil {
		t.Fatal(err)
	}
	written := viper.New()
	written.SetConfigFile(c.ConfigFileUsed())
	if err := written.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	instances := written.GetStringMap("instances")
	if _, back := instances["beta"]; back || len(instances) != 2 {
		t.Errorf("instances written: %v", instances)
	}
	if written.GetString("instances.gamma.config.spectra.url") != "http://spectra" || written.IsSet("instances.alpha.port") {
		t.Errorf("gamma or alpha wrong: %v", written.AllSettings())
	}
	if !c.GetBool("cli_state.debug") {
		t.Error("the value Set under cli_state was lost")
	}
	if err := flags.Set("quiet", "true"); err != nil {
		t.Fatal(err)
	}
	if !c.GetBool("cli_state.quiet") {
		t.Error("the bound flag no longer counts")
	}
}

// Once something under a section was Set (as every real run does), a
// smaller map Set over it doesn't remove what the file had: it comes back in
// the write. This is the reason for Replace; it documents Viper, so a Viper
// that deletes properly shows up here as a skip.
func TestSafeViperSetSmallerMapResurrectsInTheWrite(t *testing.T) {
	c := safeViperFromFile(t)
	c.Set("instances.beta.port", 4002)
	instances := c.GetStringMap("instances")
	delete(instances, "beta")
	c.Set("instances", instances)
	if err := c.WriteConfig(); err != nil {
		t.Fatal(err)
	}
	written := viper.New()
	written.SetConfigFile(c.ConfigFileUsed())
	if err := written.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	if !written.IsSet("instances.beta.name") {
		t.Skip("Viper now deletes through a smaller map; Replace is no longer needed for that")
	}
}
