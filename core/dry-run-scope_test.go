package core

import (
	"sync"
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
		if n := scopeCount.Load(); n != 0 {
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
	before := scopeCount.Load()

	RunDry(func() {
		RunDry(func() {})
		if !DryRun() {
			t.Error("the end of a nested RunDry ended the outer one")
		}
	})
	if DryRun() {
		t.Error("still dry after RunDry returned")
	}
	if n := scopeCount.Load(); n != before {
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
	// before the cleanup puts back what they read
	var running sync.WaitGroup
	defer running.Wait()
	running.Go(func() {
		RunDry(func() {
			close(firstUp)
			<-secondUp
		})
	})
	running.Go(func() {
		<-firstUp
		RunDry(func() {
			close(secondUp)
			<-firstDone
			<-release
			dryAfter <- DryRun()
		})
	})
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

// What a dry run sets is there for the rest of it and gone afterwards, so
// that the next real change doesn't write it; also when it panics.
func TestRunDryPutsTheSettingsBack(t *testing.T) {
	origConf := Conf
	t.Cleanup(func() { Conf = origConf })
	Conf = NewSafeViper()
	Conf.Set("instances.one.port", 4000)
	before := Conf.settingAt("instances")

	func() {
		defer func() { _ = recover() }()
		RunDry(func() {
			Conf.Set("instances.one.port", 4001)
			Conf.Set("instances.one.port", 4002)
			Conf.Set("instances.two.port", 5000)
			if err := UpdateConfig(func(c *ConfigChange) error { return c.Remove("instances.one") }); err != nil {
				t.Error(err)
			}
			done := make(chan struct{})
			Go(func() { defer close(done); Conf.Set("proxy.kind", "nginx") })
			<-done
			if Conf.IsSet("instances.one") || Conf.GetInt("instances.two.port") != 5000 {
				t.Error("the dry run doesn't see what it set")
			}
			panic("stop")
		})
	}()
	if after := Conf.settingAt("instances"); after == nil || Conf.GetInt("instances.one.port") != 4000 || Conf.IsSet("instances.two.port") {
		t.Errorf("settings after the dry run: %v, before: %v", after, before)
	}
	if Conf.IsSet("proxy.kind") {
		t.Error("what a goroutine of the dry run set stayed")
	}
	Conf.Set("instances.one.port", 4003) // outside of a dry run it stays
	if Conf.GetInt("instances.one.port") != 4003 {
		t.Error("a real change was lost")
	}
}
