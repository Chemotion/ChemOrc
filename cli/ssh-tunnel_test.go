package cli

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// TestSSHArgsPinNoAlgorithms: ssh and scp get no algorithm choice from
// chemOrc - no -c (ciphers), -m (MACs) or algorithm -o options; the only
// option is the connect timeout (docs/reference/security.md). The source
// guard internal/guards TestNoPinnedSSHAlgorithms covers every literal.
func TestSSHArgsPinNoAlgorithms(t *testing.T) {
	for name, argv := range map[string][]string{
		"ssh":    sshArgs("host", "user", "2222"),
		"tunnel": sshTunnelArgs("host", "user", "2222", 1234, 5678),
		"scp":    scpArgs("f", "host", "user", "2222", "/x"),
	} {
		options := argv[:slices.Index(argv, "--")]
		for i, arg := range options {
			if arg == "-c" || arg == "-m" {
				t.Errorf("%s: %s pins algorithms: %q", name, arg, argv)
			}
			if arg == "-o" && options[i+1] != "ConnectTimeout=8" && options[i+1] != "ExitOnForwardFailure=yes" && !strings.HasPrefix(options[i+1], "ServerAlive") {
				t.Errorf("%s: unexpected ssh option %q in %q", name, options[i+1], argv)
			}
		}
	}
}

// A host, ssh user or ssh port starting with "-" would reach ssh as an
// option (-oProxyCommand=... runs a local command). `gui connect` refuses it
// before running ssh at all.
func TestConnectRefusesOptionLikeSSHValues(t *testing.T) {
	commands := map[string][]string{
		"gui": {"gui", "connect", "--token=t", "--remote-gui-port=4321"},
	}
	bad := "-oProxyCommand=touch pwned"
	cases := map[string][]string{
		"host":             {"--", bad},
		"user":             {"--ssh-user=" + bad, "somehost"},
		"port":             {"--ssh-port=" + bad, "somehost"},
		"non-numeric port": {"--ssh-port=22 -v", "somehost"},
	}
	for cmdName, cmdArgs := range commands {
		for caseName, extra := range cases {
			t.Run(cmdName+"/"+caseName, func(t *testing.T) {
				stubOpenBrowser(t)
				teardown := testSetup(t)
				defer teardown()
				var calls [][]string
				origCmd := sshTunnelCommand
				t.Cleanup(func() { sshTunnelCommand = origCmd })
				sshTunnelCommand = func(name string, arg ...string) *exec.Cmd {
					calls = append(calls, append([]string{name}, arg...))
					return exec.Command("false")
				}
				args := append([]string{"--quiet"}, cmdArgs...)
				args = append(args, extra...)
				err := runCLI(t, args...)
				if err == nil {
					t.Errorf("%v: no error", args)
				}
				if len(calls) > 0 {
					t.Errorf("%v ran ssh: %v", args, calls)
				}
			})
		}
	}
}
