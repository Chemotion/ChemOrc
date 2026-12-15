package backup

import (
	"github.com/Chemotion/chemOrc/core"
)

// Retention is what a prune of an instance keeps (core.BackupRetentionKey
// in its section of chem_orc.yml; the defaults are core.RetentionKeep*).
// The same rules apply to the snapshots and to the restic archives.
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
	key := retentionConfKey(givenName)
	r := DefaultRetention()
	def := DefaultRetention()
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
	core.LogInfo("Backup retention of %s, for snapshots and archives: all of the last %d days, %d per week up to %d days, %d monthly.",
		givenName, r.KeepDays, r.KeepWeekly, core.RetentionWeeklyUntilDays, r.KeepMonthly)
	return nil
}
