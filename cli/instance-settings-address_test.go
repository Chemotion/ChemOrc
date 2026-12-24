package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

type restartPrompter struct {
	stubPrompter
	answer bool
	asked  *bool
}

func (p restartPrompter) Confirm(msg string, def bool) (bool, error) {
	if strings.HasPrefix(msg, "Restart ") {
		*p.asked = true
		return p.answer, nil
	}
	return true, nil
}

func stubRestartInstance(t *testing.T) *[]string {
	t.Helper()
	var restarted []string
	orig := restartInstance
	t.Cleanup(func() { restartInstance = orig })
	restartInstance = func(givenName string) error { restarted = append(restarted, givenName); return nil }
	return &restarted
}

// addressTestInstance gives testinst (4000) a compose file and no override.
func addressTestInstance(t *testing.T) {
	t.Helper()
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte("services:\n  eln:\n    image: eln-test:4.0\n    ports:\n      - \"4000:4000\"\n")); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "port"), 4000)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "accessAddress"), "http://localhost:4000")
}

func addressOverride(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(core.WorkPath(core.InstancesWord, "testinst-12345", core.OrcComposeFilename))
	if err != nil {
		return ""
	}
	return string(raw)
}

func TestInstanceSettingsAddress(t *testing.T) {
	for _, tc := range []struct {
		name        string
		args        []string
		answer      bool
		running     bool
		wantAsked   bool
		wantRestart bool
	}{
		{"running, answer yes", nil, true, true, true, true},
		{"running, answer no", nil, false, true, true, false},
		{"stopped", nil, true, false, false, false},
		{"quiet", []string{"--quiet"}, true, true, false, false},
		{"quiet with --restart", []string{"--quiet", "--restart"}, false, true, false, true},
		{"--restart=false", []string{"--restart=false"}, true, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			addressTestInstance(t)
			testRunningState = tc.running
			restarted := stubRestartInstance(t)
			asked := false
			prompter = restartPrompter{answer: tc.answer, asked: &asked}

			var err error
			captureOutput(func() {
				rootCmd.SetArgs(append([]string{"instance", "settings", "address", "https://eln.example.org"}, tc.args...))
				err = rootCmd.Execute()
			})
			if err != nil {
				t.Fatalf("address: %v", err)
			}
			if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "testinst", "accessAddress")); got != "https://eln.example.org" {
				t.Errorf("accessAddress = %q", got)
			}
			if !strings.Contains(addressOverride(t), "PUBLIC_URL=https://eln.example.org") {
				t.Errorf("override lacks the new PUBLIC_URL:\n%s", addressOverride(t))
			}
			if asked != tc.wantAsked {
				t.Errorf("asked = %t, want %t", asked, tc.wantAsked)
			}
			if got := len(*restarted) == 1 && (*restarted)[0] == "testinst"; got != tc.wantRestart || len(*restarted) > 1 {
				t.Errorf("restarted %v, want restart=%t", *restarted, tc.wantRestart)
			}
		})
	}
}

func TestInstanceSettingsAddressInvalidAndDryRun(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	addressTestInstance(t)
	restarted := stubRestartInstance(t)

	var err error
	captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "address", "eln.example.org"})
		err = rootCmd.Execute()
	})
	if err == nil {
		t.Error("an address without a protocol was accepted")
	}
	if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "testinst", "accessAddress")); got != "http://localhost:4000" {
		t.Errorf("accessAddress = %q after a refused address", got)
	}
	resetCommandFlagsRecursively(rootCmd)

	captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "address", "https://eln.example.org", "--dry-run", "--restart"})
		err = rootCmd.Execute()
	})
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "testinst", "accessAddress")); got != "http://localhost:4000" {
		t.Errorf("a dry run changed accessAddress to %q", got)
	}
	if addressOverride(t) != "" || len(*restarted) != 0 {
		t.Errorf("a dry run wrote the override or restarted: %q %v", addressOverride(t), *restarted)
	}
}

// The settings menu offers its commands and stays within 7 items.
func TestSettingsMenuOffersAddress(t *testing.T) {
	var found bool
	for _, c := range subcommandsOf(instanceSettingsCmd) {
		found = found || c.Name() == "address"
	}
	if !found {
		t.Error("instance settings has no address command")
	}
	if n := len(subcommandsOf(instanceSettingsCmd)); n > 7 {
		t.Errorf("the settings menu has %d items", n)
	}
	if got := categoryOfPath("instance settings address"); got != catChanges {
		t.Errorf("category = %v, want catChanges (yellow)", got)
	}
}

// addressRecorder records the questions for a web address.
type addressRecorder struct {
	stubPrompter
	asked       *[]string
	suggestions *[][]string
	validate    *func(string) error
	answer      string
}

func (a addressRecorder) String(msg string, validate func(string) error, suggestions ...string) (string, error) {
	*a.asked = append(*a.asked, msg)
	*a.suggestions = append(*a.suggestions, suggestions)
	*a.validate = validate
	return a.answer, nil
}

// A prompt for a web address starts with https://, which can be deleted, and
// refuses what is not an address with the reason.
func TestAddressPromptIsPrefilledAndChecked(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	addressTestInstance(t)
	stubRestartInstance(t)
	var asked []string
	var suggestions [][]string
	var validate func(string) error
	prompter = addressRecorder{asked: &asked, suggestions: &suggestions, validate: &validate, answer: "https://eln.example.org"}

	var err error
	captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "address", "--restart=false"})
		err = rootCmd.Execute()
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || len(suggestions[0]) != 1 || suggestions[0][0] != "https://" {
		t.Fatalf("questions %q with suggestions %q", asked, suggestions)
	}
	for input, reason := range map[string]string{
		"https://":        "address cannot be empty",
		"eln.example.org": "must start with protocol",
		"https://a b":     "can not have spaces",
		"https://h:99999": "port must be",
	} {
		if err := validate(input); err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("%q: %v, want a reason containing %q", input, err, reason)
		}
	}
	if err := validate("https://eln.example.org:4100"); err != nil {
		t.Errorf("a good address was refused: %v", err)
	}
}
