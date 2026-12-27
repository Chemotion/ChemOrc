package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

// msgCapturingPrompter is a one-off Prompter that records the message
// passed to Confirm, since stubPrompter's confirmFn deliberately doesn't
// receive it (most tests only care about the resulting behavior, not the
// prompt copy). Always declines.
type msgCapturingPrompter struct {
	lastConfirmMsg string
}

func (p *msgCapturingPrompter) Select(_ string, options []string) (string, error) {
	if len(options) > 0 {
		return options[0], nil
	}
	return "", nil
}

func (p *msgCapturingPrompter) String(_ string, _ func(string) error, _ ...string) (string, error) {
	return "testvalue", nil
}

func (p *msgCapturingPrompter) Confirm(msg string, _ bool) (bool, error) {
	p.lastConfirmMsg = msg
	return false, nil
}

func (p *msgCapturingPrompter) Password(_ string) (string, error) {
	return "testpassword", nil
}

func (p *msgCapturingPrompter) MultiSelect(_ string, _ []string, _ []bool) ([]int, error) {
	return nil, nil
}

// TestAdvancedUpdateForceDeprecatedWarning covers the deprecated --force
// flag's warning message (cli/system-maintain-update.go); TestAdvancedUpdate in root_test.go only
// covers --disable-autocheck.
// Declines the update confirm so engine.SelfUpdate is never actually invoked.
func TestAdvancedUpdateForceDeprecatedWarning(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	prompter = stubPrompter{confirmFn: func() bool { return false }}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "update", "--force"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("system maintain update --force failed: %v", err)
		}
	})
	if !strings.Contains(output, "This flag is now deprecated") {
		t.Errorf("expected the deprecated-flag warning, got: %s", output)
	}
}

// TestAdvancedUpdateAlreadyUpToDateMessage covers the "already up to date"
// question variant (cli/system-maintain-update.go) when engine.CheckLatestVersion
// matches core.VersionCLI — which is testSetup's own default mock, so this
// path was actually always exercised incidentally, just never asserted on.
func TestAdvancedUpdateAlreadyUpToDateMessage(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	capturing := &msgCapturingPrompter{}
	prompter = capturing

	rootCmd.SetArgs([]string{"system", "maintain", "update"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("system maintain update failed: %v", err)
	}
	if !strings.Contains(capturing.lastConfirmMsg, "is already up to date") {
		t.Errorf("expected the already-up-to-date question, got: %q", capturing.lastConfirmMsg)
	}
}

// TestAdvancedUpdateNewVersionAvailableMessage covers the other question
// variant, when a newer version is actually available (testSetup's default engine.CheckLatestVersion mock always matches
// core.VersionCLI, so this needed an explicit override).
func TestAdvancedUpdateNewVersionAvailableMessage(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	origCheckLatestVersion := engine.CheckLatestVersion
	defer func() { engine.CheckLatestVersion = origCheckLatestVersion }()
	engine.CheckLatestVersion = func() (string, error) { return "99.99.99", nil }

	capturing := &msgCapturingPrompter{}
	prompter = capturing

	rootCmd.SetArgs([]string{"system", "maintain", "update"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("system maintain update failed: %v", err)
	}
	if !strings.Contains(capturing.lastConfirmMsg, "Update "+core.NameCLI+" from version") || !strings.Contains(capturing.lastConfirmMsg, "99.99.99") {
		t.Errorf("expected the new-version-available question, got: %q", capturing.lastConfirmMsg)
	}
}

// TestAdvancedUpdateNeverGoesBackToAnOlderRelease: whoever runs a pre-release
// is not offered the latest release while that is an older one.
func TestAdvancedUpdateNeverGoesBackToAnOlderRelease(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	origCheckLatestVersion := engine.CheckLatestVersion
	defer func() { engine.CheckLatestVersion = origCheckLatestVersion }()
	engine.CheckLatestVersion = func() (string, error) { return "0.2.33", nil }

	capturing := &msgCapturingPrompter{}
	prompter = capturing
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "update"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("system maintain update failed: %v", err)
		}
	})
	if capturing.lastConfirmMsg != "" {
		t.Errorf("an older release was offered: %q", capturing.lastConfirmMsg)
	}
	if !strings.Contains(output, "there is nothing to update") {
		t.Errorf("expected to read that there is nothing to update, got: %s", output)
	}
}

// Offline, the latest release can't be read: the update says so and changes
// nothing; it never downloads its own version again on a guess.
func TestAdvancedUpdateOfflineChangesNothing(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	origCheckLatestVersion, origDownloadFile := engine.CheckLatestVersion, core.DownloadFile
	defer func() { engine.CheckLatestVersion, core.DownloadFile = origCheckLatestVersion, origDownloadFile }()
	engine.CheckLatestVersion = func() (string, error) { return "", errors.New("GitHub could not be reached") }
	core.DownloadFile = func(fileURL, _ string) (string, error) {
		if strings.HasSuffix(fileURL, "/"+core.NameCLI) {
			t.Errorf("an update without knowing the latest release downloaded %s", fileURL)
		}
		return "", errors.New("offline")
	}
	rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "update"})
	err := rootCmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "nothing was changed") || !strings.Contains(err.Error(), "GitHub could not be reached") {
		t.Errorf("offline update: %v", err)
	}
}

// Quiet mode doesn't download the version it runs again.
func TestAdvancedUpdateQuietUpToDateDownloadsNothing(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	origDownloadFile := core.DownloadFile
	defer func() { core.DownloadFile = origDownloadFile }()
	core.DownloadFile = func(fileURL, _ string) (string, error) {
		if strings.HasSuffix(fileURL, "/"+core.NameCLI) {
			t.Errorf("an up-to-date quiet update downloaded %s", fileURL)
		}
		return "", errors.New("offline")
	}
	rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "update"})
	if err := rootCmd.Execute(); err != nil {
		t.Errorf("quiet update when up to date: %v", err)
	}
}

func TestAdvancedUpdate(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "update", "--disable-autocheck"})
		_ = rootCmd.Execute()
	})

	if strings.Contains(output, "panic") {
		t.Errorf("update --disable-autocheck failed: %s", output)
	}
}

func TestReleaseCLIBuild(t *testing.T) {
	// Paths relative to cli/ directory
	repoRoot := ".."

	// 1. Copy payload files to root (simulating workflow cp commands)
	filesToCopy := []struct {
		src string
		dst string
	}{
		{filepath.Join(repoRoot, "payload", "compose.yml"), filepath.Join(repoRoot, "compose.yml")},
	}

	for _, f := range filesToCopy {
		data, err := os.ReadFile(f.src)
		if err != nil {
			t.Fatalf("Failed to read source file %s: %v", f.src, err)
		}
		// Write to destination
		err = os.WriteFile(f.dst, data, 0644)
		if err != nil {
			t.Fatalf("Failed to write destination file %s: %v", f.dst, err)
		}
		// Register cleanup to remove the copied file
		t.Cleanup(func() {
			_ = os.Remove(f.dst)
		})
	}

	// 2. Run go mod verify
	verifyCmd := exec.Command("go", "mod", "verify")
	verifyCmd.Dir = repoRoot
	if output, err := verifyCmd.CombinedOutput(); err != nil {
		t.Fatalf("go mod verify failed: %v\nOutput:\n%s", err, string(output))
	}

	// 3. Compile for each platform using the build commands from release-cli.yml
	tempDir := t.TempDir()

	builds := []struct {
		goos   string
		goarch string
		output string
	}{
		{"linux", "amd64", "chemOrc"},
		{"darwin", "arm64", "chemOrc.arm.osx"},
		{"darwin", "amd64", "chemOrc.amd.osx"},
		{"windows", "amd64", "chemOrc.exe"},
	}

	for _, b := range builds {
		t.Run(b.goos+"-"+b.goarch, func(t *testing.T) {
			outputPath := filepath.Join(tempDir, b.output)
			cmd := exec.Command("go", "build", "-trimpath",
				`-ldflags=-s -w -X github.com/Chemotion/chemOrc/core.VersionCLI=test-tag`,
				"-o", outputPath, "../main.go")

			// Set the environment variables
			cmd.Env = append(os.Environ(),
				"CGO_ENABLED=0",
				"GOOS="+b.goos,
				"GOARCH="+b.goarch,
			)

			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("Failed to build for %s/%s. Error: %v\nOutput:\n%s", b.goos, b.goarch, err, string(output))
			}

			// For the platform matching the test host, actually run the binary
			// and confirm the ldflag really reached core.VersionCLI - a broken
			// symbol path (e.g. the wrong package) would otherwise only be
			// caught by someone noticing every release reports the same
			// version, which is exactly the bug this test exists to catch.
			if b.goos == runtime.GOOS && b.goarch == runtime.GOARCH {
				verCmd := exec.Command(outputPath, "--version")
				verOut, err := verCmd.CombinedOutput()
				if err != nil {
					t.Fatalf("Failed to run built binary --version: %v\nOutput:\n%s", err, string(verOut))
				}
				if !strings.Contains(string(verOut), "test-tag") {
					t.Fatalf("--version output does not contain the ldflag-injected version %q; got:\n%s", "test-tag", string(verOut))
				}
			}
		})
	}
}
