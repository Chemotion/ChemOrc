package core

import (
	"errors"
	"runtime"
	"strings"
	"testing"
)

func cronLine(dir, args string) string {
	return "cd " + ShellQuoteArg(dir) + " && CHEMORC_INVOKED_BY=cron '/opt/chemOrc' " + args
}

// A clean uninstall leaves no job of its work folder in the crontab: every
// managed block that runs in the folder goes, with its header, whatever its
// type; other folders' blocks and the user's own lines stay.
func TestDropCronBlocksRunningIn(t *testing.T) {
	here, there := "/srv/chem orc/site", "/srv/other"
	content := "# my own job\n0 5 * * 1 tar -zcf /var/backups/home.tgz /home/\n" +
		BuildCronBlock("main-1", "SNAPSHOT", "0 2 * * *", cronLine(here, "'instance' 'backup' 'snapshot'")) +
		BuildCronBlock("a2e9363d", "INSTALLATION", "12 1 * * *", cronLine(here, "'system' 'maintain' 'check-installation' '-q'")) +
		BuildCronBlock("other-1", "SNAPSHOT", "0 3 * * *", cronLine(there, "'instance' 'backup' 'snapshot'")) +
		"# trailing user line\n"
	got, removed := dropCronBlocksRunningIn(content, here)
	if removed != 2 {
		t.Errorf("removed %d blocks, want 2", removed)
	}
	if strings.Contains(got, here) || strings.Contains(got, "main-1") || strings.Contains(got, "a2e9363d") {
		t.Errorf("a block of %s is left:\n%s", here, got)
	}
	for _, keep := range []string{"# my own job", "tar -zcf", "other-1", there, "# trailing user line"} {
		if !strings.Contains(got, keep) {
			t.Errorf("%q was removed too:\n%s", keep, got)
		}
	}
	if strings.Count(got, "# CHEMORC MANAGED") != 1 {
		t.Errorf("headers of removed blocks are left:\n%s", got)
	}
	if again, n := dropCronBlocksRunningIn(got, here); n != 0 || again != got {
		t.Errorf("a second pass changed something (%d)", n)
	}
}

// Removing an instance removes its backup jobs and only those.
func TestRemoveInstanceCronJobs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no cron on Windows")
	}
	cron := BuildCronBlock("main-1", "SNAPSHOT", "0 2 * * *", cronLine("/w", "a")) +
		BuildCronBlock("main-1", "ARCHIVE", "0 4 * * *", cronLine("/w", "b")) +
		BuildCronBlock("main-1", "PRUNE", "0 5 * * *", cronLine("/w", "d")) +
		BuildCronBlock("main-10", "SNAPSHOT", "0 2 * * *", cronLine("/w", "c"))
	writes := 0
	defer SetCrontabMocksForTest(
		func() (string, error) { return cron, nil },
		func(c string) error { cron = c; writes++; return nil },
	)()
	if err := RemoveInstanceCronJobs("main-1"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cron, "FOR main-1\n") || !strings.Contains(cron, "FOR main-10") {
		t.Errorf("after removing main-1:\n%s", cron)
	}
	if err := RemoveInstanceCronJobs("main-1"); err != nil || writes != 1 {
		t.Errorf("nothing left to remove must not write the crontab (writes %d, %v)", writes, err)
	}
}

// A block without its END line (a hand-edited crontab) never takes the
// user's lines with it: only chemOrc's own lines go (its header, the BEGIN
// line, the job that runs chemOrc in this folder).
func TestUpdateCrontabContentWithoutEndKeepsUserLines(t *testing.T) {
	dir := "/srv/site"
	block := BuildCronBlock("main-1", "SNAPSHOT", "0 2 * * *", cronLine(dir, "'instance' 'backup' 'snapshot'"))
	whole := block
	block = strings.TrimSuffix(block, "# END CHEMORC SNAPSHOT FOR main-1\n")
	for _, tc := range []struct{ name, tail string }{
		{"user job right after the job", "0 5 * * 1 tar -zcf /var/backups/home.tgz /home/\n# trailing user line\n"},
		{"nothing after", ""},
		{"a second, whole block later", "0 5 * * 1 tar -zcf /var/backups/home.tgz /home/\n# trailing user line\n" + whole},
	} {
		for _, replacement := range []string{"", BuildCronBlock("main-1", "SNAPSHOT", "0 4 * * *", cronLine(dir, "'instance' 'backup' 'snapshot'"))} {
			content := "# my own job\n0 1 * * * /usr/bin/true\n" + block + tc.tail
			got := UpdateCrontabContent(content, "main-1", "SNAPSHOT", replacement, dir)
			for _, keep := range []string{"# my own job", "/usr/bin/true"} {
				if !strings.Contains(got, keep) {
					t.Errorf("%s: %q was lost:\n%s", tc.name, keep, got)
				}
			}
			if tc.tail != "" && (!strings.Contains(got, "tar -zcf") || !strings.Contains(got, "# trailing user line")) {
				t.Errorf("%s: user lines after the block were lost:\n%s", tc.name, got)
			}
			if replacement == "" && (strings.Contains(got, "CHEMORC") || strings.Contains(got, "/opt/chemOrc")) {
				t.Errorf("%s: chemOrc's own lines are left:\n%s", tc.name, got)
			}
			if replacement != "" && (strings.Count(got, "BEGIN CHEMORC") != 1 || strings.Count(got, "/opt/chemOrc") != 1) {
				t.Errorf("%s: the block is not there exactly once:\n%s", tc.name, got)
			}
		}
	}
}

func TestCronSetRefusesLineBreaks(t *testing.T) {
	restore := SetCrontabMocksForTest(func() (string, error) { return "", nil }, func(string) error {
		t.Fatal("crontab written")
		return nil
	})
	defer restore()
	for _, spec := range []*ScheduledJob{
		{Cron: "0 2 * * *", Dir: "/a\nb", Args: []string{"x"}},
		{Cron: "0 2 * * *", Dir: "/a", Args: []string{"x\n* * * * * evil"}},
		{Cron: "0 2 * * *", Dir: "/a"}, // no arguments
	} {
		if err := (crontabScheduler{}).Set("main", "SNAPSHOT", spec); err == nil {
			t.Errorf("job %+v accepted", spec)
		}
	}
}

// cron's own PATH lacks the folder of docker on some machines (Docker Desktop
// puts it into /usr/local/bin): the job adds it, after cron's.
func TestCronJobAddsTheFolderOfDocker(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no cron on Windows")
	}
	orig := cronLookPath
	t.Cleanup(func() { cronLookPath = orig })
	for _, tc := range []struct{ found, want string }{
		{"/usr/bin/docker", ""},
		{"/bin/docker", ""},
		{"", ""},
		{"docker", ""},
		{"/usr/local/bin/docker", `export PATH="$PATH":'/usr/local/bin' && `},
		{"/Users/a b/50%/docker", `export PATH="$PATH":'/Users/a b/50\%' && `},
	} {
		cronLookPath = func(string) (string, error) {
			if tc.found == "" {
				return "", errors.New("not found")
			}
			return tc.found, nil
		}
		written := ""
		restore := SetCrontabMocksForTest(func() (string, error) { return "", nil }, func(c string) error { written = c; return nil })
		err := (crontabScheduler{}).Set("main", "SNAPSHOT", &ScheduledJob{Cron: "0 2 * * *", Dir: "/srv/site", Args: []string{"x", "y"}})
		restore()
		if err != nil {
			t.Fatal(err)
		}
		if want := "0 2 * * * cd '/srv/site' && " + tc.want + "CHEMORC_INVOKED_BY=cron "; !strings.Contains(written, want) {
			t.Errorf("docker at %q:\n%s\nlacks %s", tc.found, written, want)
		}
		if left, n := dropCronBlocksRunningIn(written, "/srv/site"); n != 1 || strings.Contains(left, "CHEMORC") {
			t.Errorf("docker at %q: the job is not recognised as the folder's own (%d):\n%s", tc.found, n, left)
		}
	}
}
