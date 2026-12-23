package core

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// A command bound to a context is killed once the context is done.
func TestExecCommandDirEndsWithItsContext(t *testing.T) {
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("no sleep command here")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := execCommandDir(ctx, "", nil, "sleep", "30"); err == nil {
		t.Error("an ended command succeeded")
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("the command ran on for %s", took)
	}
}
