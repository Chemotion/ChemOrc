package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// orderedPrompter answers each question with the next answer: an option by
// how it starts, a yes or no, a text. A question without an answer left, or
// an option that is not offered, fails the test.
type orderedPrompter struct {
	t       *testing.T
	answers []string
	asked   []string
}

func (p *orderedPrompter) next(question string) string {
	p.t.Helper()
	p.asked = append(p.asked, question)
	if len(p.asked) > len(p.answers) {
		p.t.Fatalf("a question too many: %s", question)
	}
	return p.answers[len(p.asked)-1]
}

func (p *orderedPrompter) Select(msg string, options []string) (string, error) {
	want := p.next(msg)
	for _, o := range options {
		if strings.HasPrefix(o, want) {
			return o, nil
		}
	}
	p.t.Fatalf("%s: no option starts with %q: %v", msg, want, options)
	return "", nil
}

func (p *orderedPrompter) MultiSelect(msg string, _ []string, _ []bool) ([]int, error) {
	p.t.Fatalf("not expected: %s", msg)
	return nil, nil
}

func (p *orderedPrompter) String(msg string, validate func(string) error, _ ...string) (string, error) {
	answer := p.next(msg)
	if validate != nil {
		if err := validate(answer); err != nil {
			return "", err
		}
	}
	return answer, nil
}

func (p *orderedPrompter) Confirm(msg string, _ bool) (bool, error) {
	return p.next(msg) == "yes", nil
}

func (p *orderedPrompter) Password(msg string) (string, error) { return p.next(msg), nil }

// inOrder makes the prompter give these answers, and checks at the end
// that all were asked for.
func inOrder(t *testing.T, answers ...string) *orderedPrompter {
	t.Helper()
	p := &orderedPrompter{t: t, answers: answers}
	prompter = p
	return p
}

func (p *orderedPrompter) done() {
	p.t.Helper()
	if len(p.asked) != len(p.answers) {
		p.t.Errorf("asked %q for the answers %q", p.asked, p.answers)
	}
}

// The schedule editor changes one thing after the other and saves them
// together; a snapshot that is turned off takes its reading-through with it.
func TestTheScheduleEditor(t *testing.T) {
	archSetup(t)
	crontab := ""
	defer core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil })()

	p := inOrder(t, "snapshot:", "daily", "snapshot verify:", "archive:", "weekly", "keep-days:", "9", "done")
	out, err := runArch(t, false, "instance", "backup", "schedule", "-n", "testinst")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	p.done()
	sched, _ := backup.GetBackupSchedule("testinst")
	if !sched.SnapshotEnabled || !sched.SnapshotVerify || !sched.ArchiveEnabled || backup.RetentionOf("testinst").KeepDays != 9 {
		t.Errorf("schedule %+v, retention %+v", sched, backup.RetentionOf("testinst"))
	}
	if !strings.Contains(crontab, "'--verify'") || !strings.Contains(out, "each snapshot verified") {
		t.Errorf("the crontab:\n%s\nsaid:\n%s", crontab, out)
	}

	p = inOrder(t, "snapshot:", "disabled", "retention defaults", "done")
	if out, err := runArch(t, false, "instance", "backup", "schedule", "-n", "testinst"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	p.done()
	sched, _ = backup.GetBackupSchedule("testinst")
	if sched.SnapshotEnabled || sched.SnapshotVerify || !sched.ArchiveEnabled || backup.RetentionOf("testinst") != backup.DefaultRetention() {
		t.Errorf("schedule %+v, retention %+v", sched, backup.RetentionOf("testinst"))
	}
	if strings.Contains(crontab, "'--verify'") {
		t.Errorf("the crontab still has the snapshot:\n%s", crontab)
	}
}

// localArchives gives testinst archives on this computer: one of today and
// two of the same old month, of which a prune forgets the older.
func localArchives(t *testing.T, f *archStorage) (forgotten string) {
	t.Helper()
	repo := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceArchiveFolder)
	if err := core.MkdirAllDefault(repo); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(repo, "config"), []byte("x")); err != nil {
		t.Fatal(err)
	}
	coretest.SetArchivePassword(t, "testinst-12345", "local-pass")
	f.password = "local-pass"
	var list []map[string]any
	for id, at := range map[string]time.Time{newArchive: time.Now().Add(-time.Hour), keptOld: time.Date(2016, 6, 15, 12, 0, 0, 0, time.UTC), oldArchive: time.Date(2016, 6, 14, 12, 0, 0, 0, time.UTC)} {
		list = append(list, map[string]any{"id": id, "time": at.UTC().Format(time.RFC3339), "paths": []string{"/data"}, "hostname": core.ArchiveHostPrefix + "testinst-12345"})
	}
	b, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	f.snapshots = string(b)
	return oldArchive
}

// A prune of the archives here lists them, asks, and forgets what is past
// the retention; a no, or quiet mode without --force, forgets nothing.
func TestPruneTheArchivesHere(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	old := localArchives(t, f)
	forgot := func() bool {
		calls := strings.Join(f.calls, "\n")
		f.calls = nil
		return strings.Contains(calls, " forget ")
	}
	args := []string{"instance", "backup", "prune", "-n", "testinst"}

	p := inOrder(t, "Prune old restic archives", "no")
	out, err := runArch(t, false, args...)
	p.done()
	if err != nil || !lineHas(out, old, "PRUNE") || !lineHas(out, newArchive, "KEEP") || !strings.Contains(out, "aborted") || forgot() {
		t.Errorf("a no: %v\n%s", err, out)
	}
	if _, err := runArch(t, true, append(args, "--type", "archive")...); err == nil || !strings.Contains(err.Error(), "--force") || forgot() {
		t.Errorf("quiet without --force: %v", err)
	}
	p = inOrder(t, "yes")
	if out, err := runArch(t, false, append(args, "--type", "archive")...); err != nil || !strings.Contains(out, "completed successfully") || !forgot() {
		t.Errorf("a yes: %v\n%s", err, out)
	}
	p.done()
	// all the instances at once are refused before anything is asked
	if _, err := runArch(t, false, "instance", "backup", "prune", "--all-instances", "--type", "archive"); err == nil || !strings.Contains(err.Error(), "use --name") || forgot() {
		t.Errorf("all instances: %v", err)
	}
}

// Without its arguments, `services version` offers the images the matrix
// allows, and asks before it takes one the matrix does not know.
func TestTheServiceIsPicked(t *testing.T) {
	const other = "other/ketcher:1"
	for _, c := range []struct {
		name    string
		answers []string
		image   string
		refusal string
	}{
		{"an allowed one", []string{"ketchersvc", "complat/chemotion:ketchersvc-4.0.3"}, "complat/chemotion:ketchersvc-4.0.3", ""},
		{"another one", []string{"ketchersvc", "another image", other, "yes"}, other, ""},
		{"another one, refused", []string{"ketchersvc", "another image", other, "no"}, "", "is not in the service matrix"},
	} {
		t.Run(c.name, func(t *testing.T) {
			archSetup(t)
			servicesMatrixFixture(t)
			p := inOrder(t, c.answers...)
			_, err := runArch(t, false, "instance", "settings", "services", "version", "-n", "testinst")
			p.done()
			if (c.refusal == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.refusal)) {
				t.Errorf("error %v, want %q", err, c.refusal)
			}
			if m, _ := core.ServiceModels("testinst"); m["ketchersvc"].Image != c.image {
				t.Errorf("runs %q, want %q", m["ketchersvc"].Image, c.image)
			}
		})
	}
	archSetup(t)
	servicesMatrixFixture(t)
	if _, err := runArch(t, false, "instance", "settings", "services", "rollback", "-n", "testinst"); err == nil || !strings.Contains(err.Error(), "has an image to go back to") {
		t.Errorf("a rollback with nothing to go back to: %v", err)
	}
	if err := runServices(t, "rollback", "nosuch"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("an unknown service: %v", err)
	}
}

// The questions of `users update` and `users create`: what is changed is
// sent in one call, and what is left alone is not sent.
func TestTheQuestionsAboutAUser(t *testing.T) {
	archSetup(t)
	testRunningState = true
	defer resetCommandFlagsRecursively(rootCmd)
	k := &keyRails{}
	k.install(t, "["+keyTestJane+"]")
	p := inOrder(t, "yes", "Janet", "no", "no", "yes", "New-secret-1")
	if out, err := runUsers(t, "update", "--user", "JD"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	p.done()
	calls := k.calls()
	last := calls[len(calls)-1]
	if !strings.Contains(last, "Janet") || !strings.Contains(last, "New-secret-1") || strings.Contains(last, "last_name") || strings.Contains(last, "name_abbreviation") {
		t.Errorf("sent %s", last)
	}
	resetCommandFlagsRecursively(rootCmd)
	before := len(k.calls())
	p = inOrder(t, "no", "no", "no", "no")
	if out, err := runUsers(t, "update", "--user", "JD"); err != nil || strings.Contains(strings.Join(k.calls()[before:], ""), `"password"`) || strings.Contains(out, "changed successfully") {
		t.Errorf("nothing to change: %v\n%s", err, out)
	}
	p.done()

}

// `users create` without flags asks for all it needs.
func TestAUserIsMadeFromTheAnswers(t *testing.T) {
	archSetup(t)
	testRunningState = true
	defer resetCommandFlagsRecursively(rootCmd)
	var sent []string
	inner := core.ExecCommandDir
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if stdin != nil {
			raw, _ := io.ReadAll(stdin)
			sent = append(sent, string(raw))
			stdin = bytes.NewReader(raw)
		}
		return inner(dir, stdin, name, args...)
	}
	p := inOrder(t, "new@example.org", "yes", "New", "Person", "NPN", "New-secret-2")
	out, err := runUsers(t, "create")
	p.done()
	if err != nil {
		t.Fatal(err)
	}
	last := sent[len(sent)-1]
	for _, want := range []string{"new@example.org", "Admin", "NPN", "New-secret-2"} {
		if !strings.Contains(last, want) {
			t.Errorf("%q was not sent: %s", want, last)
		}
	}
	noSecretsLeaked(t, out, "New-secret-2")
}
