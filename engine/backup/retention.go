package backup

import (
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// Retention is what a prune of a place of an instance's backups keeps: of
// its snapshots on this computer core.BackupRetentionKey in its section of
// chem_orc.yml (the defaults are core.RetentionKeep*), of its other places
// core.BackupRetentionPlacesKey (PlaceRetention). The same rules apply to
// the snapshots and to the restic archives.
type Retention struct {
	// KeepDays: every snapshot (archive) younger than this many days is kept.
	KeepDays int `json:"keepDays"`
	// KeepWeekly: how many snapshots of each calendar week are kept, from
	// KeepDays to core.RetentionWeeklyUntilDays.
	KeepWeekly int `json:"keepWeekly"`
	// KeepMonthly: how many monthly snapshots (one per calendar month, the
	// newest months first) are kept past core.RetentionWeeklyUntilDays.
	KeepMonthly int `json:"keepMonthly"`
}

// DefaultRetention is the retention of an instance that has set none.
func DefaultRetention() Retention {
	return Retention{
		KeepDays:    core.RetentionKeepDays,
		KeepWeekly:  core.RetentionKeepWeekly,
		KeepMonthly: core.RetentionKeepMonthly,
	}
}

// Validate refuses numbers a prune can't follow sensibly.
func (r Retention) Validate() error {
	checks := []struct {
		name          string
		value, lo, hi int
	}{
		{core.RetentionKeepDaysKey, r.KeepDays, 0, core.RetentionMaxKeepDays},
		{core.RetentionKeepWeeklyKey, r.KeepWeekly, 0, core.RetentionMaxKeepWeekly},
		{core.RetentionKeepMonthlyKey, r.KeepMonthly, 0, core.RetentionMaxKeepMonthly},
	}
	for _, c := range checks {
		if c.value < c.lo || c.value > c.hi {
			return core.ToError("%s must be between %d and %d, not %d", c.name, c.lo, c.hi, c.value)
		}
	}
	return nil
}

// retentionConfKey is the instance's record in chem_orc.yml.
func retentionConfKey(givenName string) string {
	return core.JoinKey(core.InstancesWord, givenName, core.BackupRetentionKey)
}

// RetentionOf is the retention of givenName: what it has set, the default
// for the rest. A value chem_orc.yml holds out of range (edited by hand) is
// replaced by its default, with a warning, so a prune never deletes more
// than it should.
func RetentionOf(givenName string) Retention {
	return retentionAt(givenName, retentionConfKey(givenName), DefaultRetention())
}

// retentionAt reads the retention recorded at key, with def for what is not
// set there (see RetentionOf).
func retentionAt(givenName, key string, def Retention) Retention {
	r := def
	fields := []struct {
		name string
		val  *int
		def  int
	}{
		{core.RetentionKeepDaysKey, &r.KeepDays, def.KeepDays},
		{core.RetentionKeepWeeklyKey, &r.KeepWeekly, def.KeepWeekly},
		{core.RetentionKeepMonthlyKey, &r.KeepMonthly, def.KeepMonthly},
	}
	for _, f := range fields {
		k := core.JoinKey(key, f.name)
		if !core.Conf.IsSet(k) {
			continue
		}
		*f.val = core.Conf.GetInt(k)
		probe := def
		switch f.name {
		case core.RetentionKeepDaysKey:
			probe.KeepDays = *f.val
		case core.RetentionKeepWeeklyKey:
			probe.KeepWeekly = *f.val
		case core.RetentionKeepMonthlyKey:
			probe.KeepMonthly = *f.val
		}
		if err := probe.Validate(); err != nil {
			core.LogWarn(err, "The backup retention of %s in %s is out of range; using the default %d", givenName, core.DefaultConfigFilepath, f.def)
			*f.val = f.def
		}
	}
	return r
}

// RetentionRecord is r as chem_orc.yml holds it.
func RetentionRecord(r Retention) map[string]any {
	return map[string]any{
		core.RetentionKeepDaysKey:    r.KeepDays,
		core.RetentionKeepWeeklyKey:  r.KeepWeekly,
		core.RetentionKeepMonthlyKey: r.KeepMonthly,
	}
}

// SetRetention records r for givenName and writes chem_orc.yml. The next
// prune, scheduled or not, follows it.
func SetRetention(givenName string, r Retention) error {
	if err := r.Validate(); err != nil {
		return err
	}
	if err := core.ReplaceAndWrite(retentionConfKey(givenName), RetentionRecord(r)); err != nil {
		return err
	}
	core.LogInfo("Backup retention of %s, for its snapshots on this computer and every place without its own: all of the last %d days, %d per week up to %d days, %d monthly.",
		givenName, r.KeepDays, r.KeepWeekly, core.RetentionWeeklyUntilDays, r.KeepMonthly)
	return nil
}

// placeSnapshotLocal is the place whose retention is core.BackupRetentionKey,
// which the other places follow until they have their own.
var placeSnapshotLocal = core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceLocal)

// placeRetentionKey is where chem_orc.yml records the retention of place.
func placeRetentionKey(givenName, place string) (string, error) {
	if !slices.Contains(core.BackupPlaces, place) {
		return "", core.ToError("%q is no place of backups: one of %s", place, strings.Join(core.BackupPlaces, ", "))
	}
	if place == placeSnapshotLocal {
		return retentionConfKey(givenName), nil
	}
	return core.JoinKey(core.InstancesWord, givenName, core.BackupRetentionPlacesKey, strings.ReplaceAll(place, "-", "_")), nil
}

// PlaceRetention is what a prune of place keeps (core.BackupPlaces): its
// own record, else the retention of the snapshots on this computer.
func PlaceRetention(givenName, place string) Retention {
	key, err := placeRetentionKey(givenName, place)
	if err != nil || place == placeSnapshotLocal {
		return RetentionOf(givenName)
	}
	return retentionAt(givenName, key, RetentionOf(givenName))
}

// PlaceRetentionOwn reports whether place has a retention of its own.
func PlaceRetentionOwn(givenName, place string) bool {
	key, err := placeRetentionKey(givenName, place)
	return err == nil && (place == placeSnapshotLocal || core.Conf.IsSet(key))
}

// SetPlaceRetention records r as the retention of place and writes
// chem_orc.yml; the next prune of the place follows it.
func SetPlaceRetention(givenName, place string, r Retention) error {
	key, err := placeRetentionKey(givenName, place)
	if err != nil {
		return err
	}
	if place == placeSnapshotLocal {
		return SetRetention(givenName, r)
	}
	if err := r.Validate(); err != nil {
		return err
	}
	if err := core.ReplaceAndWrite(key, RetentionRecord(r)); err != nil {
		return err
	}
	core.LogDecision(givenName, "backup retention").Str("place", place).Int("keep_days", r.KeepDays).Int("keep_weekly", r.KeepWeekly).Int("keep_monthly", r.KeepMonthly).
		Msgf("Backup retention of %s at %s: all of the last %d days, %d per week up to %d days, %d monthly.", givenName, place, r.KeepDays, r.KeepWeekly, core.RetentionWeeklyUntilDays, r.KeepMonthly)
	return nil
}

// archiveRetention is the retention of the repository the archives are made
// in: this computer's, or the remote place's when they are kept only there.
func archiveRetention(givenName string) (place string, r Retention) {
	place = core.PlaceName(core.BackupKindArchive, core.BackupPlaceLocal)
	if !KeptLocally(givenName, core.BackupKindArchive) {
		place = core.PlaceName(core.BackupKindArchive, core.BackupPlaceRemote)
	}
	return place, PlaceRetention(givenName, place)
}
