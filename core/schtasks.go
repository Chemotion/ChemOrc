package core

import (
	"encoding/csv"
	"encoding/xml"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

// The Task Scheduler scheduler (Windows): one task per job, made with the
// built-in schtasks.exe, in the folder `\chemOrc\<installation id>`. The
// tasks run as the user who made them, only while that user is logged on
// (schtasks without /RU: the same as Docker Desktop, which also runs only
// then). The source of truth for a schedule stays chem_orc.yml; the tasks are
// what runs it, and a changed schedule rewrites them (/Create /F), deletes
// the ones that are off now, and finds them again by listing the folder.

type schtasksScheduler struct{}

// NewSchtasksScheduler is the Scheduler that keeps jobs as Task Scheduler
// tasks. It runs schtasks through ExecCommand, so a test fakes that.
func NewSchtasksScheduler() Scheduler { return schtasksScheduler{} }

func (schtasksScheduler) Supported() bool { return true }

func (schtasksScheduler) Validate(cron string) error {
	_, err := parseTaskSchedule(cron)
	return err
}

// schtasksFolder is the Task Scheduler folder of this installation's tasks,
// with the leading and no trailing backslash.
func schtasksFolder() string {
	id := InstallationID()
	if id == "" {
		id = SchtasksUnkeyedFolder
	}
	return `\` + SchtasksRootFolder + `\` + id
}

var schtasksNameUnsafe = regexp.MustCompile(`[\\/:*?"<>|\s]`)

// schtasksTaskName is the full name of the task of owner's job.
func schtasksTaskName(owner, job string) string {
	return schtasksFolder() + `\` + job + SchtasksNameSeparator + schtasksNameUnsafe.ReplaceAllString(owner, "_")
}

// schtasksRun runs schtasks with args.
func schtasksRun(args ...string) ([]byte, error) {
	return ExecCommand(nil, SchtasksBinary, args...)
}

// schtasksTasks lists the full names of the tasks in this installation's
// folder (`schtasks /Query /FO CSV /NH`, whose first column is the name).
func schtasksTasks() ([]string, error) {
	out, err := schtasksRun("/Query", "/FO", "CSV", "/NH")
	if err != nil {
		return nil, err
	}
	return tasksInFolder(string(out), schtasksFolder()), nil
}

// tasksInFolder picks, from the CSV listing of `schtasks /Query /FO CSV
// /NH`, the distinct task names below folder, sorted.
func tasksInFolder(listing, folder string) []string {
	reader := csv.NewReader(strings.NewReader(listing))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	seen := map[string]bool{}
	var names []string
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(record) == 0 {
			continue
		}
		name := strings.TrimSpace(record[0])
		if strings.HasPrefix(strings.ToLower(name), strings.ToLower(folder)+`\`) && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func hasTask(tasks []string, name string) (string, bool) {
	for _, t := range tasks {
		if strings.EqualFold(t, name) {
			return t, true
		}
	}
	return "", false
}

func (s schtasksScheduler) Get(owner, job string) (string, bool, error) {
	tasks, err := schtasksTasks()
	if err != nil {
		return "", false, err
	}
	name, found := hasTask(tasks, schtasksTaskName(owner, job))
	if !found {
		return "", false, nil
	}
	out, err := schtasksRun("/Query", "/TN", name, "/XML")
	if err != nil {
		LogDebugErr(err, "Could not read the time of the task %s", name)
		return "", true, nil
	}
	cron, _ := CronFromTaskXML(out)
	return cron, true, nil
}

func (s schtasksScheduler) Set(owner, job string, spec *ScheduledJob) error {
	name := schtasksTaskName(owner, job)
	if spec == nil {
		return s.delete(name)
	}
	doc, err := TaskXML(scheduledExecutable(), absWorkFolder(spec.Dir), spec.Commands, spec.Cron)
	if err != nil {
		return err
	}
	if DryRun() {
		LogInfo("[DRY-RUN] Would schedule the task %s (%s)", name, spec.Cron)
		return nil
	}
	// The task is made from an XML file: /TR is limited to 261 characters,
	// which a real path and a chain of two commands exceed.
	file, err := os.CreateTemp("", "chemorc-task-*.xml")
	if err != nil {
		return ToError("could not write the definition of the task %s: %w", name, err)
	}
	defer os.Remove(file.Name())
	_, errWrite := file.Write(EncodeUTF16LE(doc))
	if errClose := file.Close(); errWrite == nil {
		errWrite = errClose
	}
	if errWrite != nil {
		return ToError("could not write the definition of the task %s: %w", name, errWrite)
	}
	if _, err := schtasksRun("/Create", "/F", "/TN", name, "/XML", file.Name()); err != nil {
		return ToError("could not schedule %s: %w", name, err)
	}
	LogDebug("Scheduled the task %s (%s).", name, spec.Cron)
	return nil
}

// delete removes the task name when it exists.
func (schtasksScheduler) delete(name string) error {
	tasks, err := schtasksTasks()
	if err != nil {
		return err
	}
	existing, found := hasTask(tasks, name)
	if !found {
		return nil
	}
	if _, err := schtasksRun("/Delete", "/F", "/TN", existing); err != nil {
		return ToError("could not remove the task %s: %w", existing, err)
	}
	return nil
}

func (s schtasksScheduler) RemoveOwner(owner string) error {
	tasks, err := schtasksTasks()
	if err != nil {
		return err
	}
	suffix := SchtasksNameSeparator + schtasksNameUnsafe.ReplaceAllString(owner, "_")
	for _, task := range tasks {
		base := task[strings.LastIndex(task, `\`)+1:]
		if strings.HasSuffix(strings.ToLower(base), strings.ToLower(suffix)) {
			if err := s.delete(task); err != nil {
				return err
			}
		}
	}
	return nil
}

// RemoveFolder removes every task of this installation (they all belong to
// its one work folder; dir is not read back from a task).
func (s schtasksScheduler) RemoveFolder(string) (int, error) {
	tasks, err := schtasksTasks()
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, task := range tasks {
		if _, err := schtasksRun("/Delete", "/F", "/TN", task); err != nil {
			return removed, ToError("could not remove the task %s: %w", task, err)
		}
		removed++
	}
	return removed, nil
}

var schtasksDays = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}

// taskSchedule is a cron expression in the shapes the Task Scheduler runs:
// hourly (at minute, every interval hours), daily, weekly (one weekday) or
// monthly (one day of the month).
type taskSchedule struct {
	kind     string // "hourly", "daily", "weekly" or "monthly"
	hour     int
	minute   int
	interval int // hours, for hourly
	weekday  int // 0 = Sunday, for weekly
	day      int // for monthly
}

// parseTaskSchedule translates a cron expression. The expressions of
// SchedulePeriods and the daily jobs are of those shapes; any other is
// refused with the reason.
func parseTaskSchedule(expr string) (taskSchedule, error) {
	f := strings.Fields(expr)
	if len(f) != 5 {
		return taskSchedule{}, ToError("cron expression must have exactly 5 fields")
	}
	minute, err := cronNumber(f[0], 0, 59)
	if err != nil {
		return taskSchedule{}, ToError("the Task Scheduler needs a single minute (0-59) in %q", expr)
	}
	if f[3] != "*" {
		return taskSchedule{}, ToError("the Task Scheduler can't run %q: a month is not supported", expr)
	}
	switch {
	case f[1] == "*" && f[2] == "*" && f[4] == "*":
		return taskSchedule{kind: "hourly", minute: minute, interval: 1}, nil
	case strings.HasPrefix(f[1], "*/") && f[2] == "*" && f[4] == "*":
		n, err := cronNumber(f[1][2:], 1, 23)
		if err != nil {
			return taskSchedule{}, ToError("the Task Scheduler can't run %q: the hour step must be 1-23", expr)
		}
		return taskSchedule{kind: "hourly", minute: minute, interval: n}, nil
	}
	hour, err := cronNumber(f[1], 0, 23)
	if err != nil {
		return taskSchedule{}, ToError("the Task Scheduler needs a single hour (0-23), or * or */N, in %q", expr)
	}
	switch {
	case f[2] == "*" && f[4] == "*":
		return taskSchedule{kind: "daily", hour: hour, minute: minute}, nil
	case f[2] == "*":
		day, err := cronNumber(f[4], 0, 7)
		if err != nil {
			return taskSchedule{}, ToError("the Task Scheduler needs a single weekday (0-7) in %q", expr)
		}
		return taskSchedule{kind: "weekly", hour: hour, minute: minute, weekday: day % 7}, nil
	case f[4] == "*":
		day, err := cronNumber(f[2], 1, 31)
		if err != nil {
			return taskSchedule{}, ToError("the Task Scheduler needs a single day of the month (1-31) in %q", expr)
		}
		return taskSchedule{kind: "monthly", hour: hour, minute: minute, day: day}, nil
	}
	return taskSchedule{}, ToError("the Task Scheduler can't run %q: a day of the month and a weekday together are not supported", expr)
}

// cronNumber parses a plain number in [lo, hi].
func cronNumber(field string, lo, hi int) (int, error) {
	n, err := strconv.Atoi(field)
	if err != nil || n < lo || n > hi {
		return 0, ToError("%q is not a number in %d-%d", field, lo, hi)
	}
	return n, nil
}

// xmlText escapes s for XML text.
func xmlText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// SchtasksArguments is the Arguments of a task's action: cmd.exe runs one
// command line that sets InvokedByEnv and runs execPath once per entry of
// commands (each with its arguments), stopping at the first that fails
// (/S /C, the whole chain in one pair of quotes). Every path and argument is
// in double quotes; a value that can't be quoted safely for cmd.exe (a double
// quote, a "%", a line break) is refused.
func SchtasksArguments(execPath string, commands [][]string) (string, error) {
	quote := func(v string) (string, error) {
		if strings.Contains(v, "%") {
			return "", ToError("can't schedule a command with %q in it: the Task Scheduler reads a %% as the start of a variable. Use a folder without %% in its name", v)
		}
		if v == "" || strings.ContainsAny(v, "\"\r\n") {
			return "", ToError("can't schedule a command with %q in it: Task Scheduler would misread it", v)
		}
		return `"` + v + `"`, nil
	}
	qExec, err := quote(execPath)
	if err != nil {
		return "", err
	}
	chain := []string{`set "` + InvokedByEnv + "=" + IfaceCron + `"`}
	for _, args := range commands {
		parts := []string{qExec}
		for _, a := range args {
			q, err := quote(a)
			if err != nil {
				return "", err
			}
			parts = append(parts, q)
		}
		chain = append(chain, strings.Join(parts, " "))
	}
	return SchtasksShellArgs + ` "` + strings.Join(chain, " && ") + `"`, nil
}

// TaskXML is the definition of a task (the Task Scheduler's XML, schema 1.2)
// that runs chemOrc at the time cron names: cmd.exe with SchtasksArguments in
// the work folder dir. It runs as the user who made it, only while that user
// is logged on (LogonType InteractiveToken, no stored password), without
// elevated rights. The text is what EncodeUTF16LE writes for
// `schtasks /Create /XML`, and CronFromTaskXML reads the time back from it.
func TaskXML(execPath, dir string, commands [][]string, cron string) (string, error) {
	sched, err := parseTaskSchedule(cron)
	if err != nil {
		return "", err
	}
	args, err := SchtasksArguments(execPath, commands)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(dir, "\r\n") {
		return "", ToError("can't schedule a job in a folder with a line break in its name")
	}
	start := ToSprintf("%sT%02d:%02d:00", SchtasksStartDate, sched.hour, sched.minute)
	var trigger string
	switch sched.kind {
	case "hourly":
		trigger = ToSprintf("<TimeTrigger><StartBoundary>%s</StartBoundary><Enabled>true</Enabled>"+
			"<Repetition><Interval>PT%dH</Interval></Repetition></TimeTrigger>", start, sched.interval)
	case "daily":
		trigger = ToSprintf("<CalendarTrigger><StartBoundary>%s</StartBoundary><Enabled>true</Enabled>"+
			"<ScheduleByDay><DaysInterval>1</DaysInterval></ScheduleByDay></CalendarTrigger>", start)
	case "weekly":
		trigger = ToSprintf("<CalendarTrigger><StartBoundary>%s</StartBoundary><Enabled>true</Enabled>"+
			"<ScheduleByWeek><DaysOfWeek><%s /></DaysOfWeek><WeeksInterval>1</WeeksInterval></ScheduleByWeek></CalendarTrigger>",
			start, schtasksDays[sched.weekday])
	default:
		trigger = ToSprintf("<CalendarTrigger><StartBoundary>%s</StartBoundary><Enabled>true</Enabled>"+
			"<ScheduleByMonth><DaysOfMonth><Day>%d</Day></DaysOfMonth>"+
			"<Months><January /><February /><March /><April /><May /><June /><July /><August /><September /><October /><November /><December /></Months>"+
			"</ScheduleByMonth></CalendarTrigger>", start, sched.day)
	}
	return `<?xml version="1.0" encoding="UTF-16"?>` + "\n" +
		`<Task version="1.2" xmlns="` + SchtasksXMLNamespace + `">` +
		`<RegistrationInfo><Description>` + xmlText(NameCLI+" scheduled job") + `</Description></RegistrationInfo>` +
		`<Triggers>` + trigger + `</Triggers>` +
		`<Principals><Principal id="Author"><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>` +
		`<Settings><MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>` +
		`<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries><StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>` +
		`<Enabled>true</Enabled><ExecutionTimeLimit>PT0S</ExecutionTimeLimit></Settings>` +
		`<Actions Context="Author"><Exec><Command>` + SchtasksShell + `</Command><Arguments>` + xmlText(args) +
		`</Arguments><WorkingDirectory>` + xmlText(dir) + `</WorkingDirectory></Exec></Actions></Task>`, nil
}

// EncodeUTF16LE is s as UTF-16 little endian with a byte order mark, the
// encoding `schtasks /Create /XML` requires of the file.
func EncodeUTF16LE(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, 0, 2+2*len(units))
	out = append(out, 0xFF, 0xFE)
	for _, u := range units {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}

// taskXML is the part of a task's XML (`schtasks /Query /XML`) that tells
// when it runs.
type taskXML struct {
	Calendar []struct {
		Start string    `xml:"StartBoundary"`
		Day   *struct{} `xml:"ScheduleByDay"`
		Week  *struct {
			Days struct {
				Names []struct {
					XMLName xml.Name
				} `xml:",any"`
			} `xml:"DaysOfWeek"`
		} `xml:"ScheduleByWeek"`
		Month *struct {
			Days struct {
				Day []string `xml:"Day"`
			} `xml:"DaysOfMonth"`
		} `xml:"ScheduleByMonth"`
		Repetition struct {
			Interval string `xml:"Interval"`
		} `xml:"Repetition"`
	} `xml:"Triggers>CalendarTrigger"`
	Time []struct {
		Start      string `xml:"StartBoundary"`
		Repetition struct {
			Interval string `xml:"Interval"`
		} `xml:"Repetition"`
	} `xml:"Triggers>TimeTrigger"`
}

var (
	taskStartRe    = regexp.MustCompile(`T(\d{2}):(\d{2})`)
	taskIntervalRe = regexp.MustCompile(`^PT(\d+)H$`)
)

// CronFromTaskXML is the cron expression of the schedule in a task's XML,
// the reverse of CronToSchtasks; false when the XML holds no schedule of
// those shapes.
func CronFromTaskXML(data []byte) (string, bool) {
	dec := xml.NewDecoder(strings.NewReader(string(data)))
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	var t taskXML
	if err := dec.Decode(&t); err != nil {
		return "", false
	}
	clock := func(start string) (hour, minute string, ok bool) {
		m := taskStartRe.FindStringSubmatch(start)
		if m == nil {
			return "", "", false
		}
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		return strconv.Itoa(h), strconv.Itoa(mi), true
	}
	hourly := func(start, interval string) (string, bool) {
		m := taskIntervalRe.FindStringSubmatch(interval)
		if m == nil {
			return "", false
		}
		_, minute, ok := clock(start)
		if !ok {
			return "", false
		}
		if m[1] == "1" {
			return minute + " * * * *", true
		}
		return minute + " */" + m[1] + " * * *", true
	}
	for _, tr := range t.Time {
		if cron, ok := hourly(tr.Start, tr.Repetition.Interval); ok {
			return cron, true
		}
	}
	for _, tr := range t.Calendar {
		if cron, ok := hourly(tr.Start, tr.Repetition.Interval); ok {
			return cron, true
		}
		hour, minute, ok := clock(tr.Start)
		if !ok {
			continue
		}
		switch {
		case tr.Week != nil && len(tr.Week.Days.Names) == 1:
			day := tr.Week.Days.Names[0].XMLName.Local
			for i, d := range schtasksDays {
				if strings.EqualFold(day, d) {
					return minute + " " + hour + " * * " + strconv.Itoa(i), true
				}
			}
		case tr.Month != nil && len(tr.Month.Days.Day) == 1:
			return minute + " " + hour + " " + tr.Month.Days.Day[0] + " * *", true
		case tr.Day != nil:
			return minute + " " + hour + " * * *", true
		}
	}
	return "", false
}

// schtasksUnderTest stops a test that got past the exec seam from running
// the real schtasks.exe (which would create tasks on the developer's own
// machine).
func schtasksUnderTest(name string) {
	if testing.Testing() && name == SchtasksBinary {
		panic("a test ran the real schtasks; stub core.ExecCommand")
	}
}
