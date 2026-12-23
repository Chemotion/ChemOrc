package cli

import (
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
)

// retentionField is one number of an instance's backup retention: its flag
// (and chem_orc.yml key, with _ for -) and what it means.
type retentionField struct {
	flag  string
	label string
	val   func(r *backup.Retention) *int
}

var retentionFields = []retentionField{
	{"keep-days", "snapshots and archives kept, all of them, for this many days", func(r *backup.Retention) *int { return &r.KeepDays }},
	{"keep-weekly", core.ToSprintf("snapshots and archives kept per week, up to %d days", core.RetentionWeeklyUntilDays), func(r *backup.Retention) *int { return &r.KeepWeekly }},
	{"keep-monthly", "monthly snapshots and archives kept (one per month, the newest months)", func(r *backup.Retention) *int { return &r.KeepMonthly }},
}

// describeRetention prints r, one line per number.
func describeRetention(r backup.Retention) {
	for _, f := range retentionFields {
		core.ZBoth.Info().Msgf("  %-14s %4d  %s", f.flag+":", *f.val(&r), f.label)
	}
	core.ZBoth.Info().Msg("  The newest restorable snapshot, and the newest archive, are always kept.")
}

// retentionFromFlags applies the --keep-* flags (and --default-retention)
// given to cmd to r; it says whether any was given.
func retentionFromFlags(cmd *cobra.Command, r *backup.Retention) (bool, error) {
	changed := false
	if flagChanged(cmd, "default-retention") && core.ToBool(flagVal(cmd, "default-retention")) {
		*r = backup.DefaultRetention()
		changed = true
	}
	for _, f := range retentionFields {
		if !flagChanged(cmd, f.flag) {
			continue
		}
		n, err := strconv.Atoi(flagVal(cmd, f.flag))
		if err != nil {
			return false, toError("invalid --%s %q: a whole number is needed", f.flag, flagVal(cmd, f.flag))
		}
		*f.val(r) = n
		changed = true
	}
	return changed, nil
}

// retentionLabels are the interactive editor's items for r.
func retentionLabels(r backup.Retention) []string {
	var labels []string
	for _, f := range retentionFields {
		labels = append(labels, toSprintf("%s: %d (%s)", f.flag, *f.val(&r), f.label))
	}
	return append(labels, retentionDefaultsItem)
}

const retentionDefaultsItem = "retention defaults"

// editRetention handles an editor choice that is one of retentionLabels:
// it asks for the new number (or resets r) and says whether it was one.
func editRetention(choice string, r *backup.Retention) (bool, error) {
	if choice == retentionDefaultsItem {
		*r = backup.DefaultRetention()
		return true, nil
	}
	for _, f := range retentionFields {
		if !strings.HasPrefix(choice, f.flag+":") {
			continue
		}
		answer, err := prompter.String(toSprintf("%s (%s):", f.flag, f.label), func(s string) error {
			n, err := strconv.Atoi(s)
			if err != nil {
				return toError("a whole number is needed")
			}
			// the range is checked here, so that a number the prune can't
			// follow is asked again instead of ending the editor with an error
			candidate := *r
			*f.val(&candidate) = n
			return candidate.Validate()
		}, strconv.Itoa(*f.val(r)))
		if err != nil {
			return false, err
		}
		n, _ := strconv.Atoi(answer)
		*f.val(r) = n
		return true, nil
	}
	return false, nil
}

// addRetentionFlags gives cmd the --keep-* flags.
func addRetentionFlags(cmd *cobra.Command) {
	for _, f := range retentionFields {
		cmd.Flags().String(f.flag, "", "retention: "+f.label)
	}
	cmd.Flags().Bool("default-retention", false, "retention: go back to the defaults (--keep-* flags given apply on top)")
}

// describePlaceRetentions prints the retention of each other place of
// givenName's backups that is in use: its own, or that it follows the one
// above.
func describePlaceRetentions(givenName string) {
	places, err := backup.PlacesOf(givenName)
	if err != nil {
		return
	}
	for _, kind := range []string{core.BackupKindSnapshot, core.BackupKindArchive} {
		kp := places[kind]
		for _, where := range []string{core.BackupPlaceLocal, core.BackupPlaceRemote} {
			place := core.PlaceName(kind, where)
			inUse := (where == core.BackupPlaceLocal && kp.Local) || (where == core.BackupPlaceRemote && kp.Remote.Location != "")
			if place == core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceLocal) || !inUse {
				continue
			}
			if !backup.PlaceRetentionOwn(givenName, place) {
				core.ZBoth.Info().Msgf("Retention of %s: as above (set one of its own with --%s %s).", place, flagPlace, place)
				continue
			}
			core.ZBoth.Info().Msgf("Retention of %s:", place)
			describeRetention(backup.PlaceRetention(givenName, place))
		}
	}
}
