package backup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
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
			if path, ok := strings.CutSuffix(a, ":"+core.ArchiveKeyMount+":ro"); ok {
				f.key = append(f.key, read(path))
			}
			if path, ok := strings.CutSuffix(a, ":"+core.ResticPasswordMount+":ro"); ok {
				given = read(path)
			}
		}
		last := strings.Join(args, " ")
		switch {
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

func s3Location() ArchiveLocation {
	return ArchiveLocation{Location: "s3:https://s3.example.org/bucket/inst1", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "my-id", "AWS_SECRET_ACCESS_KEY": "my-secret"}}
}

const oneArchive = `[{"id":"abcdef0123456789","time":"2026-01-02T10:00:00Z","paths":["/archive"],"hostname":"chemorc-%s"}]`

func TestArchiveLocationValidate(t *testing.T) {
	secret := map[string]string{"AWS_ACCESS_KEY_ID": "a", "AWS_SECRET_ACCESS_KEY": "b"}
	for name, c := range map[string]struct {
		l    ArchiveLocation
		want string // "" = fine
	}{
		"s3":                  {s3Location(), ""},
		"another variable":    {ArchiveLocation{Location: "s3:https://h/b", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "a", "AWS_SECRET_ACCESS_KEY": "b", "AWS_SESSION_TOKEN": "c"}}, ""},
		"port and @ in path":  {ArchiveLocation{Location: "s3:https://h:9000/b/a@b", Variables: secret}, ""},
		"sftp":                {ArchiveLocation{Location: "sftp://u@h:22//x", KeyFile: "KEY"}, ""},
		"rest without user":   {ArchiveLocation{Location: "rest:https://h/x"}, ""},
		"folder":              {ArchiveLocation{Location: "/srv/archives"}, "must start with"},
		"rclone":              {ArchiveLocation{Location: "rclone:remote:x"}, "must start with"},
		"nothing after":       {ArchiveLocation{Location: "s3:", Variables: secret}, "not complete"},
		"space":               {ArchiveLocation{Location: "s3:https://h/b c", Variables: secret}, "not complete"},
		"password in it":      {ArchiveLocation{Location: "rest:https://user:pa%zz/w@h/x"}, "must not hold a password"},
		"digits as password":  {ArchiveLocation{Location: "rest:https://user:1234@h/x"}, "must not hold a password"},
		"sftp password in it": {ArchiveLocation{Location: "sftp://user:pw@h//x", KeyFile: "KEY"}, "must not hold a password"},
		"missing secret":      {ArchiveLocation{Location: "s3:https://h/b", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "a"}}, "AWS_SECRET_ACCESS_KEY"},
		"missing key":         {ArchiveLocation{Location: "sftp://u@h//x"}, "key file"},
		"foreign variable":    {ArchiveLocation{Location: "s3:https://h/b", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "a", "AWS_SECRET_ACCESS_KEY": "b", "LD_PRELOAD": "x"}}, "LD_PRELOAD is no setting"},
		"two lines":           {ArchiveLocation{Location: "s3:https://h/b", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "a\nLD_PRELOAD=x", "AWS_SECRET_ACCESS_KEY": "b"}}, "one line"},
		"key not taken":       {ArchiveLocation{Location: "s3:https://h/b", Variables: secret, KeyFile: "KEY"}, "takes no key file"},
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

	if res, err := CheckArchiveLocation("inst1", s3Location(), ""); err != nil || res.Exists {
		t.Fatalf("check: %+v, %v", res, err)
	}
	dir := core.InstanceArchiveDir("inst1-123")
	if core.ExistingFile(filepath.Join(dir, core.ArchiveLocationFilename)) || ArchivePassword("inst1") != "" {
		t.Fatal("a check changed something")
	}

	res, err := SetArchiveLocation("inst1", s3Location(), "", false)
	if err != nil || res.Exists {
		t.Fatalf("set: %+v, %v", res, err)
	}
	pass := ArchivePassword("inst1")
	if pass == "" || f.password != pass {
		t.Errorf("the repository was made with %q, the instance has %q", f.password, pass)
	}
	info, err := os.Stat(filepath.Join(dir, core.ArchiveLocationFilename))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Errorf("the stored location: %v, %v", info, err)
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
	if left, _ := filepath.Glob(core.WorkDir.Join(".archive-*").String()); len(left) != 0 {
		t.Errorf("files left: %v", left)
	}

	place, err := ArchivePlaceOf("inst1")
	if err != nil || place.Location != s3Location().Location || strings.Join(place.Set, ",") != "AWS_ACCESS_KEY_ID,AWS_SECRET_ACCESS_KEY" || place.FolderArchives {
		t.Errorf("place %+v, %v", place, err)
	}

	// back to the folder: what was stored for the storage goes, the
	// password (it opens the archives there) stays
	if err := ArchiveLocationLocal("inst1"); err != nil {
		t.Fatal(err)
	}
	if place, _ := ArchivePlaceOf("inst1"); place.Location != "" || ArchivePassword("inst1") != pass {
		t.Errorf("after going back: %+v", place)
	}
}

func TestSetArchiveLocation_StoredValuesStayOnTheirServer(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{}
	f.install(t)
	if _, err := SetArchiveLocation("inst1", s3Location(), "", false); err != nil {
		t.Fatal(err)
	}
	// the same server: an empty value is the stored one
	l := ArchiveLocation{Location: "s3:https://s3.example.org/other/inst1", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "new-id", "AWS_SECRET_ACCESS_KEY": ""}}
	if _, err := CheckArchiveLocation("inst1", l, ""); err != nil {
		t.Fatal(err)
	}
	if got := f.env[len(f.env)-1]; got != "AWS_ACCESS_KEY_ID=new-id\nAWS_SECRET_ACCESS_KEY=my-secret\n" {
		t.Errorf("the variables: %q", got)
	}
	calls := len(f.calls)
	for _, location := range []string{"s3:https://evil.example.org/bucket/inst1", "s3:http://s3.example.org/bucket/inst1"} {
		l.Location = location
		if _, err := CheckArchiveLocation("inst1", l, ""); err == nil || !strings.Contains(err.Error(), "AWS_SECRET_ACCESS_KEY") {
			t.Errorf("%s: %v", location, err)
		}
	}
	if len(f.calls) != calls {
		t.Error("the stored secret went to another server")
	}
	// a server named by a variable
	swift := ArchiveLocation{Location: "swift:c:/x", Variables: map[string]string{"OS_AUTH_URL": "https://a", "OS_APPLICATION_CREDENTIAL_ID": "i", "OS_APPLICATION_CREDENTIAL_SECRET": "s"}}
	if err := saveArchiveLocation(resticRepoDir("inst1-123"), swift); err != nil {
		t.Fatal(err)
	}
	if got := completeLocation("inst1", ArchiveLocation{Location: "swift:c:/y", Variables: map[string]string{"OS_AUTH_URL": "https://evil"}}); got.Variables["OS_APPLICATION_CREDENTIAL_SECRET"] != "" {
		t.Errorf("completed to %v", got.Variables)
	}
}

// Archives that are there already need their password, and those of another
// instance a confirmation.
func TestSetArchiveLocation_Existing(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{password: "theirs", snapshots: fmt.Sprintf(oneArchive, "old-11111111")}
	f.install(t)

	if _, err := SetArchiveLocation("inst1", s3Location(), "", false); !errors.Is(err, ErrArchivePassword) || !strings.Contains(err.Error(), "Give their password") {
		t.Errorf("without a password: %v", err)
	}
	if _, err := SetArchiveLocation("inst1", s3Location(), "wrong", false); !errors.Is(err, ErrArchivePassword) || !strings.Contains(err.Error(), "does not open them") {
		t.Errorf("a wrong password: %v", err)
	}
	if _, err := SetArchiveLocation("inst1", s3Location(), "theirs", false); !errors.Is(err, ErrArchivesOfOthers) {
		t.Errorf("another instance's archives: %v", err)
	}
	if ArchivePassword("inst1") != "" || resticRepoExists("inst1-123") {
		t.Fatal("a refusal changed something")
	}
	res, err := SetArchiveLocation("inst1", s3Location(), "theirs", true)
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
	if res, err := SetArchiveLocation("inst1", s3Location(), "", false); err != nil || len(res.Others) != 0 {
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
	if res, err := SetArchiveLocation("inst1", s3Location(), "new-password", false); err != nil || res.Exists {
		t.Fatalf("a new place: %+v, %v", res, err)
	}
	if got, err := os.ReadFile(known); err != nil || string(got) != "learned key" {
		t.Errorf("host key after setting the place: %q, %v", got, err)
	}
}

// An instance has one archive password: it isn't swapped while it opens
// archives made so far.
func TestSetArchiveLocation_KeepsThePasswordInUse(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	f := &fakeStorage{password: "theirs", snapshots: "[]"}
	f.install(t)
	if _, err := SetArchiveLocation("inst1", s3Location(), "theirs", true); err == nil || !strings.Contains(err.Error(), "another password") {
		t.Errorf("got %v", err)
	}
	if ArchivePassword("inst1") != "test-password" {
		t.Errorf("the password is %q", ArchivePassword("inst1"))
	}
}

func TestArchiveLocation_OnePlacePerInstance(t *testing.T) {
	resticTestSetup(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst2", "name"), "inst2-456")
	f := &fakeStorage{}
	f.install(t)
	if _, err := SetArchiveLocation("inst2", s3Location(), "", false); err != nil {
		t.Fatal(err)
	}
	l := s3Location()
	l.Location += "/"
	if _, err := SetArchiveLocation("inst1", l, "", false); err == nil || !strings.Contains(err.Error(), "inst2 keeps its archives") {
		t.Errorf("got %v", err)
	}
}

// The reason restic gives reaches the user, without its retries and JSON.
func TestArchiveLocation_Unreachable(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{fail: "subprocess ssh: ssh: connect to host h port 22: Connection refused\n" +
		`{"message_type":"exit_error","code":1,"message":"Fatal: unable to open repository at sftp://u@h//x: unable to start the sftp session, error: EOF"}`}
	f.install(t)
	l := ArchiveLocation{Location: "sftp://u@h//x", KeyFile: "KEY\r\nEND\r\n"}
	_, err := SetArchiveLocation("inst1", l, "", false)
	if err == nil || err.Error() != "sftp://u@h//x can't be used: ssh: connect to host h port 22: Connection refused" {
		t.Errorf("got %v", err)
	}
	if f.key[0] != "KEY\nEND\n" {
		t.Errorf("the key file: %q", f.key[0])
	}
	if line := strings.Join(f.calls[0], " "); !strings.Contains(line, "-o sftp.args=-i "+core.ArchiveKeyMount) || !strings.Contains(line, "UserKnownHostsFile=/dev/null") {
		t.Errorf("restic was called as %s", line)
	}
	if got := resticReason(`Stat(<config/>) returned error, retrying after 11.6s: Head "http://h/config": dial tcp: connection refused
{"message_type":"exit_error","code":130,"message":"Fatal: unable to open config file: context canceled\nrest:http://h/x/"}`, true); got != `Head "http://h/config": dial tcp: connection refused` {
		t.Errorf("the reason of a timeout: %q", got)
	}
}

// The host key of an SFTP server is learned once and kept with the instance.
func TestArchiveLocation_HostKeyKept(t *testing.T) {
	resticTestSetup(t)
	dir := t.TempDir()
	l := ArchiveLocation{Location: "sftp://u@h//x", KeyFile: "KEY"}
	dockerArgs, options, remove, err := l.prepare(dir)
	if err != nil {
		t.Fatal(err)
	}
	remove()
	if !strings.Contains(strings.Join(options, " "), "StrictHostKeyChecking=accept-new") || !strings.Contains(strings.Join(dockerArgs, " "), filepath.Join(dir, core.ArchiveKnownHostsFilename)+":"+core.ArchiveKnownHostsMount) {
		t.Errorf("%v %v", dockerArgs, options)
	}
}

func TestArchiveLocation_AirgappedAndUnreadable(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{}
	f.install(t)
	dir := resticRepoDir("inst1-123")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// a file that can't be read is no reason to make a new repository
	if err := os.WriteFile(filepath.Join(dir, core.ArchiveLocationFilename), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if !resticRepoExists("inst1-123") {
		t.Error("the instance seems to have no archives")
	}
	if place, err := ArchivePlaceOf("inst1"); err != nil || !strings.Contains(place.Problem, "can't be read") {
		t.Error("the unreadable file was not reported")
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	if _, err := SetArchiveLocation("inst1", s3Location(), "", false); err == nil || !strings.Contains(err.Error(), "air-gapped") {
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
func TestArchiveLocation_EchoedSecret(t *testing.T) {
	resticTestSetup(t)
	f := &fakeStorage{fail: "Fatal: bad signature for my-secret (my-id)"}
	f.install(t)
	_, err := CheckArchiveLocation("inst1", s3Location(), "")
	if err == nil || strings.Contains(err.Error(), "my-secret") || !strings.Contains(err.Error(), "my-id") {
		t.Errorf("got %v", err)
	}
}

// A storage that refuses is told from one that isn't there, though restic
// tries both again until it is ended; and neither waits for the long list.
func TestArchiveLocation_RefusedOrAbsent(t *testing.T) {
	for reason, want := range map[string]string{
		"Stat: The request signature we calculated does not match the signature you provided.": "can't be used: Stat: The request signature",
		`Stat: Get "http://h/b/": dial tcp 10.0.0.1:9000: connect: connection refused`:         "does not answer",
	} {
		resticTestSetup(t)
		calls := 0
		restore := resticTestStubExec(func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
			calls++
			if !strings.Contains(strings.Join(args, " "), fmt.Sprintf(" %d restic ", core.ArchiveReachSeconds)) {
				t.Errorf("called as %v", args)
			}
			return []byte("Stat(<config/>) returned error, retrying after 5.1s: " + reason + "\n" +
				`{"message_type":"exit_error","code":130,"message":"Fatal: unable to open config file: context canceled"}`), fmt.Errorf("exit status 130")
		})
		_, err := CheckArchiveLocation("inst1", s3Location(), "")
		restore()
		if err == nil || !strings.Contains(err.Error(), want) || calls != 1 {
			t.Errorf("%d calls, %v; want %q", calls, err, want)
		}
	}
}
