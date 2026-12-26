package cli

// This file is part of the chemCLI 0.2 takeover, which is deprecated: remove
// it once chemOrc is the standard (docs/development/removing-the-takeover.md, "Removing the
// chemCLI takeover").

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/takeover"
)

// chemCLITest is a chemCLI 0.2.33 folder (engine/takeover/testdata/chemcli-0.2.33) as
// the test's work folder, with a fake Docker in which the instances given
// as running have running containers under chemCLI's label.
type chemCLITest struct {
	dir     string
	running map[string]bool
	calls   []string // every docker command, with the folder it ran in
}

func newChemCLITest(t *testing.T, running ...string) *chemCLITest {
	t.Helper()
	src, err := filepath.Abs("../engine/takeover/testdata/chemcli-0.2.33")
	if err != nil {
		t.Fatal(err)
	}
	upstream, _ := filepath.Abs("../engine/takeover/testdata/chemcli-upstream")
	t.Cleanup(testSetup(t))
	// after testSetup, which fakes every download
	coretest.StubChemCLIUpstream(t, upstream)
	// testSetup made a chemOrc folder; make it a chemCLI one.
	if err := os.Remove(core.DefaultConfigFilepath); err != nil {
		t.Fatal(err)
	}
	core.Conf = core.NewSafeViper()
	core.Conf.SetConfigFile(core.DefaultConfigFilepath)
	core.CurrentInstance = ""
	dir, _ := os.Getwd()
	coretest.CopyChemCLIFixture(t, src, dir)
	ct := &chemCLITest{dir: dir, running: map[string]bool{}}
	for _, name := range running {
		ct.running[name] = true
	}
	execDir := core.ExecCommandDir
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 2 && args[0] == "ps" && strings.HasPrefix(args[2], "label="+core.ChemCLILabelProject+"=") {
			ct.calls = append(ct.calls, "ps "+args[2])
			if instance := strings.TrimPrefix(args[2], "label="+core.ChemCLILabelProject+"="); ct.running[instance] {
				return []byte(instance + "-eln-1\n"), nil
			}
			return nil, nil
		}
		return execDir(dir, stdin, name, args...)
	}
	return ct
}

// snapshot records every file and folder (mode and content) but chemOrc's
// own log and lock files.
func (ct *chemCLITest) snapshot(t *testing.T) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(ct.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(ct.dir, path)
		if rel == "." || rel == core.LogFolder || strings.HasPrefix(rel, core.LogFolder+"/") || strings.HasSuffix(rel, ".lock") {
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		entry := info.Mode().String()
		if info.Mode().IsRegular() {
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			entry += " " + string(content)
		}
		tree[filepath.ToSlash(rel)] = entry
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// unchanged fails the test with every path that differs from before.
func (ct *chemCLITest) unchanged(t *testing.T, before map[string]string) {
	t.Helper()
	after := ct.snapshot(t)
	var diffs []string
	for path, entry := range before {
		if got, ok := after[path]; !ok {
			diffs = append(diffs, "deleted: "+path)
		} else if got != entry {
			diffs = append(diffs, "modified: "+path)
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			diffs = append(diffs, "created: "+path)
		}
	}
	slices.Sort(diffs)
	if len(diffs) > 0 {
		t.Errorf("the folder changed:\n%s", strings.Join(diffs, "\n"))
	}
}

// Quiet mode refuses the takeover, as before: nothing printed, nothing
// changed, a non-zero exit with the reason in the log.
func TestTakeoverQuietRefuses(t *testing.T) {
	ct := newChemCLITest(t)
	before := ct.snapshot(t)
	// InitLog reads -q from os.Args, as at a real start.
	args := []string{"--quiet", "system", "instances"}
	origArgs := os.Args
	os.Args = append([]string{"chemOrc"}, args...)
	t.Cleanup(func() { os.Args = origArgs; core.InitLog() })
	core.InitLog()
	var err error
	output := captureOutput(func() {
		rootCmd.SetArgs(args)
		err = Execute()
	})
	if err == nil || !strings.Contains(err.Error(), "taking it over needs your confirmation") {
		t.Fatalf("err = %v", err)
	}
	if strings.TrimSpace(output) != "" {
		t.Errorf("quiet mode printed %q", output)
	}
	if len(ct.calls) != 0 {
		t.Errorf("quiet mode asked Docker: %v", ct.calls)
	}
	log, _ := os.ReadFile(filepath.Join(ct.dir, core.LogFolder, core.LogFilename))
	if !strings.Contains(string(log), "taking it over needs your confirmation") {
		t.Errorf("the refusal is not in the log:\n%s", log)
	}
	ct.unchanged(t, before)
}

// The preview names the instances, their ELN versions and state, the free
// space, the leftovers and what stays down; declining it changes nothing.
func TestTakeoverPreviewDeclined(t *testing.T) {
	ct := newChemCLITest(t)
	before := ct.snapshot(t)
	var asked []string
	prompter = &recordingPrompter{asked: &asked, answers: []bool{false}}
	var err error
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "instances"})
		err = Execute()
	})
	if err == nil || !strings.Contains(err.Error(), "declined") {
		t.Fatalf("err = %v", err)
	}
	for _, want := range []string{
		"Instance legacy (" + coretest.ChemCLIFixtureLegacy + "): ELN 3.1.4, stopped. Below ELN 4.0.0",
		"Instance main (" + coretest.ChemCLIFixtureMain + "): ELN 4.0.2, stopped.",
		"Free space in this folder:",
		"backup.sh, chem_cli.log, instances/" + coretest.ChemCLIFixtureMain + "/old.251020101500.docker-compose.yml",
		"upgrade it to ELN 4.0.2 with chemCLI 0.2.33 first",
		// where each instance's compose files go
		"Upstream → compose.yml: the compose file of ELN 4.0.2 (fetched, https://raw.githubusercontent.com/Chemotion/ChemOrc/5b60739c50ef2742b518615ac57ccec4bc7dc1cc/payload/docker-compose.yml), with chemCLI's host port.",
		"chemCLI → compose.orc.yml: project name " + coretest.ChemCLIFixtureMain + "; its project label on 10 services (now chemOrc's);",
		"By hand → compose.override.yml (yours, never rewritten): services.db.restart: always; services.eln.environment: RAILS_LOG_LEVEL=warn, TZ=Europe/Berlin; services.eln.labels: traefik.enable=true,",
		"By hand → compose.override.yml: nothing.",
		"compose.override.yml sets over chemOrc: services.eln.environment PUBLIC_URL (your value wins over chemOrc's).",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("the preview lacks %q:\n%s", want, output)
		}
	}
	if len(asked) != 1 || !strings.Contains(asked[0], "Take this chemCLI folder over") {
		t.Errorf("asked %q", asked)
	}
	ct.unchanged(t, before)
}

// recordingPrompter answers the confirmations with answers, in turn (yes
// when they run out), and records the questions.
type recordingPrompter struct {
	stubPrompter
	asked   *[]string
	answers []bool
}

func (p *recordingPrompter) Confirm(msg string, _ bool) (bool, error) {
	*p.asked = append(*p.asked, msg)
	if len(p.answers) == 0 {
		return true, nil
	}
	answer := p.answers[0]
	p.answers = p.answers[1:]
	return answer, nil
}

// chemCLIStop is the stop of an instance with chemCLI's compose files: down,
// so no restart policy brings the containers back with the Docker daemon;
// never -v, the volumes stay.
var chemCLIStop = "compose -f " + core.ChemCLIComposeFilename + " -f " + core.ChemCLIOverrideFilename + " down --timeout " + core.StopTimeoutSeconds

// stubStops records every docker command run in an instance folder; a
// stop with chemCLI's compose files stops that instance, or fails with fail.
func (ct *chemCLITest) stubStops(fail error) {
	core.CallVirtualizerDir = func(dir string, args []string) error {
		name := filepath.Base(dir)
		ct.calls = append(ct.calls, name+": "+strings.Join(args, " "))
		if strings.Join(args, " ") == chemCLIStop {
			if fail != nil {
				return fail
			}
			ct.running[name] = false
		}
		return nil
	}
}

// stops are the stops the takeover ran.
func (ct *chemCLITest) stops() (stops []string) {
	for _, call := range ct.calls {
		if strings.HasSuffix(call, chemCLIStop) {
			stops = append(stops, call)
		}
	}
	return
}

// A running instance blocks the takeover until it is stopped: declining
// the stop changes nothing and exits non-zero.
func TestTakeoverRunningStopDeclined(t *testing.T) {
	ct := newChemCLITest(t, coretest.ChemCLIFixtureMain)
	ct.stubStops(nil)
	before := ct.snapshot(t)
	var asked []string
	prompter = &recordingPrompter{asked: &asked, answers: []bool{true, false}}
	var err error
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "instances"})
		err = Execute()
	})
	if err == nil || !strings.Contains(err.Error(), "stopping them was declined; nothing was changed") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(output, "Instance main ("+coretest.ChemCLIFixtureMain+"): ELN 4.0.2, running.") {
		t.Errorf("the preview doesn't say main runs:\n%s", output)
	}
	if len(asked) != 2 || !strings.HasPrefix(asked[1], "Stop main now") || !strings.Contains(asked[1], "the data in the volumes stays") {
		t.Errorf("asked %q", asked)
	}
	if stops := ct.stops(); len(stops) != 0 {
		t.Errorf("stopped although declined: %q", stops)
	}
	ct.unchanged(t, before)
}

// A failed stop ends the takeover before it starts.
func TestTakeoverStopFails(t *testing.T) {
	ct := newChemCLITest(t, coretest.ChemCLIFixtureMain)
	ct.stubStops(coretest.ErrStubFailed)
	before := ct.snapshot(t)
	prompter = &recordingPrompter{asked: new([]string)}
	var err error
	captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "instances"})
		err = Execute()
	})
	if err == nil || !strings.Contains(err.Error(), "failed to stop the instance main") || !strings.Contains(err.Error(), "the takeover did not start") {
		t.Fatalf("err = %v", err)
	}
	ct.unchanged(t, before)
}

// The stop uses chemCLI's own compose files, in the instance folder, and
// only for the instances that run. The report names the archive, how to go
// back and what stays down, and starts again what ran, with chemOrc.
func TestTakeoverStopsRunningInstances(t *testing.T) {
	ct := newChemCLITest(t, coretest.ChemCLIFixtureMain)
	ct.stubStops(nil)
	var asked []string
	prompter = &recordingPrompter{asked: &asked}
	var err error
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "instances"})
		err = Execute()
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"chemOrc has taken this folder over.",
		"chemCLI's files are archived in migration-from-chemCLI-",
		"To go back to chemCLI 0.2: stop the instances (`chemOrc off -i <name>`), delete chem_orc.yml and, in each instance folder, compose.yml, compose.orc.yml, compose.override.yml and .env; then unpack the archive here (`tar -xzf migration-from-chemCLI-",
		"These instances stay down until you upgrade them: legacy.",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("the report lacks %q:\n%s", want, output)
		}
	}
	if last := asked[len(asked)-1]; last != "Start main again now, with chemOrc?" {
		t.Errorf("asked %q", asked)
	}
	started := false
	for _, call := range ct.calls {
		if call == coretest.ChemCLIFixtureMain+": compose up -d" {
			started = true
		}
	}
	if !started {
		t.Errorf("main wasn't started again: %q", ct.calls)
	}
	want := coretest.ChemCLIFixtureMain + ": " + chemCLIStop
	if stops := ct.stops(); len(stops) != 1 || stops[0] != want {
		t.Errorf("stops = %q; want [%q]", stops, want)
	}
	// and the folder is chemOrc's now
	for _, file := range append([]string{core.DefaultConfigFilepath}, prefixed("instances/"+coretest.ChemCLIFixtureMain+"/", core.InstanceComposeFiles)...) {
		if !core.ExistingFile(filepath.Join(ct.dir, file)) {
			t.Errorf("%s is missing after the takeover", file)
		}
	}
	for _, file := range []string{core.ChemCLI02ConfigFilename, "instances/" + coretest.ChemCLIFixtureMain + "/" + core.ChemCLIComposeFilename} {
		if core.ExistingFile(filepath.Join(ct.dir, file)) {
			t.Errorf("%s is still there after the takeover", file)
		}
	}
}

// prefixed puts prefix before each name.
func prefixed(prefix string, names []string) (out []string) {
	for _, name := range names {
		out = append(out, prefix+name)
	}
	return
}

// A dry run shows the preview and takes nothing over.
func TestTakeoverDryRun(t *testing.T) {
	ct := newChemCLITest(t)
	before := ct.snapshot(t)
	prompter = &recordingPrompter{asked: new([]string)}
	var err error
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--dry-run", "system", "instances"})
		err = Execute()
	})
	if err != nil || !strings.Contains(output, "The dry run found nothing that stops the takeover, and changed nothing.") || strings.Contains(output, "failed") {
		t.Fatalf("err = %v\n%s", err, output)
	}
	ct.unchanged(t, before)
}

// A dry run that finds a problem fails with it.
func TestTakeoverDryRunWithAProblem(t *testing.T) {
	newChemCLITest(t)
	prompter = &recordingPrompter{asked: new([]string)}
	names, err := filepath.Glob(filepath.Join(core.WorkDir, core.InstancesWord, "*", core.ChemCLIComposeFilename))
	if err != nil || len(names) == 0 {
		t.Fatal(names, err)
	}
	if err := os.Remove(names[0]); err != nil {
		t.Fatal(err)
	}
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--dry-run", "system", "instances"})
		err = Execute()
	})
	if err == nil || !strings.Contains(err.Error(), "can't be taken over until these are fixed") || strings.Contains(output, "nothing that stops") {
		t.Fatalf("err = %v\n%s", err, output)
	}
}

// The first run in an empty folder points to the takeover; a chemOrc
// folder gets no hint.
func TestTakeoverHint(t *testing.T) {
	t.Cleanup(testSetup(t))
	if output := captureOutput(takeoverHint); strings.Contains(output, "Coming from chemCLI 0.2?") {
		t.Errorf("a chemOrc folder got the hint: %s", output)
	}
	if err := os.Remove(core.DefaultConfigFilepath); err != nil {
		t.Fatal(err)
	}
	if output := captureOutput(takeoverHint); !strings.Contains(output, "Coming from chemCLI 0.2? Quit, and run chemOrc in the chemCLI folder (the one with chem_cli.yml)") {
		t.Errorf("no hint in an empty folder: %q", output)
	}
}

// The takeover runs after the checks of Docker and Compose: the files it
// writes need Compose's !override and !reset tags. Too old a Compose stops
// it before the preview, and the folder stays as it was.
func TestTakeoverChecksComposeFirst(t *testing.T) {
	ct := newChemCLITest(t)
	before := ct.snapshot(t)
	execDir := core.ExecCommandDir
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "compose version --short" {
			return []byte("2.20.0\n"), nil
		}
		return execDir(dir, stdin, name, args...)
	}
	prompter = &recordingPrompter{asked: new([]string)}
	var err error
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "instances"})
		err = Execute()
	})
	if err == nil || !strings.Contains(err.Error(), core.MinimumCompose) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(output, "This folder belongs to chemCLI 0.2") {
		t.Errorf("the preview ran before the check of Compose:\n%s", output)
	}
	ct.unchanged(t, before)
}

// The takeover takes chem_orc.lock and the operation lock: while the
// dashboard (or another run) holds them, it refuses and changes nothing.
func TestTakeoverTakesTheLocks(t *testing.T) {
	ct := newChemCLITest(t)
	holdLockLikeTheDashboard(t)
	before := ct.snapshot(t)
	prompter = &recordingPrompter{asked: new([]string)}
	var err error
	captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "instances"})
		err = Execute()
	})
	if err == nil || !strings.Contains(err.Error(), "another") {
		t.Fatalf("err = %v", err)
	}
	ct.unchanged(t, before)
}

// After an interruption during the conversion, the report says what was
// done but offers no start: chemOrc stops once it has reported.
func TestReportTakeoverInterrupted(t *testing.T) {
	t.Cleanup(testSetup(t))
	var asked []string
	prompter = &recordingPrompter{asked: &asked}
	output := captureOutput(func() {
		reportTakeover(takenOver{
			done:       takeover.ChemCLITakeover{Archive: "a.tar.gz", OldConfig: "old.chem_cli.yml", Interrupted: true},
			wasRunning: []takeover.ChemCLIInstance{{GivenName: "main"}},
		})
	})
	if len(asked) != 0 {
		t.Errorf("asked %q", asked)
	}
	if !strings.Contains(output, "Start main when you are ready") {
		t.Errorf("output:\n%s", output)
	}
}

// The report gives the plain-HTTP warning once per instance on a plain
// http:// public address.
func TestReportTakeoverPlainHTTP(t *testing.T) {
	t.Cleanup(testSetup(t))
	prompter = &recordingPrompter{asked: new([]string)}
	output := captureOutput(func() {
		reportTakeover(takenOver{done: takeover.ChemCLITakeover{Archive: "a.tar.gz", OldConfig: "old.chem_cli.yml", PlainHTTP: []string{"main"}}})
	})
	if strings.Count(output, "main is served over plain HTTP. "+core.PlainHTTPWarning+".") != 1 {
		t.Errorf("output:\n%s", output)
	}
}

// The preview and the report name the files an instance's COMPOSE_FILE
// adds to chemCLI's, which are not carried, with what to do about them.
func TestTakeoverNamesComposeFileExtras(t *testing.T) {
	t.Cleanup(testSetup(t))
	prompter = &recordingPrompter{asked: new([]string)}
	advice := "If you want their settings for main, copy them into " + core.InstancesWord + "/main-1/" + core.AdminComposeFilename + ", then restart it (`" + core.CommandForCLI + " off -i main`, then `" + core.CommandForCLI + " on -i main`)."
	output := captureOutput(func() {
		showTakeoverPreview(takeover.ChemCLIPreview{Instances: []takeover.ChemCLIInstance{{GivenName: "main", Name: "main-1", ComposeFileExtras: []string{"extra.yml", "more.yml"}}}})
	})
	for _, want := range []string{"extra.yml, more.yml", "chemCLI's own commands never used", "they stay where they are and are archived", advice} {
		if !strings.Contains(output, want) {
			t.Errorf("the preview lacks %q:\n%s", want, output)
		}
	}
	output = captureOutput(func() {
		reportTakeover(takenOver{done: takeover.ChemCLITakeover{Archive: "a.tar.gz", OldConfig: "old.chem_cli.yml", WithComposeFileExtras: []takeover.ChemCLIInstance{{GivenName: "main", Name: "main-1", ComposeFileExtras: []string{"extra.yml", "more.yml"}}}}})
	})
	if !strings.Contains(output, "extra.yml, more.yml") || !strings.Contains(output, advice) {
		t.Errorf("the report:\n%s", output)
	}
}
