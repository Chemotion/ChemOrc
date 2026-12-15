//go:build integration

// Package engine: opt-in Docker integration test.
//
// This file is excluded from the default build/test (`go build ./...`,
// `go test ./...`, and the CI gate in .github/workflows/test.yml never
// compile it) because it drives a real docker-compose lifecycle against the
// full Chemotion image set (~30GB, several real containers, a genuine Rails
// boot + DB migration) — the exact thing the project's stub-seam testing
// model deliberately avoids for speed/portability/determinism. Run it
// explicitly, on demand, when you want end-to-end confidence that the real
// (non-stubbed) CallVirtualizerDir/ExecCommandDir path still works against
// real Docker:
//
//	go test -tags=integration ./engine/... -run TestDockerIntegration -v
//
// Requires: docker on PATH, and the images in payload/compose.yml already
// pulled (the test does not pull anything itself — a cold pull would make
// this unusably slow and is exactly what the tag is meant to let you avoid
// paying for on every normal test run).
package engine

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/rs/zerolog"
)

// integrationTestRecoverFatal runs f and, if it panics with a logFatal-raised
// *fatalError, converts that into a returned error so a slow-but-real failure
// (e.g. a ping timeout) fails the test with a clear message instead of
// crashing the test binary. Any other panic is re-raised.
func integrationTestRecoverFatal(f func()) (ferr error) {
	defer func() {
		if r := recover(); r != nil {
			if fe := core.FatalToError(r); fe != nil {
				ferr = fe
			} else {
				panic(r)
			}
		}
	}()
	f()
	return
}

// TestDockerIntegration_InstanceLifecycle drives the real (unstubbed)
// InstanceCreate -> InstanceStart -> InstanceStatus/ping -> InstanceRemove
// path against the project's actual default compose template
// (payload/compose.yml), using a throwaway instance name and an
// auto-assigned port so it cannot collide with any real instance already
// running on this machine. This is the one path nothing else in the test
// suite exercises for real: every other test stubs CallVirtualizerDir/
// ExecCommandDir, so this is the only automated check that the real Docker
// orchestration still works end to end.
func TestDockerIntegration_InstanceLifecycle(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not found on PATH; skipping integration test")
	}

	coretest.CoreTestFixture(t)

	origZBoth := core.ZBoth
	t.Cleanup(func() { core.ZBoth = origZBoth })
	core.ZBoth = zerolog.New(os.Stderr).With().Timestamp().Logger()

	origCurrentInstance := core.CurrentInstance
	t.Cleanup(func() { core.CurrentInstance = origCurrentInstance })
	core.CurrentInstance = ""

	// A cold first boot (dbupgrade + migrations) can take longer than the
	// production default even with images already cached; give it more room
	// here since a real integration run is expected to be slow, not fast.
	origPingTimeoutDefault := core.PingTimeoutDefault
	t.Cleanup(func() { core.PingTimeoutDefault = origPingTimeoutDefault })
	core.PingTimeoutDefault = 5 * time.Minute

	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())
	if err := core.WriteConfig(true); err != nil {
		t.Fatalf("failed to write initial config: %v", err)
	}

	givenName := "integtest"
	details := map[string]string{
		"givenName":     givenName,
		"name":          givenName + "-" + core.GetNewUniqueID(),
		"accessAddress": "http://localhost",
		"use":           "../payload/compose.yml",
	}

	t.Logf("creating throwaway instance %q from ../payload/compose.yml", details["name"])
	if err := InstanceCreate(details); err != nil {
		t.Fatalf("InstanceCreate failed: %v", err)
	}

	// However the test ends, tear the real containers/volumes down — this
	// touches the host Docker daemon, not the temp WorkDir, so it must run
	// regardless of pass/fail/panic.
	t.Cleanup(func() {
		t.Logf("removing throwaway instance %q", givenName)
		if err := InstanceRemove(givenName, true); err != nil {
			t.Errorf("cleanup: InstanceRemove failed, you may need to clean up manually (docker compose -p %s down --volumes): %v", details["name"], err)
		}
	})

	t.Logf("starting instance %q and waiting for it to become pingable (up to %s)", givenName, core.PingTimeoutDefault)
	if err := integrationTestRecoverFatal(func() { InstanceStart(givenName) }); err != nil {
		t.Fatalf("InstanceStart did not succeed: %v", err)
	}

	if status := core.InstanceStatus(givenName); status != core.StatusUp {
		t.Errorf("expected instance status %q after start, got %q", core.StatusUp, status)
	}

	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), "instance", givenName), 10*time.Second)
	defer cancel()
	if err := IsInstancePingable(ctx); err != nil {
		t.Errorf("expected the instance to still be pingable right after a successful start, got: %v", err)
	}
}
