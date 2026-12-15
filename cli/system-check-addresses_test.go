package cli

import (
	"io"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

// stubAddressTest puts the containers and the network out of reach: the ELN's
// container answers "reachable", this machine gets 403 from every host but
// one that is not found.
func stubAddressTest(t *testing.T, up bool) {
	t.Helper()
	origExec, origDir, origProbe := core.ExecCommand, core.ExecCommandDir, engine.AddressProbe
	t.Cleanup(func() {
		core.ExecCommand, core.ExecCommandDir, engine.AddressProbe = origExec, origDir, origProbe
	})
	core.ExecCommand = func(in io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) == 0 || args[0] != "ps" {
			return origExec(in, name, args...)
		}
		if up {
			return []byte("eln\tUp 1 hour x\n"), nil
		}
		return []byte("eln\tExited (0) 1 hour ago x\n"), nil
	}
	core.ExecCommandDir = func(dir string, in io.Reader, name string, args ...string) ([]byte, error) {
		line := strings.Join(args, " ")
		if strings.HasPrefix(line, "compose ps --status") {
			return []byte("eln\nspectra\n"), nil
		}
		if !strings.HasPrefix(line, "compose exec -T") {
			return origDir(dir, in, name, args...)
		}
		var b strings.Builder
		for _, h := range args[8:] {
			b.WriteString(h + " 0 200\n")
		}
		return []byte(b.String()), nil
	}
	engine.AddressProbe = func(target string) (int, error) {
		if target == "github.com" {
			return 0, io.ErrUnexpectedEOF
		}
		return 403, nil
	}
}

func TestSystemCheckAddressesLists(t *testing.T) {
	defer testSetup(t)()
	stubAddressTest(t, true)
	out, err := runEncCLI(t, "system", "check", "addresses")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"The ELN's containers (eln and worker) contact:", "pubchem.ncbi.nlm.nih.gov: names, CAS numbers", "without it:", "only with a CAS API key",
		"A user's browser contacts", "chemOrc contacts, on this machine:", "Docker contacts, on this machine:", "registry-1.docker.io"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "reachable") {
		t.Errorf("nothing was tried:\n%s", out)
	}
}

func TestSystemCheckAddressesTest(t *testing.T) {
	defer testSetup(t)()
	stubAddressTest(t, true)
	out, err := runEncCLI(t, "system", "check", "addresses", "--test")
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + out)
	for _, want := range []string{"[REACHABLE  ] pubchem.ncbi.nlm.nih.gov: answered with HTTP 200 (from the ELN's container)",
		"[BROWSER    ] service.tib.eu: open https://service.tib.eu in a user's browser",
		"[BLOCKED    ] github.com:", "blocked or not reachable"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}

func TestSystemCheckAddressesTestInstanceOff(t *testing.T) {
	defer testSetup(t)()
	stubAddressTest(t, false)
	out, err := runEncCLI(t, "system", "check", "addresses", "--test")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "turn the instance on to test") {
		t.Errorf("no hint:\n%s", out)
	}
}

func TestSystemCheckAddressesAirgappedRefusesAndQuietPrintsNothing(t *testing.T) {
	defer testSetup(t)()
	stubAddressTest(t, true)
	if out, err := runEncCLI(t, "system", "check", "addresses", "--quiet"); err != nil || strings.Contains(out, "pubchem") {
		t.Errorf("quiet: %q, %v", out, err)
	}
	if out, err := runEncCLI(t, "system", "check", "addresses", "--test", "--quiet"); err != nil || strings.Contains(out, "pubchem") || strings.Contains(out, "reachable") {
		t.Errorf("quiet test: %q, %v", out, err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	_, err := runEncCLI(t, "system", "check", "addresses", "--test")
	if err == nil || !strings.Contains(err.Error(), "air-gapped") {
		t.Errorf("air-gapped: %v", err)
	}
}
