package guards

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A `docker run --rm` container carries labels, so that one left behind can
// be found: every such call is built with core.HelperRun. (`docker compose
// run` labels its containers itself.)
func TestHelperContainersAreLabelled(t *testing.T) {
	bare := regexp.MustCompile(`(^|[^,\s]\s*|Virtualizer,\s*)"run",\s*"--rm"`)
	for _, root := range []string{"../../core", "../../engine", "../../cli", "../../api"} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || filepath.Base(p) == "helper-containers.go" {
				return err
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(data), "\n") {
				if bare.MatchString(line) && !strings.Contains(line, `"compose"`) {
					t.Errorf("%s:%d runs a helper container without labels; use core.HelperRun: %s", p, i+1, strings.TrimSpace(line))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
