package core

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func cronFailuresIn(t *testing.T) {
	t.Helper()
	orig := WorkDir
	t.Cleanup(func() { WorkDir = orig })
	WorkDir = t.TempDir()
}

// A failed scheduled job is remembered in a private file, one entry per
// job and instance, its reason redacted; a success forgets it, and taking
// the failures (they were shown) forgets them all.
func TestCronFailuresAreRememberedUntilShown(t *testing.T) {
	cronFailuresIn(t)
	if got, err := CronFailures(); err != nil || len(got) != 0 {
		t.Fatalf("no file yet: %v, %v", got, err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	record := func(job, instance, ref string, failure error) {
		t.Helper()
		_, err := RecordCronFailure(job, instance, ref, failure)
		must(err)
	}
	record("instance backup snapshot", "main", "run1/op1", errors.New("disk full"))
	record("instance backup snapshot", "main", "run2/op2", errors.New("restic said RESTIC_PASSWORD=CRONfake01"))
	record("instance backup archive", "main", "run3/op3", errors.New("no network"))
	record("system telemetry send", "", "run4/op4", errors.New("offline"))
	info, err := os.Stat(CronFailuresPath())
	if err != nil || info.Mode().Perm() != PrivateFileMode {
		t.Fatalf("file %v, %v: want mode %v", info, err, PrivateFileMode)
	}
	content, _ := os.ReadFile(CronFailuresPath())
	if strings.Contains(string(content), "CRONfake01") {
		t.Errorf("a secret reached %s:\n%s", CronFailuresFilename, content)
	}
	got, _ := CronFailures()
	if len(got) != 3 || got[0].Ref != "run2/op2" || got[0].Instance != "main" || got[1].Job != "instance backup archive" {
		t.Fatalf("remembered %+v: want the newest snapshot failure only", got)
	}
	must(ClearCronFailure("instance backup archive", "main"))
	if got, _ = CronFailures(); len(got) != 2 {
		t.Fatalf("after the archive succeeded: %+v", got)
	}
	msg := CronFailureMessage(got[0])
	for _, want := range []string{"`instance backup snapshot`", "of main", "reference run2/op2", LogDisplayName} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q lacks %q", msg, want)
		}
	}
	taken, err := TakeCronFailures()
	if err != nil || len(taken) != 2 {
		t.Fatalf("taken %+v, %v", taken, err)
	}
	if got, _ = CronFailures(); len(got) != 0 {
		t.Errorf("still remembered after they were shown: %+v", got)
	}
}
