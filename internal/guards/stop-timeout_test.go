package guards

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every compose stop/down/restart that keeps an instance's data must pass
// --timeout StopTimeoutSeconds: compose's 10 s default SIGKILLs a
// large database mid-checkpoint. The calls listed in exempt either throw the
// data away or stop stateless helper stacks.
func TestDataKeepingStopsUseTimeout(t *testing.T) {
	exempt := map[string]string{
		"engine/instance-remove.go": "down --volumes deletes the data anyway",
		"engine/proxy/proxy.go":     "the proxy containers keep no data",
	}
	call := regexp.MustCompile(`"compose",\s*"(stop|down|restart)"`)
	timeout := regexp.MustCompile(`"--timeout", (core\.)?StopTimeoutSeconds`)
	var files []string
	const root = "../.."
	for _, pattern := range []string{"engine/*.go", "core/*.go", "engine/signin/*.go", "engine/takeover/*.go", "engine/backup/*.go", "engine/compose/*.go", "engine/proxy/*.go", "engine/patch/*.go", "api/*.go", "cli/*.go"} {
		matches, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
	found := 0
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatal(err)
		}
		f = filepath.ToSlash(f)
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if !call.MatchString(line) {
				continue
			}
			found++
			if _, ok := exempt[f]; ok {
				continue
			}
			if !timeout.MatchString(line) {
				t.Errorf("%s:%d: compose stop/down/restart without --timeout StopTimeoutSeconds: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
	if found == 0 {
		t.Fatal("found no compose stop/down/restart calls; the pattern is out of date")
	}
}
