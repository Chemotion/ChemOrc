package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// --key-id exports an older key of the instance than the one in use, and an
// unknown id is refused without writing a file.
func TestKeyExportKeyID(t *testing.T) {
	defer testSetup(t)()
	t.Cleanup(backup.ResetKeyringForTest)

	if _, err := runEncCLI(t, "instance", "backup", "encryption", "on", "--quiet", "--i-understand-key-loss"); err != nil {
		t.Fatal(err)
	}
	oldID := backup.GetEncryptionStatus("testinst").KeyID
	if _, err := runEncCLI(t, "instance", "backup", "encryption", "on", "--quiet", "--i-understand-key-loss", "--new-key"); err != nil {
		t.Fatal(err)
	}
	newID := backup.GetEncryptionStatus("testinst").KeyID
	if oldID == newID {
		t.Fatal("--new-key kept the key")
	}

	dir := t.TempDir()
	oldCopy := filepath.Join(dir, "old.key")
	if _, err := runEncCLI(t, "instance", "backup", "encryption", "key", "export", "--quiet", "--key-id", oldID, "--output", oldCopy); err != nil {
		t.Fatal(err)
	}
	newCopy := filepath.Join(dir, "new.key")
	if _, err := runEncCLI(t, "instance", "backup", "encryption", "key", "export", "--quiet", "--output", newCopy); err != nil {
		t.Fatal(err)
	}
	oldBytes, _ := os.ReadFile(oldCopy)
	newBytes, _ := os.ReadFile(newCopy)
	if len(oldBytes) == 0 || string(oldBytes) == string(newBytes) {
		t.Errorf("--key-id %s exported the current key (or nothing)", oldID)
	}

	missing := filepath.Join(dir, "missing.key")
	if _, err := runEncCLI(t, "instance", "backup", "encryption", "key", "export", "--quiet", "--key-id", "no-such-key", "--output", missing); err == nil {
		t.Error("an unknown --key-id was exported")
	}
	if _, err := os.Stat(missing); err == nil {
		t.Error("a file was written for an unknown --key-id")
	}
}

// recordLogsArgs wraps an ExecCommandDir stub, keeping the arguments of
// `docker logs` calls.
func recordLogsArgs(inner func(string, io.Reader, string, ...string) ([]byte, error), into *[]string) func(string, io.Reader, string, ...string) ([]byte, error) {
	return func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "logs" {
			*into = args
			return []byte("a log line"), nil
		}
		return inner(dir, stdin, name, args...)
	}
}

// Only the instance's `-n`/--tail and the flags given reach docker logs.
func TestInstanceCheckLogsFlags(t *testing.T) {
	defer testSetup(t)()
	var logsArgs, followArgs []string
	execInner := core.ExecCommandDir
	core.ExecCommandDir = recordLogsArgs(execInner, &logsArgs)
	callInner := core.CallVirtualizer
	core.CallVirtualizer = func(args []string) error {
		if len(args) > 0 && args[0] == "logs" {
			followArgs = args
			return nil
		}
		return callInner(args)
	}

	if _, err := runEncCLI(t, "instance", "check", "logs", "--service", "eln", "--details", "--timestamps", "--since", "2h", "--until", "1h", "--tail", "20"); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(logsArgs, " ")
	for _, want := range []string{"--tail 20", "--details", "--timestamps", "--since 2h", "--until 1h"} {
		if !strings.Contains(got, want) {
			t.Errorf("docker logs got %q, lacks %q", got, want)
		}
	}
	if strings.Contains(got, "--follow") || followArgs != nil {
		t.Errorf("a snapshot of the log was followed: %q %q", got, followArgs)
	}

	logsArgs = nil
	if _, err := runEncCLI(t, "instance", "check", "logs", "--service", "eln", "--follow"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(followArgs, " "), "--follow") {
		t.Errorf("--follow did not reach the streaming call: %q", followArgs)
	}
	if logsArgs != nil {
		t.Errorf("--follow also took a snapshot: %q", logsArgs)
	}
}
