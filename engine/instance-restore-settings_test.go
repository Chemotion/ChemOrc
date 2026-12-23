package engine

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// A full snapshot carries the instance's section of chem_orc.yml, without
// the archive password (which has its own file); a new instance made from
// it takes its configuration, networks, privileges and service model (the Shibboleth
// id only at the same address),
// and keeps its own name and address.
func TestFullSnapshotCarriesTheSettings(t *testing.T) {
	coretest.AllPortsFree(t)
	coretest.DuplicateTestSetup(t, "main")
	for key, value := range map[string]any{
		"shibboleth_app_id":           "https://eln.example.org/shibboleth",
		"networks":                    core.NetworksPerLink,
		"privileges":                  core.PrivilegesMinimal,
		"config":                      map[string]any{"env": []string{"A=1"}},
		"services.ketchersvc.enabled": false,
		"services.eln.enabled":        true,
		"services.eln.image":          "eln-test:4.0",
	} {
		if value != nil {
			core.Conf.Set(core.JoinKey(core.InstancesWord, "main", key), value)
		}
	}
	coretest.SetArchivePassword(t, "main-123", "s3cr3t")
	set, err := backup.TakeSnapshot("main", core.PortionFull)
	if err != nil {
		t.Fatal(err)
	}
	if !set.Full() {
		t.Fatalf("a full snapshot is not full: %+v", set)
	}
	content, err := os.ReadFile(set.Settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(content), "s3cr3t") || !strings.Contains(string(content), "eln.example.org/shibboleth") {
		t.Errorf("the settings file:\n%s", content)
	}
	if info, err := os.Stat(set.Settings); err != nil || info.Mode().Perm() != core.PrivateFileMode {
		t.Errorf("the settings file is not private: %v %v", info, err)
	}

	details := map[string]string{"givenName": "copy", "name": "copy-1", "accessAddress": "http://localhost:4100"}
	if err := InstanceRestore(details, set.DB, set.Data, set.Folder); err != nil {
		t.Fatal(err)
	}
	inst, err := core.GetInstance("copy")
	if err != nil {
		t.Fatal(err)
	}
	if inst.Name != "copy-1" || inst.AccessAddress != "http://localhost:4100" {
		t.Errorf("the new instance took the old one's name or address: %+v", inst)
	}
	// the Shibboleth id names the old address: only an instance there takes it
	if inst.ShibbolethAppID != "" || inst.Networks != core.NetworksPerLink || inst.Privileges != core.PrivilegesMinimal {
		t.Errorf("settings not carried: %+v", inst)
	}
	if env, _ := inst.Config["env"].([]any); len(env) != 1 || env[0] != "A=1" {
		t.Errorf("config not carried: %#v", inst.Config)
	}
	if m, ok := inst.Services["ketchersvc"]; ok && m.Enabled {
		t.Errorf("the service model was not carried: %+v", inst.Services)
	}
	if coretest.ArchivePasswordOf(t, "copy-1") != "" || strings.Contains(fmt.Sprint(core.Conf.Get(core.JoinKey(core.InstancesWord, "copy"))), "s3cr3t") {
		t.Error("the new instance got the archive password")
	}
}

// A database-only snapshot is listed, but not restorable, with the reason.
func TestDBOnlySnapshotIsNotRestorable(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	set, err := backup.TakeSnapshot("main", core.PortionDB)
	if err != nil {
		t.Fatal(err)
	}
	if set.Full() || set.Folder != "" || set.Settings != "" || set.Data != "" || set.DB == "" {
		t.Fatalf("a db-only set: %+v", set)
	}
	all, _ := backup.GetSnapshotsInfo("main")
	if len(all) != 1 || all[0].Full {
		t.Fatalf("listed: %+v", all)
	}
	if list, _ := backup.RestorableSnapshots("main"); len(list) != 0 {
		t.Errorf("a db-only set counts as restorable: %+v", list)
	}
	if reason := backup.NotRestorableReason(all[0]); !strings.Contains(reason, "database-only") || !strings.Contains(reason, "can't be restored") {
		t.Errorf("reason: %s", reason)
	}
}

// A new instance takes over the backup encryption record of the settings it
// is restored from only when the key it names is known here: without the
// key its snapshots would be encrypted to one nobody here holds. It gets a
// copy of the key in its own entry, so that removing the other instance
// with its backups does not take the key away.
func TestCarryEncryption(t *testing.T) {
	coretest.DuplicateTestSetup(t, "keysrc")
	t.Cleanup(backup.ResetKeyringForTest)
	if _, _, err := backup.EncryptionOn("keysrc", false); err != nil {
		t.Fatal(err)
	}
	have := backup.EncryptionOf("keysrc")
	record := backup.EncryptionRecord(backup.EncryptionSettings{Enabled: true, Algorithm: have.Algorithm, Recipient: have.Recipient, KeyID: have.KeyID})
	recorded := func(name string) map[string]any {
		return core.Conf.GetStringMap(core.JoinKey(core.InstancesWord, name, core.BackupEncryptionKey))
	}

	if !carryEncryption("newone", "newone-1", record) {
		t.Fatal("a record whose key is stored was not carried")
	}
	if got := backup.EncryptionOf("newone"); got != have {
		t.Errorf("carried %+v, want %+v", got, have)
	}
	creds, err := core.ReadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := creds.Of("newone-1").BackupKeys[have.KeyID]; !ok {
		t.Error("the new instance has no copy of the key")
	}
	coretest.DropCredentials(t, core.GetInternalName("keysrc"))
	if _, ok := backup.StoredKey(have.KeyID); !ok {
		t.Error("the key went with the other instance's entry")
	}

	foreign := backup.EncryptionRecord(backup.EncryptionSettings{Enabled: true, Algorithm: have.Algorithm, Recipient: have.Recipient, KeyID: "ffffffffffffffff"})
	if carryEncryption("other", "other-1", foreign) || len(recorded("other")) != 0 {
		t.Errorf("a record whose key is not here was carried: %v", recorded("other"))
	}
	for name, bad := range map[string]any{
		"nothing":    nil,
		"not a map":  "on",
		"no key id":  map[string]any{"enabled": true, "recipient": have.Recipient},
		"no address": map[string]any{"enabled": true, "key_id": have.KeyID},
	} {
		if carryEncryption("third", "third-1", bad) || len(recorded("third")) != 0 {
			t.Errorf("%s: a record was carried", name)
		}
	}
	// a record that was off stays off
	off := backup.EncryptionRecord(backup.EncryptionSettings{Enabled: false, Algorithm: have.Algorithm, Recipient: have.Recipient, KeyID: have.KeyID})
	if !carryEncryption("fourth", "fourth-1", off) || backup.EncryptionOf("fourth").Enabled {
		t.Errorf("a record that was off: %+v", backup.EncryptionOf("fourth"))
	}
}

// The retention of the backups, and that of each place, go with the
// settings into an instance made from a full snapshot: the sets brought
// along are pruned by the rules they were kept by.
func TestFullSnapshotCarriesTheRetention(t *testing.T) {
	coretest.AllPortsFree(t)
	coretest.DuplicateTestSetup(t, "main")
	remote := core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceRemote)
	if err := backup.SetRetention("main", backup.Retention{KeepDays: 40, KeepWeekly: 5, KeepMonthly: 30}); err != nil {
		t.Fatal(err)
	}
	if err := backup.SetPlaceRetention("main", remote, backup.Retention{KeepDays: 90}); err != nil {
		t.Fatal(err)
	}
	set, err := backup.TakeSnapshot("main", core.PortionFull)
	if err != nil {
		t.Fatal(err)
	}
	details := map[string]string{"givenName": "copy", "name": "copy-1", "accessAddress": "http://localhost:4100"}
	if err := InstanceRestore(details, set.DB, set.Data, set.Folder); err != nil {
		t.Fatal(err)
	}
	if r := backup.RetentionOf("copy"); r.KeepDays != 40 || r.KeepWeekly != 5 || r.KeepMonthly != 30 {
		t.Errorf("the retention was not carried: %+v", r)
	}
	if r := backup.PlaceRetention("copy", remote); r.KeepDays != 90 || !backup.PlaceRetentionOwn("copy", remote) {
		t.Errorf("the retention of the remote place was not carried: %+v", r)
	}
}
