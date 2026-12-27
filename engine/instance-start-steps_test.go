package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// Each step of a start fails in turn: the error says which, and nothing after
// it runs.
func TestInstanceStartFailsAtEveryStep(t *testing.T) {
	const up = "compose up -d [instances/alpha-a1b2c3]"
	pull := strings.ReplaceAll(createPull, "gamma-0a0b0c", "alpha-a1b2c3")
	for _, tc := range []struct {
		name     string
		setup    func(t *testing.T, s *stepTrace)
		err      []string // none: it starts
		commands []string
		event    string // one of the log
	}{
		{
			name:  "host folders",
			setup: func(t *testing.T, _ *stepTrace) { writeInWork(t, "instances/alpha-a1b2c3/shared", "in the way") },
			err:   []string{"Could not create directory <work>/instances/alpha-a1b2c3/shared/", "Please check folder permissions"},
		},
		{
			name: "compose.orc.yml",
			setup: func(t *testing.T, _ *stepTrace) {
				replaceByFolder(t, core.WorkPath("instances/alpha-a1b2c3/compose.orc.yml"))
			},
			err: []string{"Could not update the docker compose override configuration file for alpha: "},
		},
		{
			name: "download",
			setup: func(_ *testing.T, s *stepTrace) {
				s.missing, s.fail["pull"] = []string{"eln-4.0.1"}, coretest.ErrStubFailed
			},
			err: []string{"Could not download the images of the instance 'alpha': "}, commands: []string{pull},
		},
		{
			name: "download, which is cancelled",
			setup: func(_ *testing.T, s *stepTrace) {
				s.missing, s.fail["pull"] = []string{"eln-4.0.1"}, core.ErrPullCancelled
			},
			err: []string{"Stopped: "}, commands: []string{pull},
		},
		{
			name:  "starting",
			setup: func(_ *testing.T, s *stepTrace) { s.fail["up -d"] = coretest.ErrStubFailed },
			err:   []string{"Could not start the instance 'alpha'. Details are in "}, commands: []string{up},
		},
		{
			name:  "no answer in time",
			setup: func(*testing.T, *stepTrace) { InstancePing = func(string) string { return "connection refused" } },
			err:   []string{"The instance 'alpha' did not respond in time.", "no answer within 0 seconds: " + context.DeadlineExceeded.Error()}, commands: []string{up},
		},
		{
			name:  "an address it can't have",
			setup: func(*testing.T, *stepTrace) { InstancePing = func(string) string { return "no such host" } },
			err:   []string{"The startup check of the instance 'alpha' failed: ", "ping failed after 0 seconds: ping failed with permanent error: no such host"}, commands: []string{up},
		},
		{
			name:     "a certificate of its own",
			setup:    func(*testing.T, *stepTrace) { InstancePing = func(string) string { return "x509: unknown authority" } },
			commands: []string{up}, event: "warn: Ping failed because of an SSL error.",
		},
		{name: "nothing", setup: func(*testing.T, *stepTrace) {}, commands: []string{up}, event: "info: Successfully started instance called alpha in 0 seconds at "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := createSteps(t)
			s.missing = nil
			origPing, origSpinner := InstancePing, core.StartSpinner
			origExited, origDefault, origInterval := core.PingTimeoutExited, core.PingTimeoutDefault, core.PingInterval
			t.Cleanup(func() {
				InstancePing, core.StartSpinner = origPing, origSpinner
				core.PingTimeoutExited, core.PingTimeoutDefault, core.PingInterval = origExited, origDefault, origInterval
			})
			core.StartSpinner = nil
			core.PingTimeoutExited, core.PingTimeoutDefault, core.PingInterval = 20*time.Millisecond, 20*time.Millisecond, time.Millisecond
			InstancePing = func(string) string { return "200 OK" }
			tc.setup(t, s)
			r := runTraced(t, s, func() error { return InstanceStart("alpha") })
			if len(tc.err) == 0 && r.err != nil {
				t.Errorf("it failed: %v", r.err)
			}
			if len(tc.err) > 0 {
				r.wantError(t, false, tc.err...)
			}
			wantLines(t, "Docker commands", r.commands, tc.commands)
			if !slices.ContainsFunc(r.events, func(e string) bool { return strings.HasPrefix(e, tc.event) }) {
				t.Errorf("events:\n%s\nwant %q", strings.Join(r.events, "\n"), tc.event)
			}
			if tc.name == "no answer in time" {
				op, ok := errors.AsType[*core.OpError](r.err)
				if !ok || op.Op != "startup check" || op.Output != "connection refused" {
					t.Errorf("the error does not carry the last answer: %+v", op)
				}
			}
		})
	}
}
