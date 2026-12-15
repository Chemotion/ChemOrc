package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// writeCompanionCompose writes a companion's compose file for a status test.
func writeCompanionCompose(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// statusOutput runs a status command with `docker compose ps` answering
// "Up".
func statusOutput(t *testing.T, args ...string) string {
	t.Helper()
	origExecCommand := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExecCommand })
	core.ExecCommand = func(stdin io.Reader, name string, a ...string) ([]byte, error) {
		if joined := strings.Join(a, " "); strings.Contains(joined, "compose") && strings.Contains(joined, "ps") {
			return []byte("Up 5 minutes"), nil
		}
		return origExecCommand(stdin, name, a...) // `docker --version` and the like: the test setup's stand-ins
	}
	return captureOutput(func() {
		rootCmd.SetArgs(args)
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	})
}

// `dozzle status` names Dozzle's loopback address and its path in the
// dashboard, as the dashboard links it.
func TestDozzleStatusNamesBothAddresses(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	writeCompanionCompose(t, core.DozzleCompanion.ComposePath(), "services:\n  dozzle:\n    ports:\n      - \"127.0.0.1:8095:8080\"\n")

	out := statusOutput(t, "system", "plugins", "dozzle", "status")
	if !strings.Contains(out, "Dozzle on this machine: http://127.0.0.1:8095"+core.DozzleBasePath+"/") {
		t.Errorf("no direct address in:\n%s", out)
	}
	if !strings.Contains(out, "Dozzle in the dashboard: "+core.DozzleBasePath+"/") {
		t.Errorf("no dashboard path in:\n%s", out)
	}
}

// `proxy status` names Traefik's dashboard both ways, and only for Traefik.
func TestProxyStatusNamesTraefikDashboardOnlyForTraefik(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	compose := core.ProxyCompanion.ComposePath()

	writeCompanionCompose(t, compose, "services:\n  traefik:\n    image: traefik\n")
	out := statusOutput(t, "system", "plugins", "proxy", "status")
	if !strings.Contains(out, fmt.Sprintf("Traefik's dashboard on this machine: http://127.0.0.1:%d/dashboard/", core.TraefikDashboardDefaultPort)) ||
		!strings.Contains(out, "Traefik's dashboard in the dashboard: "+core.TraefikDashboardBasePath+"/") {
		t.Errorf("Traefik's dashboard not named in:\n%s", out)
	}

	writeCompanionCompose(t, compose, "services:\n  nginx:\n    image: nginx\n")
	if out := statusOutput(t, "system", "plugins", "proxy", "status"); strings.Contains(out, "Traefik") {
		t.Errorf("Traefik named for nginx:\n%s", out)
	}
}
