package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// ScheduledJob is what a scheduler runs: chemOrc, in the work folder Dir,
// with the arguments Args, at the time the five-field cron expression Cron
// names. The expression is the one
// form of a time that chemOrc keeps (chem_orc.yml's backup_schedule); a
// scheduler that is not cron translates it.
type ScheduledJob struct {
	Cron string
	Dir  string
	Args []string
}

// Scheduler is the host's way of running jobs at a set time: crontab on
// Linux and macOS, the Task Scheduler (schtasks.exe) on Windows. A job is
// named by its owner (an instance's internal name, a work folder's hash) and
// its type (the managed job names: SNAPSHOT, PRUNE, ARCHIVE, TELEMETRY,
// INSTALLATION); everything that schedules goes through it.
type Scheduler interface {
	// Supported reports whether this host can schedule at all.
	Supported() bool
	// Validate reports whether the scheduler can run a job at cron.
	Validate(cron string) error
	// Get returns the cron expression of the job and whether it exists; the
	// expression is empty when the scheduler can't tell it.
	Get(owner, job string) (cron string, found bool, err error)
	// Set creates or replaces the job; a nil spec removes it.
	Set(owner, job string, spec *ScheduledJob) error
	// RemoveOwner removes every managed job of owner.
	RemoveOwner(owner string) error
	// RemoveFolder removes every managed job that runs in the work folder
	// dir and returns how many it removed.
	RemoveFolder(dir string) (int, error)
}

// Sched is the scheduler of this host; tests replace it (SetSchedulerForTest).
var Sched Scheduler = defaultScheduler()

func defaultScheduler() Scheduler {
	if runtime.GOOS == "windows" {
		return NewSchtasksScheduler()
	}
	return crontabScheduler{}
}

// SetSchedulerForTest replaces the scheduler and returns the function that
// puts the previous one back.
func SetSchedulerForTest(s Scheduler) func() {
	orig := Sched
	Sched = s
	return func() { Sched = orig }
}

// scheduledExecutable is the chemOrc a scheduled job runs.
func scheduledExecutable() string {
	execPath, err := os.Executable()
	if err != nil {
		return "./chemOrc"
	}
	return execPath
}

// absWorkFolder is dir as an absolute path ("." when that fails).
func absWorkFolder(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "."
	}
	return abs
}

// crontabScheduler keeps the jobs as managed blocks of the user's crontab.
type crontabScheduler struct{}

func (crontabScheduler) Supported() bool { return runtime.GOOS != "windows" }

func (crontabScheduler) Validate(cron string) error { return ValidateCronExpression(cron) }

func (crontabScheduler) Get(owner, job string) (string, bool, error) {
	content, err := ReadCrontab()
	if err != nil {
		return "", false, err
	}
	cron, found := ParseCronFromCrontab(content, owner, job)
	return cron, found, nil
}

func (c crontabScheduler) Set(owner, job string, spec *ScheduledJob) error {
	unlock, err := lockCrontab()
	if err != nil {
		return err
	}
	defer unlock()
	content, err := ReadCrontab()
	if err != nil {
		return err
	}
	var block string
	dir := WorkDir
	if spec != nil {
		dir = spec.Dir
		if err := c.Validate(spec.Cron); err != nil {
			return err
		}
		if err := checkCronJobText(spec); err != nil {
			return err
		}
		block = BuildCronBlock(owner, job, spec.Cron, cronJobLine(spec))
	}
	updated := UpdateCrontabContent(content, owner, job, block, dir)
	if updated == content {
		return nil
	}
	return WriteCrontab(updated)
}

// checkCronJobText refuses a job a crontab line can't hold: a line break in
// the folder or an argument would start a second crontab line.
func checkCronJobText(spec *ScheduledJob) error {
	if len(spec.Args) == 0 {
		return ToError("a scheduled job needs a command")
	}
	if strings.ContainsAny(spec.Dir, "\r\n") {
		return ToError("the folder of a scheduled job can't contain a line break")
	}
	for _, arg := range spec.Args {
		if strings.ContainsAny(arg, "\r\n") {
			return ToError("an argument of a scheduled job can't contain a line break")
		}
	}
	return nil
}

// cronJobLine is the command of a crontab block: cd into the work folder,
// then the command of the job. Defense in depth: cron runs the line via
// `/bin/sh -c`, unlike this codebase's argv-only exec.Command calls, so
// every interpolated value is quoted (instance names are validated, but the
// folder or the executable may hold a space), and a "%" is escaped.
func cronJobLine(spec *ScheduledJob) string {
	execPath := scheduledExecutable()
	qDir := strings.ReplaceAll(ShellQuoteArg(absWorkFolder(spec.Dir)), "%", `\%`)
	return ToSprintf("cd %s && %s%s", qDir, cronPath(), CronCommand(execPath, spec.Args))
}

// cronLookPath finds a program; a variable for tests.
var cronLookPath = exec.LookPath

// cronPath is the start of a crontab command that adds the folder of the
// docker command to cron's own PATH, which is /usr/bin:/bin or little more:
// Docker Desktop, for one, puts it into /usr/local/bin. "" where cron finds
// it anyway, or where it isn't found now.
func cronPath() string {
	found, err := cronLookPath(Virtualizer)
	if err != nil {
		return ""
	}
	dir := filepath.Dir(found)
	if !filepath.IsAbs(dir) || slices.Contains([]string{"/usr/bin", "/bin"}, dir) || strings.ContainsAny(dir, "\r\n:") {
		return ""
	}
	return ToSprintf(`export PATH="$PATH":%s && `, strings.ReplaceAll(ShellQuoteArg(dir), "%", `\%`))
}

func (crontabScheduler) RemoveOwner(owner string) error {
	unlock, err := lockCrontab()
	if err != nil {
		return err
	}
	defer unlock()
	content, err := ReadCrontab()
	if err != nil {
		return err
	}
	updated := content
	for _, job := range InstanceCronJobs {
		updated = UpdateCrontabContent(updated, owner, job, "", WorkDir)
	}
	if updated == content {
		return nil
	}
	return WriteCrontab(updated)
}

func (crontabScheduler) RemoveFolder(dir string) (int, error) {
	unlock, err := lockCrontab()
	if err != nil {
		return 0, err
	}
	defer unlock()
	content, err := ReadCrontab()
	if err != nil {
		return 0, err
	}
	updated, removed := dropCronBlocksRunningIn(content, dir)
	if removed == 0 {
		return 0, nil
	}
	if err := WriteCrontab(updated); err != nil {
		return 0, err
	}
	return removed, nil
}
