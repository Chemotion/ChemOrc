package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
)

const locationPath = "/api/instances/testinst/backups/location"

// archiveStorage stands in for restic and the storage it reaches: the
// archives that are at the location, and what each call was given.
type archiveStorage struct {
	password  string // "" = no repository yet
	snapshots string
	fail      string // output of a failing call
	envs      []string
}

func (s *archiveStorage) install(t *testing.T) {
	t.Helper()
	orig := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = orig })
	core.ExecCommandDir = func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		given := ""
		for i, a := range args {
			read := func(path string) string {
				content, _ := os.ReadFile(path)
				return string(content)
			}
			if a == "--env-file" {
				s.envs = append(s.envs, read(args[i+1]))
			}
			if path, ok := strings.CutSuffix(a, ":"+core.ResticPasswordMount+":ro"); ok {
				given = read(path)
			}
		}
		last := strings.Join(args, " ")
		switch {
		case s.fail != "":
			return []byte(s.fail), fmt.Errorf("exit status 1")
		case strings.HasSuffix(last, " init"):
			s.password, s.snapshots = given, "[]"
			return nil, nil
		case s.password == "":
			return []byte(`{"message_type":"exit_error","code":10,"message":"Fatal: repository does not exist"}`), fmt.Errorf("exit status 10")
		case given != s.password:
			return []byte(`{"message_type":"exit_error","code":12,"message":"Fatal: wrong password or no key found"}`), fmt.Errorf("exit status 12")
		}
		return []byte(s.snapshots), nil
	}
}

func s3Request() map[string]any {
	return map[string]any{
		"location":  "s3:https://s3.example.org/bucket/testinst",
		"variables": map[string]string{"AWS_ACCESS_KEY_ID": "id-of-the-key", "AWS_SECRET_ACCESS_KEY": "secret-of-the-key"},
	}
}

func decode(t *testing.T, body string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("not JSON: %v: %s", err, body)
	}
	return m
}

// The form is built from the answer: the storages with their settings, and
// where the archives are now.
func TestPlaceGet(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	rec := apiJSON(t, "GET", locationPath, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := decode(t, rec.Body.String())
	if got["location"] != "" || !strings.Contains(got["folder"].(string), core.InstanceArchiveFolder) {
		t.Errorf("place: %v", got)
	}
	if got["reachSeconds"] != float64(core.PlaceReachSeconds) {
		t.Errorf("reachSeconds: %v", got["reachSeconds"])
	}
	backends, _ := got["backends"].([]any)
	if len(backends) != len(core.RemoteBackends) || backends[0].(map[string]any)["example"] == "" {
		t.Errorf("backends: %v", backends)
	}
	// the names the dashboard's form reads (its mocks have the same)
	for _, b := range backends {
		for _, key := range []string{"scheme", "title", "example", "variables", "keyFile", "keyFileRequired"} {
			if _, ok := b.(map[string]any)[key]; !ok {
				t.Errorf("a backend has no %q: %v", key, b)
			}
		}
	}
	variable := backends[0].(map[string]any)["variables"].([]any)[0].(map[string]any)
	for _, key := range []string{"name", "label", "secret", "required"} {
		if _, ok := variable[key]; !ok {
			t.Errorf("a variable has no %q: %v", key, variable)
		}
	}
	if rec = apiJSON(t, "GET", "/api/instances/no..such/backups/location", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("a bad name: %d", rec.Code)
	}
}

// A try changes nothing and shows no credential.
func TestPlaceTest(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	s := &archiveStorage{}
	s.install(t)

	rec := apiJSON(t, "POST", locationPath+"/test", s3Request())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "no archives in it yet") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if len(s.envs) == 0 || !strings.Contains(s.envs[0], "secret-of-the-key") {
		t.Errorf("restic was not given the settings: %v", s.envs)
	}
	if strings.Contains(rec.Body.String(), "secret-of-the-key") {
		t.Error("the answer holds the secret")
	}
	if place, _ := backup.PlaceOf("testinst", core.BackupKindArchive); place.Location != "" || s.password != "" {
		t.Errorf("a try changed something: %+v", place)
	}

	bad := s3Request()
	bad["location"] = "/srv/archives"
	if rec = apiJSON(t, "POST", locationPath+"/test", bad); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "must start with") {
		t.Errorf("invalid: %d %s", rec.Code, rec.Body.String())
	}
	s.fail = "connection refused"
	if rec = apiJSON(t, "POST", locationPath+"/test", s3Request()); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "can't be used") {
		t.Errorf("a failed try: %d %s", rec.Code, rec.Body.String())
	}
	if rec = apiJSON(t, "POST", locationPath+"/test", "not an object"); rec.Code != http.StatusBadRequest {
		t.Errorf("a bad body: %d", rec.Code)
	}
}

// Setting a place makes the repository, stores the place, and answers with
// the place, which names what is stored and never shows it; a secret left
// empty keeps the stored one for the same server; the way back to the folder
// works and says that archives are still there.
func TestPlaceSetAndBack(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	s := &archiveStorage{}
	s.install(t)

	rec := apiJSON(t, "POST", locationPath, s3Request())
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "secret-of-the-key") || strings.Contains(rec.Body.String(), "id-of-the-key") {
		t.Errorf("the answer holds a credential: %s", rec.Body.String())
	}
	got := decode(t, rec.Body.String())
	place := got["place"].(map[string]any)
	if place["location"] != "s3:https://s3.example.org/bucket/testinst" || len(place["set"].([]any)) != 2 || got["check"] == nil {
		t.Errorf("answer: %s", rec.Body.String())
	}
	if s.password == "" {
		t.Error("no repository was made")
	}

	again := s3Request()
	again["variables"] = map[string]string{"AWS_ACCESS_KEY_ID": "", "AWS_SECRET_ACCESS_KEY": ""}
	if rec = apiJSON(t, "POST", locationPath, again); rec.Code != http.StatusOK {
		t.Fatalf("with empty settings: %d %s", rec.Code, rec.Body.String())
	}
	if last := s.envs[len(s.envs)-1]; !strings.Contains(last, "AWS_SECRET_ACCESS_KEY=secret-of-the-key") {
		t.Errorf("the stored secret was not kept: %q", last)
	}

	if rec = apiJSON(t, "GET", locationPath, nil); !strings.Contains(rec.Body.String(), `"location":"s3:https://s3.example.org/bucket/testinst"`) {
		t.Errorf("GET: %s", rec.Body.String())
	}
	// kept only there: the archives there are the only copies, which the
	// request must say it leaves
	rec = apiJSON(t, "DELETE", locationPath, nil)
	if got := decode(t, rec.Body.String()); rec.Code != http.StatusConflict || got["confirm"] != "leaveOnlyCopies" ||
		!strings.Contains(got["error"].(string), "only copies") || !strings.Contains(got["error"].(string), "credentials forget") {
		t.Errorf("back without leaving the only copies: %d %s", rec.Code, rec.Body.String())
	}
	if rec = apiJSON(t, "GET", locationPath, nil); decode(t, rec.Body.String())["location"] == "" {
		t.Fatal("the place went without the confirmation")
	}
	rec = apiJSON(t, "DELETE", locationPath+"?leaveOnlyCopies=true", nil)
	got = decode(t, rec.Body.String())
	key, _ := got["keptKey"].(string)
	if rec.Code != http.StatusOK || got["location"] != "" || key == "" || !strings.Contains(got["message"].(string), "credentials forget "+key) {
		t.Errorf("back: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "secret-of-the-key") {
		t.Errorf("the answer holds a credential: %s", rec.Body.String())
	}
	if c, _ := core.ReadCredentials(); c.Of(key).Places[core.BackupKindArchive].Variables["AWS_SECRET_ACCESS_KEY"] != "secret-of-the-key" {
		t.Errorf("the logins were not kept under %q: %+v", key, c.Instances)
	}
	if rec = apiJSON(t, "DELETE", locationPath, nil); rec.Code != http.StatusOK {
		t.Errorf("back again: %d %s", rec.Code, rec.Body.String())
	}
}

// Archives there that the password does not open: the answer says the form
// should ask for theirs.
func TestPlaceNeedsPassword(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	s := &archiveStorage{password: "theirs", snapshots: "[]"}
	s.install(t)
	for _, path := range []string{locationPath + "/test", locationPath} {
		rec := apiJSON(t, "POST", path, s3Request())
		got := decode(t, rec.Body.String())
		if rec.Code != http.StatusBadRequest || got["needsPassword"] != true || got["error"] == "" {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	if rec := apiJSON(t, "POST", locationPath+"/test", map[string]any{"location": "/x"}); decode(t, rec.Body.String())["needsPassword"] != nil {
		t.Error("another failure asks for a password")
	}
}

// Archives of another instance at the place need the admin's agreement: 409
// with what to confirm, and who they belong to; then takeOver goes through.
func TestPlaceOfOthers(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	s := &archiveStorage{password: "the-password", snapshots: fmt.Sprintf(`[{"id":"abcdef0123456789","time":"2026-01-02T10:00:00Z","paths":["/archive"],"hostname":"%sother-12345"}]`, core.ArchiveHostPrefix)}
	s.install(t)

	req := s3Request()
	req["password"] = "the-password"
	rec := apiJSON(t, "POST", locationPath, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := decode(t, rec.Body.String())
	others, _ := got["others"].([]any)
	if got["confirm"] != "takeOver" || len(others) != 1 || others[0] != "other-12345" || got["error"] == "" {
		t.Errorf("409: %s", rec.Body.String())
	}
	if place, _ := backup.PlaceOf("testinst", core.BackupKindArchive); place.Location != "" {
		t.Error("the place was stored without the agreement")
	}
	req["takeOver"] = true
	if rec = apiJSON(t, "POST", locationPath, req); rec.Code != http.StatusOK {
		t.Fatalf("takeOver: %d %s", rec.Code, rec.Body.String())
	}
	if place, _ := backup.PlaceOf("testinst", core.BackupKindArchive); place.Location == "" {
		t.Error("the place was not stored")
	}
}

// No answer, log line or file but the stored place holds a credential, the
// key file or the password; the log is the real chem_orc.log.
func TestPlaceKeepsSecretsOutOfLogs(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	origArgs := os.Args
	os.Args = []string{"chemOrc", "--quiet", "--debug"}
	core.InitLog()
	defer func() { os.Args = origArgs; core.InitLog() }()
	s := &archiveStorage{password: "typed-password-of-archives", snapshots: "[]"}
	s.install(t)

	secrets := []string{"secret-of-the-key", "id-of-the-key", "typed-password-of-archives", "KEY-FILE-CONTENT"}
	var answers []string
	for _, c := range []struct{ path, method string }{{"/test", "POST"}, {"", "POST"}, {"", "GET"}, {"", "DELETE"}} {
		var body any
		if c.method == "POST" {
			req := s3Request()
			req["password"] = "typed-password-of-archives"
			req["keyFile"] = "KEY-FILE-CONTENT"
			body = req
		}
		answers = append(answers, apiJSON(t, c.method, locationPath+c.path, body).Body.String())
	}
	// failures say what went wrong, not what was typed
	bad := s3Request()
	bad["location"] = "s3:https://user:secret-of-the-key@h/b"
	bad["keyFile"] = "KEY-FILE-CONTENT"
	answers = append(answers, apiJSON(t, "POST", locationPath, bad).Body.String())
	s.fail = "Fatal: unable to open config file: access denied"
	answers = append(answers, apiJSON(t, "POST", locationPath+"/test", s3Request()).Body.String())

	for _, a := range answers {
		for _, secret := range secrets {
			if strings.Contains(a, secret) {
				t.Errorf("an answer holds %q: %s", secret, a)
			}
		}
	}
	logged := 0
	entries, _ := os.ReadDir(core.WorkPath(core.LogFolder))
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "chem_orc.log") {
			continue
		}
		content, err := os.ReadFile(core.LogPath(e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		logged += len(content)
		for _, secret := range secrets {
			if strings.Contains(string(content), secret) {
				t.Errorf("%s holds %q", e.Name(), secret)
			}
		}
	}
	if logged == 0 {
		t.Fatal("nothing was logged: the test saw no log")
	}
}
