package engine

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/chigopher/pathlib"
)

// ---------------------------------------------------------------------------
// GetFreshPort
// ---------------------------------------------------------------------------

// TestGetFreshPortInstanceNewExtra covers several existing-instance port
// layouts and asserts the returned port always avoids every occupied port.
func TestGetFreshPortInstanceNewExtra(t *testing.T) {
	origConf := core.Conf
	defer func() { core.Conf = origConf }()

	t.Run("skips contiguous occupied ports from the default floor", func(t *testing.T) {
		core.Conf = core.NewSafeViper()
		core.Conf.Set(core.JoinKey(core.InstancesWord, "a", "name"), "a-1")
		core.Conf.Set(core.JoinKey(core.InstancesWord, "a", "port"), 4000)
		core.Conf.Set(core.JoinKey(core.InstancesWord, "b", "name"), "b-1")
		core.Conf.Set(core.JoinKey(core.InstancesWord, "b", "port"), 4001)
		core.Conf.Set(core.JoinKey(core.InstancesWord, "c", "name"), "c-1")
		core.Conf.Set(core.JoinKey(core.InstancesWord, "c", "port"), 4002)

		port := GetFreshPort()
		if port != 4003 {
			t.Errorf("expected 4003, got %d", port)
		}
		for _, occupied := range []uint64{4000, 4001, 4002} {
			if port == occupied {
				t.Errorf("returned port %d collides with occupied port %d", port, occupied)
			}
		}
	})

	t.Run("finds a gap among non-contiguous occupied ports", func(t *testing.T) {
		core.Conf = core.NewSafeViper()
		core.Conf.Set(core.JoinKey(core.InstancesWord, "a", "name"), "a-1")
		core.Conf.Set(core.JoinKey(core.InstancesWord, "a", "port"), 4000)
		core.Conf.Set(core.JoinKey(core.InstancesWord, "b", "name"), "b-1")
		core.Conf.Set(core.JoinKey(core.InstancesWord, "b", "port"), 4002)

		port := GetFreshPort()
		if port != 4001 {
			t.Errorf("expected the gap at 4001, got %d", port)
		}
		for _, occupied := range []uint64{4000, 4002} {
			if port == occupied {
				t.Errorf("returned port %d collides with occupied port %d", port, occupied)
			}
		}
	})

	t.Run("honors an already configured first_port floor", func(t *testing.T) {
		core.Conf = core.NewSafeViper()
		core.Conf.Set(core.JoinKey(core.StateWord, "first_port"), 5000)
		core.Conf.Set(core.JoinKey(core.InstancesWord, "a", "name"), "a-1")
		core.Conf.Set(core.JoinKey(core.InstancesWord, "a", "port"), 5000)

		port := GetFreshPort()
		if port != 5001 {
			t.Errorf("expected 5001 honoring the first_port floor, got %d", port)
		}
		if port == 5000 {
			t.Errorf("returned port %d collides with occupied port 5000", port)
		}
	})

	t.Run("no existing instances returns the default floor", func(t *testing.T) {
		core.Conf = core.NewSafeViper()
		port := GetFreshPort()
		if port != 4000 {
			t.Errorf("expected default floor 4000 with no existing instances, got %d", port)
		}
	})
}

// ---------------------------------------------------------------------------
// InstanceCreate partial-failure cleanup asymmetry
// ---------------------------------------------------------------------------

// instanceNewExtraTestComposeWithPort4000 is a minimal but valid compose file
// exposing the eln service on 4000, matching the shape ChangeExposedPort
// expects (services.eln.ports[0] == "4000:...").
const instanceNewExtraTestComposeWithPort4000 = `services:
  eln:
    image: chemotion/eln:4.2.3
    ports:
      - "4000:4000"
`

// instanceNewExtraTestMalformedCompose is not valid YAML, so ChangeExposedPort's
// EvaluateYamlExpression parse step fails deterministically without any
// docker/exec call being involved.
const instanceNewExtraTestMalformedCompose = "services: [eln: {ports: - unterminated\n"

// instanceNewExtraTestSetup wires up the common WorkDir/Conf fixture used by
// the InstanceCreate cleanup-asymmetry tests below. WorkDir/Conf are restored
// automatically via t.Cleanup (coreTestFixture).
func instanceNewExtraTestSetup(t *testing.T) (workDir pathlib.Path) {
	t.Helper()
	coretest.CoreTestFixture(t)
	workDir = core.WorkDir
	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())
	return workDir
}

// TestInstanceCreate_ChangeExposedPortFailureRemovesComposeFile documents the
// one explicit cleanup path in InstanceCreate: when ChangeExposedPort fails,
// the freshly copied compose file IS removed before the error is returned.
func TestInstanceCreate_ChangeExposedPortFailureRemovesComposeFile(t *testing.T) {
	origCallVirtualizerDir := core.CallVirtualizerDir
	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
	}()

	workDir := instanceNewExtraTestSetup(t)
	core.CallVirtualizerDir = func(dir string, args []string) error {
		t.Fatalf("CallVirtualizerDir must not be reached when ChangeExposedPort fails first, got dir=%q args=%v", dir, args)
		return coretest.ErrStubFailed
	}

	badComposePath := pathlib.NewPath(t.TempDir()).Join("bad-compose.yml")
	if err := badComposePath.WriteFile([]byte(instanceNewExtraTestMalformedCompose)); err != nil {
		t.Fatalf("failed to write malformed fixture compose file: %v", err)
	}

	details := map[string]string{
		"givenName":     "badinst",
		"name":          "badinst-abc12",
		"accessAddress": "http://localhost",
		"use":           badComposePath.String(),
	}

	err := InstanceCreate(details)
	if err == nil {
		t.Fatalf("expected InstanceCreate to fail on a malformed compose file, got nil error")
	}

	// The instance directory must never have been created for this path, and
	// no stray copied compose file should remain anywhere under WorkDir root
	// (it was written directly under WorkDir before the rename step, then
	// removed by the composeFile.Remove() cleanup at the ChangeExposedPort
	// failure site).
	instanceDir := workDir.Join(core.InstancesWord, details["name"])
	if exists, _ := instanceDir.Exists(); exists {
		t.Errorf("instance directory %s should not exist: ChangeExposedPort failed before MkdirAll", instanceDir.String())
	}

	entries, errList := workDir.ReadDir()
	if errList != nil {
		t.Fatalf("failed to list WorkDir: %v", errList)
	}
	for _, e := range entries {
		name := e.Name()
		if len(name) > len(core.ComposeFilename) && name[len(name)-len(core.ComposeFilename):] == core.ComposeFilename {
			t.Errorf("expected the temporary compose file to be removed by the ChangeExposedPort failure cleanup, but found %s in WorkDir", name)
		}
	}
}

// TestInstanceCreate_CallVirtualizerDirFailureRemovesInstanceDir: when
// CallVirtualizerDir (compose up) fails AFTER the instance directory, compose
// files and Conf entries were created, InstanceCreate returns an error and
// takes all of it back — the folder too (it must not stay behind with no
// config entry pointing at it).
func TestInstanceCreate_CallVirtualizerDirFailureRemovesInstanceDir(t *testing.T) {
	origCallVirtualizerDir := core.CallVirtualizerDir
	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
	}()

	workDir := instanceNewExtraTestSetup(t)

	var callVirtualizerDirCalled bool
	core.CallVirtualizerDir = func(dir string, args []string) error {
		callVirtualizerDirCalled = true
		return coretest.ErrStubFailed // simulate `docker compose up --no-start` failing
	}
	// what the partly failed `compose up` made: its networks are removed too
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	var removedNetworks []string
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		switch {
		case len(args) > 1 && args[0] == "network" && args[1] == "ls":
			return []byte("goodinst-abc12_chemotion|chemotion\n"), nil
		case len(args) > 1 && args[0] == "network" && args[1] == "rm":
			removedNetworks = append(removedNetworks, args[2])
			return nil, nil
		}
		return []byte("Error: No such volume"), errors.New("exit status 1")
	}
	t.Cleanup(func() {
		if len(removedNetworks) != 1 || removedNetworks[0] != "goodinst-abc12_chemotion" {
			t.Errorf("networks of the failed instance removed: %v", removedNetworks)
		}
	})

	composePath := pathlib.NewPath(t.TempDir()).Join("good-compose.yml")
	if err := composePath.WriteFile([]byte(instanceNewExtraTestComposeWithPort4000)); err != nil {
		t.Fatalf("failed to write fixture compose file: %v", err)
	}

	details := map[string]string{
		"givenName":     "goodinst",
		"name":          "goodinst-abc12",
		"accessAddress": "http://localhost",
		"use":           composePath.String(),
	}

	err := InstanceCreate(details)
	if err == nil {
		t.Fatalf("expected InstanceCreate to surface the CallVirtualizerDir failure as an error")
	}
	if !callVirtualizerDirCalled {
		t.Fatalf("expected CallVirtualizerDir to have been invoked (ChangeExposedPort should have succeeded first)")
	}

	instanceDir := workDir.Join(core.InstancesWord, details["name"])
	if exists, _ := instanceDir.Exists(); exists {
		t.Errorf("the failed instance's directory %s was left behind", instanceDir.String())
	}

	// The in-memory config is rolled back as well: a half-created instance
	// left there would be persisted by the next unrelated write.
	if core.Conf.IsSet(core.JoinKey(core.InstancesWord, details["givenName"])) {
		t.Errorf("expected instances.%s to be rolled back out of the in-memory config", details["givenName"])
	}
}

// A failed `instance new fresh` must not leave the new instance in the in-memory
// config: in the long-running dashboard, the next unrelated WriteConfig
// would otherwise persist a half-created instance.
func TestInstanceCreateFailureLeavesNoInstanceInMemory(t *testing.T) {
	origWorkDir, origConf, origCall, origCurrent := core.WorkDir, core.Conf, core.CallVirtualizerDir, core.CurrentInstance
	t.Cleanup(func() {
		core.WorkDir, core.Conf, core.CallVirtualizerDir, core.CurrentInstance = origWorkDir, origConf, origCall, origCurrent
	})
	core.WorkDir = *pathlib.NewPath(t.TempDir())
	core.Conf = core.NewSafeViper()
	core.CurrentInstance = "alpha"
	var calls []string
	core.CallVirtualizerDir = func(_ string, args []string) error { // compose up fails
		calls = append(calls, strings.Join(args, " "))
		return coretest.ErrStubFailed
	}
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		return []byte("Error: No such volume"), errors.New("exit status 1") // no Docker in tests
	}

	cfgPath := core.WorkDir.Join(core.DefaultConfigFilepath).String()
	yml := `version: "3.0"
cli_state:
  selected: alpha
  quiet: false
  debug: false
  version: 3.0.0
  first_port: 4000
instances:
  alpha:
    name: alpha-a1b2c3
    image: complat/chemotion:eln-4.0.2
    port: 4000
    accessaddress: http://localhost:4000
`
	if err := os.WriteFile(cfgPath, []byte(yml), 0600); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(cfgPath)
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	compose := core.WorkDir.Join("my-compose.yml").String()
	if err := os.WriteFile(compose, []byte("services:\n  eln:\n    image: eln:4\n    ports:\n      - \"4000:4000\"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	err := InstanceCreate(map[string]string{
		"givenName":     "beta",
		"name":          "beta-d4e5f6",
		"accessAddress": "http://localhost",
		"use":           compose,
	})
	if err == nil {
		t.Fatal("InstanceCreate succeeded although compose up failed")
	}

	instances, _ := core.GetInstances()
	if _, still := instances["beta"]; still {
		t.Errorf("the failed instance stayed in the in-memory config: %v", instances)
	}
	if a, ok := instances["alpha"]; !ok || a.Name != "alpha-a1b2c3" {
		t.Errorf("the existing instance was disturbed: %v", instances)
	}
	if core.CurrentInstance != "alpha" {
		t.Errorf("CurrentInstance = %q, want alpha", core.CurrentInstance)
	}
	// Nor anything on disk or in Docker.
	if exists, _ := core.WorkDir.Join(core.InstancesWord, "beta-d4e5f6").Exists(); exists {
		t.Error("the failed instance's folder was left behind")
	}
	if len(calls) != 2 || calls[1] != "compose down --volumes --remove-orphans --timeout "+core.StopTimeoutSeconds {
		t.Errorf("want compose up, then compose down --volumes of what it made; got %q", calls)
	}
}

// A port asked for with --address is refused, before any file is made, when
// another instance has it or something listens on it; an instance that
// replaces another may take over its port.
func TestInstanceCreateRefusesPortsInUse(t *testing.T) {
	coretest.CoreTestFixture(t)
	origCall := core.CallVirtualizerDir
	t.Cleanup(func() { core.CallVirtualizerDir = origCall })
	core.CallVirtualizerDir = func(string, []string) error { return coretest.ErrStubFailed }
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "name"), "alpha-a1b2c3")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "port"), 4711)

	for port, want := range map[int]string{4711: "alpha", busy: "in use"} {
		details := map[string]string{"givenName": "beta", "name": "beta-d4e5f6", "accessAddress": fmt.Sprintf("http://localhost:%d", port), "use": core.ComposeEmbedded}
		err := InstanceCreate(details)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("port %d: %v, want a refusal naming %q", port, err, want)
		}
		entries, _ := os.ReadDir(core.WorkDir.String())
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), core.ComposeFilename) || e.Name() == core.InstancesWord {
				t.Errorf("port %d: %s was made before the refusal", port, e.Name())
			}
		}
	}

	// the instance that replaces another takes its port: no refusal for it
	details := map[string]string{"givenName": "beta", "name": "beta-d4e5f6", "accessAddress": "http://localhost:4711", "use": core.ComposeEmbedded, DetailKeepsPort: "true"}
	if err := InstanceCreate(details); err != nil && (strings.Contains(err.Error(), "taken") || strings.Contains(err.Error(), "in use")) {
		t.Errorf("the port of the replaced instance was refused: %v", err)
	}
}
