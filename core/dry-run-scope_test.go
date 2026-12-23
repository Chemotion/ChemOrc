package core

import (
	"testing"
	"testing/synctest"
	"time"
)

// RunDry makes its own goroutine dry, and goroutines it starts with Go;
// another goroutine at the same time stays live.
func TestRunDryIsPerGoroutine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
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
		synctest.Wait()
		if n := dryGoroutineCount.Load(); n != 0 {
			t.Fatalf("%d dry goroutines left", n)
		}
	})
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

// When the goroutine id cannot be read every goroutine has id 0: a RunDry
// that ends must not end the dry run of another that is still running.
func TestRunDryWithUnreadableGoroutineIDs(t *testing.T) {
	origConf, origID := Conf, goroutineID
	t.Cleanup(func() { Conf, goroutineID = origConf, origID })
	Conf = NewSafeViper()
	goroutineID = func() uint64 { return 0 }

	firstUp, firstDone := make(chan struct{}), make(chan struct{})
	secondUp, release := make(chan struct{}), make(chan struct{})
	dryAfter := make(chan bool)
	go RunDry(func() {
		close(firstUp)
		<-secondUp
	})
	go func() {
		<-firstUp
		RunDry(func() {
			close(secondUp)
			<-firstDone
			<-release
			dryAfter <- DryRun()
		})
	}()
	<-secondUp
	// the first RunDry ends; the second is still running
	synctestWait := time.After(50 * time.Millisecond)
	<-synctestWait
	close(firstDone)
	close(release)
	if !<-dryAfter {
		t.Error("the end of one RunDry ended the dry run of another")
	}
}
