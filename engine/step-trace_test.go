package engine

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/rs/zerolog"
)

// stepTrace follows an operation on an instance: what it logs and which
// Docker commands it runs, in one order. Docker is a stand-in that has every
// image; a command can be made to fail, or to do something while it runs.
type stepTrace struct {
	root     string // the work folder
	mu       sync.Mutex
	events   []string
	fail     map[string]error  // the command with this text in it fails
	during   map[string]func() // what happens while the command with this text runs
	missing  []string          // images that are not on the computer
	status   string            // what `docker ps` says
	networks string            // what `docker network ls` says
	rename   func(oldpath, newpath string) error
	unlock   func() // ends the write of another process
}

func (s *stepTrace) add(event string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, tidy(event))
}

// Write takes the lines of the logs.
func (s *stepTrace) Write(line []byte) (int, error) {
	var l map[string]any
	if err := json.Unmarshal(line, &l); err != nil {
		return 0, err
	}
	event := core.ToSprintf("%v: %v", l["level"], l["message"])
	if l["decision"] != nil {
		event = core.ToSprintf("decision %v (%v)", l["decision"], l["choice"])
	}
	s.add(event)
	return len(line), nil
}

// command runs a Docker command that changes something.
func (s *stepTrace) command(dir string, args []string) error {
	line := strings.Join(args, " ")
	if dir != "" {
		line += " [" + strings.TrimPrefix(dir, core.WorkDir+"/") + "]"
	}
	s.add("docker " + line)
	return s.outcome(line)
}

func (s *stepTrace) outcome(line string) error {
	for text, do := range s.during {
		if strings.Contains(line, text) {
			do()
		}
	}
	for text, err := range s.fail {
		if strings.Contains(line, text) {
			return err
		}
	}
	return nil
}

// query answers a command whose output is read.
func (s *stepTrace) query(args []string) ([]byte, error) {
	line := strings.Join(args, " ")
	if strings.HasPrefix(line, "network rm") {
		s.add("docker " + line)
	}
	if err := s.outcome(line); err != nil {
		return nil, err
	}
	switch {
	case args[0] == "ps":
		return []byte(s.status), nil
	case strings.HasPrefix(line, "image inspect"):
		if slices.ContainsFunc(s.missing, func(image string) bool { return strings.Contains(line, image) }) {
			return nil, coretest.ErrStubFailed
		}
		return []byte("[]"), nil
	case strings.HasPrefix(line, "network ls"):
		return []byte(s.networks), nil
	case strings.HasPrefix(line, "network rm"):
		return nil, nil
	}
	return nil, coretest.ErrStubFailed
}

// commands are the Docker commands that ran, without the lines of the log.
func (s *stepTrace) commands() (out []string) {
	for _, e := range s.events {
		if line, ok := strings.CutPrefix(e, "docker "); ok {
			out = append(out, line)
		}
	}
	return out
}

var tidyRules = []struct {
	pattern *regexp.Regexp
	with    string
}{
	{regexp.MustCompile(`old\.\d{8}-\d{6}\.`), "old.<stamp>."},
	{regexp.MustCompile(`\b[0-9a-f]{8}\.compose`), "<id>.compose"},
	{regexp.MustCompile(`Step took \S+:`), "Step took:"},
}

// tidy replaces what differs from run to run: the work folder, stamps, ids.
func tidy(s string) string {
	s = strings.ReplaceAll(s, core.WorkDir, "<work>")
	for _, r := range tidyRules {
		s = r.pattern.ReplaceAllString(s, r.with)
	}
	return s
}

// traceSteps puts a stepTrace in place of Docker and of the logs. The home
// folder is a temporary one too.
func traceSteps(t *testing.T) *stepTrace {
	t.Helper()
	coretest.WithTestHome(t)
	s := &stepTrace{root: core.WorkDir, fail: map[string]error{}, during: map[string]func(){}, status: "eln\tExited (0) 2 minutes ago"}
	origLog, origBoth, origNotify := core.ZLog, core.ZBoth, core.NotifyUI
	origCall, origCallDir, origExec, origExecDir := core.CallVirtualizer, core.CallVirtualizerDir, core.ExecCommand, core.ExecCommandDir
	origImages, origRename := core.ComposeImages, core.RenamePath
	s.rename = origRename
	t.Cleanup(func() {
		core.ZLog, core.ZBoth, core.NotifyUI = origLog, origBoth, origNotify
		core.CallVirtualizer, core.CallVirtualizerDir, core.ExecCommand, core.ExecCommandDir = origCall, origCallDir, origExec, origExecDir
		core.ComposeImages, core.RenamePath = origImages, origRename
	})
	core.ZLog, core.NotifyUI = zerolog.New(s).Level(zerolog.InfoLevel), nil
	core.ZBoth = core.ZLog
	core.CallVirtualizer = func(args []string) error { return s.command("", args) }
	core.CallVirtualizerDir = s.command
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) { return s.query(args) }
	core.ExecCommandDir = func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) { return s.query(args) }
	core.ComposeImages = func(string) ([]string, error) { return s.missing, nil }
	return s
}

// failRenames makes the renames with these numbers (from 1) fail, after
// before ran when it is set.
func failRenames(before func(), numbers ...int) {
	inner, n := core.RenamePath, 0
	core.RenamePath = func(oldpath, newpath string) error {
		if n++; slices.Contains(numbers, n) {
			if before != nil {
				before()
			}
			return coretest.ErrStubFailed
		}
		return inner(oldpath, newpath)
	}
}

// stepResult is what an operation left.
type stepResult struct {
	err      error
	fatal    bool     // it ended by LogFatal, not by returning an error
	changes  []string // of the files of the work folder, chem_orc.yml and the credentials included
	commands []string
	events   []string
	config   string // the instances in memory
	selected string // the instance in use, and the one chem_orc.yml names
}

// runTraced runs op and collects what it left.
func runTraced(t *testing.T, s *stepTrace, op func() error) (r stepResult) {
	t.Helper()
	s.events = nil
	root := s.root // the test may have moved the work folder away
	before := coretest.SnapshotTree(t, root)
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				if r.err = core.FatalToError(rec); r.err == nil {
					panic(rec)
				}
				r.fatal = true
			}
		}()
		r.err = op()
	}()
	core.WorkDir = root
	for _, c := range coretest.DiffTrees(before, coretest.SnapshotTree(t, root), []string{".*.lock", "*.lock", core.PatchFeedStateFilename}) {
		r.changes = append(r.changes, tidy(strings.Join(strings.Fields(c), " ")))
	}
	r.commands, r.events, r.config = s.commands(), s.events, instancesInMemory(t)
	r.selected = selectedInMemory()
	return r
}

// selectedInMemory is the instance in use, and the one the configuration
// names as selected.
func selectedInMemory() string {
	return core.CurrentInstance + "|" + core.Conf.GetString(core.JoinKey(core.StateWord, core.SelectorWord))
}

// instancesInMemory is the section `instances` of the configuration in memory.
func instancesInMemory(t *testing.T) string {
	t.Helper()
	body, err := json.Marshal(core.Conf.GetStringMap(core.InstancesWord))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// wantError checks that the operation failed with every text of want in its
// error, and in the way given.
func (r stepResult) wantError(t *testing.T, fatal bool, want ...string) {
	t.Helper()
	if r.err == nil {
		t.Fatal("it did not fail")
	}
	if r.fatal != fatal {
		t.Errorf("ended by LogFatal: %v, want %v (%v)", r.fatal, fatal, r.err)
	}
	for _, text := range want {
		if !strings.Contains(tidy(r.err.Error()), text) {
			t.Errorf("the error lacks %q: %v", text, r.err)
		}
	}
}

// wantLines compares two lists, line by line.
func wantLines(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n  %s\nwant\n  %s", what, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// heal makes every command work again, and every image be there.
func (s *stepTrace) heal() {
	clear(s.fail)
	clear(s.during)
	s.missing, s.status = nil, "eln\tExited (0) 2 minutes ago"
	core.RenamePath = s.rename
	if s.unlock != nil {
		s.unlock()
	}
}

// anotherProcessWrites holds the lock of chem_orc.yml as another chemOrc
// process does, until the test tries again or ends.
func (s *stepTrace) anotherProcessWrites(t *testing.T) {
	t.Helper()
	lock, err := core.AcquireGUILock()
	if err != nil {
		t.Fatal(err)
	}
	s.unlock = sync.OnceFunc(lock.Unlock)
	t.Cleanup(s.unlock)
}

// unreadableConfig damages chem_orc.yml while this process holds its lock, as
// a command does.
func unreadableConfig(t *testing.T) {
	t.Helper()
	if err := core.AcquireConfigLock(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(core.ReleaseConfigLock)
	if err := os.WriteFile(core.Conf.ConfigFileUsed(), []byte("{ damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// replaceByFolder puts a folder where a file is, so that writing it fails.
func replaceByFolder(t *testing.T, path string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(path+"/in-the-way", 0o755); err != nil {
		t.Fatal(err)
	}
}
