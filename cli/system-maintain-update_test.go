package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/chigopher/pathlib"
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
	core.DownloadFile = func(fileURL, _ string) (pathlib.Path, error) {
		if strings.HasSuffix(fileURL, "/"+core.NameCLI) {
			t.Errorf("an update without knowing the latest release downloaded %s", fileURL)
		}
		return pathlib.Path{}, errors.New("offline")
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
	core.DownloadFile = func(fileURL, _ string) (pathlib.Path, error) {
		if strings.HasSuffix(fileURL, "/"+core.NameCLI) {
			t.Errorf("an up-to-date quiet update downloaded %s", fileURL)
		}
		return pathlib.Path{}, errors.New("offline")
	}
	rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "update"})
	if err := rootCmd.Execute(); err != nil {
		t.Errorf("quiet update when up to date: %v", err)
	}
}
