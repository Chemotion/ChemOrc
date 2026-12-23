package backup

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// The dashboard's Backups page asks for a list of the backups here, with
// where each one is, and for the list of what is at the remote place, at
// almost the same time: both need the same look at the place, which can take
// long. The functions named …Shared let those requests use one look. They
// are for showing a list only: what sends, prunes or fetches reads the place
// itself (RemoteSnapshots, RemoteArchives, snapshotsAtPlace).

// sharedListing is one look at a remote place, running or done.
type sharedListing struct {
	done    chan struct{} // closed when list and err are set
	list    []ResticSnapshotInfo
	err     error
	expires time.Time // when a finished look is no longer used
}

var (
	sharedListingsLock sync.Mutex
	sharedListings     = map[string]*sharedListing{}
	sharedListingFor   = core.BackupSharedListingFor
)

// ForgetSharedListings makes the next shared look at any remote place a new
// one: after a change at a place. A look still running is answered to those
// already waiting for it and to nobody else.
func ForgetSharedListings() {
	sharedListingsLock.Lock()
	defer sharedListingsLock.Unlock()
	clear(sharedListings)
}

// sharedSnapshots lists the repository like Snapshots, or, with a bound,
// like snapshotsWithin, unless a look at it is running or was finished
// within sharedListingFor: then it answers with that one. A failed look is
// not kept. The caller may change the list it gets.
func (r ResticRepo) sharedSnapshots(bound time.Duration) ([]ResticSnapshotInfo, error) {
	key := strings.Join([]string{r.Label, r.Location.Location, r.Password}, "\x00")
	sharedListingsLock.Lock()
	look := sharedListings[key]
	if look == nil || (look.finished() && time.Now().After(look.expires)) {
		look = &sharedListing{done: make(chan struct{})}
		sharedListings[key] = look
		sharedListingsLock.Unlock()
		return r.lookShared(key, look, bound)
	}
	sharedListingsLock.Unlock()

	core.LogDebug("Using the look at the remote place of %s that another request started", r.Label)
	var giveUp <-chan time.Time
	if bound > 0 {
		giveUp = time.After(bound)
	}
	select {
	case <-look.done:
	case <-giveUp:
		return nil, r.gaveUp(bound)
	}
	if _, ended := errors.AsType[WhereTimeoutError](look.err); ended && bound == 0 {
		// that look had a bound, this one has none
		return r.Snapshots()
	}
	return slices.Clone(look.list), look.err
}

func (l *sharedListing) finished() bool {
	select {
	case <-l.done:
		return true
	default:
		return false
	}
}

// lookShared reads the repository for look, which others may be waiting for.
func (r ResticRepo) lookShared(key string, look *sharedListing, bound time.Duration) (list []ResticSnapshotInfo, err error) {
	defer func() {
		p := recover()
		if p != nil {
			err = core.ToError("the look at the remote place of %s failed: %v", r.Label, p)
		}
		sharedListingsLock.Lock()
		look.list, look.err, look.expires = slices.Clone(list), err, time.Now().Add(sharedListingFor)
		if err != nil && sharedListings[key] == look {
			delete(sharedListings, key)
		}
		close(look.done)
		sharedListingsLock.Unlock()
		if p != nil {
			panic(p)
		}
	}()
	if bound > 0 {
		return r.snapshotsWithin(bound)
	}
	return r.Snapshots()
}
