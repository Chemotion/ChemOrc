// Package coretest holds test helpers shared by the tests of engine and its
// subpackages. It is a normal package so that any package's tests can import it;
// core's own tests keep internal copies (they cannot import a package that
// imports core).
package coretest

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
)

// CaptureLog points ZLog at a buffer at trace level for one test, with
// NotifyUI recording what the interface was given.
func CaptureLog(t *testing.T) (*LogBuffer, *[]string) {
	t.Helper()
	var buf LogBuffer
	var notified []string
	origLog, origNotify, origLevel := core.ZLog, core.NotifyUI, zerolog.GlobalLevel()
	t.Cleanup(func() { core.ZLog, core.NotifyUI = origLog, origNotify; zerolog.SetGlobalLevel(origLevel) })
	zerolog.SetGlobalLevel(zerolog.TraceLevel)
	core.ZLog = zerolog.New(&buf)
	core.NotifyUI = func(level, message string) { notified = append(notified, level+"|"+message) }
	return &buf, &notified
}

// CoreTestFixture points WorkDir at a fresh temp directory and Conf at a fresh
// SafeViper for the duration of a test, restoring both via t.Cleanup. Shared
// by tests that need nothing beyond a clean workspace + config; each caller
// layers its own additional setup (instance dirs, Conf entries, seam stubs)
// on top.
func CoreTestFixture(t *testing.T) {
	t.Helper()
	origWorkDir := core.WorkDir
	origConf := core.Conf
	origCurrentInstance := core.CurrentInstance
	t.Cleanup(func() {
		core.WorkDir = origWorkDir
		core.Conf = origConf
		core.CurrentInstance = origCurrentInstance
	})
	core.WorkDir = t.TempDir()
	core.Conf = core.NewSafeViper()
	// InstanceCreate sets CurrentInstance on a first run; a value left over
	// from an earlier test turns the next "first run" into a normal config
	// write on a missing file (an order-dependent panic).
	core.CurrentInstance = ""
}

// ErrStubFailed is what a stubbed CallVirtualizer/CallVirtualizerDir returns
// to fake a failed docker command.
var ErrStubFailed = errors.New("stubbed docker command failed: exit status 1")

// LogLines decodes the JSON lines in buf.
func LogLines(t *testing.T, buf interface{ String() string }) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for raw := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if raw == "" {
			continue
		}
		var line map[string]any
		if err := json.Unmarshal([]byte(raw), &line); err != nil {
			t.Fatalf("log line is not JSON: %s", raw)
		}
		lines = append(lines, line)
	}
	return lines
}

// WithTestHome points os.UserHomeDir() at a temp dir for the duration of the
// test, so ChemOrcStateFilePath() never touches the real user's home.
func WithTestHome(t *testing.T) string {
	t.Helper()
	tempDir := t.TempDir()
	origHome, hadHome := os.LookupEnv("HOME")
	if err := os.Setenv("HOME", tempDir); err != nil {
		t.Fatalf("failed to set HOME: %v", err)
	}
	t.Cleanup(func() {
		if hadHome {
			_ = os.Setenv("HOME", origHome)
		} else {
			_ = os.Unsetenv("HOME")
		}
	})
	return tempDir
}

// SpectraConfigTestFixture registers givenName (internalName, image if
// given) in a fresh config file and makes its instance folder.
func SpectraConfigTestFixture(t *testing.T, givenName, internalName, image string) {
	t.Helper()
	CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatalf("failed to write initial config: %v", err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "name"), internalName)
	if image != "" {
		core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "image"), image)
	}
	if err := core.WriteConfig(false); err != nil {
		t.Fatalf("failed to write updated config: %v", err)
	}
	if err := core.MkdirAllDefault(core.WorkPath(core.InstancesWord, internalName)); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}
}

// FakeCompanionImage is the image of FakeCompanion.
const FakeCompanionImage = "example.org/testcompanion:1.0"

// FakeCompanion adds a third companion to the registry (core.Companions)
// for one test, so that a test shows the registry, not a list of its own,
// drives what it covers. Its name, folder and component are
// "testcompanion"; its image is FakeCompanionImage, and it has one extra
// configuration file pattern, "*.toml". No hooks: it is configured while
// its compose file exists.
func FakeCompanion(t *testing.T) *core.Companion {
	t.Helper()
	orig := core.Companions
	t.Cleanup(func() { core.Companions = orig })
	c := &core.Companion{
		Name:        "testcompanion",
		Folder:      "testcompanion",
		ComposeFile: core.ComposeFilename,
		Component:   "testcompanion",
		Summary:     "a companion of the tests",
		Images:      []string{FakeCompanionImage},
		ExtraFiles:  []string{"*.toml"},
	}
	core.Companions = append(append([]*core.Companion{}, orig...), c)
	return c
}

// fakeListener is the listener of a port that is free.
type fakeListener struct{ net.Listener }

func (fakeListener) Close() error { return nil }

// AllPortsFree makes every port look free for the test (for tests that name
// ports the machine they run on may use).
func AllPortsFree(t *testing.T) {
	t.Helper()
	orig := core.ListenTCP
	t.Cleanup(func() { core.ListenTCP = orig })
	core.ListenTCP = func(string, string) (net.Listener, error) { return fakeListener{}, nil }
}

// FreePorts returns n distinct TCP ports that are free at this moment, asked
// of the system rather than guessed: on a shared machine (CI) a port next to
// a known one may well be taken. Each is held until all are found, then
// released.
func FreePorts(t *testing.T, n int) []int {
	t.Helper()
	ports := make([]int, 0, n)
	for range n {
		l, err := net.Listen("tcp", ":0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		ports = append(ports, l.Addr().(*net.TCPAddr).Port)
	}
	return ports
}

// SetArchivePassword makes pass the archive password of the instance folder
// internal in the credentials file ("" removes it).
func SetArchivePassword(t *testing.T, internal, pass string) {
	t.Helper()
	if err := core.UpdateInstanceCredentials(internal, "test", func(c *core.InstanceCredentials) error {
		c.ArchivePassword = pass
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// DropCredentials removes the entry of the instance folder internal from the
// credentials file.
func DropCredentials(t *testing.T, internal string) {
	t.Helper()
	if err := core.UpdateCredentials("test drop of "+internal, func(c *core.Credentials) error {
		delete(c.Instances, internal)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// ArchivePasswordOf is the archive password of the instance folder internal
// in the credentials file.
func ArchivePasswordOf(t *testing.T, internal string) string {
	t.Helper()
	c, err := core.ReadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	return c.Of(internal).ArchivePassword
}

// SetPlace makes location the remote place of kind of the instance folder
// internal in the credentials file.
func SetPlace(t *testing.T, internal, kind, location string) {
	t.Helper()
	if err := core.UpdateInstanceCredentials(internal, "test", func(c *core.InstanceCredentials) error {
		if c.Places == nil {
			c.Places = map[string]core.CredentialsPlace{}
		}
		c.Places[kind] = core.CredentialsPlace{Location: location}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// CredentialsFileText is the content of the credentials file ("" without).
func CredentialsFileText(t *testing.T) string {
	t.Helper()
	content, err := os.ReadFile(core.CredentialsPath())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(content)
}
