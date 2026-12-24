package guards

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// returnsFailure are the actions, and the variables that stand for them,
// whose failure is only in the error they return: called without looking at
// it, a failed start would be reported as done.
var returnsFailure = regexp.MustCompile(`(?m)^\s*(?:engine\.|compose\.|core\.)?(InstanceStart|InstanceStop|InstanceRestart|InstanceSwitch|InstanceLog|SelfUpdate|ParseCompose|ParseAndPullCompose|UpdateConfig|Failure|Stopped|startInstance|restartInstance|startNewInstance|selectOnlyInstance|replaceStart|replaceStop)\(.*$`)

func TestNoFailureOfAnActionIsDropped(t *testing.T) {
	for _, dir := range []string{"core", "engine", "api", "cli"} {
		err := filepath.WalkDir(filepath.Join("..", "..", dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			source, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, call := range returnsFailure.FindAllString(string(source), -1) {
				t.Errorf("%s: the error of `%s` is dropped", path, strings.TrimSpace(call))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
