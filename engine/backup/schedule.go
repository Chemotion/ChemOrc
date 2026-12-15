package backup

import (
	"github.com/Chemotion/chemOrc/core"
)

// BackupSchedule represents backup and prune schedule settings.
type BackupSchedule struct {
	Supported       bool   `json:"supported"`
	SnapshotEnabled bool   `json:"snapshotEnabled"`
	SnapshotCron    string `json:"snapshotCron"`
	// SnapshotVerify makes the scheduled snapshot read itself through
	// (`instance backup snapshot --verify`). It is recorded in chem_orc.yml
	// with the schedule; the crontab holds only the command line.
	SnapshotVerify bool   `json:"snapshotVerify"`
	PruneEnabled   bool   `json:"pruneEnabled"`
	PruneCron      string `json:"pruneCron"`
	ArchiveEnabled bool   `json:"archiveEnabled"`
	ArchiveCron    string `json:"archiveCron"`
}

// GetBackupSchedule reads and parses the crontab for the given instance.
func GetBackupSchedule(givenName string) (schedule BackupSchedule, err error) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return schedule, core.ToError("invalid instance name")
	}
	schedule, err = getSchedule(name)
	return fillFromRecord(schedule, RecordedSchedule(givenName)), err
}

// fillFromRecord gives a job that is on but whose time the scheduler could
// not read (the Task Scheduler's XML is the only place a task's time is, and
// may differ in shape) the time chem_orc.yml records for it.
func fillFromRecord(sched, recorded BackupSchedule) BackupSchedule {
	if sched.SnapshotEnabled && sched.SnapshotCron == "" {
		sched.SnapshotCron = recorded.SnapshotCron
	}
	sched.SnapshotVerify = sched.SnapshotEnabled && recorded.SnapshotVerify
	if sched.PruneEnabled && sched.PruneCron == "" {
		sched.PruneCron = recorded.PruneCron
	}
	if sched.ArchiveEnabled && sched.ArchiveCron == "" {
		sched.ArchiveCron = recorded.ArchiveCron
	}
	if sched.ArchiveCron == "" {
		sched.ArchiveCron = "0 3 * * *"
	}
	return sched
}

// GetAllInstancesSchedule reads the one schedule that backs up every
// instance (`--all-instances`).
func GetAllInstancesSchedule() (BackupSchedule, error) {
	sched, err := getSchedule(core.AllInstancesCronName())
	return fillFromRecord(sched, RecordedAllInstancesSchedule()), err
}

// getSchedule reads the schedule whose jobs are named name.
func getSchedule(name string) (schedule BackupSchedule, err error) {
	if !core.Sched.Supported() {
		return
	}
	schedule.Supported = true
	read := func(job string) (cron string, on bool) {
		cron, on, errRead := core.Sched.Get(name, job)
		if errRead != nil && err == nil {
			err = errRead
		}
		return
	}
	schedule.SnapshotCron, schedule.SnapshotEnabled = read(jobSnapshot)
	schedule.PruneCron, schedule.PruneEnabled = read(jobPrune)
	schedule.ArchiveCron, schedule.ArchiveEnabled = read(jobArchive)
	return
}

// The job types of the backup schedule, as the scheduler names them.
const (
	jobSnapshot = "SNAPSHOT"
	jobPrune    = "PRUNE"
	jobArchive  = "ARCHIVE"
)

// SetBackupSchedule writes the backup and prune schedule to the crontab.
func SetBackupSchedule(givenName string, sched BackupSchedule) (err error) {
	done := core.ActionStart("backup schedule", givenName)
	defer func() { done(err, recover()) }()
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return core.ToError("invalid instance name")
	}
	if err := setSchedule(name, ScheduledBackupArgs(givenName, sched.SnapshotVerify), sched); err != nil {
		return err
	}
	return recordSchedule(givenName, InstanceScheduleKey(givenName), sched)
}

// SetAllInstancesSchedule writes the one schedule that backs up, prunes and
// archives every instance (`--all-instances`): one job each, one summary,
// one entry in the memory of failed scheduled jobs.
func SetAllInstancesSchedule(sched BackupSchedule) (err error) {
	done := core.ActionStart("backup schedule", core.AllInstancesLabel)
	defer func() { done(err, recover()) }()
	if err := setSchedule(core.AllInstancesCronName(), ScheduledAllInstancesArgs(sched.SnapshotVerify), sched); err != nil {
		return err
	}
	return recordSchedule(core.AllInstancesLabel, AllInstancesScheduleKey(), sched)
}

// setSchedule writes the jobs named name, running jobs: one per job that is
// on, and none for one that is off.
func setSchedule(name string, jobs map[string][]string, sched BackupSchedule) error {
	if !core.Sched.Supported() {
		return core.ToError("backup scheduling is not supported on this system")
	}
	dir := core.WorkDir.String()
	for _, j := range []struct {
		label, cron string
		on          bool
	}{
		{"snapshot", sched.SnapshotCron, sched.SnapshotEnabled},
		{"prune", sched.PruneCron, sched.PruneEnabled},
		{"archive", sched.ArchiveCron, sched.ArchiveEnabled},
	} {
		if j.on {
			if err := core.Sched.Validate(j.cron); err != nil {
				return core.ToError("invalid %s cron: %w", j.label, err)
			}
		}
	}
	// the archive prune follows the snapshot prune when archives are scheduled
	prune := [][]string{jobs["prune-snapshot"]}
	if sched.ArchiveEnabled {
		prune = append(prune, jobs["prune-archive"])
	}
	for _, j := range []struct {
		job, cron string
		on        bool
		commands  [][]string
	}{
		{jobSnapshot, sched.SnapshotCron, sched.SnapshotEnabled, [][]string{jobs["snapshot"]}},
		{jobPrune, sched.PruneCron, sched.PruneEnabled, prune},
		{jobArchive, sched.ArchiveCron, sched.ArchiveEnabled, [][]string{jobs["archive"]}},
	} {
		var spec *core.ScheduledJob
		if j.on {
			spec = &core.ScheduledJob{Cron: j.cron, Dir: dir, Commands: j.commands}
		}
		if err := core.Sched.Set(name, j.job, spec); err != nil {
			return err
		}
	}
	return nil
}

// ScheduledBackupArgs returns the chemOrc arguments each scheduled job runs,
// keyed "snapshot", "prune-snapshot", "prune-archive" and "archive". They
// were once written as `instance snapshot|backups|archive`, commands that
// don't exist, so every scheduled job failed silently; the CLI tests resolve
// these against the real command tree. cronCommand runs them with
// InvokedByEnv=IfaceCron, so their log lines carry iface "cron".
func ScheduledBackupArgs(givenName string, verify bool) map[string][]string {
	return map[string][]string{
		"snapshot":       withVerify([]string{"instance", "backup", "snapshot", "-q", "-i", givenName}, verify),
		"prune-snapshot": {"instance", "backup", "prune", "-q", "--name", givenName, "--type", "snapshot", "--force"},
		"prune-archive":  {"instance", "backup", "prune", "-q", "--name", givenName, "--type", "archive", "--force"},
		"archive":        {"instance", "backup", "archive", "-q", "-i", givenName},
	}
}

// withVerify adds --verify to the snapshot job's arguments when the schedule
// asks for verified snapshots.
func withVerify(args []string, verify bool) []string {
	if verify {
		core.ZLog.Debug().Msg("The scheduled snapshot runs with --verify")
		return append(args, "--"+core.ScheduleVerifyFlag)
	}
	return args
}

// ScheduledAllInstancesArgs are ScheduledBackupArgs for every instance.
func ScheduledAllInstancesArgs(verify bool) map[string][]string {
	all := "--" + core.AllInstancesFlag
	return map[string][]string{
		"snapshot":       withVerify([]string{"instance", "backup", "snapshot", "-q", all}, verify),
		"prune-snapshot": {"instance", "backup", "prune", "-q", all, "--type", "snapshot", "--force"},
		"prune-archive":  {"instance", "backup", "prune", "-q", all, "--type", "archive", "--force"},
		"archive":        {"instance", "backup", "archive", "-q", all},
	}
}

// ScheduleOfInternal reads the schedule of the instance whose internal name
// is internal (a restore moves it while given names change); recorded is
// what chem_orc.yml records for it, which gives the time of a job the
// scheduler can't read back.
func ScheduleOfInternal(internal string, recorded BackupSchedule) (BackupSchedule, error) {
	sched, err := getSchedule(internal)
	return fillFromRecord(sched, recorded), err
}

// SetScheduleOfInternal writes the schedule of the instance whose internal
// name is internal, its jobs naming it by givenName.
func SetScheduleOfInternal(internal, givenName string, sched BackupSchedule) error {
	if err := RestoreScheduleOfInternal(internal, givenName, sched); err != nil {
		return err
	}
	return recordSchedule(givenName, InstanceScheduleKey(givenName), sched)
}

// RestoreScheduleOfInternal is SetScheduleOfInternal without the record in
// chem_orc.yml: it puts jobs back that something took off.
func RestoreScheduleOfInternal(internal, givenName string, sched BackupSchedule) error {
	return setSchedule(internal, ScheduledBackupArgs(givenName, sched.SnapshotVerify), sched)
}

// InstanceScheduleKey is where chem_orc.yml records the backup schedule of
// givenName (core.BackupScheduleKey in its section), so that every
// snapshot's settings file carries it.
func InstanceScheduleKey(givenName string) string {
	return core.JoinKey(core.InstancesWord, givenName, core.BackupScheduleKey)
}

// AllInstancesScheduleKey is where chem_orc.yml records the "all
// instances" backup schedule.
func AllInstancesScheduleKey() string {
	return core.JoinKey(core.StateWord, core.BackupScheduleKey)
}

// recordSchedule records sched at key in chem_orc.yml, beside the crontab
// that runs it: the cron expression of each job that is on; a schedule
// without any job removes the record. The crontab stays what runs the jobs;
// the record travels with the settings (snapshots, archives), sets the age
// limit of the backups (Freshness), and is what a recovery offers to
// recreate. Under --dry-run nothing is written (setSchedule wrote nothing
// either).
func recordSchedule(label, key string, sched BackupSchedule) error {
	if core.DryRun() {
		return nil
	}
	record := ScheduleRecord(sched)
	var value any
	if len(record) > 0 {
		value = record
	}
	if err := core.ReplaceAndWrite(key, value); err != nil {
		return core.ToError("the backup schedule of %s is in the crontab, but could not be recorded in %s: %w", label, core.DefaultConfigFilepath, err)
	}
	core.LogDecision(label, "backup schedule record").Str("choice", map[bool]string{true: "recorded", false: "removed"}[len(record) > 0]).
		Str("jobs", core.ToSprintf("%v", record)).Msgf("Recorded the backup schedule of %s in %s.", label, core.DefaultConfigFilepath)
	return nil
}

// ScheduleRecord is how chem_orc.yml records sched: job -> cron expression,
// for each job that is on.
func ScheduleRecord(sched BackupSchedule) map[string]any {
	record := map[string]any{}
	for _, job := range []struct {
		key, cron string
		on        bool
	}{
		{core.ScheduleJobSnapshot, sched.SnapshotCron, sched.SnapshotEnabled},
		{core.ScheduleJobPrune, sched.PruneCron, sched.PruneEnabled},
		{core.ScheduleJobArchive, sched.ArchiveCron, sched.ArchiveEnabled},
	} {
		if job.on && job.cron != "" {
			record[job.key] = job.cron
		}
	}
	if sched.SnapshotEnabled && sched.SnapshotCron != "" && sched.SnapshotVerify {
		record[core.ScheduleSnapshotVerify] = true
	}
	return record
}

// ScheduleFromRecord reads a recorded schedule (ScheduleRecord): from
// chem_orc.yml, or from a snapshot's settings file. A job whose value is
// not a valid cron expression is off.
func ScheduleFromRecord(record any) BackupSchedule {
	sched := BackupSchedule{Supported: core.Sched.Supported()}
	m, ok := record.(map[string]any)
	if !ok {
		return sched
	}
	get := func(key string) (string, bool) {
		cron, _ := m[key].(string)
		if core.ValidateCronExpression(cron) != nil {
			return "", false
		}
		return cron, true
	}
	sched.SnapshotCron, sched.SnapshotEnabled = get(core.ScheduleJobSnapshot)
	verify, _ := m[core.ScheduleSnapshotVerify].(bool)
	sched.SnapshotVerify = sched.SnapshotEnabled && verify
	sched.PruneCron, sched.PruneEnabled = get(core.ScheduleJobPrune)
	sched.ArchiveCron, sched.ArchiveEnabled = get(core.ScheduleJobArchive)
	return sched
}

// RecordedSchedule is the backup schedule chem_orc.yml records for
// givenName.
func RecordedSchedule(givenName string) BackupSchedule {
	return ScheduleFromRecord(core.Conf.Get(InstanceScheduleKey(givenName)))
}

// RecordedAllInstancesSchedule is the "all instances" backup schedule
// chem_orc.yml records.
func RecordedAllInstancesSchedule() BackupSchedule {
	return ScheduleFromRecord(core.Conf.Get(AllInstancesScheduleKey()))
}

// Any reports whether a job of the schedule is on.
func (s BackupSchedule) Any() bool {
	return s.SnapshotEnabled || s.PruneEnabled || s.ArchiveEnabled
}
