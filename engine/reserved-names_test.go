package engine

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// Every way to a new instance refuses a reserved name before it does
// anything: create (and so a restore and a parcel import), duplicate (no
// snapshot is taken), the recovery of a site (the scan says so too). A
// replacement that takes the old instance's reserved name keeps it.
func TestReservedNamesRefusedInCore(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	var docker []string
	core.CallVirtualizer = func(args []string) error { docker = append(docker, strings.Join(args, " ")); return nil }
	core.CallVirtualizerDir = func(_ string, args []string) error { docker = append(docker, strings.Join(args, " ")); return nil }

	for _, name := range []string{"dozzle", "NMRium", "retired-main-2026-12-07"} {
		err := InstanceCreate(map[string]string{"givenName": name, "name": name + "-1", "accessAddress": "http://localhost", "use": "embedded"})
		if err == nil || !strings.Contains(err.Error(), "reserved name") {
			t.Errorf("InstanceCreate(%s): %v", name, err)
		}
		err = InstanceRestore(map[string]string{"givenName": name, "name": name + "-1"}, "x.sql.gz", "x.tar.gz", "")
		if err == nil || !strings.Contains(err.Error(), "reserved name") {
			t.Errorf("InstanceRestore(%s): %v, want the refusal before the files are looked at", name, err)
		}
	}
	if err := InstanceDuplicate("main", "proxy", true); err == nil || !strings.Contains(err.Error(), "reserved name") {
		t.Errorf("InstanceDuplicate: %v", err)
	}
	if len(docker) != 0 {
		t.Errorf("a refused name ran docker: %v", docker)
	}
	if got := core.AllInstances(); len(got) != 1 {
		t.Errorf("instances after the refusals: %v", got)
	}
	if ok, why := (RecoverySource{GivenName: "shuttle", LooseDB: "x.sql.gz"}).Recoverable(); ok || !strings.Contains(why, "reserved") || !strings.Contains(why, "--name") {
		t.Errorf("a reserved name recoverable: %v %s", ok, why)
	}
	if _, err := RecoverInstance(PreparedRecovery{Source: RecoverySource{GivenName: "shuttle"}}, RecoverOptions{}); err == nil || !strings.Contains(err.Error(), "reserved name") {
		t.Errorf("RecoverInstance: %v", err)
	}

	// the name a replacement takes over is not a new one
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false) })
	if err := InstanceCreate(map[string]string{"givenName": "dozzle", "name": "dozzle-2", "accessAddress": "http://localhost", "use": "embedded", DetailKeepsName: "true"}); err != nil {
		t.Errorf("a kept reserved name refused: %v", err)
	}
}
