package engine

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/chigopher/pathlib"
)

// --- shared fixture helpers (prefixed fileTest to avoid collisions with
// sibling _test.go files being added concurrently to this package) ---

// fileTestFixture wires up WorkDir/Conf for a single instance called
// givenName -> internalName, restoring globals via t.Cleanup.
func fileTestFixture(t *testing.T, givenName, internalName string) {
	t.Helper()
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "name"), internalName)
}

// fileTestStubCallVirtualizer installs a CallVirtualizer stub recording every
// invocation's argv and returning result for each call; restores the
// original on cleanup.
func fileTestStubCallVirtualizer(t *testing.T, result bool) *[][]string {
	t.Helper()
	origCallVirtualizer := core.CallVirtualizer
	calls := &[][]string{}
	t.Cleanup(func() { core.CallVirtualizer = origCallVirtualizer })
	core.CallVirtualizer = func(args []string) error {
		*calls = append(*calls, args)
		return stubResult(result)
	}
	return calls
}

func TestCopyIntoInstance_PathTraversalRejected(t *testing.T) {
	fileTestFixture(t, "inst1", "inst1-123")
	calls := fileTestStubCallVirtualizer(t, true)

	hostSrc := t.TempDir()

	maliciousDests := []string{
		"../escape.txt",
		"../../etc/passwd",
		"sub/../../escape.txt",
		"/etc/passwd",
		"/absolute/path",
	}

	for _, dest := range maliciousDests {
		t.Run(dest, func(t *testing.T) {
			err := CopyIntoInstance("inst1", hostSrc, dest)
			if err == nil {
				t.Fatalf("expected CopyIntoInstance to reject destination %q, got nil error", dest)
			}
			if !strings.Contains(err.Error(), "cannot escape it") {
				t.Errorf("expected escape-related error for %q, got %q", dest, err.Error())
			}
		})
	}

	if len(*calls) != 0 {
		t.Errorf("expected no CallVirtualizer invocations for rejected paths, got %d: %v", len(*calls), *calls)
	}
}

func TestCopyIntoInstance_LegitPathSucceeds(t *testing.T) {
	fileTestFixture(t, "inst1", "inst1-123")
	calls := fileTestStubCallVirtualizer(t, true)

	hostSrc := t.TempDir()
	if err := pathlibWriteHelper(hostSrc, "myfile.txt", "hello"); err != nil {
		t.Fatalf("failed to write source file: %v", err)
	}

	err := CopyIntoInstance("inst1", hostSrc+"/myfile.txt", "sub/dir/myfile.txt")
	if err != nil {
		t.Fatalf("unexpected error for legitimate destination: %v", err)
	}

	if len(*calls) != 1 {
		t.Fatalf("expected exactly one CallVirtualizer invocation, got %d", len(*calls))
	}
	argv := (*calls)[0]

	if len(argv) < 2 || argv[0] != "run" || argv[1] != "--rm" {
		t.Errorf("expected argv to start with [run --rm], got %v", argv)
	}
	joined := strings.Join(argv, " ")
	if !strings.Contains(joined, "-v "+hostSrc+":/src") {
		t.Errorf("expected argv to bind-mount host source dir, got %v", argv)
	}
	instanceDir := core.WorkDir.Join(core.InstancesWord, "inst1-123").String()
	if !strings.Contains(joined, "-v "+instanceDir+":/dest") {
		t.Errorf("expected argv to bind-mount instance dir, got %v", argv)
	}
	if !strings.Contains(joined, "busybox") {
		t.Errorf("expected argv to invoke busybox helper, got %v", argv)
	}
	if !strings.Contains(joined, "/dest/sub/dir/myfile.txt") {
		t.Errorf("expected argv shell command to reference cleaned destination path, got %v", argv)
	}
}

func TestCopyIntoInstance_VirtualizerFailure(t *testing.T) {
	fileTestFixture(t, "inst1", "inst1-123")
	fileTestStubCallVirtualizer(t, false)

	hostSrc := t.TempDir()
	err := CopyIntoInstance("inst1", hostSrc, "dest.txt")
	if err == nil {
		t.Fatalf("expected an error when CallVirtualizer reports failure")
	}
	if !strings.Contains(err.Error(), "failed to copy file into instance") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestCopyIntoInstance_InvalidInstanceName(t *testing.T) {
	coretest.CoreTestFixture(t)

	var err error
	if didFatal(func() { err = CopyIntoInstance("no-such-instance", t.TempDir(), "dest.txt") }) {
		t.Fatal("CopyIntoInstance of an unknown instance is fatal: it must be an error")
	}
	if err == nil {
		t.Errorf("expected CopyIntoInstance to fail for an unknown instance")
	}
}

func TestCopyOutInstance_PathTraversalRejected(t *testing.T) {
	fileTestFixture(t, "inst1", "inst1-123")
	calls := fileTestStubCallVirtualizer(t, true)

	hostDest := t.TempDir()

	maliciousSrcs := []string{
		"../escape.txt",
		"../../etc/passwd",
		"sub/../../escape.txt",
		"/etc/passwd",
		"/absolute/path",
	}

	for _, src := range maliciousSrcs {
		t.Run(src, func(t *testing.T) {
			err := CopyOutInstance("inst1", src, hostDest)
			if err == nil {
				t.Fatalf("expected CopyOutInstance to reject source %q, got nil error", src)
			}
			if !strings.Contains(err.Error(), "cannot escape it") {
				t.Errorf("expected escape-related error for %q, got %q", src, err.Error())
			}
		})
	}

	if len(*calls) != 0 {
		t.Errorf("expected no CallVirtualizer invocations for rejected paths, got %d: %v", len(*calls), *calls)
	}
}

func TestCopyOutInstance_LegitPathSucceeds(t *testing.T) {
	fileTestFixture(t, "inst1", "inst1-123")
	calls := fileTestStubCallVirtualizer(t, true)

	hostDest := t.TempDir()

	err := CopyOutInstance("inst1", "sub/dir/myfile.txt", hostDest+"/myfile.txt")
	if err != nil {
		t.Fatalf("unexpected error for legitimate source: %v", err)
	}

	if len(*calls) != 1 {
		t.Fatalf("expected exactly one CallVirtualizer invocation, got %d", len(*calls))
	}
	argv := (*calls)[0]

	if len(argv) < 2 || argv[0] != "run" || argv[1] != "--rm" {
		t.Errorf("expected argv to start with [run --rm], got %v", argv)
	}
	joined := strings.Join(argv, " ")
	instanceDir := core.WorkDir.Join(core.InstancesWord, "inst1-123").String()
	if !strings.Contains(joined, "-v "+instanceDir+":/src") {
		t.Errorf("expected argv to bind-mount instance dir as source, got %v", argv)
	}
	if !strings.Contains(joined, "-v "+hostDest+":/dest") {
		t.Errorf("expected argv to bind-mount host dest dir, got %v", argv)
	}
	if !strings.Contains(joined, "busybox") {
		t.Errorf("expected argv to invoke busybox helper, got %v", argv)
	}
	if !strings.Contains(joined, "/src/sub/dir/myfile.txt") {
		t.Errorf("expected argv shell command to reference cleaned source path, got %v", argv)
	}
}

func TestCopyOutInstance_VirtualizerFailure(t *testing.T) {
	fileTestFixture(t, "inst1", "inst1-123")
	fileTestStubCallVirtualizer(t, false)

	hostDest := t.TempDir()
	err := CopyOutInstance("inst1", "src.txt", hostDest)
	if err == nil {
		t.Fatalf("expected an error when CallVirtualizer reports failure")
	}
	if !strings.Contains(err.Error(), "failed to copy file out of instance") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestCopyOutInstance_InvalidInstanceName(t *testing.T) {
	coretest.CoreTestFixture(t)

	var err error
	if didFatal(func() { err = CopyOutInstance("no-such-instance", "src.txt", t.TempDir()) }) {
		t.Fatal("CopyOutInstance of an unknown instance is fatal: it must be an error")
	}
	if err == nil {
		t.Errorf("expected CopyOutInstance to fail for an unknown instance")
	}
}

// pathlibWriteHelper is a tiny local convenience for writing a file inside an
// already-existing directory in tests above.
func pathlibWriteHelper(dir, name, content string) error {
	return pathlib.NewPath(dir).Join(name).WriteFile([]byte(content))
}
