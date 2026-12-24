package cli

import "github.com/spf13/cobra"

// What chemOrc does around a command (the locks, the history, the ELN
// minimum, the normal start) depends on the traits set in its Annotations
// where it is defined: `Annotations: traits(readOnly, belowMinimum)`.
//
// A command without a trait gets the safe treatment: it is taken to change
// the configuration, so it takes the locks and is recorded in the history,
// it gets the normal start, and if it acts on an instance it is refused on
// one below core.MinimumELNVersion. Cobra annotations are not inherited: a
// subcommand has only its own traits. That also goes for cobra's own `help`
// and `completion` commands, which have none. TestCommandTraitsSnapshot
// lists what holds for every command.

// commandTrait is an annotation key of a command; the key being there is
// what counts.
type commandTrait string

const (
	// readOnly commands never write chem_orc.yml, so they take no lock, run
	// while the dashboard does and are not recorded in the history. Bare
	// menus are read-only: the command a menu dispatches is checked on its
	// own.
	readOnly commandTrait = "chemorc/read-only"
	// selfLocking commands take chem_orc.lock themselves for as long as they
	// run.
	selfLocking commandTrait = "chemorc/self-locking"
	// backupJob commands are what scheduled backups run
	// (engine/backup/schedule.go). They don't change chem_orc.yml, so while
	// the dashboard holds chem_orc.lock they still run: they wait for the
	// operation lock instead (see lockConfigFor). Anything in them that would
	// write the configuration fails then with core.ErrConfigLocked rather
	// than undo the dashboard's changes; the credentials file, where a first
	// archive saves its password, has a lock of its own.
	backupJob commandTrait = "chemorc/backup-job"
	// belowMinimum commands act on one existing instance (elnGuarded) and
	// still run on one whose ELN is below core.MinimumELNVersion: what gets it
	// to ELN 4 safely (upgrade, a backup first, its logs if the upgrade
	// fails) and stopping it. Removing and listing instances aren't guarded at
	// all. chemOrc installs and manages ELN 4 and newer only: anything below
	// must be upgraded to be compatible.
	belowMinimum commandTrait = "chemorc/below-eln-minimum"
	// startupFree commands touch only chemOrc's own log or the user's shell
	// files and need nothing of the normal start: no Docker and Compose check,
	// no configuration (a broken chem_orc.yml is what the admin may be looking
	// into), no locks, no history hook, no welcome. The log is exactly what
	// has to stay readable when those fail. They never set lastCommand, so the
	// deferred cleanups of Execute that touch the configuration don't run for
	// them.
	startupFree commandTrait = "chemorc/startup-free"
	// namesNewInstance commands take with --name the name of an instance yet
	// to be made, not of one to act on (see namedInstance).
	namesNewInstance commandTrait = "chemorc/names-new-instance"
	// usesInstance commands of `system` act on an instance, the one -i names
	// among others; the rest of `system` says that -i has no effect.
	usesInstance commandTrait = "chemorc/uses-instance"
)

// traits is the Annotations of a command that has the traits given.
func traits(set ...commandTrait) map[string]string {
	annotations := make(map[string]string, len(set))
	for _, trait := range set {
		annotations[string(trait)] = ""
	}
	return annotations
}

// hasTrait reports whether cmd has trait; not for a nil cmd.
func hasTrait(cmd *cobra.Command, trait commandTrait) bool {
	if cmd == nil {
		return false
	}
	_, set := cmd.Annotations[string(trait)]
	return set
}

func isReadOnly(cmd *cobra.Command) bool       { return hasTrait(cmd, readOnly) }
func isSelfLocking(cmd *cobra.Command) bool    { return hasTrait(cmd, selfLocking) }
func isBackupJob(cmd *cobra.Command) bool      { return hasTrait(cmd, backupJob) }
func runsBelowMinimum(cmd *cobra.Command) bool { return hasTrait(cmd, belowMinimum) }
func isStartupFree(cmd *cobra.Command) bool    { return hasTrait(cmd, startupFree) }
func readsInstance(cmd *cobra.Command) bool    { return hasTrait(cmd, usesInstance) }
