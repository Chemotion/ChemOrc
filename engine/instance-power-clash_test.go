package engine

import (
	"io"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// clashTestInstances gives inst1 (from powerTestSetup) and a second
// instance "other" the admin files admins (by internal name).
func clashTestInstances(t *testing.T, admins map[string]string) {
	t.Helper()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "other", "name"), "other-1")
	for internal, admin := range admins {
		dir := core.WorkDir.Join(core.InstancesWord, internal)
		_ = dir.MkdirAll()
		_ = dir.Join(core.ComposeFilename).WriteFile([]byte("services:\n  eln:\n    image: eln:4.0.2\n"))
		_ = dir.Join(core.AdminComposeFilename).WriteFile([]byte(admin))
	}
}

// `on` names every clash with another instance and still starts, except
// when a named volume is shared: then it refuses, before `compose up`.
func TestInstanceStartRefusesAVolumeOfTwo(t *testing.T) {
	origCallVirtualizerDir, origExecCommand, origPing, origSpinner := core.CallVirtualizerDir, core.ExecCommand, InstancePing, core.StartSpinner
	defer func() {
		core.CallVirtualizerDir, core.ExecCommand, InstancePing, core.StartSpinner = origCallVirtualizerDir, origExecCommand, origPing, origSpinner
	}()
	powerTestSetup(t)
	core.StartSpinner = nil
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) { return nil, nil }
	InstancePing = func(givenName string) string { return "200 OK" }
	var ups int
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "compose up") {
			ups++
		}
		return nil
	}
	clashTestInstances(t, map[string]string{
		"inst1-123": "services:\n  eln:\n    container_name: chemotion\n",
		"other-1":   "services:\n  eln:\n    container_name: chemotion\n",
	})
	buf, _ := coretest.CaptureLog(t)

	// a container_name clash: named, and started anyway
	InstanceStart("inst1")
	if ups != 1 || !strings.Contains(buf.String(), `"decision":"clash"`) {
		t.Fatalf("a container_name clash: %d starts, log:\n%s", ups, buf.String())
	}

	// a shared named volume: refused
	clashTestInstances(t, map[string]string{
		"inst1-123": "volumes:\n  chemotion_db:\n    name: lab-db\n",
		"other-1":   "volumes:\n  chemotion_db:\n    name: lab-db\n",
	})
	err := powerTestRecoverFatal(func() { InstanceStart("inst1") })
	if err == nil || !strings.Contains(err.Error(), "lab-db") || ups != 1 {
		t.Errorf("a shared volume: err %v, %d starts; want a refusal before compose up", err, ups)
	}
}

// A new instance whose copied admin file names another instance's volume is
// refused before `compose up --no-start` makes or touches the volume, and
// leaves nothing behind.
func TestInstanceCreateRefusesAVolumeOfTwo(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	_ = core.WorkDir.Join(core.InstancesWord, "main-123", core.AdminComposeFilename).WriteFile([]byte("volumes:\n  chemotion_db:\n    name: lab-db\n"))
	var ups int
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "compose up") {
			ups++
		}
		return coretest.FakeSnapshotContainers(dir, args)
	}
	admin := core.WorkDir.Join("copied-admin.yml")
	_ = admin.WriteFile([]byte("volumes:\n  chemotion_db:\n    name: lab-db\n"))
	compose := core.WorkDir.Join("compose-src.yml")
	_ = compose.WriteFile([]byte("services:\n  eln:\n    image: eln-test:4.0.2\n    ports:\n      - \"4000:4000\"\n"))
	details := map[string]string{"givenName": "copy", "name": "copy-1", "accessAddress": "http://localhost", "use": compose.String(), DetailAdminCompose: admin.String()}
	err := InstanceCreate(details)
	if err == nil || !strings.Contains(err.Error(), "lab-db") || ups != 0 {
		t.Fatalf("InstanceCreate = %v with %d compose up; want a refusal before any", err, ups)
	}
	if exists, _ := core.WorkDir.Join(core.InstancesWord, "copy-1").Exists(); exists || core.Conf.IsSet(core.JoinKey(core.InstancesWord, "copy", "name")) {
		t.Error("the refused instance was left behind")
	}
}
