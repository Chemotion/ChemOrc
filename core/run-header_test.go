package core

import (
	"runtime"
	"strings"
	"sync"
	"testing"
)

// The run header is written once per run, at info, and says what a log
// excerpt needs to describe itself.
func TestRunHeaderIsWrittenOnceWithTheRunsFacts(t *testing.T) {
	origEngine, origCompose := foundEngineVersion, foundComposeVersion
	t.Cleanup(func() { foundEngineVersion, foundComposeVersion = origEngine, origCompose; runHeaderOnce = sync.Once{} })
	runHeaderOnce = sync.Once{}
	foundEngineVersion, foundComposeVersion = "28.1.1", "2.35.1"
	path := initLogIn(t, "instance", "settings", "--value", "s3cr3tvalue", "--airgap")
	Conf.Set("version", "3.0")
	LogRunHeader()
	LogRunHeader()
	var headers []map[string]any
	for _, line := range decodeLines(t, writtenLines(t, path)) {
		if line["message"] == NameCLI+" "+VersionCLI+" started" {
			headers = append(headers, line)
		}
	}
	if len(headers) != 1 {
		t.Fatalf("want one header line, got %d", len(headers))
	}
	header := headers[0]
	for key, want := range map[string]any{
		"level": "info", "version": VersionCLI, "os": runtime.GOOS, "arch": runtime.GOARCH,
		"docker_engine": "28.1.1", "docker_compose": "2.35.1", "config_version": "3.0", "quiet": true,
	} {
		if header[key] != want {
			t.Errorf("header %s = %v, want %v", key, header[key], want)
		}
	}
	for _, key := range []string{"commit", "work_dir", "installation_id", "airgap", "dry_run", "accessible", "debug"} {
		if _, ok := header[key]; !ok {
			t.Errorf("header lacks %s: %v", key, header)
		}
	}
	command, _ := header["command"].(string)
	if !strings.Contains(command, "--value <redacted>") || strings.Contains(command, "s3cr3tvalue") {
		t.Errorf("command line not redacted: %q", command)
	}
}
