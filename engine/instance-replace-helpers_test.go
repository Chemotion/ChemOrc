package engine

import (
	"testing"
	"time"
)

// rollbackViaReplace restores main from its newest full snapshot into a new
// instance named newName (main is retired on 2026-12-07), with the start,
// stop and proxy seams stubbed; it returns the snapshot's stamp.
func rollbackViaReplace(t *testing.T, newName string) (string, error) {
	t.Helper()
	origStart, origStop, origRefresh, origNow := replaceStart, replaceStop, replaceRefreshProxy, replaceNow
	t.Cleanup(func() {
		replaceStart, replaceStop, replaceRefreshProxy, replaceNow = origStart, origStop, origRefresh, origNow
	})
	replaceStart = func(string) error { return nil }
	replaceStop = func(string) error { return nil }
	replaceRefreshProxy = func() {}
	replaceNow = func() time.Time { return time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local) }
	res, err := InstanceReplace("main", ReplaceOptions{NewName: newName})
	return res.Stamp, err
}
