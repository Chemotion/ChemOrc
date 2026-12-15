package engine

import (
	"encoding/json"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/rs/zerolog"
)

// captureArgv installs an ExecCommandDir stub that records every call's argv
// (and stdin) and returns the given output. Returns the recorder and a restore func.
type argvCall struct {
	name  string
	args  []string
	stdin string
}

func captureArgv(output string) (*[]argvCall, func()) {
	origExecCommandDir := core.ExecCommandDir
	calls := &[]argvCall{}
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		in := ""
		if stdin != nil {
			b, _ := io.ReadAll(stdin)
			in = string(b)
		}
		*calls = append(*calls, argvCall{name: name, args: args, stdin: in})
		return []byte(output), nil
	}
	return calls, func() { core.ExecCommandDir = origExecCommandDir }
}

// TestGetColumnGoldenArgv locks in the exact argv GetColumn produces, and
// proves that a hostile service string travels as ONE literal argument —
// never parsed by a shell, never split.
func TestGetColumnGoldenArgv(t *testing.T) {
	origConf := core.Conf
	origZBoth := core.ZBoth
	defer func() { core.Conf = origConf; core.ZBoth = origZBoth }()
	core.Conf = core.NewSafeViper()
	core.ZBoth = zerolog.New(os.Stderr).With().Timestamp().Logger()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-123")

	calls, restore := captureArgv("Up inst1-123-eln-1\n")
	defer restore()

	core.GetColumn("inst1", "Status", "")
	want := []string{"ps", "-a", "--filter", "label=net.chemotion.orc.project=inst1-123", "--format", `{{.Label "com.docker.compose.service"}}` + "\t{{.Status}} {{.Names}}"}
	if len(*calls) != 1 || !reflect.DeepEqual((*calls)[0].args, want) {
		t.Errorf("golden argv mismatch:\nwant %q\ngot  %+v", want, *calls)
	}

	// hostile service value stays a single literal argv element
	*calls = (*calls)[:0]
	evil := `eln"; rm -rf / #$(reboot)`
	core.GetColumn("inst1", "Names", evil)
	if len(*calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(*calls))
	}
	got := (*calls)[0].args
	found := false
	for _, a := range got {
		if a == "label=com.docker.compose.service="+evil {
			found = true
		}
		if strings.Contains(a, "rm -rf") && a != "label=com.docker.compose.service="+evil {
			t.Errorf("hostile input leaked into another argument: %q", a)
		}
	}
	if !found {
		t.Errorf("hostile service string was not passed as one literal argv element: %q", got)
	}
}

// TestResticGoldenArgv locks in runResticCommand's argv and proves the
// repository password never reaches the docker argv (visible in `ps`, logged
// in debug mode): restic reads it from a 0600 file mounted read-only, which
// holds the password byte for byte and is removed afterwards.
func TestResticGoldenArgv(t *testing.T) {
	coretest.CoreTestFixture(t)
	origZBoth := core.ZBoth
	defer func() { core.ZBoth = origZBoth }()
	core.ZBoth = zerolog.New(os.Stderr).With().Timestamp().Logger()
	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-123")
	// a password full of shell metacharacters must be no problem at all
	evilPass := `pa ss'"$(boom)|;` + "`tick`"
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "resticPassword"), evilPass)

	var passFile, passContent string
	var passMode os.FileMode
	orig := core.ExecCommandDir
	defer func() { core.ExecCommandDir = orig }()
	var args []string
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, a ...string) ([]byte, error) {
		args = a
		for i, x := range a {
			if x == "-v" && i+1 < len(a) && strings.HasSuffix(a[i+1], ":"+core.ResticPasswordMount+":ro") {
				passFile = strings.TrimSuffix(a[i+1], ":"+core.ResticPasswordMount+":ro")
				b, _ := os.ReadFile(passFile)
				passContent = string(b)
				if fi, err := os.Stat(passFile); err == nil {
					passMode = fi.Mode().Perm()
				}
			}
		}
		return []byte("[]"), nil
	}

	if _, err := backup.RunResticCommand("inst1", []string{"snapshots", "--json"}, nil); err != nil {
		t.Fatalf("runResticCommand failed: %v", err)
	}
	wantTail := []string{core.ImageRestic, "-r", "/repo", "--password-file", core.ResticPasswordMount, "snapshots", "--json"}
	if len(args) < len(wantTail) || !reflect.DeepEqual(args[len(args)-len(wantTail):], wantTail) {
		t.Errorf("golden argv tail mismatch: got %q", args)
	}
	for _, a := range args {
		if strings.Contains(a, evilPass) || strings.Contains(a, "RESTIC_PASSWORD") {
			t.Errorf("password leaked into the docker argv: %q", args)
		}
	}
	if passFile == "" {
		t.Fatalf("no password file mounted: %q", args)
	}
	if passContent != evilPass {
		t.Errorf("password file holds %q, want %q", passContent, evilPass)
	}
	if passMode != 0600 {
		t.Errorf("password file mode = %o, want 600", passMode)
	}
	if core.ExistingFile(passFile) {
		t.Errorf("password file %s left behind", passFile)
	}
}

// TestRailsInjectionCorpus proves user-supplied values (emails, names,
// passwords with any shell/Ruby metacharacters) reach Rails ONLY as JSON on
// stdin — never inside the Ruby script or the argv.
func TestRailsInjectionCorpus(t *testing.T) {
	coretest.CoreTestFixture(t)
	origZBoth := core.ZBoth
	defer func() { core.ZBoth = origZBoth }()
	core.ZBoth = zerolog.New(os.Stderr).With().Timestamp().Logger()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-123")

	corpus := []string{
		`x'; system("rm -rf /"); '`,
		`"; User.destroy_all; "`,
		"back`tick`",
		`$(reboot)`,
		`multi
line`,
		`{"json":"looking"}`,
	}

	for _, evil := range corpus {
		calls, restore := captureArgv("nil")
		UserExists("inst1", evil)
		if len(*calls) != 1 {
			restore()
			t.Fatalf("expected 1 call for %q, got %d", evil, len(*calls))
		}
		call := (*calls)[0]
		restore()

		// 1. the hostile value must never appear in the command line
		for _, a := range call.args {
			if strings.Contains(a, evil) {
				t.Errorf("hostile input %q leaked into argv element %q", evil, a)
			}
		}
		// 2. it must arrive intact as JSON on stdin
		var payload map[string]string
		if err := json.Unmarshal([]byte(call.stdin), &payload); err != nil {
			t.Fatalf("stdin was not valid JSON for %q: %v", evil, err)
		}
		if payload["email"] != evil {
			t.Errorf("hostile input mangled in JSON payload: want %q got %q", evil, payload["email"])
		}
		// 3. the ruby script itself is a fixed literal reading from stdin
		script := call.args[len(call.args)-1]
		if !strings.Contains(script, "JSON.parse(STDIN.read)") {
			t.Errorf("rails runner script does not read data from stdin: %q", script)
		}
	}
}
