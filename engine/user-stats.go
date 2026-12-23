package engine

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// UserStat is one row of `instance users list`.
type UserStat struct {
	Email        string `json:"email"`
	Abbreviation string `json:"abbreviation"`
	// Name is the first and the last name (the dashboard searches it).
	Name string `json:"name"`
	// DaysSinceLogin counts calendar days (UTC) since the last sign-in; nil
	// means the user never signed in.
	DaysSinceLogin *int `json:"days_since_login"`
	// UsedSpace and AllocatedSpace are text: human-readable sizes, "not set"
	// when both are 0 or empty, "n/a" when the ELN has no such column.
	UsedSpace      string `json:"used_space"`
	AllocatedSpace string `json:"allocated_space"`
	// DefaultAdmin: the admin account every new ELN comes with, unchanged
	// (core.ELNDefaultAdminEmail with core.ELNDefaultAdminAbbreviation).
	DefaultAdmin bool `json:"defaultAdmin"`
}

// rawUser is what the rails script prints per user. The sign-in columns are
// Devise's :trackable pair; the space columns may be absent (nil).
type rawUser struct {
	Email          string  `json:"email"`
	Abbreviation   *string `json:"abbr"`
	Name           string  `json:"name"`
	CurrentSignIn  *string `json:"current"`
	LastSignIn     *string `json:"last"`
	UsedSpace      *int64  `json:"used"`
	AllocatedSpace *int64  `json:"allocated"`
	HasSpace       bool    `json:"has_space"`
}

// listUsersScript prints one JSON line: for every non-deleted user the
// email, abbreviation, both Devise sign-in timestamps (UTC, ISO 8601) and
// the space columns, for people and admins (groups are not users to manage).
// Read-only. `has_attribute?` keeps it working on an ELN
// whose users table lacks used_space/allocated_space.
const listUsersScript = "require 'json'; puts User.where(deleted_at: nil).where(type: %w[Person Admin]).order(:id).map { |u| " +
	"t = ->(a) { u.has_attribute?(a) && u[a] ? u[a].utc.iso8601 : nil }; " +
	"{ email: u.email, abbr: u.name_abbreviation, name: [u.first_name, u.last_name].join(' '), current: t.call(:current_sign_in_at), last: t.call(:last_sign_in_at), " +
	"has_space: u.has_attribute?(:used_space), used: u.has_attribute?(:used_space) ? u[:used_space] : nil, " +
	"allocated: u.has_attribute?(:allocated_space) ? u[:allocated_space] : nil } }.to_json"

// ParseUserStats turns the output of listUsersScript into rows, with days
// counted against now. The last sign-in is the later of current_sign_in_at
// and last_sign_in_at: Devise moves current into last at every sign-in, so
// current is normally the later one, but the larger is safe when only one
// is set or the values were edited.
func ParseUserStats(output string, now time.Time) ([]UserStat, error) {
	output = strings.TrimSpace(output)
	if output == "" {
		return nil, nil
	}
	var raws []rawUser
	if err := json.Unmarshal([]byte(output), &raws); err != nil {
		return nil, core.ToError("output of the user list not understood")
	}
	stats := make([]UserStat, 0, len(raws))
	for _, r := range raws {
		st := UserStat{Email: r.Email, Name: strings.TrimSpace(r.Name)}
		if r.Abbreviation != nil {
			st.Abbreviation = *r.Abbreviation
		}
		st.DefaultAdmin = strings.EqualFold(r.Email, core.ELNDefaultAdminEmail) && st.Abbreviation == core.ELNDefaultAdminAbbreviation
		var latest time.Time
		for _, ts := range []*string{r.CurrentSignIn, r.LastSignIn} {
			if ts == nil {
				continue
			}
			if tm, err := time.Parse(time.RFC3339, *ts); err == nil && tm.After(latest) {
				latest = tm
			}
		}
		if !latest.IsZero() {
			days := max(0, int(dayOf(now).Sub(dayOf(latest)).Hours()/24))
			st.DaysSinceLogin = &days
		}
		st.UsedSpace, st.AllocatedSpace = userSpaceTexts(r)
		stats = append(stats, st)
	}
	return stats, nil
}

func dayOf(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func userSpaceTexts(r rawUser) (used, allocated string) {
	if !r.HasSpace && r.UsedSpace == nil && r.AllocatedSpace == nil {
		return core.UserSpaceUnknown, core.UserSpaceUnknown
	}
	var u, a int64
	if r.UsedSpace != nil {
		u = max(0, *r.UsedSpace)
	}
	if r.AllocatedSpace != nil {
		a = max(0, *r.AllocatedSpace)
	}
	switch {
	case u == 0 && a == 0:
		return core.UserSpaceNotSet, core.UserSpaceNotSet
	case a == 0:
		return core.HumanBytes(uint64(u)), core.UserSpaceNoQuota
	}
	return core.HumanBytes(uint64(u)), core.HumanBytes(uint64(a))
}

// InactiveUsers keeps the users who did not sign in for at least days days;
// a user who never signed in counts as inactive. days <= 0 keeps everyone.
func InactiveUsers(stats []UserStat, days int) []UserStat {
	if days <= 0 {
		return stats
	}
	var kept []UserStat
	for _, s := range stats {
		if s.DaysSinceLogin == nil || *s.DaysSinceLogin >= days {
			kept = append(kept, s)
		}
	}
	return kept
}

// ListUsers queries the non-deleted Chemotion users with their statistics,
// most recently signed in first (never-signed-in last), optionally only
// those inactive for at least inactiveDays days (0 = all). Read-only. Only
// counts are logged at info: emails are personal data.
func ListUsers(givenName string, inactiveDays int) ([]UserStat, error) {
	output, err := compose.RunRailsCommand(givenName, core.PrimaryService, listUsersScript, nil)
	if err != nil {
		return nil, err
	}
	stats, err := ParseUserStats(output, time.Now())
	if err != nil {
		return nil, &core.OpError{Op: "rails user list", OpID: core.CurrentOpID(), Instance: givenName, Output: core.RedactSecrets(core.OutputExcerpt([]byte(output))), Err: err}
	}
	slices.SortStableFunc(stats, func(x, y UserStat) int {
		a, b := x.DaysSinceLogin, y.DaysSinceLogin
		switch {
		case a == nil && b == nil:
			return 0
		case a == nil:
			return 1
		case b == nil:
			return -1
		}
		return cmp.Compare(*a, *b)
	})
	total := len(stats)
	stats = InactiveUsers(stats, inactiveDays)
	core.LogInfo("Listed %d of %d user(s) of %s (inactive filter: %d day(s)).", len(stats), total, givenName, inactiveDays)
	return stats, nil
}
