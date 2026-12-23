package backup

import (
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// Going back to this computer keeps the logins of the former place, with
// the password that opens it (and, for snapshots, the backup keys), under
// a kept key of the credentials file: what is there stays there, and
// nobody could reach it without them. The kept entry is listed and
// forgotten like the ones a removal keeps; the instance's own entry keeps
// its password and keys.
func TestRemoveLocationKeepsTheLogins(t *testing.T) {
	for _, kind := range []string{core.BackupKindSnapshot, core.BackupKindArchive} {
		t.Run(kind, func(t *testing.T) {
			resticTestSetup(t)
			remotePlaceSetup(t, kind, s3Location())
			if err := core.UpdateInstanceCredentials("inst1-123", "test", func(c *core.InstanceCredentials) error {
				c.BackupKeys = map[string]string{"k1": "AGE-SECRET-KEY-1"}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			key, err := RemoveLocationKeeping("inst1", kind)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(key, "inst1-123"+core.RemovedFolderInfix) {
				t.Fatalf("kept under %q", key)
			}
			c, _ := core.ReadCredentials()
			kept, own := c.Of(key), c.Of("inst1-123")
			if kept.Places[kind].Variables["AWS_SECRET_ACCESS_KEY"] != "my-secret" || kept.ArchivePassword != "test-password" {
				t.Errorf("kept %+v", kept)
			}
			if (kind == core.BackupKindSnapshot) != (kept.BackupKeys["k1"] != "") {
				t.Errorf("%s place: kept keys %v", kind, kept.BackupKeys)
			}
			if len(own.Places) != 0 || own.ArchivePassword != "test-password" || own.BackupKeys["k1"] == "" {
				t.Errorf("the instance's own entry: %+v", own)
			}
			list, _ := core.KeptCredentials()
			if len(list) != 1 || list[0].Key != key || len(list[0].Places) != 1 || list[0].Places[0].Location != s3Location().Location {
				t.Errorf("listed as %+v", list)
			}
			notice := PlaceLoginsKeptNotice("inst1", kind, s3Location().Location, key)
			if !strings.Contains(notice, key) || !strings.Contains(notice, "credentials forget "+key) {
				t.Errorf("notice %q", notice)
			}
			if again, err := RemoveLocationKeeping("inst1", kind); err != nil || again != "" {
				t.Errorf("without a place: %q, %v", again, err)
			}
		})
	}
}

// Back on this computer, a snapshot no longer counts that is only at the
// former place: the time of the newest one recorded for it goes.
func TestRemoveLocationForgetsTheSnapshotStamp(t *testing.T) {
	resticTestSetup(t)
	remotePlaceSetup(t, core.BackupKindSnapshot, s3Location())
	writeSnapshotStamp("inst1-123", time.Now())
	if newestFullSnapshot("inst1") == nil {
		t.Fatal("no stamp written")
	}
	if _, err := RemoveLocationKeeping("inst1", core.BackupKindSnapshot); err != nil {
		t.Fatal(err)
	}
	if at := newestFullSnapshot("inst1"); at != nil {
		t.Errorf("a set only at the former place still counts: %v", at)
	}
}
