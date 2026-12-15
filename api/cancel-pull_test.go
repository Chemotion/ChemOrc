//go:build !windows

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// The download an operation waits for is cancelled while the operation holds
// the gate; its answer says so.
func TestCancelPullRoute(t *testing.T) {
	run := core.CallVirtualizerDir
	teardown := apiTestSetup(t)
	defer teardown()
	core.CallVirtualizerDir = run // with a stand-in for docker, below
	core.CallVirtualizer = func(args []string) error { return run("", args) }
	server := NewServer()
	ask := func(method, path, body string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-ChemOrc-GUI", "1")
		server.ServeHTTP(rec, req)
		var got map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		return rec.Code, got
	}
	if code, got := ask(http.MethodPost, cancelPullPath, ""); code != http.StatusNotFound || got["error"] == nil {
		t.Errorf("nothing runs: %d %v", code, got)
	}

	bin := t.TempDir()
	if err := os.WriteFile(bin+"/"+core.Virtualizer, []byte("#!/bin/sh\ncase \"$*\" in *pull*) trap 'exit 130' INT; echo ' abc Downloading 1MB'; while :; do sleep 0.05; done;; esac\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	compose := t.TempDir() + "/compose.yml"
	if err := os.WriteFile(compose, []byte("services:\n  eln:\n    image: eln:4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		code int
		body map[string]any
	}
	done := make(chan answer, 1)
	go func() {
		code, got := ask(http.MethodPost, "/api/instances/testinst/upgrade", `{"action":"pull-only","use":"`+compose+`"}`)
		done <- answer{code, got}
	}()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		_, got := ask(http.MethodGet, "/api/operations/current", "")
		if lines, _ := got["lines"].([]any); got["pulling"] == true && len(lines) > 0 {
			if got["notice"] != nil {
				t.Errorf("a notice for a download that just started: %v", got["notice"])
			}
			break
		}
		select {
		case a := <-done:
			t.Fatalf("the operation ended: %+v", a)
		default:
		}
		if time.Now().After(end) {
			t.Fatalf("no download: %v", got)
		}
	}
	if code, got := ask(http.MethodPost, cancelPullPath, ""); code != http.StatusOK || got["cancelled"] != true {
		t.Errorf("cancel: %d %v", code, got)
	}
	a := <-done
	if a.code < 400 || a.body["cancelled"] != true || a.body["ref"] == nil {
		t.Errorf("the operation's answer: %+v", a)
	}
}
