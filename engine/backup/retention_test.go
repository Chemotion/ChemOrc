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

// retentionConf gives the test a fresh configuration in a temporary work
// folder, written to chem_orc.yml there.
func retentionConf(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	origWorkDir, origConf := core.WorkDir, core.Conf
	t.Cleanup(func() { core.WorkDir, core.Conf = origWorkDir, origConf })
	core.WorkDir = dir
	file := filepath.Join(dir, core.DefaultConfigFilepath)
	conf := "version: \"3.0\"\ncli_state:\n  debug: false\n  quiet: true\n  selected: inst1\n  version: 3.0.0\ninstances:\n  inst1:\n    name: inst1-123\n"
	if err := os.WriteFile(file, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	core.Conf = core.NewSafeViper()
	core.Conf.SetConfigFile(file)
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	return file
}

// sets makes one snapshot per age (in days, newest first), all full unless
// listed in partial.
func sets(now time.Time, ages []float64, partial ...int) []SnapshotInfo {
	out := make([]SnapshotInfo, len(ages))
	for i, d := range ages {
		out[i] = SnapshotInfo{Time: now.Add(-time.Duration(d * 24 * float64(time.Hour))), Full: true}
	}
	for _, i := range partial {
		out[i].Full = false
	}
	return out
}

// retentionNow is a Friday in the middle of a month: 10 to 10.2 days before
// it is one calendar week, and steps of 30 days are different months.
var retentionNow = time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local)

func kept(b []SnapshotInfo) []bool {
	out := make([]bool, len(b))
	for i := range b {
		out[i] = b[i].Keep
	}
	return out
}

func TestMarkRetentionDefaults(t *testing.T) {
	now := retentionNow
	// 2 days; 3 in week 1 (2 kept); 2 in month 1 (1 kept)
	b := sets(now, []float64{2, 10, 10.1, 10.2, 45, 45.1})
	markRetention(b, now, DefaultRetention())
	want := []bool{true, true, true, false, true, false}
	for i, k := range kept(b) {
		if k != want[i] {
			t.Errorf("set %d (%s): keep %v, want %v", i, b[i].Reason, k, want[i])
		}
	}
}

// Monthly snapshots are kept for the newest keep_monthly months only, not forever.
func TestMarkRetentionCapsMonthly(t *testing.T) {
	now := retentionNow
	var ages []float64
	for m := 1; m <= 15; m++ {
		ages = append(ages, float64(m*30+1))
	}
	b := sets(now, append([]float64{1}, ages...))
	markRetention(b, now, DefaultRetention())
	months := 0
	for i, s := range b[1:] {
		if s.Keep {
			months++
			if i >= core.RetentionKeepMonthly {
				t.Errorf("month %d kept: %s", i+1, s.Reason)
			}
		} else if !strings.Contains(s.Reason, "monthly snapshots kept") {
			t.Errorf("month %d: reason %q", i+1, s.Reason)
		}
	}
	if months != core.RetentionKeepMonthly {
		t.Errorf("%d monthly snapshots kept, want %d", months, core.RetentionKeepMonthly)
	}
}

func TestMarkRetentionFollowsTheNumbers(t *testing.T) {
	now := retentionNow
	// past keep_days the weeks start: 3 and 4 days old share one, of which one is kept
	b := sets(now, []float64{1, 3, 4, 10, 10.1, 40, 70, 100})
	markRetention(b, now, Retention{KeepDays: 2, KeepWeekly: 1, KeepMonthly: 2})
	want := []bool{true, true, false, true, false, true, true, false}
	for i, k := range kept(b) {
		if k != want[i] {
			t.Errorf("set %d (%s): keep %v, want %v", i, b[i].Reason, k, want[i])
		}
	}
}

// Whatever the numbers, a prune never takes the last restorable snapshot:
// here the only full set is old enough for every rule to drop it.
func TestMarkRetentionKeepsTheNewestRestorableSet(t *testing.T) {
	now := retentionNow
	b := sets(now, []float64{1, 400, 500}, 0)
	markRetention(b, now, Retention{KeepDays: 7, KeepWeekly: 0, KeepMonthly: 0})
	if !b[1].Keep || !strings.Contains(b[1].Reason, "always kept") {
		t.Errorf("newest full set: keep %v (%s)", b[1].Keep, b[1].Reason)
	}
	if b[2].Keep {
		t.Errorf("older full set kept: %s", b[2].Reason)
	}
}

// A damaged newest set doesn't cost the last sound one: both stay, and what
// is older than the sound one still goes.
func TestMarkRetentionKeepsTheNewestSoundSetBesideADamagedOne(t *testing.T) {
	now, none := retentionNow, Retention{}
	b := sets(now, []float64{1, 2, 32, 63})
	b[0].Verified, b[1].Verified = &VerifyResult{OK: false}, &VerifyResult{OK: false}
	markRetention(b, now, none)
	for i, want := range []bool{true, false, true, false} {
		if b[i].Keep != want {
			t.Errorf("set %d: keep %v, want %v (%s)", i, b[i].Keep, want, b[i].Reason)
		}
	}
	if !strings.Contains(b[2].Reason, "without known damage") {
		t.Errorf("reason of the sound set: %s", b[2].Reason)
	}

	b = sets(now, []float64{1, 32})
	b[0].Verified = &VerifyResult{OK: true}
	markRetention(b, now, none)
	if !b[0].Keep || b[1].Keep {
		t.Errorf("sound newest set: keep %v and %v, want only the newest", b[0].Keep, b[1].Keep)
	}
}

func TestRetentionOfDefaultsAndRecord(t *testing.T) {
	file := retentionConf(t)
	if got := RetentionOf("inst1"); got != DefaultRetention() {
		t.Fatalf("unset retention = %+v, want the defaults", got)
	}
	want := Retention{KeepDays: 3, KeepWeekly: 1, KeepMonthly: 24}
	if err := SetRetention("inst1", want); err != nil {
		t.Fatal(err)
	}
	if got := RetentionOf("inst1"); got != want {
		t.Errorf("after SetRetention: %+v, want %+v", got, want)
	}
	if err := core.ValidateConfig(file); err != nil {
		t.Errorf("the written chem_orc.yml fails its schema: %v", err)
	}
	if err := core.Conf.Reload(); err != nil {
		t.Fatal(err)
	}
	if got := RetentionOf("inst1"); got != want {
		t.Errorf("after a reload: %+v, want %+v", got, want)
	}
}

func TestSetRetentionRefusesOutOfRange(t *testing.T) {
	retentionConf(t)
	for _, r := range []Retention{
		{KeepDays: -1, KeepWeekly: 2, KeepMonthly: 12},
		{KeepDays: 7, KeepWeekly: 8, KeepMonthly: 12},
		{KeepDays: 7, KeepWeekly: 2, KeepMonthly: -1},
	} {
		if err := SetRetention("inst1", r); err == nil {
			t.Errorf("SetRetention(%+v) accepted", r)
		}
	}
	if got := RetentionOf("inst1"); got != DefaultRetention() {
		t.Errorf("a refused retention was recorded: %+v", got)
	}
}

// A number edited into chem_orc.yml by hand that is out of range falls back
// to its default, so a prune never deletes more than it should.
func TestRetentionOfIgnoresAnOutOfRangeValue(t *testing.T) {
	retentionConf(t)
	core.Conf.Set(core.JoinKey(retentionConfKey("inst1"), core.RetentionKeepDaysKey), -4)
	core.Conf.Set(core.JoinKey(retentionConfKey("inst1"), core.RetentionKeepMonthlyKey), 6)
	got := RetentionOf("inst1")
	if got.KeepDays != core.RetentionKeepDays || got.KeepMonthly != 6 {
		t.Errorf("RetentionOf = %+v, want keep_days at its default and keep_monthly 6", got)
	}
}

// Archives are marked by the snapshots' rules: the newest is always kept,
// then the days, weekly and monthly numbers apply.
func TestMarkArchivesFollowsTheSnapshotRules(t *testing.T) {
	now := retentionNow
	ageOf := func(days float64) time.Time { return now.Add(-time.Duration(days * 24 * float64(time.Hour))) }
	// two years old and alone: the newest, so kept
	only := []ResticSnapshotInfo{{ID: "old", Time: ageOf(700)}}
	markArchives(only, now, Retention{KeepDays: 1, KeepWeekly: 0, KeepMonthly: 0})
	if !only[0].Keep || !strings.Contains(only[0].Reason, "Newest archive (always kept)") {
		t.Errorf("the only archive: %+v", only[0])
	}
	// the defaults over a spread of ages, newest first
	list := []ResticSnapshotInfo{
		{ID: "a", Time: ageOf(1)}, {ID: "b", Time: ageOf(10)}, {ID: "c", Time: ageOf(10.1)}, {ID: "d", Time: ageOf(10.2)},
		{ID: "e", Time: ageOf(45)}, {ID: "f", Time: ageOf(45.1)}, {ID: "g", Time: ageOf(400)},
	}
	markArchives(list, now, DefaultRetention())
	got := map[string]bool{}
	for _, a := range list {
		got[a.ID] = a.Keep
	}
	want := map[string]bool{"a": true, "b": true, "c": true, "d": false, "e": true, "f": false, "g": true}
	for id, k := range want {
		if got[id] != k {
			t.Errorf("archive %s: keep %v, want %v", id, got[id], k)
		}
	}
	// no monthly archives kept: the old ones go, the newest stays
	markArchives(list, now, Retention{KeepDays: 7, KeepWeekly: 2, KeepMonthly: 0})
	if list[4].Keep || list[5].Keep || list[6].Keep || !list[0].Keep {
		t.Errorf("without monthly keeps: %+v", list)
	}
}

// What a schedule leaves after two years of taking a snapshot and pruning,
// daily or weekly: snapshots really grow old. A single prune of a full
// history can't show that.
func TestRetentionOverTwoYearsOfPruning(t *testing.T) {
	start := time.Date(2025, 1, 1, 2, 0, 0, 0, time.Local)
	for name, c := range map[string]struct {
		every  int // days between two runs
		r      Retention
		months int // calendar months older than RetentionWeeklyUntilDays that keep one
	}{
		"daily, defaults":             {1, DefaultRetention(), core.RetentionKeepMonthly},
		"weekly, defaults":            {7, DefaultRetention(), core.RetentionKeepMonthly},
		"daily, one a week, 3 months": {1, Retention{KeepDays: 7, KeepWeekly: 1, KeepMonthly: 3}, 3},
		"daily, no weekly":            {1, Retention{KeepDays: 7, KeepWeekly: 0, KeepMonthly: 6}, 6},
		"daily, no monthly":           {1, Retention{KeepDays: 7, KeepWeekly: 2, KeepMonthly: 0}, 0},
	} {
		var list []SnapshotInfo // newest first
		var now time.Time
		for day := 0; day < 2*365; day += c.every {
			now = start.AddDate(0, 0, day)
			list = append([]SnapshotInfo{{Time: now, Full: true}}, list...)
			markRetention(list, now, c.r)
			var left []SnapshotInfo
			for _, s := range list {
				if s.Keep {
					left = append(left, s)
				}
			}
			list = left
		}
		recent, months, weeks := 0, map[string]int{}, map[string]int{}
		for _, s := range list {
			switch age := int(now.Sub(s.Time).Hours() / 24); {
			case age < c.r.KeepDays:
				recent++
			case age < core.RetentionWeeklyUntilDays:
				y, w := s.Time.ISOWeek()
				weeks[core.ToSprintf("%d-%d", y, w)]++
			default:
				months[s.Time.Format("2006-01")]++
			}
		}
		if want := (c.r.KeepDays + c.every - 1) / c.every; recent != want {
			t.Errorf("%s: %d recent ones, want %d", name, recent, want)
		}
		if len(months) != c.months {
			t.Errorf("%s: %d months, want %d: %v", name, len(months), c.months, months)
		}
		for m, n := range months {
			if n != 1 {
				t.Errorf("%s: %d in %s", name, n, m)
			}
		}
		if c.r.KeepWeekly > 0 && len(weeks) < 3 {
			t.Errorf("%s: only %v between %d and %d days", name, weeks, c.r.KeepDays, core.RetentionWeeklyUntilDays)
		}
		for w, n := range weeks {
			if max := c.r.KeepWeekly; n > max && max > 0 {
				t.Errorf("%s: %d in week %s", name, n, w)
			}
		}
	}
}

// Each place has its own retention; one that has none follows the
// snapshots on this computer.
func TestPlaceRetention(t *testing.T) {
	file := retentionConf(t)
	local := Retention{KeepDays: 3, KeepWeekly: 1, KeepMonthly: 24}
	if err := SetRetention("inst1", local); err != nil {
		t.Fatal(err)
	}
	for _, place := range core.BackupPlaces {
		if got := PlaceRetention("inst1", place); got != local {
			t.Errorf("%s follows %+v, want %+v", place, got, local)
		}
		if own := PlaceRetentionOwn("inst1", place); own != (place == "snapshot-local") {
			t.Errorf("%s: own %v", place, own)
		}
	}
	remote := Retention{KeepDays: 30, KeepWeekly: 0, KeepMonthly: 60}
	if err := SetPlaceRetention("inst1", "archive-remote", remote); err != nil {
		t.Fatal(err)
	}
	if got := PlaceRetention("inst1", "archive-remote"); got != remote || !PlaceRetentionOwn("inst1", "archive-remote") {
		t.Errorf("archive-remote: %+v", got)
	}
	if RetentionOf("inst1") != local || PlaceRetention("inst1", "archive-local") != local {
		t.Error("another place changed")
	}
	if err := core.ValidateConfig(file); err != nil {
		t.Errorf("the written chem_orc.yml fails its schema: %v", err)
	}
	if err := SetPlaceRetention("inst1", "elsewhere", remote); err == nil {
		t.Error("an unknown place was accepted")
	}
	if err := SetPlaceRetention("inst1", "snapshot-remote", Retention{KeepDays: -1}); err == nil {
		t.Error("an out-of-range retention was accepted")
	}
}

// The archives kept only at their remote place are pruned by its retention.
func TestArchiveRetentionFollowsWhereTheyAreMade(t *testing.T) {
	retentionConf(t)
	if place, _ := archiveRetention("inst1"); place != "archive-local" {
		t.Errorf("archives here: %s", place)
	}
	coretest.SetPlace(t, "inst1-123", core.BackupKindArchive, "rest:https://h/x")
	if place, _ := archiveRetention("inst1"); place != "archive-remote" {
		t.Errorf("archives only there: %s", place)
	}
}

// A database-only dump takes no weekly or monthly place of a full set: the
// full sets share those among themselves, and so do the dumps.
func TestMarkRetentionDatabaseOnlyDumpsTakeNoSlotOfAFullSet(t *testing.T) {
	now := retentionNow
	// 10 and 10.1 days old share a week, 40 and 40.1 a month
	b := sets(now, []float64{1, 10, 10.1, 40, 40.1}, 1, 3)
	markRetention(b, now, Retention{KeepDays: 2, KeepWeekly: 1, KeepMonthly: 2})
	want := []bool{true, true, true, true, true}
	for i, k := range kept(b) {
		if k != want[i] {
			t.Errorf("set %d (full %v, %s): keep %v, want %v", i, b[i].Full, b[i].Reason, k, want[i])
		}
	}
	// two dumps in one week still share its one place
	b = sets(now, []float64{1, 10, 10.1}, 1, 2)
	markRetention(b, now, Retention{KeepDays: 2, KeepWeekly: 1, KeepMonthly: 0})
	if !b[1].Keep || b[2].Keep {
		t.Errorf("dumps of one week: %v (%s / %s)", kept(b), b[1].Reason, b[2].Reason)
	}
}
