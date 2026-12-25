package backup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// fakeStorage answers restic's calls for one location: what it holds, which
// password opens it, and what each call was given.
type fakeStorage struct {
	password  string // "" = no repository yet
	snapshots string
	fail      string // output of a failing call (exit 1)
	calls     [][]string
	env, key  []string // the content of the files each call was given
	modes     []os.FileMode
	onInit    func() // what `restic init` does besides (learning a host key)
	sshProbe  string // what a plain ssh call (the host key probe) prints
}

func (f *fakeStorage) install(t *testing.T) {
	t.Helper()
	t.Cleanup(resticTestStubExec(func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		f.calls = append(f.calls, args)
		given := ""
		for i, a := range args {
			read := func(path string) string {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Errorf("a file of the call is missing: %v", err)
				}
				if info, err := os.Stat(path); err == nil {
					f.modes = append(f.modes, info.Mode().Perm())
				}
				return string(content)
			}
			if a == "--env-file" {
				f.env = append(f.env, read(args[i+1]))
			}
			if path, ok := strings.CutSuffix(a, ":"+core.PlaceKeyMount+":ro"); ok {
				f.key = append(f.key, read(path))
			}
			if path, ok := strings.CutSuffix(a, ":"+core.ResticPasswordMount+":ro"); ok {
				given = read(path)
			}
		}
		last := strings.Join(args, " ")
		switch {
		case strings.Contains(last, "--entrypoint ssh "):
			return []byte(f.sshProbe), fmt.Errorf("exit status 255")
		case f.fail != "":
			return []byte(f.fail), fmt.Errorf("exit status 1")
		case strings.HasSuffix(last, " init"):
			f.password, f.snapshots = given, "[]"
			if f.onInit != nil {
				f.onInit()
			}
			return nil, nil
		case f.password == "":
			return []byte(`{"message_type":"exit_error","code":10,"message":"Fatal: repository does not exist"}`), fmt.Errorf("exit status 10")
		case given != f.password:
			return []byte(`{"message_type":"exit_error","code":12,"message":"Fatal: wrong password or no key found"}`), fmt.Errorf("exit status 12")
		}
		return []byte(f.snapshots), nil
	}))
}

func s3Location() RemotePlace {
	return RemotePlace{Location: "s3:https://s3.example.org/bucket/inst1", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "my-id", "AWS_SECRET_ACCESS_KEY": "my-secret"}}
}

const oneArchive = `[{"id":"abcdef0123456789","time":"2026-01-02T10:00:00Z","paths":["/archive"],"hostname":"chemorc-%s"}]`

func TestRemotePlaceValidate(t *testing.T) {
	secret := map[string]string{"AWS_ACCESS_KEY_ID": "a", "AWS_SECRET_ACCESS_KEY": "b"}
	for name, c := range map[string]struct {
		l    RemotePlace
		want string // "" = fine
	}{
		"s3":                  {s3Location(), ""},
		"another variable":    {RemotePlace{Location: "s3:https://h/b", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "a", "AWS_SECRET_ACCESS_KEY": "b", "AWS_SESSION_TOKEN": "c"}}, ""},
		"port and @ in path":  {RemotePlace{Location: "s3:https://h:9000/b/a@b", Variables: secret}, ""},
		"sftp":                {RemotePlace{Location: "sftp://u@h:22//x", KeyFile: "KEY"}, ""},
		"sftp host as option": {RemotePlace{Location: "sftp:-oProxyCommand=x:/a", KeyFile: "KEY"}, "must not start with a dash"},
		"sftp host in URL":    {RemotePlace{Location: "sftp://u@-oProxyCommand=x//a", KeyFile: "KEY"}, "must not start with a dash"},
		"sftp user as option": {RemotePlace{Location: "sftp://-oX@h//a", KeyFile: "KEY"}, "must not start with a dash"},
		"rest without user":   {RemotePlace{Location: "rest:https://h/x"}, ""},
		"folder":              {RemotePlace{Location: "/srv/archives"}, "must start with"},
		"rclone":              {RemotePlace{Location: "rclone:remote:x"}, "must start with"},
		"nothing after":       {RemotePlace{Location: "s3:", Variables: secret}, "not complete"},
		"space":               {RemotePlace{Location: "s3:https://h/b c", Variables: secret}, "not complete"},
		"password in it":      {RemotePlace{Location: "rest:https://user:pa%zz/w@h/x"}, "must not hold a password"},
		"digits as password":  {RemotePlace{Location: "rest:https://user:1234@h/x"}, "must not hold a password"},
		"sftp password in it": {RemotePlace{Location: "sftp://user:pw@h//x", KeyFile: "KEY"}, "must not hold a password"},
		"missing secret":      {RemotePlace{Location: "s3:https://h/b", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "a"}}, "AWS_SECRET_ACCESS_KEY"},
		"missing key":         {RemotePlace{Location: "sftp://u@h//x"}, "key file"},
		"foreign variable":    {RemotePlace{Location: "s3:https://h/b", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "a", "AWS_SECRET_ACCESS_KEY": "b", "LD_PRELOAD": "x"}}, "LD_PRELOAD is no setting"},
		"two lines":           {RemotePlace{Location: "s3:https://h/b", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "a\nLD_PRELOAD=x", "AWS_SECRET_ACCESS_KEY": "b"}}, "one line"},
		"key not taken":       {RemotePlace{Location: "s3:https://h/b", Variables: secret, KeyFile: "KEY"}, "takes no key file"},
	} {
		err := c.l.Validate()
		if c.want == "" && err != nil {
			t.Errorf("%s: %v", name, err)
		} else if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "pa%zz") {
			t.Errorf("%s: the error shows the password: %v", name, err)
		}
	}
}

// A new location: tried, made with the instance's password, stored
// owner-only, and used by what reads archives from then on.
func TestSetArchiveLocation(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{}
	f.install(t)

	if res, err := CheckLocation("inst1", core.BackupKindArchive, s3Location(), ""); err != nil || res.Exists {
		t.Fatalf("check: %+v, %v", res, err)
	}
	dir := core.InstanceArchiveDir("inst1-123")
	if coretest.CredentialsFileText(t) != "" || ArchivePassword("inst1") != "" || core.ExistingDir(dir) && len(mustReadDir(dir)) != 0 {
		t.Fatal("a check changed something")
	}

	res, err := SetLocation("inst1", core.BackupKindArchive, s3Location(), "", false)
	if err != nil || res.Exists {
		t.Fatalf("set: %+v, %v", res, err)
	}
	pass := ArchivePassword("inst1")
	if pass == "" || f.password != pass {
		t.Errorf("the repository was made with %q, the instance has %q", f.password, pass)
	}
	if stored := coretest.CredentialsFileText(t); !strings.Contains(stored, s3Location().Location) || !strings.Contains(stored, "my-secret") {
		t.Errorf("the stored location:\n%s", stored)
	}
	if info, err := os.Stat(core.CredentialsPath()); err != nil || info.Mode().Perm() != 0600 {
		t.Errorf("the credentials file: %v, %v", info, err)
	}
	config, _ := os.ReadFile(core.Conf.ConfigFileUsed())
	if strings.Contains(string(config), "my-secret") {
		t.Error("chem_orc.yml holds the credentials")
	}

	if _, err := RunResticCommand("inst1", []string{"check"}, nil); err != nil {
		t.Fatal(err)
	}
	last := strings.Join(f.calls[len(f.calls)-1], " ")
	if !strings.Contains(last, "-r s3:https://s3.example.org/bucket/inst1 ") || strings.Contains(last, ":/repo") || strings.Contains(last, "--no-lock") {
		t.Errorf("restic was called as %s", last)
	}
	for _, call := range f.calls {
		if line := strings.Join(call, " "); strings.Contains(line, "my-secret") || strings.Contains(line, "my-id") || strings.Contains(line, pass) {
			t.Errorf("a command line shows a credential: %s", line)
		}
	}
	if got := f.env[len(f.env)-1]; got != "AWS_ACCESS_KEY_ID=my-id\nAWS_SECRET_ACCESS_KEY=my-secret\n" {
		t.Errorf("the variables: %q", got)
	}
	for _, mode := range f.modes {
		if mode != 0600 {
			t.Errorf("a private file had the mode %v", mode)
		}
	}
	if left, _ := filepath.Glob(core.WorkPath(".archive-*")); len(left) != 0 {
		t.Errorf("files left: %v", left)
	}

	place, err := PlaceOf("inst1", core.BackupKindArchive)
	if err != nil || place.Location != s3Location().Location || strings.Join(place.Set, ",") != "AWS_ACCESS_KEY_ID,AWS_SECRET_ACCESS_KEY" || place.FolderArchives {
		t.Errorf("place %+v, %v", place, err)
	}

	// back to the folder: what was stored for the storage goes, the
	// password (it opens the archives there) stays
	if err := RemoveLocation("inst1", core.BackupKindArchive); err != nil {
		t.Fatal(err)
	}
	if place, _ := PlaceOf("inst1", core.BackupKindArchive); place.Location != "" || ArchivePassword("inst1") != pass {
		t.Errorf("after going back: %+v", place)
	}
}

func TestSetArchiveLocation_StoredValuesStayOnTheirServer(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{}
	f.install(t)
	if _, err := SetLocation("inst1", core.BackupKindArchive, s3Location(), "", false); err != nil {
		t.Fatal(err)
	}
	// the same server: an empty value is the stored one
	l := RemotePlace{Location: "s3:https://s3.example.org/other/inst1", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "new-id", "AWS_SECRET_ACCESS_KEY": ""}}
	if _, err := CheckLocation("inst1", core.BackupKindArchive, l, ""); err != nil {
		t.Fatal(err)
	}
	if got := f.env[len(f.env)-1]; got != "AWS_ACCESS_KEY_ID=new-id\nAWS_SECRET_ACCESS_KEY=my-secret\n" {
		t.Errorf("the variables: %q", got)
	}
	calls := len(f.calls)
	for _, location := range []string{"s3:https://evil.example.org/bucket/inst1", "s3:http://s3.example.org/bucket/inst1"} {
		l.Location = location
		if _, err := CheckLocation("inst1", core.BackupKindArchive, l, ""); err == nil || !strings.Contains(err.Error(), "AWS_SECRET_ACCESS_KEY") {
			t.Errorf("%s: %v", location, err)
		}
	}
	if len(f.calls) != calls {
		t.Error("the stored secret went to another server")
	}
	// a server named by a variable
	swift := RemotePlace{Location: "swift:c:/x", Variables: map[string]string{"OS_AUTH_URL": "https://a", "OS_APPLICATION_CREDENTIAL_ID": "i", "OS_APPLICATION_CREDENTIAL_SECRET": "s"}}
	if err := savePlace("inst1-123", core.BackupKindArchive, swift); err != nil {
		t.Fatal(err)
	}
	if got := completeLocation("inst1", core.BackupKindArchive, RemotePlace{Location: "swift:c:/y", Variables: map[string]string{"OS_AUTH_URL": "https://evil"}}); got.Variables["OS_APPLICATION_CREDENTIAL_SECRET"] != "" {
		t.Errorf("completed to %v", got.Variables)
	}
}

// Archives that are there already need their password, and those of another
// instance a confirmation.
func TestSetArchiveLocation_Existing(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{password: "theirs", snapshots: fmt.Sprintf(oneArchive, "old-11111111")}
	f.install(t)

	if _, err := SetLocation("inst1", core.BackupKindArchive, s3Location(), "", false); !errors.Is(err, ErrArchivePassword) || !strings.Contains(err.Error(), "Give their password") {
		t.Errorf("without a password: %v", err)
	}
	if _, err := SetLocation("inst1", core.BackupKindArchive, s3Location(), "wrong", false); !errors.Is(err, ErrArchivePassword) || !strings.Contains(err.Error(), "does not open them") {
		t.Errorf("a wrong password: %v", err)
	}
	if _, err := SetLocation("inst1", core.BackupKindArchive, s3Location(), "theirs", false); !errors.Is(err, ErrArchivesOfOthers) {
		t.Errorf("another instance's archives: %v", err)
	}
	if ArchivePassword("inst1") != "" || resticRepoExists("inst1-123") {
		t.Fatal("a refusal changed something")
	}
	res, err := SetLocation("inst1", core.BackupKindArchive, s3Location(), "theirs", true)
	if err != nil || !res.Exists || res.Archives != 1 || strings.Join(res.Others, ",") != "old-11111111" {
		t.Fatalf("taking over: %+v, %v", res, err)
	}
	if ArchivePassword("inst1") != "theirs" {
		t.Errorf("the password is %q", ArchivePassword("inst1"))
	}
	if at := readArchiveStamp(core.InstanceArchiveDir("inst1-123")); at == nil || at.Year() != 2026 {
		t.Errorf("the newest archive's time: %v", at)
	}
	// new credentials for the place it has: nothing to confirm again, and
	// the server's key is learned anew
	known := filepath.Join(core.InstanceArchiveDir("inst1-123"), core.ArchiveKnownHostsFilename)
	if err := os.WriteFile(known, []byte("old key"), 0600); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if core.ExistingFile(known) {
			t.Error("the old host key is still known")
		}
	}()
	if res, err := SetLocation("inst1", core.BackupKindArchive, s3Location(), "", false); err != nil || len(res.Others) != 0 {
		t.Errorf("the same place again: %+v, %v", res, err)
	}
}

// The host key that `restic init` learns for a new place is kept: an old
// one goes before, not the one just learned.
func TestSetArchiveLocation_KeepsTheKeyLearnedAtInit(t *testing.T) {
	resticTestSetup(t)
	known := filepath.Join(core.InstanceArchiveDir("inst1-123"), core.ArchiveKnownHostsFilename)
	if err := os.MkdirAll(filepath.Dir(known), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(known, []byte("old key"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeStorage{onInit: func() {
		if err := os.WriteFile(known, []byte("learned key"), 0o600); err != nil {
			t.Error(err)
		}
	}}
	f.install(t)
	if res, err := SetLocation("inst1", core.BackupKindArchive, s3Location(), "new-password", false); err != nil || res.Exists {
		t.Fatalf("a new place: %+v, %v", res, err)
	}
	if got, err := os.ReadFile(known); err != nil || string(got) != "learned key" {
		t.Errorf("host key after setting the place: %q, %v", got, err)
	}
}

// A place that could not be set leaves the host key of the one kept so far.
func TestSetArchiveLocation_AFailureKeepsTheKnownHostKey(t *testing.T) {
	resticTestSetup(t)
	known := filepath.Join(core.InstanceArchiveDir("inst1-123"), core.ArchiveKnownHostsFilename)
	if err := os.MkdirAll(filepath.Dir(known), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(known, []byte("old key"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeStorage{password: "theirs", snapshots: fmt.Sprintf(oneArchive, "old-11111111")}
	f.install(t)
	if _, err := SetLocation("inst1", core.BackupKindArchive, s3Location(), "wrong", false); err == nil {
		t.Fatal("a wrong password was taken")
	}
	if got, err := os.ReadFile(known); err != nil || string(got) != "old key" {
		t.Errorf("host key after the failure: %q, %v", got, err)
	}
}

// An instance has one archive password: it isn't swapped while it opens
// archives made so far.
func TestSetArchiveLocation_KeepsThePasswordInUse(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	f := &fakeStorage{password: "theirs", snapshots: "[]"}
	f.install(t)
	known := filepath.Join(core.InstanceArchiveDir("inst1-123"), core.ArchiveKnownHostsFilename)
	if err := os.MkdirAll(filepath.Dir(known), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(known, []byte("known key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := SetLocation("inst1", core.BackupKindArchive, s3Location(), "theirs", true); err == nil || !strings.Contains(err.Error(), "another password") {
		t.Errorf("got %v", err)
	}
	if !core.ExistingFile(known) {
		t.Error("a refused change of place forgot the host key")
	}
	if ArchivePassword("inst1") != "test-password" {
		t.Errorf("the password is %q", ArchivePassword("inst1"))
	}
}

func TestRemotePlace_OnePlacePerInstance(t *testing.T) {
	resticTestSetup(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst2", "name"), "inst2-456")
	f := &fakeStorage{}
	f.install(t)
	if _, err := SetLocation("inst2", core.BackupKindArchive, s3Location(), "", false); err != nil {
		t.Fatal(err)
	}
	l := s3Location()
	l.Location += "/"
	if _, err := SetLocation("inst1", core.BackupKindArchive, l, "", false); err == nil || !strings.Contains(err.Error(), "inst2 keeps its archives") {
		t.Errorf("got %v", err)
	}
}

// The reason restic gives reaches the user, without its retries and JSON.
func TestRemotePlace_Unreachable(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{fail: "subprocess ssh: ssh: connect to host h port 22: Connection refused\n" +
		`{"message_type":"exit_error","code":1,"message":"Fatal: unable to open repository at sftp://u@h//x: unable to start the sftp session, error: EOF"}`}
	f.install(t)
	l := RemotePlace{Location: "sftp://u@h//x", KeyFile: "KEY\r\nEND\r\n"}
	_, err := SetLocation("inst1", core.BackupKindArchive, l, "", false)
	if err == nil || err.Error() != "sftp://u@h//x does not answer; check the address and the network (ssh: connect to host h port 22: Connection refused)" {
		t.Errorf("got %v", err)
	}
	if f.key[0] != "KEY\nEND\n" {
		t.Errorf("the key file: %q", f.key[0])
	}
	if line := strings.Join(f.calls[0], " "); !strings.Contains(line, "-o sftp.args=-i "+core.PlaceKeyMount) || !strings.Contains(line, "UserKnownHostsFile=/dev/null") {
		t.Errorf("restic was called as %s", line)
	}
	if got := resticReason(`Stat(<config/>) returned error, retrying after 11.6s: Head "http://h/config": dial tcp: connection refused
{"message_type":"exit_error","code":130,"message":"Fatal: unable to open config file: context canceled\nrest:http://h/x/"}`, true); got != `Head "http://h/config": dial tcp: connection refused` {
		t.Errorf("the reason of a timeout: %q", got)
	}
}

// The host key of an SFTP server is learned once and kept with the instance.
func TestRemotePlace_HostKeyKept(t *testing.T) {
	resticTestSetup(t)
	dir := t.TempDir()
	l := RemotePlace{Location: "sftp://u@h//x", KeyFile: "KEY"}
	dockerArgs, options, remove, err := l.prepare(dir)
	if err != nil {
		t.Fatal(err)
	}
	remove()
	if !strings.Contains(strings.Join(options, " "), "StrictHostKeyChecking=accept-new") || !strings.Contains(strings.Join(dockerArgs, " "), filepath.Join(dir, core.ArchiveKnownHostsFilename)+":"+core.ArchiveKnownHostsMount) {
		t.Errorf("%v %v", dockerArgs, options)
	}
}

// A server whose host key changed since the place was set is told in a
// sentence of chemOrc's, not by ssh's warning about a file in the container.
func TestRemotePlace_HostKeyChanged(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{}
	f.install(t)
	l := RemotePlace{Location: "sftp://u@h//x", KeyFile: "KEY"}
	if _, err := SetLocation("inst1", core.BackupKindArchive, l, "", false); err != nil {
		t.Fatal(err)
	}
	f.fail = "subprocess ssh: WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!\n" +
		"subprocess ssh: Add correct host key in " + core.ArchiveKnownHostsMount + " to get rid of this message.\n" +
		`{"message_type":"exit_error","code":1,"message":"Fatal: unable to open repository at sftp://u@h//x: unable to start the sftp session, error: EOF"}`
	_, err := RemoteArchives("inst1")
	if err == nil || !strings.Contains(err.Error(), "another host key") || !strings.Contains(err.Error(), "set the place again") ||
		strings.Contains(err.Error(), core.ArchiveKnownHostsMount) {
		t.Errorf("got %v", err)
	}
}

// Restic sometimes loses ssh's warning and only says the file was closed:
// a plain ssh call to the server then tells whether the host key changed.
func TestRemotePlace_HostKeyChangedBehindALostWarning(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{}
	f.install(t)
	l := RemotePlace{Location: "sftp://u@h:2222//x", KeyFile: "KEY"}
	if _, err := SetLocation("inst1", core.BackupKindArchive, l, "", false); err != nil {
		t.Fatal(err)
	}
	f.fail = `{"message_type":"exit_error","code":1,"message":"Fatal: unable to open repository at sftp://u@h:2222//x: file already closed"}`
	f.sshProbe = "@@@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @@@\nHost key verification failed."
	f.calls = nil
	_, err := RemoteArchives("inst1")
	if err == nil || !strings.Contains(err.Error(), "another host key") || strings.Contains(err.Error(), "already closed") {
		t.Fatalf("got %v", err)
	}
	probe := ""
	for _, c := range f.calls {
		if j := strings.Join(c, " "); strings.Contains(j, "--entrypoint ssh ") {
			probe = j
		}
	}
	if !strings.Contains(probe, "-p 2222") || !strings.Contains(probe, "u@h") || !strings.Contains(probe, "BatchMode=yes") {
		t.Errorf("the probe was %q", probe)
	}

	// the probe finds nothing wrong: restic's own sentence stays
	f.sshProbe = "Permission denied (publickey)."
	if _, err = RemoteArchives("inst1"); err == nil || !strings.Contains(err.Error(), "already closed") {
		t.Errorf("got %v", err)
	}
}

func TestRemotePlace_AirgappedAndUnreadable(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{}
	f.install(t)
	dir := resticRepoDir("inst1-123")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// a file that can't be read is no reason to make a new repository
	if err := os.WriteFile(core.CredentialsPath(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if !resticRepoExists("inst1-123") {
		t.Error("the instance seems to have no archives")
	}
	if place, err := PlaceOf("inst1", core.BackupKindArchive); err != nil || !strings.Contains(place.Problem, "can't be read") {
		t.Error("the unreadable file was not reported")
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	if _, err := SetLocation("inst1", core.BackupKindArchive, s3Location(), "", false); err == nil || !strings.Contains(err.Error(), "air-gapped") {
		t.Errorf("got %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("restic was called: %v", f.calls)
	}
}

func TestArchivesAt(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{password: "pw", snapshots: `[
		{"id":"a","time":"2026-01-01T10:00:00Z","paths":["/archive"],"hostname":"chemorc-main-11111111"},
		{"id":"b","time":"2026-01-03T10:00:00Z","paths":["/archive"],"hostname":"chemorc-main-11111111"},
		{"id":"c","time":"2026-01-02T10:00:00Z","paths":["/archive"],"hostname":"laptop"}]`}
	f.install(t)
	repo, byInstance, err := ArchivesAt(s3Location(), "pw")
	if err != nil || len(byInstance) != 1 || len(byInstance["main-11111111"]) != 2 || byInstance["main-11111111"][0].ID != "b" {
		t.Errorf("got %v, %v", byInstance, err)
	}
	if !repo.ReadOnly || !strings.Contains(strings.Join(f.calls[0], " "), "--no-lock") {
		t.Error("the archives were not only read")
	}
	if _, _, err := ArchivesAt(s3Location(), "nope"); err == nil || !strings.Contains(err.Error(), "does not open") {
		t.Errorf("a wrong password: %v", err)
	}
	f.password = ""
	if _, _, err := ArchivesAt(s3Location(), "pw"); err == nil || !strings.Contains(err.Error(), "no archives at") {
		t.Errorf("an empty location: %v", err)
	}
}

// Should a storage repeat a secret in its error, it goes no further.
func TestRemotePlace_EchoedSecret(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{fail: "Fatal: bad signature for my-secret (my-id)"}
	f.install(t)
	_, err := CheckLocation("inst1", core.BackupKindArchive, s3Location(), "")
	if err == nil || strings.Contains(err.Error(), "my-secret") || !strings.Contains(err.Error(), "my-id") {
		t.Errorf("got %v", err)
	}
}

// A storage that refuses is told from one that isn't there, though restic
// tries both again until it is ended; and neither waits for the long list.
func TestRemotePlace_RefusedOrAbsent(t *testing.T) {
	for reason, want := range map[string]string{
		"Stat: The request signature we calculated does not match the signature you provided.": "can't be used: Stat: The request signature",
		`Stat: Get "http://h/b/": dial tcp 10.0.0.1:9000: connect: connection refused`:         "does not answer",
	} {
		resticTestSetup(t)
		calls := 0
		restore := resticTestStubExec(func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
			calls++
			if !strings.Contains(strings.Join(args, " "), fmt.Sprintf(" %d restic ", core.PlaceReachSeconds)) {
				t.Errorf("called as %v", args)
			}
			return []byte("Stat(<config/>) returned error, retrying after 5.1s: " + reason + "\n" +
				`{"message_type":"exit_error","code":130,"message":"Fatal: unable to open config file: context canceled"}`), fmt.Errorf("exit status 130")
		})
		_, err := CheckLocation("inst1", core.BackupKindArchive, s3Location(), "")
		restore()
		if err == nil || !strings.Contains(err.Error(), want) || calls != 1 {
			t.Errorf("%d calls, %v; want %q", calls, err, want)
		}
	}
}

// A bucket that is not there yet is a place with nothing in it: restic makes
// the bucket with the repository, when the place is set.
func TestRemotePlace_NoBucketYet(t *testing.T) {
	resticTestSetup(t)
	inits := 0
	t.Cleanup(resticTestStubExec(func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		if strings.HasSuffix(strings.Join(args, " "), " init") {
			inits++
			return nil, nil
		}
		return []byte("Stat(<config/>) returned error, retrying after 5.1s: Stat: The specified bucket does not exist.\n" +
			`{"message_type":"exit_error","code":130,"message":"Fatal: unable to open config file: context canceled"}`), fmt.Errorf("exit status 130")
	}))
	res, err := CheckLocation("inst1", core.BackupKindArchive, s3Location(), "")
	if err != nil || res.Exists || !strings.Contains(res.Message, "bucket") {
		t.Errorf("the check: %+v %v", res, err)
	}
	if _, err := SetLocation("inst1", core.BackupKindArchive, s3Location(), "", false); err != nil || inits != 1 {
		t.Errorf("setting it: %d inits, %v", inits, err)
	}
}

// mustReadDir lists dir (nothing when it can't be read).
func mustReadDir(dir string) []os.DirEntry {
	entries, _ := os.ReadDir(dir)
	return entries
}

func s3SnapshotLocation() RemotePlace {
	l := s3Location()
	l.Location = "s3:https://s3.example.org/bucket/inst1-snapshots"
	return l
}

// A remote place for snapshots: tried, made with the instance's password,
// stored owner-only in the backup folder, shown without its values.
func TestSetSnapshotLocation(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{}
	f.install(t)
	l := s3SnapshotLocation()
	l.Local = true
	if _, err := SetLocation("inst1", core.BackupKindSnapshot, l, "", false); err != nil {
		t.Fatal(err)
	}
	pass := ArchivePassword("inst1")
	if pass == "" || f.password != pass {
		t.Errorf("the repository was made with %q, the instance has %q", f.password, pass)
	}
	c, _ := core.ReadCredentials()
	if c.Of("inst1-123").Places[core.BackupKindSnapshot].Location != l.Location {
		t.Fatalf("the stored place: %+v", c.Of("inst1-123"))
	}
	if _, ok := c.Of("inst1-123").Places[core.BackupKindArchive]; ok {
		t.Error("the snapshot place was stored as the archive place")
	}
	if files, _ := filepath.Glob(filepath.Join(core.InstanceBackupDir("inst1-123"), "*.json")); len(files) != 0 {
		t.Errorf("a place file was written: %v", files)
	}
	place, err := PlaceOf("inst1", core.BackupKindSnapshot)
	if err != nil || place.Location != l.Location || !place.Local || place.Kind != core.BackupKindSnapshot || strings.Join(place.Set, ",") != "AWS_ACCESS_KEY_ID,AWS_SECRET_ACCESS_KEY" {
		t.Errorf("place %+v, %v", place, err)
	}
	if archives, _ := PlaceOf("inst1", core.BackupKindArchive); archives.Location != "" {
		t.Errorf("the archives moved too: %+v", archives)
	}
	repo, err := RemotePlaceRepo("inst1", core.BackupKindSnapshot)
	if err != nil || repo.Location == nil || repo.Location.Location != l.Location {
		t.Errorf("the place's repository: %+v, %v", repo, err)
	}

	if err := RemoveLocation("inst1", core.BackupKindSnapshot); err != nil {
		t.Fatal(err)
	}
	if c, _ := core.ReadCredentials(); len(c.Of("inst1-123").Places) != 0 {
		t.Error("the place stayed")
	}
	if place, _ := PlaceOf("inst1", core.BackupKindSnapshot); place.Location != "" || !place.Local {
		t.Errorf("after removing it: %+v", place)
	}
}

// One restic repository never holds both kinds: a prune of the archives
// would forget the snapshot sets, and the other way round.
func TestPlaceIsNeverSharedByTheKinds(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{}
	f.install(t)
	if _, err := SetLocation("inst1", core.BackupKindArchive, s3Location(), "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := SetLocation("inst1", core.BackupKindSnapshot, s3Location(), "", false); err == nil || !strings.Contains(err.Error(), "archives") {
		t.Errorf("the archive place was taken for the snapshots: %v", err)
	}
	// a repository of archives elsewhere
	f.snapshots = `[{"id":"abcdef0123456789","time":"2026-01-02T10:00:00Z","paths":["/archive"],"hostname":"chemorc-inst1-123"}]`
	if _, err := CheckLocation("inst1", core.BackupKindSnapshot, s3SnapshotLocation(), ""); err == nil || !strings.Contains(err.Error(), "archives") {
		t.Errorf("a repository of archives was taken for the snapshots: %v", err)
	}
	// a repository of snapshot sets for the archives
	f.snapshots = `[{"id":"abcdef0123456789","time":"2026-01-02T10:00:00Z","paths":["/snapshot/x"],"hostname":"chemorc-inst1-123","tags":["chemorc-snapshot","20260102-100000"]}]`
	if _, err := CheckLocation("inst1", core.BackupKindArchive, s3SnapshotLocation(), ""); err == nil || !strings.Contains(err.Error(), "snapshot") {
		t.Errorf("a repository of snapshot sets was taken for the archives: %v", err)
	}
}

// Archives kept here and at the remote place: the archive folder stays the
// repository archiving writes to, the place is the remote one.
func TestArchivesInBothPlaces(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{}
	f.install(t)
	resticTestMarkRepoInitialized(t, "inst1")
	f.password, f.snapshots = "test-password", "[]"
	l := s3Location()
	l.Local = true
	if _, err := SetLocation("inst1", core.BackupKindArchive, l, "", false); err != nil {
		t.Fatal(err)
	}
	repo, err := InstanceResticRepo("inst1")
	if err != nil || repo.Location != nil {
		t.Errorf("the archives on this computer: %+v, %v", repo, err)
	}
	remote, err := RemotePlaceRepo("inst1", core.BackupKindArchive)
	if err != nil || remote.Location == nil || remote.Location.Location != l.Location {
		t.Errorf("the remote archives: %+v, %v", remote, err)
	}
	if !KeptLocally("inst1", core.BackupKindArchive) {
		t.Error("the archives are not kept here")
	}
	// remote only from now on: archiving goes there
	if err := SetPlaceLocal("inst1", core.BackupKindArchive, false); err != nil {
		t.Fatal(err)
	}
	if repo, _ := InstanceResticRepo("inst1"); repo.Location == nil || KeptLocally("inst1", core.BackupKindArchive) {
		t.Errorf("remote only: %+v", repo)
	}
}

// A place stored before archives could go to both places replaced the
// archive folder: it still does, without any step by the user.
func TestArchivePlaceOfBeforeIsRemoteOnly(t *testing.T) {
	resticTestSetup(t)
	coretest.SetPlace(t, "inst1-123", core.BackupKindArchive, "rest:https://h/x")
	coretest.SetArchivePassword(t, "inst1-123", "pw")
	repo, err := InstanceResticRepo("inst1")
	if err != nil || repo.Location == nil || repo.Location.Location != "rest:https://h/x" {
		t.Errorf("the archives: %+v, %v", repo, err)
	}
	if KeptLocally("inst1", core.BackupKindArchive) {
		t.Error("the archives count as kept on this computer")
	}
	if remote, err := RemotePlaceRepo("inst1", core.BackupKindArchive); err != nil || remote.Location == nil {
		t.Errorf("the remote place: %+v, %v", remote, err)
	}
}

// Without a remote place a kind is kept here, and can't be sent off.
func TestNoRemotePlace(t *testing.T) {
	resticTestSetup(t)
	for _, kind := range []string{core.BackupKindSnapshot, core.BackupKindArchive} {
		if !KeptLocally("inst1", kind) {
			t.Errorf("%s: not kept locally", kind)
		}
		if err := SetPlaceLocal("inst1", kind, false); err == nil {
			t.Errorf("%s: remote only without a remote place", kind)
		}
	}
	if _, err := RemotePlaceRepo("inst1", core.BackupKindSnapshot); err == nil {
		t.Error("a snapshot place without one")
	}
}

// restic ended by its bound is a place that does not answer, however it
// ended: timeout's own status, restic's when told to stop, or the signal.
func TestLocationErrorTellsATimeout(t *testing.T) {
	l := s3Location()
	out := "Fatal: unable to open repository: dial tcp 192.0.2.1:443: i/o timeout"
	for _, status := range []string{"exit status 124", "exit status 130", "exit status 143"} {
		if err := locationError(l, out, errors.New(status)); !strings.Contains(err.Error(), "does not answer") {
			t.Errorf("%s: %v", status, err)
		}
	}
	// a firewall that drops everything: restic was stopped before it had a reason
	out = "signal terminated received, cleaning up\n" + `{"message_type":"exit_error","code":130,"message":"Fatal: unable to open config file: context canceled\nrest:http://192.0.2.1/x/"}`
	if err := locationError(l, out, errors.New("exit status 130")); !strings.Contains(err.Error(), "does not answer") || !strings.Contains(err.Error(), "timed out") {
		t.Errorf("silence: %v", err)
	}
	if err := locationError(l, "Fatal: wrong password or no key found", errors.New("exit status 1")); !strings.Contains(err.Error(), "can't be used") {
		t.Errorf("another failure: %v", err)
	}
}

// Setting an SFTP place where a repository is already learns the server's
// host key at once, as making one does: not only at the first backup. The
// read takes no lock, so that another machine's prune does not stop it.
func TestSetLocationLearnsTheHostKeyOfAnExistingRepository(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{password: "test-password", snapshots: "[]"}
	f.install(t)
	coretest.SetArchivePassword(t, "inst1-123", "test-password")
	l := RemotePlace{Location: "sftp://u@h//x", KeyFile: "KEY"}
	res, err := SetLocation("inst1", core.BackupKindArchive, l, "", false)
	if err != nil || !res.Exists {
		t.Fatalf("%+v, %v", res, err)
	}
	pinned := slices.ContainsFunc(f.calls, func(c []string) bool {
		j := strings.Join(c, " ")
		return strings.Contains(j, "StrictHostKeyChecking=accept-new") && strings.HasSuffix(j, " cat config --no-lock")
	})
	if !pinned {
		t.Errorf("the host key was not learned: %v", f.calls)
	}
}

// A read-only place is opened without known hosts, so the probe whether
// its host key changed can tell nothing, and is not run.
func TestReadOnlyPlaceRunsNoHostKeyProbe(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{fail: `{"message_type":"exit_error","code":1,"message":"Fatal: unable to open repository at sftp://u@h//x: file already closed"}`}
	f.install(t)
	l := RemotePlace{Location: "sftp://u@h//x", KeyFile: "KEY"}
	repo := ResticRepo{Label: "copied", Password: "p", Location: &l, ReadOnly: true}
	if _, err := repo.Snapshots(); err == nil {
		t.Fatal("want the failure")
	}
	if slices.ContainsFunc(f.calls, func(c []string) bool { return strings.Contains(strings.Join(c, " "), "--entrypoint ssh ") }) {
		t.Errorf("a probe ran: %v", f.calls)
	}
}

// The host and port the probe asks, of each form of an SFTP location.
func TestSFTPTarget(t *testing.T) {
	for location, want := range map[string][2]string{
		"sftp://u@h//x":              {"u@h", ""},
		"sftp://u@h:2222//x":         {"u@h", "2222"},
		"sftp://u@[2001:db8::1]//x":  {"u@2001:db8::1", ""},
		"sftp://u@[2001:db8::1]:22/": {"u@2001:db8::1", "22"},
		"sftp:u@h:/srv/x":            {"u@h", ""},
		"sftp:u@[2001:db8::1]:/srv":  {"u@2001:db8::1", ""},
		"sftp:h:/srv":                {"h", ""},
		"sftp:h:dir@1/x":             {"h", ""},
		"sftp://u@[]//x":             {"", ""},
	} {
		host, port := sftpTarget(location)
		if host != want[0] || port != want[1] {
			t.Errorf("%s: %q %q, want %q %q", location, host, port, want[0], want[1])
		}
	}
}

// Another remote place replaces the former one: what is there stays there, so
// the logins that reach it are kept aside. The same place again keeps none.
func TestSetLocationKeepsTheFormerLogins(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{}
	f.install(t)
	first := s3SnapshotLocation()
	first.Local = true
	set := func(l RemotePlace) PlaceCheck {
		t.Helper()
		check, err := SetLocation("inst1", core.BackupKindSnapshot, l, "", false)
		if err != nil {
			t.Fatal(err)
		}
		return check
	}
	if check := set(first); check.KeptKey != "" {
		t.Errorf("the first place kept %q", check.KeptKey)
	}
	again := first
	again.Location += "/"
	if check := set(again); check.KeptKey != "" {
		t.Errorf("the same place kept %q", check.KeptKey)
	}
	next := s3SnapshotLocation()
	next.Local = true
	next.Location = strings.TrimRight(next.Location, "/") + "-new"
	check := set(next)
	if check.KeptKey == "" || !strings.Contains(check.Message, check.KeptKey) {
		t.Fatalf("nothing kept: %+v", check)
	}
	c, _ := core.ReadCredentials()
	if got := c.Of("inst1-123").Places[core.BackupKindSnapshot].Location; got != next.Location {
		t.Errorf("the place is %q", got)
	}
	kept := c.Of(check.KeptKey)
	if strings.TrimRight(kept.Places[core.BackupKindSnapshot].Location, "/") != first.Location || kept.Places[core.BackupKindSnapshot].Variables["AWS_SECRET_ACCESS_KEY"] == "" || kept.ArchivePassword == "" {
		t.Errorf("kept under %s: %+v", check.KeptKey, kept)
	}
}
