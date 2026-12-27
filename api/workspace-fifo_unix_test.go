//go:build !windows

package api

import (
	"net/http"
	"net/http/httptest"
	"syscall"
	"testing"
	"time"
)

// A named pipe in the work folder is refused at once instead of reading
// from it, which would block until something writes into it.
func TestWorkspaceRefusesANonRegularFile(t *testing.T) {
	defer apiTestSetup(t)()
	t.Chdir(t.TempDir())
	if err := syscall.Mkfifo("pipe.log", 0o600); err != nil {
		t.Skip("can't make a named pipe here:", err)
	}
	server := NewServer()
	done := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/workspace/file?path=pipe.log", nil))
		done <- rec.Code
	}()
	select {
	case code := <-done:
		if code == http.StatusOK {
			t.Errorf("a named pipe was read: %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("reading a named pipe blocked")
	}
}
