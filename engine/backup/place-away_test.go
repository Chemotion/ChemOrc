package backup

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A remote place that is away is told soon and before anything long starts:
// restic's own tries go on for many minutes. It says nothing about the
// archives there, so none is recorded as damaged. An S3 storage is tried until
// the bound ends restic; SFTP fails at once, with what ssh said.
func TestRemotePlaceThatIsAway(t *testing.T) {
	for name, place := range map[string]struct {
		location RemotePlace
		out      string
		status   int
	}{
		"S3": {s3Location(), "Stat(<config/>) returned error, retrying after 1s: Stat: Get \"https://s3.example.org/\": dial tcp 192.0.2.1:443: connect: connection refused\n", core.TimeoutExitCode},
		"SFTP": {RemotePlace{Location: "sftp://me@nas.example.org//backups", KeyFile: "KEY"},
			"subprocess ssh: ssh: connect to host nas.example.org port 22: Network unreachable\nFatal: unable to open repository at sftp://me@nas.example.org//backups: unable to start the sftp session, error: error receiving version packet from server: error reading packet length: 0 of 4: read |0: file already closed\n", 1},
	} {
		t.Run(name, func(t *testing.T) { testPlaceAway(t, place.location, place.out, place.status) })
	}
}

func testPlaceAway(t *testing.T, l RemotePlace, out string, status int) {
	for name, tc := range map[string]struct {
		kind  string
		local bool
		run   func() error
	}{
		"a snapshot is sent": {core.BackupKindSnapshot, true, func() error { return sendPending("inst1", "20261201-020000") }},
		"archives are copied": {core.BackupKindArchive, true, func() error {
			_, err := copyPendingArchives("inst1")
			return err
		}},
		"an archive is made there": {core.BackupKindArchive, false, func() error { return ResticBackup("inst1") }},
		"the archive is verified": {core.BackupKindArchive, false, func() error {
			_, err := VerifyArchive("inst1", "")
			return err
		}},
		"a backup is looked for by its ID": {core.BackupKindArchive, false, func() error {
			_, err := VerifyBackup("inst1", "0123abcd")
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			resticTestSetup(t)
			resticTestInstance(t)
			resticTestMarkRepoInitialized(t, "inst1")
			l := l
			l.Local = tc.local
			remotePlaceSetup(t, tc.kind, l)
			var there []string
			t.Cleanup(resticTestStubExec(func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
				line := strings.Join(args, " ")
				if !strings.Contains(line, " -r "+l.Location+" ") {
					if strings.Contains(line, " snapshots --json") {
						return []byte("[]"), nil
					}
					return nil, nil
				}
				there = append(there, line)
				return []byte(out), core.ToError("exit status %d", status)
			}))
			err := tc.run()
			if err == nil || !strings.Contains(err.Error(), "does not answer") {
				t.Errorf("got %v", err)
			}
			var refused *RemotePlaceError
			if !errors.As(err, &refused) {
				t.Errorf("not told as a failure of the place: %v", err)
			}
			if len(there) != 1 || !strings.Contains(there[0], "--entrypoint timeout ") {
				t.Errorf("not one bounded look: %q", there)
			}
			if got := ArchiveVerifyResult("inst1"); got != nil {
				t.Errorf("recorded: %+v", got)
			}
		})
	}
}
