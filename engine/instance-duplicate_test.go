package engine

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// snapshotSetFiles lists the files in backups/<internal>/ by stamp.
func snapshotSetFiles(t *testing.T, internal string) map[string][]string {
	t.Helper()
	entries, err := os.ReadDir(core.WorkDir.Join(core.InstancesWord, internal, core.InstanceBackupFolder).String())
	if err != nil {
		t.Fatalf("failed to list snapshot folder: %v", err)
	}
	re := backup.SnapshotFileRegexp(internal)
	sets := map[string][]string{}
	for _, e := range entries {
		m := re.FindStringSubmatch(e.Name())
		if m == nil {
			t.Errorf("unexpected file in the snapshot folder: %s", e.Name())
			continue
		}
		sets[m[2]] = append(sets[m[2]], m[3])
	}
	return sets
}

func TestInstanceDuplicate(t *testing.T) {
	sourceInternal := coretest.DuplicateTestSetup(t, "srcinst")
	var externalRestore string
	core.CallVirtualizer = func(args []string) error {
		if j := strings.Join(args, " "); strings.Contains(j, ":/archive:ro") {
			externalRestore = j
		}
		coretest.FakeSnapshotContainers("", args)
		return nil
	}

	if err := InstanceDuplicate("srcinst", "dupinst", true); err != nil {
		t.Fatalf("InstanceDuplicate failed: %v", err)
	}

	dupName := core.Conf.GetString(core.JoinKey(core.InstancesWord, "dupinst", "name"))
	if dupName == "" {
		t.Fatalf("expected dupinst to be configured")
	}
	dupDir := core.WorkDir.Join(core.InstancesWord, dupName)
	if exists, _ := dupDir.Join(core.ComposeFilename).Exists(); !exists {
		t.Errorf("expected duplicate compose file to exist at %s", dupDir.Join(core.ComposeFilename).String())
	}

	// One snapshot set, all three parts under one stamp (an external archive stamped with the
	// host clock while the others carry the container's would be silently
	// dropped by the duplicate).
	sets := snapshotSetFiles(t, sourceInternal)
	if len(sets) != 1 {
		t.Fatalf("expected exactly one snapshot set, got %v", sets)
	}
	for _, kinds := range sets {
		if strings.Join(kinds, ",") != "compose.tar.gz,data.tar.gz,folder.tar.gz,secrets.env,settings.yml,sql.gz" {
			t.Errorf("expected db, data, folder, secrets, settings and compose files in the set, got %v", kinds)
		}
	}

	// The duplicate keeps the source's 2FA key (else the ELN wipes every
	// user's 2FA) but has its own session key.
	src, _ := backup.InstanceSecrets("srcinst")
	dup, _ := backup.InstanceSecrets("dupinst")
	if src[backup.SecretOTPKey] == "" || dup[backup.SecretOTPKey] != src[backup.SecretOTPKey] {
		t.Errorf("OTP_SECRET_KEY: source %q, duplicate %q; want the same", src[backup.SecretOTPKey], dup[backup.SecretOTPKey])
	}
	if dup[backup.SecretKeyBase] == "" || dup[backup.SecretKeyBase] == src[backup.SecretKeyBase] {
		t.Errorf("SECRET_KEY_BASE: source %q, duplicate %q; want a new one", src[backup.SecretKeyBase], dup[backup.SecretKeyBase])
	}
	assertNewSecret(t, "duplicate's SECRET_KEY_BASE", dup[backup.SecretKeyBase])
	// Nothing left behind in the source instance.
	left, _ := backup.ContainerBackupFiles(core.WorkDir.Join(core.InstancesWord, sourceInternal, "backup").String())
	if len(left) != 0 {
		t.Errorf("the container's backup files were left in shared/backup: %v", left)
	}

	// The external archive of that set was restored into the duplicate.
	var stamp string
	for s := range sets {
		stamp = s
	}
	if !strings.Contains(externalRestore, core.WorkDir.Join(core.InstancesWord, sourceInternal, core.InstanceBackupFolder).String()+":/archive:ro") ||
		!strings.Contains(externalRestore, stamp+core.SnapshotFolderSuffix) {
		t.Errorf("expected the set's external archive to be restored, got %q", externalRestore)
	}
}

func TestInstanceDuplicate_ExcludesExternalWhenDeclined(t *testing.T) {
	coretest.DuplicateTestSetup(t, "srcinst2")
	restored := false
	core.CallVirtualizer = func(args []string) error {
		if strings.Contains(strings.Join(args, " "), ":/archive:ro") {
			restored = true
		}
		coretest.FakeSnapshotContainers("", args)
		return nil
	}

	// includeExternal=false: the snapshot still holds an external archive,
	// but it must never be restored into the duplicate.
	if err := InstanceDuplicate("srcinst2", "dupinst2", false); err != nil {
		t.Fatalf("InstanceDuplicate failed: %v", err)
	}
	if restored {
		t.Errorf("the external archive was restored into the duplicate although includeExternal=false")
	}
}
