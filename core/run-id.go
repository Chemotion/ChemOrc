package core

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
)

var (
	runIDOnce  sync.Once
	runIDValue string
)

// RunID is a short random id for this chemOrc process, the same for every
// call. It links the records one run leaves behind: the history's
// Chemorc-Run trailer (engine/history/history.go) and the log lines' `run` field.
func RunID() string {
	runIDOnce.Do(func() {
		buf := make([]byte, 4)
		if _, err := rand.Read(buf); err != nil {
			runIDValue = "00000000"
			return
		}
		runIDValue = hex.EncodeToString(buf)
	})
	return runIDValue
}
