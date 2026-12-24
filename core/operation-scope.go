package core

import (
	"bytes"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
)

// The dashboard answers several requests at the same time, and some things
// hold for one of them only: that it runs dry (RunDry), or the key files it
// was given. Such a value belongs to the goroutine that runs the operation
// (Scoped), so that the functions it calls find it (ScopedValues) without a
// parameter for it, and other operations don't. A goroutine an operation
// starts has the operation's values only when started with Go.
var (
	scopeMu    sync.RWMutex
	scopes     = map[uint64][]*scopedValue{} // goroutine id -> its values, the oldest first
	scopeCount atomic.Int64                  // how many values there are, over all goroutines
)

// ScopeKey names one kind of scoped value. Each kind is one variable made
// with new(ScopeKey): it is the pointer that tells kinds apart.
type ScopeKey struct{ _ byte }

type scopedValue struct {
	key   *ScopeKey
	value any
}

// Scoped gives the calling goroutine, and those it starts with Go from here
// on, value under key until the function it returns is called, on the same
// goroutine. Values of one key don't replace each other: see ScopedValues.
func Scoped(key *ScopeKey, value any) (end func()) {
	return addScoped(goroutineID(), []*scopedValue{{key: key, value: value}})
}

func addScoped(id uint64, values []*scopedValue) (end func()) {
	scopeMu.Lock()
	scopes[id] = append(scopes[id], values...)
	scopeMu.Unlock()
	scopeCount.Add(int64(len(values)))
	return sync.OnceFunc(func() {
		scopeMu.Lock()
		// One occurrence each: when ids can't be read, all goroutines share
		// one list, and a value passed on with Go is in it more than once.
		for _, v := range values {
			if i := slices.Index(scopes[id], v); i >= 0 {
				scopes[id] = slices.Delete(scopes[id], i, i+1)
			}
		}
		if len(scopes[id]) == 0 {
			delete(scopes, id)
		}
		scopeMu.Unlock()
		scopeCount.Add(-int64(len(values)))
	})
}

// ScopedValues are the values the calling goroutine has under key, the
// newest first.
func ScopedValues(key *ScopeKey) []any {
	var values []any
	for _, v := range slices.Backward(scopedHere()) {
		if v.key == key {
			values = append(values, v.value)
		}
	}
	return values
}

// scopedHere are all values of the calling goroutine.
func scopedHere() []*scopedValue {
	if scopeCount.Load() == 0 {
		return nil // no operation has any: skip reading the stack
	}
	id := goroutineID()
	scopeMu.RLock()
	defer scopeMu.RUnlock()
	return slices.Clone(scopes[id])
}

// Go runs fn on a new goroutine that has the scoped values of the calling
// one: code that an operation runs on a goroutine of its own starts it with
// Go, so that a dry run stays dry there and what a request was given is
// found there.
func Go(fn func()) {
	values := scopedHere()
	if len(values) == 0 {
		go fn()
		return
	}
	go func() {
		defer addScoped(goroutineID(), values)()
		fn()
	}()
}

// goroutineID is readGoroutineID, as a variable so that a test can make the
// id unreadable. It is the calling goroutine's id, read from the first line of
// its stack trace ("goroutine 18 [running]:"), which has had that form
// since Go 1. Go has no other way to name the goroutine that runs. It is 0
// if the line cannot be read; then all goroutines share their values, and a
// RunDry makes all of them dry, as --dry-run would: never fewer than it
// should.
var goroutineID = readGoroutineID

func readGoroutineID() uint64 {
	var buf [64]byte
	line := bytes.TrimPrefix(buf[:runtime.Stack(buf[:], false)], []byte("goroutine "))
	if end := bytes.IndexByte(line, ' '); end > 0 {
		if id, err := strconv.ParseUint(string(line[:end]), 10, 64); err == nil {
			return id
		}
	}
	return 0
}
