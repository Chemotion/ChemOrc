package engine

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

const carriedAddress = "http://eln.example.org:4000"

// routedMain puts chemOrc's proxy in front of main, at a public host name.
func routedMain(t *testing.T) {
	t.Helper()
	origLookup := core.LookupHost
	core.LookupHost = func(string) ([]string, error) { return []string{"192.0.2.1"}, nil }
	t.Cleanup(func() { core.LookupHost = origLookup })
	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := InstanceSetAddress("main", carriedAddress); err != nil {
		t.Fatal(err)
	}
}

func setRouting(t *testing.T, routed bool) {
	t.Helper()
	if _, err := InstanceSetProxyRouting("main", routed); err != nil {
		t.Fatal(err)
	}
}

func fullSnapshotOfMain(t *testing.T) backup.SnapshotSet {
	t.Helper()
	set, err := backup.TakeSnapshot("main", core.PortionFull)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// checkRouting compares everything that follows the routing of an instance:
// its mark, its PUBLIC_URL and the routes of the proxy.
func checkRouting(t *testing.T, givenName, address string, routed bool) {
	t.Helper()
	inst, err := core.GetInstance(givenName)
	if err != nil {
		t.Fatal(err)
	}
	if inst.NoProxy == routed {
		t.Errorf("%s: %s is %v, want routed %v", givenName, core.NoProxyKey, inst.NoProxy, routed)
	}
	want := address
	if routed {
		want = core.ProxyPublicURL(address)
	}
	if got := overridePublicURL(t, inst.Name); got != want {
		t.Errorf("%s: PUBLIC_URL = %q, want %q", givenName, got, want)
	}
	if slices.Contains(routedNames(t), givenName) != routed {
		t.Errorf("the proxy routes %v, want %s routed: %v", routedNames(t), givenName, routed)
	}
}

// The new instance keeps the routing the old one has now, not the one of
// the snapshot, and its proxy routes are right at the first refresh.
func TestInstanceReplace_KeepsTheRouting(t *testing.T) {
	for _, tc := range []struct {
		name                string
		inSet, now, newName bool // inSet and now: routed
	}{
		{"kept out since the snapshot", true, false, false},
		{"kept out since the snapshot, a new name", true, false, true},
		{"kept out in both", false, false, false},
		{"routed since the snapshot", false, true, false},
		{"routed in both", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replaceFixture(t)
			routedMain(t)
			setRouting(t, tc.inSet)
			set := fullSnapshotOfMain(t)
			setRouting(t, tc.now)
			opts, newGiven := ReplaceOptions{TakeName: true, MoveBackups: true, Stamp: set.Stamp}, "main"
			if tc.newName {
				opts.TakeName, opts.NewName, newGiven = false, "main2", "main2"
			}
			if _, err := InstanceReplace("main", opts); err != nil {
				t.Fatal(err)
			}
			checkRouting(t, newGiven, carriedAddress, tc.now)
			if err := core.ValidateConfig(core.Conf.ConfigFileUsed()); err != nil {
				t.Errorf("chem_orc.yml no longer validates: %v", err)
			}
			// as the next command reads it, and replaced once more
			if err := core.Conf.Reload(); err != nil {
				t.Fatal(err)
			}
			checkRouting(t, newGiven, carriedAddress, tc.now)
			if tc.newName {
				return
			}
			if _, err := InstanceReplace("main", opts); err != nil {
				t.Fatal(err)
			}
			checkRouting(t, "main", carriedAddress, tc.now)
		})
	}
}

// A replacement that is undone leaves the old instance with its routing.
func TestInstanceReplace_UndoKeepsTheRouting(t *testing.T) {
	for _, routed := range []bool{false, true} {
		replaceFixture(t)
		routedMain(t)
		setRouting(t, !routed)
		fullSnapshotOfMain(t)
		setRouting(t, routed)
		before, _ := os.ReadFile(core.Conf.ConfigFileUsed())
		replaceStart = func(givenName string) error {
			if core.GetInternalName(givenName) != "main-123" {
				return errors.New("no answer within 120 seconds")
			}
			return nil
		}
		if _, err := InstanceReplace("main", ReplaceOptions{TakeName: true, MoveBackups: true}); err == nil || !strings.Contains(err.Error(), "everything was put back") {
			t.Fatalf("err = %v", err)
		}
		checkRouting(t, "main", carriedAddress, routed)
		if after, _ := os.ReadFile(core.Conf.ConfigFileUsed()); string(after) != string(before) {
			t.Errorf("chem_orc.yml:\n%s\nwas\n%s", after, before)
		}
	}
}

// An instance made from a backup is kept out of the proxy as the backup's
// instance was only at the same address; a duplicate has its own.
func TestInstanceRestore_CarriesTheRoutingAtTheSameAddress(t *testing.T) {
	for _, tc := range []struct {
		name, address string
		inSet, want   bool // routed
	}{
		{"kept out, same address", carriedAddress, false, false},
		{"kept out, another address", "http://other.example.org:4100", false, true},
		{"routed, same address", carriedAddress, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replaceFixture(t)
			routedMain(t)
			setRouting(t, tc.inSet)
			set := fullSnapshotOfMain(t)
			details := &NewInstance{GivenName: "copy", Name: "copy-1", AccessAddress: tc.address, SettingsFile: set.Settings, KeepsPort: true}
			if err := InstanceRestore(details, set.DB, set.Data, set.Folder); err != nil {
				t.Fatal(err)
			}
			checkRouting(t, "copy", tc.address, tc.want)
		})
	}
	t.Run("duplicate", func(t *testing.T) {
		replaceFixture(t)
		routedMain(t)
		setRouting(t, false)
		if err := InstanceDuplicate("main", "copy", true); err != nil {
			t.Fatal(err)
		}
		if core.InstanceNoProxy("copy") {
			t.Error("the duplicate is kept out of the proxy")
		}
	})
}

// A recovered instance has the address it had, and so its routing.
func TestRecoverInstanceKeepsItOutOfTheProxy(t *testing.T) {
	scan, _, _ := recoveryFixture(t)
	files, _ := os.ReadDir(scan + "/instances/main-1a2b3c4d/" + core.InstanceBackupFolder)
	for _, f := range files {
		if strings.HasSuffix(f.Name(), core.SnapshotSettingsSuffix) {
			path := scan + "/instances/main-1a2b3c4d/" + core.InstanceBackupFolder + "/" + f.Name()
			content, _ := os.ReadFile(path)
			text := strings.ReplaceAll(string(content), "http://localhost:4000", carriedAddress) + core.NoProxyKey + ": true\n"
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	sources, err := ScanForRecovery(scan)
	if err != nil {
		t.Fatal(err)
	}
	p, err := PrepareRecovery(sourceNamed(t, sources, "main"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Cleanup()
	if _, err := RecoverInstance(p, RecoverOptions{}); err != nil {
		t.Fatal(err)
	}
	checkRouting(t, "main", carriedAddress, false)
}
