package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// A set with files missing for its kind is listed as incomplete, with what
// is missing; a full set and a database-only set are not, and a restore is
// never offered the incomplete one.
func TestGetSnapshotsInfo_MarksIncompleteSets(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "snapincomplete")
	dir := core.InstanceBackupDir(internal)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	stamp := func(ago time.Duration) string { return time.Now().Add(-ago).Format(core.FileStampLayout) }
	full, dbOnly, partial := stamp(3*time.Hour), stamp(2*time.Hour), stamp(time.Hour)
	write := func(stamp string, suffixes ...string) {
		for _, s := range suffixes {
			if err := os.WriteFile(filepath.Join(dir, internal+"-4.0.2-"+stamp+s), []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(full, ".sql.gz", ".data.tar.gz", ".folder.tar.gz", ".settings.yml")
	write(dbOnly, ".sql.gz", ".secrets.env")
	write(partial, ".folder.tar.gz", ".settings.yml")

	infos, err := GetSnapshotsInfo("snapincomplete")
	if err != nil {
		t.Fatal(err)
	}
	byStamp := map[string]SnapshotInfo{}
	for _, s := range infos {
		byStamp[s.TimestampStr] = s
	}
	if byStamp[full].Incomplete || byStamp[dbOnly].Incomplete {
		t.Errorf("a full or database-only set is not incomplete: %+v %+v", byStamp[full], byStamp[dbOnly])
	}
	p := byStamp[partial]
	if !p.Incomplete || !strings.Contains(p.Reason, "INCOMPLETE") || !strings.Contains(p.Reason, "database dump") {
		t.Errorf("the partial set should be listed as incomplete, got %+v", p)
	}
	restorable, err := RestorableSnapshots("snapincomplete")
	if err != nil {
		t.Fatal(err)
	}
	if len(restorable) != 1 || restorable[0].TimestampStr != full {
		t.Errorf("only the full set is restorable, got %+v", restorable)
	}
}
