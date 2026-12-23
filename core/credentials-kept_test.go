package core

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// keptFixture: an instance with credentials, and the entries a removal left.
func keptFixture(t *testing.T) {
	t.Helper()
	coreTestFixture(t)
	ResetCredentialsChangedForTest()
	t.Cleanup(ResetCredentialsChangedForTest)
	Conf.Set(JoinKey(InstancesWord, "main", "name"), "main-1234")
	set := func(key string, entry InstanceCredentials) {
		t.Helper()
		if err := UpdateInstanceCredentials(key, "test", func(e *InstanceCredentials) error { *e = entry; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	set("main-1234", InstanceCredentials{ArchivePassword: "live-pass"})
	set("old-5678.removed-20261215-101112", InstanceCredentials{
		ArchivePassword: "restic-secret",
		Places: map[string]CredentialsPlace{
			BackupKindArchive: {Location: "s3:https://user:pw-secret@s3.example.org/bucket/old", Variables: map[string]string{"AWS_SECRET_ACCESS_KEY": "aws-secret"}},
		},
		BackupKeys: map[string]string{"aaaaaaaaaaaa": "AGE-SECRET-KEY-1"},
	})
	set("kept-9999.removed-20261216-080000", InstanceCredentials{ArchivePassword: "other"})
	if err := os.MkdirAll(WorkPath(InstancesWord, "kept-9999.removed-20261216-080000", InstanceArchiveFolder), 0700); err != nil {
		t.Fatal(err)
	}
}

// Only a folder that holds backups keeps an entry from being forgotten: an
// empty one does not, and a key that is no folder name (edited by hand)
// names no folder at all.
func TestForgetCredentialsLooksOnlyAtAKeptFolder(t *testing.T) {
	keptFixture(t)
	if err := os.MkdirAll(WorkPath(InstancesWord, "old-5678.removed-20261215-101112"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(WorkPath("escape", InstanceBackupFolder), 0700); err != nil {
		t.Fatal(err)
	}
	if err := UpdateInstanceCredentials("../escape", "test", func(e *InstanceCredentials) error { e.ArchivePassword = "x"; return nil }); err != nil {
		t.Fatal(err)
	}
	kept, err := KeptCredentials()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range kept {
		if want := k.Key == "kept-9999.removed-20261216-080000"; k.BackupsKept != want {
			t.Errorf("%s: backups kept %v, want %v", k.Key, k.BackupsKept, want)
		}
	}
	for _, key := range []string{"old-5678.removed-20261215-101112", "../escape"} {
		if err := ForgetCredentials(key); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
}

func TestKeptCredentialsListsWhatBelongsToNoInstance(t *testing.T) {
	keptFixture(t)
	kept, err := KeptCredentials()
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 2 || kept[0].Key != "kept-9999.removed-20261216-080000" || kept[1].Key != "old-5678.removed-20261215-101112" {
		t.Fatalf("kept: %+v", kept)
	}
	old := kept[1]
	if old.Stamp != "2026-12-15 10:11:12" || old.BackupKeys != 1 || !old.HasPassword || old.BackupsKept {
		t.Errorf("old: %+v", old)
	}
	if len(old.Places) != 1 || old.Places[0].Kind != BackupKindArchive || old.Places[0].Location != "s3:https://user:"+Redacted+"@s3.example.org/bucket/old" {
		t.Errorf("places: %+v", old.Places)
	}
	if !kept[0].BackupsKept {
		t.Errorf("a kept folder is not noticed: %+v", kept[0])
	}
	if text := strings.Join([]string{old.Places[0].Location, old.Stamp, old.Key}, " "); strings.Contains(text, "secret") {
		t.Errorf("a secret is shown: %s", text)
	}
}

func TestForgetCredentials(t *testing.T) {
	keptFixture(t)
	ResetCredentialsChangedForTest()
	for key, want := range map[string]error{
		"main-1234":                         ErrCredentialsOfInstance,
		"kept-9999.removed-20261216-080000": ErrCredentialsBackupsKept,
		"nothing-here":                      ErrCredentialsNoEntry,
	} {
		if err := ForgetCredentials(key); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", key, err, want)
		}
	}
	if c, _ := ReadCredentials(); len(c.Instances) != 3 {
		t.Fatalf("a refusal changed the file: %v", c.Instances)
	}
	if CredentialsChangedThisRun() {
		t.Error("a refusal counts as a change")
	}
	if err := ForgetCredentials("old-5678.removed-20261215-101112"); err != nil {
		t.Fatal(err)
	}
	c, _ := ReadCredentials()
	if _, there := c.Instances["old-5678.removed-20261215-101112"]; there || len(c.Instances) != 2 {
		t.Errorf("after: %v", c.Instances)
	}
	if !CredentialsChangedThisRun() {
		t.Error("the copy notice does not fire")
	}
}
