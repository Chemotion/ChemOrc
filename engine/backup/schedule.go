package backup

import (
	"errors"
	"slices"

	"github.com/Chemotion/chemOrc/core"
)

// BackupSchedule is when the backups of an instance (or of every instance)
// are made and pruned: one snapshot run and one archive run, each writing
// to every place its kind is kept, and one prune per place.
type BackupSchedule struct {
	Supported       bool   `json:"supported"`
	SnapshotEnabled bool   `json:"snapshotEnabled"`
	SnapshotCron    string `json:"snapshotCron"`
	// SnapshotVerify makes the scheduled snapshot read itself through
	// (`instance backup snapshot --verify`). It is recorded in chem_orc.yml
	// with the schedule; the crontab holds only the command line.
	SnapshotVerify bool   `json:"snapshotVerify"`
	ArchiveEnabled bool   `json:"archiveEnabled"`
	ArchiveCron    string `json:"archiveCron"`
	// Prunes is the prune of each place of the backups.
	Prunes PruneSchedule `json:"prunes"`
}

// JobTime is whether a job runs, and when (a cron expression).
type JobTime struct {
	Enabled bool   `json:"enabled"`
	Cron    string `json:"cron"`
}

// PruneSchedule is the prune job of each place of the backups
// (core.BackupPlaces, core.SchedulePruneJobs); each prunes its place by the
// place's own retention (PlaceRetention).
type PruneSchedule struct {
	SnapshotLocal  JobTime `json:"snapshot-local"`
	SnapshotRemote JobTime `json:"snapshot-remote"`
	ArchiveLocal   JobTime `json:"archive-local"`
	ArchiveRemote  JobTime `json:"archive-remote"`
}

// Of is the prune job of place (one of core.BackupPlaces), nil for another.
func (p *PruneSchedule) Of(place string) *JobTime {
	switch place {
	case core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceLocal):
		return &p.SnapshotLocal
	case core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceRemote):
		return &p.SnapshotRemote
	case core.PlaceName(core.BackupKindArchive, core.BackupPlaceLocal):
		return &p.ArchiveLocal
	case core.PlaceName(core.BackupKindArchive, core.BackupPlaceRemote):
		return &p.ArchiveRemote
	}
	return nil
}

// pruneJob is the name of the prune job of place in the scheduler.
func pruneJob(place string) string {
	return core.ScheduleJobName(core.SchedulePruneJobs[place])
}

// pruneArgsKey is the key of the prune of place in ScheduledBackupArgs.
func pruneArgsKey(place string) string { return "prune-" + place }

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
	for _, place := range core.BackupPlaces {
		if j := sched.Prunes.Of(place); j.Enabled && j.Cron == "" {
			j.Cron = recorded.Prunes.Of(place).Cron
		}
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
	schedule.ArchiveCron, schedule.ArchiveEnabled = read(jobArchive)
	for _, place := range core.BackupPlaces {
		j := schedule.Prunes.Of(place)
		j.Cron, j.Enabled = read(pruneJob(place))
	}
	return
}

// The backup runs, as the scheduler names them; the prunes are named by
// pruneJob.
var (
	jobSnapshot = core.ScheduleJobName(core.ScheduleJobSnapshot)
	jobArchive  = core.ScheduleJobName(core.ScheduleJobArchive)
)

// ErrRetiredSchedule refuses a backup schedule for a retired instance.
var ErrRetiredSchedule = errors.New("a retired instance gets no backup schedule")

// SetBackupSchedule writes the backup and prune schedule to the crontab. A
// retired instance gets none: it stays off, and the one that replaced it has
// its backups.
func SetBackupSchedule(givenName string, sched BackupSchedule) error {
	if retired := core.InstanceRetired(givenName); retired != nil && sched.Any() {
		return core.ToError("%w: %s was replaced by %s; schedule the backups of that one", ErrRetiredSchedule, givenName, retired.ReplacedBy)
	}
	return setBackupSchedule(givenName, sched)
}

// setBackupSchedule is SetBackupSchedule for any instance.
func setBackupSchedule(givenName string, sched BackupSchedule) (err error) {
	done := core.ActionStart("backup schedule", givenName)
	defer func() { done(err, recover()) }()
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return core.ToError("invalid instance name")
	}
	if err := needRemotePlaces(givenName, sched); err != nil {
		return err
	}
	if err := setSchedule(name, ScheduledBackupArgs(givenName, sched.SnapshotVerify), sched); err != nil {
		return err
	}
	return recordSchedule(givenName, InstanceScheduleKey(givenName), sched)
}

// needRemotePlaces refuses the prune of a remote place that givenName does
// not have.
func needRemotePlaces(givenName string, sched BackupSchedule) error {
	for _, kind := range []string{core.BackupKindSnapshot, core.BackupKindArchive} {
		place := core.PlaceName(kind, core.BackupPlaceRemote)
		if !sched.Prunes.Of(place).Enabled {
			continue
		}
		l, err := placeIn(core.GetInternalName(givenName), kind)
		if err != nil {
			return err
		}
		if l == nil {
			return NoRemotePlaceError(givenName, kind)
		}
	}
	return nil
}

// WithoutUnplacedRemotePrunes is sched without the prune of each remote
// place the instance whose internal name is internal has not (which could
// only fail), and the places whose prune it took off.
func WithoutUnplacedRemotePrunes(internal string, sched BackupSchedule) (BackupSchedule, []string) {
	var dropped []string
	for _, kind := range []string{core.BackupKindSnapshot, core.BackupKindArchive} {
		place := core.PlaceName(kind, core.BackupPlaceRemote)
		if job := sched.Prunes.Of(place); job.Enabled {
			if _, elsewhere := readPlace(internal, kind); !elsewhere {
				job.Enabled = false
				dropped = append(dropped, place)
			}
		}
	}
	return sched, dropped
}

// onlyTurnsOff reports whether after has no job that before has not, or has
// at another time.
func onlyTurnsOff(before, after BackupSchedule) bool {
	kept := func(was, is JobTime) bool { return !is.Enabled || was == is }
	for _, place := range core.BackupPlaces {
		if !kept(*before.Prunes.Of(place), *after.Prunes.Of(place)) {
			return false
		}
	}
	return kept(JobTime{before.SnapshotEnabled, before.SnapshotCron}, JobTime{after.SnapshotEnabled, after.SnapshotCron}) &&
		kept(JobTime{before.ArchiveEnabled, before.ArchiveCron}, JobTime{after.ArchiveEnabled, after.ArchiveCron}) &&
		(!after.SnapshotVerify || before.SnapshotVerify)
}

// SetAllInstancesSchedule writes the one schedule that backs up, prunes and
// archives every instance (`--all-instances`): one job each, one summary,
// one entry in the memory of failed scheduled jobs. Unless that is offered
// (core.AllInstancesUpkeep), it only turns jobs off.
func SetAllInstancesSchedule(sched BackupSchedule) (err error) {
	done := core.ActionStart("backup schedule", core.AllInstancesLabel)
	defer func() { done(err, recover()) }()
	if !core.AllInstancesUpkeep {
		before, err := GetAllInstancesSchedule()
		if err != nil {
			return err
		}
		if !onlyTurnsOff(before, sched) {
			return AllInstancesUpkeepRefusal("a backup schedule")
		}
	}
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
	dir := core.WorkDir
	all := sched.jobs(jobs)
	for _, j := range all {
		if j.on {
			if err := core.Sched.Validate(j.cron); err != nil {
				return core.ToError("invalid %s cron: %w", j.label, err)
			}
		}
	}
	for _, j := range all {
		var spec *core.ScheduledJob
		if j.on {
			spec = &core.ScheduledJob{Cron: j.cron, Dir: dir, Args: j.args}
		}
		if err := core.Sched.Set(name, j.job, spec); err != nil {
			return err
		}
	}
	return nil
}

// scheduleJob is one job of a schedule: its name in the scheduler, its
// record key (core.ScheduleJob*), a label for messages, when it runs and
// the chemOrc arguments it runs (from ScheduledBackupArgs).
type scheduleJob struct {
	job, key, label, cron string
	on                    bool
	args                  []string
}

// jobs are the jobs of s, each with its arguments from args.
func (s BackupSchedule) jobs(args map[string][]string) []scheduleJob {
	out := []scheduleJob{
		{jobSnapshot, core.ScheduleJobSnapshot, "snapshot", s.SnapshotCron, s.SnapshotEnabled, args["snapshot"]},
		{jobArchive, core.ScheduleJobArchive, "archive", s.ArchiveCron, s.ArchiveEnabled, args["archive"]},
	}
	for _, place := range core.BackupPlaces {
		j := s.Prunes.Of(place)
		out = append(out, scheduleJob{pruneJob(place), core.SchedulePruneJobs[place], "prune of " + place, j.Cron, j.Enabled, args[pruneArgsKey(place)]})
	}
	return out
}

// ScheduledBackupArgs returns the chemOrc arguments each scheduled job runs,
// keyed "snapshot", "archive" and "prune-<place>" (pruneArgsKey). They
// were once written as `instance snapshot|backups|archive`, commands that
// don't exist, so every scheduled job failed silently; the CLI tests resolve
// these against the real command tree. cronCommand runs them with
// InvokedByEnv=IfaceCron, so their log lines carry iface "cron".
func ScheduledBackupArgs(givenName string, verify bool) map[string][]string {
	args := map[string][]string{
		"snapshot": withVerify([]string{"instance", "backup", "snapshot", "-q", "-i", givenName}, verify),
		"archive":  {"instance", "backup", "archive", "-q", "-i", givenName},
	}
	addPruneArgs(args, []string{"--name", givenName})
	return args
}

// addPruneArgs adds the arguments of the prune of each place to args; who
// names the instances it prunes (--name or --all-instances).
func addPruneArgs(args map[string][]string, who []string) {
	for _, place := range core.BackupPlaces {
		kind, where := core.PlaceParts(place)
		a := append(append([]string{"instance", "backup", "prune", "-q"}, who...), "--type", kind)
		if where == core.BackupPlaceRemote {
			a = append(a, "--"+core.RemoteFlag)
		}
		args[pruneArgsKey(place)] = append(a, "--force")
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
	args := map[string][]string{
		"snapshot": withVerify([]string{"instance", "backup", "snapshot", "-q", all}, verify),
		"archive":  {"instance", "backup", "archive", "-q", all},
	}
	addPruneArgs(args, []string{all})
	return args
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
// name is internal, its jobs naming it by givenName, without the prune of a
// remote place it has not (WithoutUnplacedRemotePrunes).
func SetScheduleOfInternal(internal, givenName string, sched BackupSchedule) error {
	sched, dropped := WithoutUnplacedRemotePrunes(internal, sched)
	for _, place := range dropped {
		core.LogDecision(givenName, "backup schedule").Str("place", place).Str("choice", "prune dropped").Str("reason", "no remote place").
			Msgf("%s has no remote place for the prune of %s: that prune is not set up.", givenName, place)
	}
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
	for _, job := range sched.jobs(nil) {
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
	sched.ArchiveCron, sched.ArchiveEnabled = get(core.ScheduleJobArchive)
	for _, place := range core.BackupPlaces {
		j := sched.Prunes.Of(place)
		j.Cron, j.Enabled = get(core.SchedulePruneJobs[place])
	}
	verify, _ := m[core.ScheduleSnapshotVerify].(bool)
	sched.SnapshotVerify = sched.SnapshotEnabled && verify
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
	return slices.ContainsFunc(s.jobs(nil), func(j scheduleJob) bool { return j.on })
}

// dropRemotePrune takes the prune of the remote place of kind off the
// schedule of givenName: the place is gone. A failure is logged: the place
// is removed all the same, and the schedule can be set again.
func dropRemotePrune(givenName, kind string) {
	if !core.Sched.Supported() || core.DryRun() {
		return
	}
	sched, err := GetBackupSchedule(givenName)
	if err != nil {
		core.LogWarn(err, "Could not read the backup schedule of %s to take off the prune of the remote place of its %ss", givenName, kind)
		return
	}
	place := core.PlaceName(kind, core.BackupPlaceRemote)
	if !sched.Prunes.Of(place).Enabled {
		return
	}
	sched.Prunes.Of(place).Enabled = false
	if err := setBackupSchedule(givenName, sched); err != nil {
		core.LogWarn(err, "Could not take the prune of %s off the backup schedule of %s; set the schedule again", place, givenName)
		return
	}
	core.LogDecision(givenName, "backup schedule").Str("place", place).Str("choice", "prune off").Str("reason", "the remote place is gone").
		Msgf("The %ss of %s have no remote place any more: its prune is off the schedule.", kind, givenName)
}

// KindPlaces is where the backups of a kind of an instance are kept: here
// (Local) and at the remote place Remote (its Location "" without one).
// The run of the kind writes to each.
type KindPlaces struct {
	Kind   string    `json:"kind"`
	Local  bool      `json:"local"`
	Remote PlaceInfo `json:"remote"`
}

// PlacesOf says, for each kind, where the backups of givenName are kept.
func PlacesOf(givenName string) (map[string]KindPlaces, error) {
	places := map[string]KindPlaces{}
	for _, kind := range []string{core.BackupKindSnapshot, core.BackupKindArchive} {
		p, err := PlaceOf(givenName, kind)
		if err != nil {
			return nil, err
		}
		places[kind] = KindPlaces{Kind: kind, Local: p.Local, Remote: p}
	}
	return places, nil
}
