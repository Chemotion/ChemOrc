package core

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

// fakeSchtasks stands in for schtasks.exe behind ExecCommand: it keeps the
// tasks /Create makes (and the XML file each was given, read during the call
// as the real one does) and lists them like `/Query /FO CSV /NH`; `/Query
// /XML` answers with the XML the task was made from (or xml[name]). Every
// call is recorded.
type fakeSchtasks struct {
	calls   [][]string
	tasks   map[string][]string // task name -> its /Create arguments
	created map[string]string   // task name -> its XML, decoded
	xml     map[string]string
	files   []string // the XML files /Create was given
}

func decodeUTF16(t *testing.T, b []byte) string {
	t.Helper()
	if len(b) < 2 || b[0] != 0xFF || b[1] != 0xFE || len(b)%2 != 0 {
		t.Fatalf("not UTF-16 LE with a byte order mark: % x", b[:min(len(b), 4)])
	}
	units := make([]uint16, 0, len(b)/2)
	for i := 2; i < len(b); i += 2 {
		units = append(units, uint16(b[i])|uint16(b[i+1])<<8)
	}
	return string(utf16.Decode(units))
}

func useFakeSchtasks(t *testing.T) *fakeSchtasks {
	t.Helper()
	f := &fakeSchtasks{tasks: map[string][]string{}, created: map[string]string{}, xml: map[string]string{}}
	orig := ExecCommand
	ExecCommand = func(_ io.Reader, name string, args ...string) ([]byte, error) {
		if name != SchtasksBinary {
			t.Fatalf("ran %s, want %s", name, SchtasksBinary)
		}
		f.calls = append(f.calls, args)
		switch args[0] {
		case "/Create":
			task := args[slices.Index(args, "/TN")+1]
			file := args[slices.Index(args, "/XML")+1]
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("the XML file of %s: %v", task, err)
			}
			f.files = append(f.files, file)
			f.tasks[task] = args
			f.created[task] = decodeUTF16(t, raw)
		case "/Delete":
			task := args[slices.Index(args, "/TN")+1]
			delete(f.tasks, task)
			delete(f.created, task)
		case "/Query":
			if slices.Contains(args, "/XML") {
				task := args[slices.Index(args, "/TN")+1]
				if doc, ok := f.xml[task]; ok {
					return []byte(doc), nil
				}
				return []byte(f.created[task]), nil
			}
			var out strings.Builder
			out.WriteString("\"\\Microsoft\\Windows\\Defrag\\ScheduledDefrag\",\"N/A\",\"Ready\"\r\n")
			for name := range f.tasks {
				fmt.Fprintf(&out, "\"%s\",\"2026-12-10 02:00:00\",\"Ready\"\r\n", name)
			}
			return []byte(out.String()), nil
		}
		return nil, nil
	}
	t.Cleanup(func() { ExecCommand = orig })
	restore := SetSchedulerForTest(NewSchtasksScheduler())
	t.Cleanup(restore)
	return f
}

func (f *fakeSchtasks) names() []string {
	var names []string
	for name := range f.tasks {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func TestParseTaskScheduleAndTheXMLRoundTrip(t *testing.T) {
	for _, cron := range []string{
		"0 * * * *", "30 * * * *", "45 */6 * * *", "0 2 * * *", "7 1 * * *",
		"0 3 * * 0", "0 2 * * 6", "0 2 1 * *", "0 4 28 * *", "59 23 31 * *",
	} {
		doc, err := TaskXML(`C:\x\chemOrc.exe`, `C:\w`, []string{"a"}, cron)
		if err != nil {
			t.Errorf("%q: %v", cron, err)
			continue
		}
		if got, ok := CronFromTaskXML([]byte(doc)); !ok || got != cron {
			t.Errorf("%q came back as %q (%v)", cron, got, ok)
		}
	}
	// 7 is Sunday too: it reads back as 0
	doc, _ := TaskXML(`C:\x.exe`, `C:\w`, []string{"a"}, "0 4 * * 7")
	if got, _ := CronFromTaskXML([]byte(doc)); got != "0 4 * * 0" {
		t.Errorf("weekday 7 came back as %q", got)
	}
	for _, bad := range []string{"", "* * * *", "*/5 * * * *", "0,30 2 * * *", "0 2,14 * * *", "0 2 * 6 *", "0 2 1 * 1", "0 24 * * *", "0 2 32 * *", "0 2 * * 8", "0 */0 * * *", "0 1-5 * * *"} {
		if doc, err := TaskXML(`C:\x.exe`, `C:\w`, []string{"a"}, bad); err == nil {
			t.Errorf("%q was accepted: %s", bad, doc)
		}
	}
}

// The schedule periods the CLI and the dashboard offer all run on Windows.
func TestEverySchedulePeriodRunsOnTheTaskScheduler(t *testing.T) {
	for job, periods := range SchedulePeriods {
		for period, cron := range periods {
			if _, err := parseTaskSchedule(cron); err != nil {
				t.Errorf("%s %s (%s): %v", job, period, cron, err)
			}
		}
	}
}

func TestCronFromTaskXMLReadsWhatTheTaskSchedulerReturns(t *testing.T) {
	wrap := func(trigger string) []byte {
		return []byte(`<?xml version="1.0" encoding="UTF-16"?><Task xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task"><Triggers>` + trigger + `</Triggers></Task>`)
	}
	for want, trigger := range map[string]string{
		"0 2 * * *":    `<CalendarTrigger><StartBoundary>2026-12-10T02:00:00</StartBoundary><ScheduleByDay><DaysInterval>1</DaysInterval></ScheduleByDay></CalendarTrigger>`,
		"0 3 * * 0":    `<CalendarTrigger><StartBoundary>2026-12-13T03:00:00</StartBoundary><ScheduleByWeek><WeeksInterval>1</WeeksInterval><DaysOfWeek><Sunday /></DaysOfWeek></ScheduleByWeek></CalendarTrigger>`,
		"0 4 1 * *":    `<CalendarTrigger><StartBoundary>2026-12-10T04:00:00</StartBoundary><ScheduleByMonth><DaysOfMonth><Day>1</Day></DaysOfMonth><Months><January /></Months></ScheduleByMonth></CalendarTrigger>`,
		"30 * * * *":   `<TimeTrigger><StartBoundary>2026-12-10T00:30:00</StartBoundary><Repetition><Interval>PT1H</Interval></Repetition></TimeTrigger>`,
		"45 */6 * * *": `<CalendarTrigger><StartBoundary>2026-12-10T00:45:00</StartBoundary><Repetition><Interval>PT6H</Interval></Repetition><ScheduleByDay><DaysInterval>1</DaysInterval></ScheduleByDay></CalendarTrigger>`,
	} {
		if got, ok := CronFromTaskXML(wrap(trigger)); !ok || got != want {
			t.Errorf("got %q (%v), want %q", got, ok, want)
		}
	}
	if got, ok := CronFromTaskXML([]byte("not xml")); ok {
		t.Errorf("read %q from garbage", got)
	}
}

func TestTaskXMLRunsChemOrcItselfAndLoggedOnOnly(t *testing.T) {
	doc, err := TaskXML(`C:\Program Files\chem & orc\chemOrc.exe`, `C:\Users\Ana Sol\50% & more`,
		[]string{"instance", "backup", "prune", "-q", "--name", "my inst"}, "0 4 * * 0")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<LogonType>InteractiveToken</LogonType>",
		"<RunLevel>LeastPrivilege</RunLevel>",
		`<Command>C:\Program Files\chem &amp; orc\chemOrc.exe</Command>`,
		`<Arguments>--scheduled &#34;instance&#34; &#34;backup&#34; &#34;prune&#34; &#34;-q&#34; &#34;--name&#34; &#34;my inst&#34;</Arguments>`,
		`<WorkingDirectory>C:\Users\Ana Sol\50% &amp; more</WorkingDirectory>`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the task XML lacks %s:\n%s", want, doc)
		}
	}
	for _, bad := range []string{"<Password", "<UserId", "HighestAvailable", "cmd.exe"} {
		if strings.Contains(doc, bad) {
			t.Errorf("the task XML has %s: it must run chemOrc as the logged-on user, no shell, no password, no elevation", bad)
		}
	}
}

func TestTaskXMLRefusesWhatTheTaskSchedulerWouldMisread(t *testing.T) {
	const exe, dir = `C:\x.exe`, `C:\w`
	for name, tc := range map[string]struct {
		exe, dir string
		args     []string
	}{
		"no command":               {exe, dir, nil},
		"empty argument":           {exe, dir, []string{""}},
		"quote in an argument":     {exe, dir, []string{`a"b`}},
		"line break in argument":   {exe, dir, []string{"a\nb"}},
		"backslash before a quote": {exe, dir, []string{`C:\a\`}},
		"variable in an argument":  {exe, dir, []string{"%TEMP%"}},
		"variable over arguments":  {exe, dir, []string{"50%", "60%"}},
		"variable in the program":  {`C:\%TEMP%\x.exe`, dir, []string{"a"}},
		"variable in the folder":   {exe, `C:\%TEMP%`, []string{"a"}},
		"line break in the folder": {exe, "C:\\a\nb", []string{"a"}},
	} {
		if doc, err := TaskXML(tc.exe, tc.dir, tc.args, "0 4 * * 0"); err == nil {
			t.Errorf("%s: accepted:\n%s", name, doc)
		}
	}
}

func TestEncodeUTF16LE(t *testing.T) {
	got := EncodeUTF16LE("a\u00e9\U0001F600")
	want := []byte{0xFF, 0xFE, 'a', 0, 0xE9, 0, 0x3D, 0xD8, 0x00, 0xDE}
	if !slices.Equal(got, want) {
		t.Errorf("% x, want % x", got, want)
	}
}

// /TR is limited to 261 characters; a real path and
// a command exceed it, so a task is made from an XML file whatever its length.
func TestSchtasksSchedulerHandlesACommandLongerThanTRAllows(t *testing.T) {
	coreTestFixture(t)
	f := useFakeSchtasks(t)
	long := `C:\Users\Dr. Annabelle Hargreaves-Whittington\Documents\Chemotion Research Group\Electronic Lab Notebook\Installation of the Institute for Organic Chemistry\Production Installation of the Year 2026, Second Floor`
	job := []string{"instance", "backup", "prune", "-q", "--name", "organic-chemistry-institute-main", "--type", "archive", "--force"}
	if len(long)+len(scheduledExecutable())+len(strings.Join(job, " ")) <= 261 {
		t.Fatal("the test command is not long enough to matter")
	}
	if err := Sched.Set("organic-chemistry-institute-main", "PRUNE", &ScheduledJob{Cron: "0 4 * * 0", Dir: long, Args: job}); err != nil {
		t.Fatal(err)
	}
	for name, create := range f.tasks {
		if slices.Contains(create, "/TR") {
			t.Errorf("%s made with /TR: %v", name, create)
		}
		for _, a := range create {
			if len(a) > 261 {
				t.Errorf("an argument of /Create is %d characters: %s", len(a), a)
			}
		}
		doc := f.created[name]
		if !strings.Contains(doc, long) || !strings.Contains(doc, "&#34;--type&#34; &#34;archive&#34;") {
			t.Errorf("the XML lost part of the long command:\n%s", doc)
		}
	}
	if len(f.tasks) != 1 {
		t.Errorf("tasks = %v", f.names())
	}
}

func TestSchtasksSchedulerSetGetRemove(t *testing.T) {
	coreTestFixture(t)
	seed, id, _ := NewInstallationKey()
	if err := SetInstallation(seed, nil); err != nil {
		t.Fatal(err)
	}
	f := useFakeSchtasks(t)
	folder := `\chemOrc\` + id
	dir := t.TempDir()

	if err := Sched.Set("main-1", "SNAPSHOT", &ScheduledJob{Cron: "0 2 * * *", Dir: dir, Args: []string{"instance", "backup", "snapshot", "-q", "-i", "main"}}); err != nil {
		t.Fatal(err)
	}
	if err := Sched.Set("main-1", "PRUNE", &ScheduledJob{Cron: "0 4 * * 0", Dir: dir, Args: []string{"x", "y"}}); err != nil {
		t.Fatal(err)
	}
	if err := Sched.Set("other-1", "SNAPSHOT", &ScheduledJob{Cron: "0 2 * * *", Dir: dir, Args: []string{"z"}}); err != nil {
		t.Fatal(err)
	}
	if want := []string{folder + `\PRUNE.main-1`, folder + `\SNAPSHOT.main-1`, folder + `\SNAPSHOT.other-1`}; !slices.Equal(f.names(), want) {
		t.Fatalf("tasks = %v, want %v", f.names(), want)
	}
	create := f.tasks[folder+`\SNAPSHOT.main-1`]
	if create[0] != "/Create" || !slices.Contains(create, "/F") || slices.Contains(create, "/RU") {
		t.Errorf("not /Create /F as the logged-on user: %v", create)
	}
	if doc := f.created[folder+`\SNAPSHOT.main-1`]; !strings.Contains(doc, `&#34;instance&#34; &#34;backup&#34; &#34;snapshot&#34; &#34;-q&#34; &#34;-i&#34; &#34;main&#34;`) {
		t.Errorf("task XML:\n%s", doc)
	}
	// the temporary XML files are gone again
	for _, file := range f.files {
		if _, err := os.Stat(file); err == nil {
			t.Errorf("the temporary file %s was left", file)
		}
	}

	// a job that is found, and its time, read back from the XML it was made from
	if cron, found, err := Sched.Get("main-1", "PRUNE"); err != nil || !found || cron != "0 4 * * 0" {
		t.Errorf("Get = %q, %v, %v", cron, found, err)
	}
	if _, found, _ := Sched.Get("main-1", "ARCHIVE"); found {
		t.Error("an ARCHIVE task was found")
	}

	// turning a job off deletes its task, and only that one
	if err := Sched.Set("main-1", "PRUNE", nil); err != nil {
		t.Fatal(err)
	}
	if want := []string{folder + `\SNAPSHOT.main-1`, folder + `\SNAPSHOT.other-1`}; !slices.Equal(f.names(), want) {
		t.Errorf("tasks after turning PRUNE off = %v", f.names())
	}
	// turning off a job that isn't there runs no delete
	before := len(f.calls)
	if err := Sched.Set("main-1", "ARCHIVE", nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.calls[before:] {
		if c[0] == "/Delete" {
			t.Errorf("deleted a task that was not there: %v", c)
		}
	}

	// an instance's jobs go with it, another's stay
	if err := Sched.RemoveOwner("main-1"); err != nil {
		t.Fatal(err)
	}
	if want := []string{folder + `\SNAPSHOT.other-1`}; !slices.Equal(f.names(), want) {
		t.Errorf("tasks after RemoveOwner = %v", f.names())
	}

	// a clean uninstall: the whole folder, and nothing outside it
	f.tasks[`\Other\Thing`] = nil
	if n, err := Sched.RemoveFolder(dir); err != nil || n != 1 {
		t.Errorf("RemoveFolder = %d, %v", n, err)
	}
	if want := []string{`\Other\Thing`}; !slices.Equal(f.names(), want) {
		t.Errorf("tasks after RemoveFolder = %v", f.names())
	}
	for _, c := range f.calls {
		if c[0] == "/Delete" && !strings.HasPrefix(c[slices.Index(c, "/TN")+1], folder+`\`) {
			t.Errorf("deleted a task outside the folder: %v", c)
		}
	}
}

func TestSchtasksSchedulerRefusesATimeItCannotRun(t *testing.T) {
	coreTestFixture(t)
	f := useFakeSchtasks(t)
	err := Sched.Set("main-1", "SNAPSHOT", &ScheduledJob{Cron: "*/5 * * * *", Dir: t.TempDir(), Args: []string{"x"}})
	if err == nil || len(f.tasks) != 0 {
		t.Errorf("a schedule the Task Scheduler can't run was made: %v %v", err, f.tasks)
	}
}

func TestSchtasksFolderWithoutAKey(t *testing.T) {
	coreTestFixture(t)
	useFakeSchtasks(t)
	if got, want := schtasksFolder(), `\chemOrc\`+SchtasksUnkeyedFolder; got != want {
		t.Errorf("folder = %s, want %s", got, want)
	}
}

// Under test the real schtasks must never run: an unstubbed call panics.
func TestRealSchtasksPanicsUnderTest(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("the real schtasks ran under test")
		}
	}()
	_, _ = ExecCommand(nil, SchtasksBinary, "/Query")
}

func TestRemoveCronJobsInFolderUsesTheScheduler(t *testing.T) {
	coreTestFixture(t)
	f := useFakeSchtasks(t)
	if n, err := RemoveCronJobsInFolder(t.TempDir()); err != nil || n != 0 || len(f.calls) == 0 {
		t.Errorf("RemoveCronJobsInFolder = %d, %v, calls %v", n, err, f.calls)
	}
}

// Tasks made while the installation had another id are still its own: found,
// replaced instead of doubled, turned off and removed. Another installation's
// and those of the shared folder without an id are not touched.
func TestSchtasksOfAPreviousID(t *testing.T) {
	coreTestFixture(t)
	oldSeed, oldID, _ := NewInstallationKey()
	if err := SetInstallation(oldSeed, nil); err != nil {
		t.Fatal(err)
	}
	f := useFakeSchtasks(t)
	dir := t.TempDir()
	job := func(cron string) *ScheduledJob {
		return &ScheduledJob{Cron: cron, Dir: dir, Args: []string{"x"}}
	}
	for _, kind := range []string{"SNAPSHOT", "PRUNE", "ARCHIVE"} {
		if err := Sched.Set("main-1", kind, job("0 2 * * *")); err != nil {
			t.Fatal(err)
		}
	}
	others := []string{`\chemOrc\` + SchtasksUnkeyedFolder + `\SNAPSHOT.main-1`, `\chemOrc\ffffffff\SNAPSHOT.main-1`}
	for _, other := range others {
		f.tasks[other] = nil
	}
	seed, id, _ := NewInstallationKey()
	if err := SetInstallation(seed, []string{oldID}); err != nil {
		t.Fatal(err)
	}
	was, is := `\chemOrc\`+oldID, `\chemOrc\`+id

	if cron, found, err := Sched.Get("main-1", "SNAPSHOT"); err != nil || !found || cron != "0 2 * * *" {
		t.Errorf("Get = %q, %v, %v", cron, found, err)
	}
	if err := Sched.Set("main-1", "SNAPSHOT", job("0 3 * * *")); err != nil {
		t.Fatal(err)
	}
	if err := Sched.Set("main-1", "PRUNE", nil); err != nil {
		t.Fatal(err)
	}
	want := append([]string{is + `\SNAPSHOT.main-1`, was + `\ARCHIVE.main-1`}, others...)
	slices.Sort(want)
	if got := f.names(); !slices.Equal(got, want) {
		t.Errorf("after changing one and turning one off:\n%v\nwant\n%v", got, want)
	}
	if err := Sched.RemoveOwner("main-1"); err != nil {
		t.Fatal(err)
	}
	slices.Sort(others)
	if got := f.names(); !slices.Equal(got, others) {
		t.Errorf("after RemoveOwner %v, want %v", got, others)
	}
}
