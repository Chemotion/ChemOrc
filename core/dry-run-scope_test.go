package core

import (
	"testing"
	"time"
)

// RunDry makes its own goroutine dry, and goroutines it starts with Go;
// another goroutine at the same time stays live.
func TestRunDryIsPerGoroutine(t *testing.T) {
	origConf := Conf
	t.Cleanup(func() { Conf = origConf })
	Conf = NewSafeViper()

	if DryRun() {
		t.Fatal("dry before any dry run")
	}
	inside, started := make(chan struct{}), make(chan struct{})
	release := make(chan struct{})
	var dryInside, dryStarted bool
	go RunDry(func() {
		dryInside = DryRun()
		Go(func() {
			dryStarted = DryRun()
			close(started)
		})
		<-started
		close(inside)
		<-release
	})
	<-inside
	// The dry run is still going on: this goroutine is not part of it.
	liveMeanwhile := !DryRun()
	other := make(chan bool)
	go func() { other <- DryRun() }()
	otherDry := <-other
	close(release)

	if !dryInside || !dryStarted {
		t.Errorf("not dry inside RunDry (%v) or on a goroutine it started with Go (%v)", dryInside, dryStarted)
	}
	if !liveMeanwhile || otherDry {
		t.Errorf("a dry run leaked: the test goroutine dry %v, another goroutine dry %v", !liveMeanwhile, otherDry)
	}
	// Both dry goroutines end and leave no dry run behind.
	for deadline := time.Now().Add(5 * time.Second); dryGoroutineCount.Load() != 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d dry goroutines left", dryGoroutineCount.Load())
		}
	}
}

// A nested RunDry keeps the outer dry run until the outer one ends, and the
// end of the dry run leaves the goroutine live again.
func TestRunDryNestsAndEnds(t *testing.T) {
	origConf := Conf
	t.Cleanup(func() { Conf = origConf })
	Conf = NewSafeViper()
	before := dryGoroutineCount.Load()

	RunDry(func() {
		RunDry(func() {})
		if !DryRun() {
			t.Error("the end of a nested RunDry ended the outer one")
		}
	})
	if DryRun() {
		t.Error("still dry after RunDry returned")
	}
	if n := dryGoroutineCount.Load(); n != before {
		t.Errorf("%d dry goroutines left, %d before", n, before)
	}
}

// The process-wide --dry-run makes every goroutine dry.
func TestDryRunFlagCoversEveryGoroutine(t *testing.T) {
	origConf := Conf
	t.Cleanup(func() { Conf = origConf })
	Conf = NewSafeViper()
	Conf.Set(JoinKey(StateWord, "dry-run"), true)

	other := make(chan bool)
	go func() { other <- DryRun() }()
	if !DryRun() || !<-other {
		t.Error("--dry-run does not cover every goroutine")
	}
}

func TestGoroutineIDsDiffer(t *testing.T) {
	here := goroutineID()
	other := make(chan uint64)
	go func() { other <- goroutineID() }()
	if there := <-other; here == 0 || there == 0 || here == there {
		t.Errorf("goroutine ids %d and %d", here, there)
	}
}
