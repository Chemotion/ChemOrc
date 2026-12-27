package cli

import (
	"compress/gzip"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

func TestDuplicateLocalExcludesExternalWhenDeclined(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	srcDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(srcDir); err != nil {
		t.Fatalf("failed to create source instance dir: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(srcDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: eln-test:4.0\n    ports:\n      - \"4000:4000\"\n")); err != nil {
		t.Fatalf("failed to write source compose file: %v", err)
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "new", "duplicate", "local", "--name", "dupnoext", "--external=false"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(output, "Restoration completed successfully") {
		t.Fatalf("duplicate local failed, output: %s", output)
	}

	dupName := core.Conf.GetString(core.JoinKey(core.InstancesWord, "dupnoext", "name"))
	dupDir := core.JoinPath(core.WorkDir, core.InstancesWord, dupName)
	// includeExternal=false must force-skip external regardless of whether
	// InstanceSnapshot's mocked "both" portion produced one as a side effect.
	if exists, _ := core.PathExists(core.JoinPath(dupDir, "external.tar.gz")); exists {
		t.Error("expected no external.tar.gz to be copied into the duplicate when --external=false")
	}
}

func TestDuplicateRemoteHappyPath(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	origSSHCmd := sshTunnelCommand
	origSCPCmd := scpCommand
	defer func() {
		sshTunnelCommand = origSSHCmd
		scpCommand = origSCPCmd
	}()

	// Each call's argv, one element per line, with the timestamps in the
	// staging folder and the snapshot names replaced by STAMP.
	stampRe := regexp.MustCompile(`\d{8}-\d{6}`)
	record := func(calls *[]string, arg []string) {
		*calls = append(*calls, stampRe.ReplaceAllString(strings.Join(arg, "\n"), "STAMP"))
	}
	var scpCalls []string
	var sshCalls []string
	sshTunnelCommand = func(name string, arg ...string) *exec.Cmd {
		record(&sshCalls, arg)
		return exec.Command("echo", "Restoration completed successfully")
	}
	scpCommand = func(name string, arg ...string) *exec.Cmd {
		record(&scpCalls, arg)
		return exec.Command("true")
	}

	// No snapshot files are prepared: the command takes its own snapshot
	// (the fake containers write it) and must ship exactly that set.
	srcDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(srcDir); err != nil {
		t.Fatalf("failed to create source instance dir: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(srcDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: eln-test:4.0\n")); err != nil {
		t.Fatalf("failed to write source compose file: %v", err)
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{
			"instance", "new", "duplicate", "remote", "target.example.org",
			"--name", "testinst",
			"--remote-name", "testinst-copy",
			"--remote-address", "https://chemotion.example.org",
			"--remote-dir", "~/chem orc",
			"--remote-cli", "./chemOrc",
			"--ssh-user", "alice",
			"--ssh-port", "2222",
			"--external=false",
		})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Successfully duplicated") {
		t.Fatalf("duplicate remote failed, output: %s", output)
	}

	lines := func(argv ...string) string { return strings.Join(argv, "\n") }
	staging := `"$HOME"/'.chemorc_transfer/testinst-copy-STAMP`
	wantSCP := []string{
		// scp spells the port -P (its -p is "preserve times") and takes the
		// user in the target; the remote path is relative to the remote home.
		lines("-o", "ConnectTimeout=8", "-P", "2222", "--", "./instances/testinst-12345/compose.yml", "alice@target.example.org:.chemorc_transfer/testinst-copy-STAMP/compose.yml"),
		lines("-o", "ConnectTimeout=8", "-P", "2222", "--", "instances/testinst-12345/backup/testinst-12345-unknown-STAMP.sql.gz", "alice@target.example.org:.chemorc_transfer/testinst-copy-STAMP/backup.sql.gz"),
		lines("-o", "ConnectTimeout=8", "-P", "2222", "--", "instances/testinst-12345/backup/testinst-12345-unknown-STAMP.data.tar.gz", "alice@target.example.org:.chemorc_transfer/testinst-copy-STAMP/backup.data.tar.gz"),
		lines("-o", "ConnectTimeout=8", "-P", "2222", "--", "instances/testinst-12345/backup/testinst-12345-unknown-STAMP.secrets.env", "alice@target.example.org:.chemorc_transfer/testinst-copy-STAMP/backup.secrets.env"),
		// the compose files go next to the dump, where from-backup finds them
		lines("-o", "ConnectTimeout=8", "-P", "2222", "--", "instances/testinst-12345/backup/testinst-12345-unknown-STAMP.compose.tar.gz", "alice@target.example.org:.chemorc_transfer/testinst-copy-STAMP/backup.compose.tar.gz"),
	}
	sshPrefix := []string{"-o", "ConnectTimeout=8", "-l", "alice", "-p", "2222", "--", "target.example.org"}
	wantSSH := []string{
		// "~" stays outside the quotes ("$HOME"), so the remote shell
		// expands it instead of creating a folder named "~".
		lines(append(sshPrefix, "umask 077 && mkdir -p "+staging+"' && chmod 700 "+`"$HOME"/'.chemorc_transfer' `+staging+"'")...),
		lines(append(sshPrefix, `cd "$HOME"/'chem orc' && './chemOrc' --quiet instance new from-backup --name 'testinst-copy'`+
			` --use `+staging+`/compose.yml' --db `+staging+`/backup.sql.gz' --data `+staging+`/backup.data.tar.gz'`+
			` --address 'https://chemotion.example.org'`+
			` --secrets `+staging+`/backup.secrets.env'`)...),
		lines(append(sshPrefix, "rm -rf "+staging+`'; rmdir "$HOME"/'.chemorc_transfer' 2>/dev/null; true`)...),
	}
	if !reflect.DeepEqual(scpCalls, wantSCP) {
		t.Errorf("scp argv:\n got %q\nwant %q", scpCalls, wantSCP)
	}
	if !reflect.DeepEqual(sshCalls, wantSSH) {
		t.Errorf("ssh argv:\n got %q\nwant %q", sshCalls, wantSSH)
	}
}

func TestSCPArgsWithoutUserOrPort(t *testing.T) {
	got := scpArgs("/tmp/a b.gz", "me@host", "", "", "~/x/y.gz")
	want := []string{"-o", "ConnectTimeout=8", "--", "/tmp/a b.gz", "me@host:x/y.gz"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("scpArgs = %q, want %q", got, want)
	}
	// --ssh-user replaces a user given in the host, as ssh's -l does.
	got = scpArgs("f", "me@host", "you", "22", "/abs/f")
	want = []string{"-o", "ConnectTimeout=8", "-P", "22", "--", "f", "you@host:/abs/f"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("scpArgs = %q, want %q", got, want)
	}
}

func TestRemoteRestoreCommandWithExternalAndNoDir(t *testing.T) {
	got := remoteRestoreCommand("", "chemOrc", "n'x", "http://h", "/s/c.yml", "~/s/db.gz", "/s/data.gz", "/s/ext.gz")
	want := `'chemOrc' --quiet instance new from-backup --name 'n'\''x' --use '/s/c.yml' --db "$HOME"/'s/db.gz' --data '/s/data.gz' --address 'http://h' --folder '/s/ext.gz'`
	if got != want {
		t.Errorf("remoteRestoreCommand =\n %s\nwant\n %s", got, want)
	}
}

// startNewPrompter answers "Start the new instance now?" with start and every
// other confirmation with yes, and records whether the start was asked.
type startNewPrompter struct {
	stubPrompter
	start bool
	asked *bool
}

func (p startNewPrompter) Confirm(msg string, def bool) (bool, error) {
	if msg == "Start the new instance now?" {
		*p.asked = true
		if !def {
			return false, nil // the offer defaults to yes
		}
		return p.start, nil
	}
	return true, nil
}

type startCase struct {
	name      string
	args      []string
	answer    bool
	wantAsked bool
	wantStart bool
}

var startCases = []startCase{
	{"answer yes", nil, true, true, true},
	{"answer no", nil, false, true, false},
	{"quiet", []string{"--quiet"}, true, false, false},
	{"quiet with --start", []string{"--quiet", "--start"}, true, false, true},
	{"--start=false", []string{"--start=false"}, true, false, false},
	{"--start", []string{"--start"}, false, false, true},
}

func checkStartCase(t *testing.T, tc startCase, name string, asked bool, started []string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	if asked != tc.wantAsked {
		t.Errorf("asked to start = %t, want %t", asked, tc.wantAsked)
	}
	if got := strings.Join(started, ","); (got == name) != tc.wantStart || (got != "" && got != name) {
		t.Errorf("started %q, want start=%t", got, tc.wantStart)
	}
}

// After `instance new duplicate local` chemOrc offers to start the copy
// (default yes); quiet mode neither asks nor starts unless --start says so.
func TestDuplicateLocalOffersStart(t *testing.T) {
	for _, tc := range startCases {
		t.Run(tc.name, func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			srcDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
			if err := core.MkdirAllDefault(srcDir); err != nil {
				t.Fatal(err)
			}
			if err := core.WriteFileDefault(core.JoinPath(srcDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: eln-test:4.0\n    ports:\n      - \"4000:4000\"\n")); err != nil {
				t.Fatal(err)
			}
			started := stubStartInstance(t)
			asked := false
			prompter = startNewPrompter{start: tc.answer, asked: &asked}
			answersTyped(t)
			var err error
			captureOutput(func() {
				rootCmd.SetArgs(append([]string{"instance", "new", "duplicate", "local", "--name", "dupstart", "--external=false"}, tc.args...))
				err = rootCmd.Execute()
			})
			checkStartCase(t, tc, "dupstart", asked, *started, err)
		})
	}
}

// `instance new` needs no existing instance, but `instance new duplicate`
// copies one: it gets the same source-instance checks as the rest of the
// `instance` branch.
func TestDuplicateKeepsSourceInstanceChecks(t *testing.T) {
	t.Run("no instance", func(t *testing.T) {
		defer testSetup(t)()
		core.Conf.Set(core.InstancesWord, map[string]any{})
		core.CurrentInstance = ""
		rootCmd.SetArgs([]string{"instance", "new", "duplicate", "local", "--name", "dupnone"})
		err := rootCmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "no instances found to manage; create one first with") {
			t.Errorf("duplicate with no instance: err = %v, want the no-instances error", err)
		}
	})
	t.Run("below the minimum ELN", func(t *testing.T) {
		defer testSetup(t)()
		core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "complat/chemotion:eln-3.1.5")
		rootCmd.SetArgs([]string{"instance", "new", "duplicate", "local", "--name", "dupold"})
		err := rootCmd.Execute()
		if !errors.Is(err, core.ErrELNBelowMinimum) {
			t.Errorf("duplicate of an ELN 3 instance: err = %v, want a refusal", err)
		}
	})
	t.Run("guard paths", func(t *testing.T) {
		if !elnGuarded("instance new duplicate local") || !elnGuarded("instance new duplicate remote") {
			t.Error("a duplicate must be ELN-guarded")
		}
		if elnGuarded("instance new fresh") || elnGuarded("instance new") {
			t.Error("a fresh instance must not be ELN-guarded")
		}
	})
}

// An IPv6 address is given to scp in brackets, whoever the user is.
func TestSCPArgsBracketsAnIPv6Host(t *testing.T) {
	for _, tc := range []struct{ host, user, want string }{
		{"2001:db8::1", "", "[2001:db8::1]:/f"},
		{"me@2001:db8::1", "", "me@[2001:db8::1]:/f"},
		{"me@2001:db8::1", "you", "you@[2001:db8::1]:/f"},
		{"[2001:db8::1]", "you", "you@[2001:db8::1]:/f"},
		{"host", "you", "you@host:/f"},
	} {
		got := scpArgs("f", tc.host, tc.user, "", "/f")
		if last := got[len(got)-1]; last != tc.want {
			t.Errorf("scpArgs(%q, %q) target %q, want %q", tc.host, tc.user, last, tc.want)
		}
	}
}

func TestInstanceDuplicateCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	sourceInternal := "testinst-12345"

	// Create source instance directory and compose file
	srcDir := core.JoinPath(core.WorkDir, core.InstancesWord, sourceInternal)
	if err := core.MkdirAllDefault(srcDir); err != nil {
		t.Fatalf("failed to create source dir: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(srcDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: eln-test:4.0\n    ports:\n      - \"4000:4000\"\n")); err != nil {
		t.Fatalf("failed to write source compose file: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(srcDir, core.OrcComposeFilename), []byte("services:\n  eln:\n    environment:\n      - PUBLIC_URL=http://localhost:4000\n")); err != nil {
		t.Fatalf("failed to write source cli compose: %v", err)
	}

	// Create a mock backup for the source instance
	backupDir := core.JoinPath(core.WorkDir, core.InstancesWord, sourceInternal, core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatalf("failed to create backup dir: %v", err)
	}

	now := time.Now()
	stamp := now.Format(core.FileStampLayout)
	dbFile := toSprintf("%s-%s.sql.gz", sourceInternal, stamp)
	dataFile := toSprintf("%s-%s.data.tar.gz", sourceInternal, stamp)

	fDb, err := os.Create(core.JoinPath(backupDir, dbFile))
	if err != nil {
		t.Fatalf("failed to create mock db backup file: %v", err)
	}
	gwDb := gzip.NewWriter(fDb)
	_, _ = gwDb.Write([]byte("-- " + core.PgDumpHeader + "\nSELECT 1;\n-- " + core.PgDumpTrailer + "\n"))
	_ = gwDb.Close()
	_ = fDb.Close()
	if err := core.WriteFileDefault(core.JoinPath(backupDir, dataFile), []byte("mock data")); err != nil {
		t.Fatalf("failed to write mock data backup: %v", err)
	}
	coretest.WriteFullSetParts(t, core.JoinPath(backupDir, strings.TrimSuffix(dataFile, core.SnapshotDataSuffix)))

	// Capture execution of CLI command
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "new", "duplicate", "local", "--name", "dupinst"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Restoration completed successfully") {
		t.Errorf("duplicate command failed, output: %s", output)
	}

	// Verify duplicate configurations exist in Conf
	dupName := core.Conf.GetString(core.JoinKey(core.InstancesWord, "dupinst", "name"))
	if dupName == "" {
		t.Fatalf("expected dupinst to be configured in Conf")
	}

	// Verify duplicate compose file exists
	dupDir := core.JoinPath(core.WorkDir, core.InstancesWord, dupName)
	exists, _ := core.PathExists(core.JoinPath(dupDir, core.ComposeFilename))
	if !exists {
		t.Errorf("expected duplicate compose file to exist at %s", core.JoinPath(dupDir, core.ComposeFilename))
	}
}
