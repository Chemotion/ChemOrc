package engine

import (
	"testing"
	"time"
)

var statsNow = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

func TestParseUserStats(t *testing.T) {
	out := `[
 {"email":"a@example.org","abbr":"AA","current":"2026-12-07T01:00:00Z","last":"2026-11-01T00:00:00Z","has_space":true,"used":1536,"allocated":0},
 {"email":"b@example.org","abbr":null,"current":null,"last":"2026-11-27T23:59:00Z","has_space":true,"used":0,"allocated":0},
 {"email":"c@example.org","abbr":"CC","current":null,"last":null,"has_space":true,"used":1048576,"allocated":2097152},
 {"email":"d@example.org","abbr":"DD","current":null,"last":null,"has_space":false,"used":null,"allocated":null}]`
	stats, err := ParseUserStats(out, statsNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 4 {
		t.Fatalf("got %d rows", len(stats))
	}
	days := func(i int) int {
		if stats[i].DaysSinceLogin == nil {
			return -1
		}
		return *stats[i].DaysSinceLogin
	}
	// larger of current/last; calendar days, not 24h blocks
	if days(0) != 0 {
		t.Errorf("a: days = %d, want 0", days(0))
	}
	if days(1) != 10 {
		t.Errorf("b (only last_sign_in_at): days = %d, want 10", days(1))
	}
	if days(2) != -1 || days(3) != -1 {
		t.Errorf("never-signed-in users must have no days")
	}
	if stats[0].UsedSpace != "1.5 KiB" || stats[0].AllocatedSpace != "no limit" {
		t.Errorf("a space = %q / %q", stats[0].UsedSpace, stats[0].AllocatedSpace)
	}
	if stats[1].Abbreviation != "" || stats[1].UsedSpace != "not set" || stats[1].AllocatedSpace != "not set" {
		t.Errorf("b = %+v", stats[1])
	}
	if stats[2].UsedSpace != "1.0 MiB" || stats[2].AllocatedSpace != "2.0 MiB" {
		t.Errorf("c space = %q / %q", stats[2].UsedSpace, stats[2].AllocatedSpace)
	}
	if stats[3].UsedSpace != "n/a" || stats[3].AllocatedSpace != "n/a" {
		t.Errorf("missing columns must give n/a, got %q / %q", stats[3].UsedSpace, stats[3].AllocatedSpace)
	}
}

func TestParseUserStatsRejectsGarbageAndEmpty(t *testing.T) {
	if _, err := ParseUserStats("not json", statsNow); err == nil {
		t.Error("garbage must be an error")
	}
	if s, err := ParseUserStats("", statsNow); err != nil || len(s) != 0 {
		t.Errorf("empty output = no users, got %v, %v", s, err)
	}
}

func TestInactiveUsers(t *testing.T) {
	d := func(n int) *int { return &n }
	all := []UserStat{{Email: "new", DaysSinceLogin: d(1)}, {Email: "edge", DaysSinceLogin: d(30)}, {Email: "old", DaysSinceLogin: d(90)}, {Email: "never"}}
	got := InactiveUsers(all, 30)
	if len(got) != 3 || got[0].Email != "edge" || got[1].Email != "old" || got[2].Email != "never" {
		t.Errorf("--inactive 30 = %v", got)
	}
	if len(InactiveUsers(all, 0)) != 4 {
		t.Error("0 must keep everyone")
	}
}

// The admin account a new ELN comes with is marked while it is unchanged:
// its e-mail (any case) and its abbreviation both still the defaults.
func TestParseUserStatsMarksTheDefaultAdmin(t *testing.T) {
	out := `[{"email":"ELN-admin@kit.edu","abbr":"ADM","has_space":false},{"email":"eln-admin@kit.edu","abbr":"ME","has_space":false},{"email":"a@example.org","abbr":"ADM","has_space":false}]`
	stats, err := ParseUserStats(out, statsNow)
	if err != nil {
		t.Fatal(err)
	}
	if !stats[0].DefaultAdmin || stats[1].DefaultAdmin || stats[2].DefaultAdmin {
		t.Errorf("marked: %v %v %v, want only the first", stats[0].DefaultAdmin, stats[1].DefaultAdmin, stats[2].DefaultAdmin)
	}
}
