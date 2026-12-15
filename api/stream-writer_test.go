package api

import (
	"errors"
	"io"
	"testing"
)

type brokenClient struct{ writes int }

func (b *brokenClient) Write(p []byte) (int, error) {
	b.writes++
	return 0, errors.New("write: broken pipe")
}

// A dashboard that goes away mid-operation (a reload) must not fail the
// writes of the docker command's output: an error would stop the copy and
// docker would die of the broken pipe.
func TestStreamWriterOutlivesTheClient(t *testing.T) {
	client := &brokenClient{}
	fw := &flushingWriter{writer: client}
	var tail capture
	out := io.MultiWriter(fw, &tail) // as CallVirtualizerDir chains it
	for i := 0; i < 3; i++ {
		if n, err := out.Write([]byte("Downloading 4.2MB\n")); err != nil || n != 18 {
			t.Fatalf("write %d: n=%d err=%v", i, n, err)
		}
	}
	if client.writes != 1 {
		t.Errorf("the gone client was written %d times, want once", client.writes)
	}
	if tail.n != 3 {
		t.Errorf("the rest of the chain got %d writes, want 3", tail.n)
	}
}

type capture struct{ n int }

func (c *capture) Write(p []byte) (int, error) { c.n++; return len(p), nil }
