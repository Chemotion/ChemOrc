package engine

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

func problemTexts(problems []HealthProblem) string {
	var texts []string
	for _, p := range problems {
		texts = append(texts, p.Text)
	}
	return strings.Join(texts, "\n")
}

func TestContainerProblems(t *testing.T) {
	now := time.Now()
	for name, tc := range map[string]struct {
		c     containerState
		phase string
		want  string
	}{
		"runs":                     {c: containerState{Service: "eln", Status: "running", Health: "healthy", Started: now}},
		"restarted long ago":       {c: containerState{Service: "eln", Status: "running", Restarts: 2, Started: now.Add(-3 * time.Hour)}},
		"restarted just now":       {c: containerState{Service: "eln", Status: "running", Restarts: 2, Started: now.Add(-5 * time.Minute)}, want: "eln stopped on its own and Docker restarted it (2 times so far, last 5 minutes ago)"},
		"restarts again and again": {c: containerState{Service: "converter", Status: "restarting", Restarts: 8, ExitCode: 3}, want: "converter stops again and again: Docker restarted it 8 times, the last exit code is 3: file conversion stops working"},
		"out of memory":            {c: containerState{Service: "spectra", Status: "running", OutOfMemory: true, Started: now}, want: "spectra ran out of memory"},
		"worker off":               {c: containerState{Service: "worker", Status: "exited"}, want: "worker is not running (exited): imports, exports"},
		"unhealthy":                {c: containerState{Service: "eln", Status: "running", Health: "unhealthy", Started: now}, want: "eln runs but doesn't answer its health check"},
		"unhealthy while it migrates": {c: containerState{Service: "eln", Status: "running", Health: "unhealthy", Started: now},
			phase: "migrating the database"},
		"dbupgrade done":   {c: containerState{Service: "dbupgrade", Status: "exited"}},
		"dbupgrade failed": {c: containerState{Service: "dbupgrade", Status: "exited", ExitCode: 2}, want: "failed with exit code 2"},
	} {
		got := problemTexts(containerProblems(tc.c, tc.phase, now))
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestJobProblems(t *testing.T) {
	if got := jobProblems(&JobQueue{Waiting: 3, WaitingSeconds: 60, Running: 1}); len(got) != 0 {
		t.Errorf("jobs that just wait are no problem: %v", got)
	}
	got := problemTexts(jobProblems(&JobQueue{Waiting: 3, WaitingSeconds: 2400, FailingCount: 4,
		Lost:    []JobInfo{{Name: "ExportCollectionsJob", Seconds: 7300}},
		Failing: []JobInfo{{Name: "ImportCollectionsJob", Attempts: 3, NextTrySeconds: 600, Error: "no space"}, {Name: "DiskUsageJob", Attempts: 1, NextTrySeconds: -5}}}))
	for _, want := range []string{
		"3 background jobs wait for the worker, the oldest for 40 minutes",
		"ExportCollectionsJob has been held for 2 hours",
		"ImportCollectionsJob failed 3 times; the next try is in 10 minutes. Last error: no space",
		"DiskUsageJob failed once; it is due again now",
		"2 background jobs fail as well",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}

// The error of a job can name a person or hold a password.
func TestJobErrorTextNamesNobody(t *testing.T) {
	got := jobErrorText(`Validation failed for "Jane Doe" <jane@example.org>: 'x' at https://u:hunter2@host.example.org`)
	for _, leak := range []string{"Jane", "jane@", "hunter2"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q shows %s", got, leak)
		}
	}
	if !strings.Contains(got, "Validation failed for") {
		t.Errorf("the message itself is gone: %q", got)
	}
}

func TestReadInstanceHealth(t *testing.T) {
	origExec, origDir, origFree, origPhase := core.ExecCommand, core.ExecCommandDir, core.FreeSpace, compose.StartupPhase
	t.Cleanup(func() {
		core.ExecCommand, core.ExecCommandDir, core.FreeSpace, compose.StartupPhase = origExec, origDir, origFree, origPhase
	})
	origConf := core.Conf
	core.Conf = core.NewSafeViper()
	core.Conf.Set("instances.testinst.name", "testinst-1234")
	t.Cleanup(func() { core.Conf = origConf })
	compose.StartupPhase = func(string, string) string { return "" }
	core.FreeSpace = func(string) (uint64, error) { return 500 << 30, nil }
	inspect := ""
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		if args[0] == "ps" {
			return []byte("eln\ta\nworker\tb\ndb\tc\ndbupgrade\td\neln\te\n"), nil
		}
		return []byte(inspect), nil
	}
	freeKB, asked := "900000000", 0
	core.ExecCommandDir = func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		asked++
		if strings.Contains(strings.Join(args, " "), " df ") {
			return []byte("Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/sda 1000000000 1 " + freeKB + " 1% /var/lib/postgresql/data\n"), nil
		}
		return []byte(`{"waiting":0,"waitingSeconds":0,"running":1,"lost":[],"failingCount":0,"failing":[]}`), nil
	}
	const start = "2026-01-01T10:00:00.5Z"
	rows := func(worker string) string {
		return "eln|False|running|healthy|false|0|0|" + start + "\nworker|False|" + worker + "||false|1|0|" + start +
			"\ndb|False|running||false|0|0|" + start + "\ndbupgrade|False|exited||false|0|0|" + start +
			"\neln|True|exited||true|137|0|" + start + "\n" // a one-off command
	}

	inspect = rows("running")
	h, err := ReadInstanceHealth("testinst")
	if err != nil || !h.Up || h.Running != 3 || h.Services != 3 || len(h.Problems) != 0 || h.Jobs == nil || h.Jobs.Running != 1 {
		t.Errorf("all well: %+v, %v", h, err)
	}

	inspect, freeKB = rows("exited"), "2097152"
	h, err = ReadInstanceHealth("testinst")
	got := problemTexts(h.Problems)
	if err != nil || h.Running != 2 || h.Services != 3 || !strings.Contains(got, "worker is not running") ||
		!strings.Contains(got, "Only 2.0 GiB of disk space left where Docker keeps the database") {
		t.Errorf("worker off, disk low: %+v, %v", h, err)
	}

	// an instance that is off: nothing runs in it
	inspect, asked = strings.ReplaceAll(rows("exited"), "running", "exited"), 0
	h, err = ReadInstanceHealth("testinst")
	if err != nil || h.Up || h.Jobs != nil || len(h.Problems) != 0 || asked != 0 {
		t.Errorf("off: %+v, %v, %d commands in it", h, err, asked)
	}
}
