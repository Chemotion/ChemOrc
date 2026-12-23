package api

import (
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

const adminJSON = `,"admin":{"email":" boss@example.org ","firstname":"Ada","lastname":"Boss","password":"s3cret-Pass"}`

// answerUserUpdate answers the ELN's user update of the default admin:
// result is what the ELN says ("true" when it took the change).
func answerUserUpdate(result string) func(string) ([]byte, bool) {
	return func(args string) ([]byte, bool) {
		if strings.Contains(args, "runner") {
			return []byte(`{"found":[{"id":1,"email":"` + core.ELNDefaultAdminEmail + `","abbr":"ADM","name":"Admin"}],"result":"` + result + `"}`), true
		}
		return nil, false
	}
}

// An admin account given with a creation that starts the instance replaces
// the default one once it has started; its password is written nowhere.
func TestBackgroundCreateSetsUpTheAdminAccountAfterTheStart(t *testing.T) {
	defer apiTestSetup(t)()
	buf, _ := coretest.CaptureLog(t)
	log := recordDocker(answerUserUpdate("true"))
	code, body := requestBackgroundCreate(t, adminJSON+`,"start":true`)
	if code != http.StatusOK {
		t.Fatalf("create: %d %v", code, body)
	}
	waitForSetup(t)
	st := setupState(t, "bg")
	if st["state"] != "none" || st["admin"] != "done" {
		t.Fatalf("state after the job = %v", st)
	}
	upAt := slices.IndexFunc(log.calls, func(c string) bool { return strings.Contains(c, "up -d") })
	runnerAt := slices.IndexFunc(log.calls, func(c string) bool { return strings.Contains(c, "runner") })
	if upAt < 0 || runnerAt < upAt {
		t.Errorf("the account is not set up after the start: %v", log.calls)
	}
	if len(log.stdin) == 0 || !strings.Contains(log.stdin[len(log.stdin)-1], `"email":"boss@example.org"`) ||
		!strings.Contains(log.stdin[len(log.stdin)-1], `"user":"`+core.ELNDefaultAdminEmail+`"`) {
		t.Errorf("the update: %v", log.stdin)
	}
	conf, _ := os.ReadFile(core.Conf.ConfigFileUsed())
	if strings.Contains(string(conf), "s3cret-Pass") || strings.Contains(buf.String(), "s3cret-Pass") {
		t.Error("the password was written down")
	}
}

func TestAdminAccountRefusalOfTheELNIsReported(t *testing.T) {
	defer apiTestSetup(t)()
	recordDocker(answerUserUpdate("ERROR: Email has already been taken"))
	if code, body := requestBackgroundCreate(t, adminJSON+`,"start":true`); code != http.StatusOK {
		t.Fatalf("create: %d %v", code, body)
	}
	waitForSetup(t)
	st := setupState(t, "bg")
	if st["state"] != "none" || st["admin"] != "failed" || !strings.Contains(st["adminError"].(string), "already been taken") {
		t.Errorf("state after a refusal = %v", st)
	}
}

// A bad account is refused before anything is made, and so is one with a
// creation that does not run in the background.
func TestCreateRefusesAnAdminAccountItCannotSetUp(t *testing.T) {
	defer apiTestSetup(t)()
	for extra, want := range map[string]string{
		`,"admin":{"email":"` + core.ELNDefaultAdminEmail + `","firstname":"A","lastname":"B","password":"x"}`: "default",
		`,"admin":{"email":"boss@example.org","firstname":"A","lastname":"B","password":""}`:                   "password",
	} {
		code, body := requestBackgroundCreate(t, extra)
		if code != http.StatusBadRequest || !strings.Contains(body["error"].(string), want) {
			t.Errorf("%s: %d %v", extra, code, body)
		}
	}
	rec := doRequest(t, "POST", "/api/instances", `{"name":"bg","use":"`+setupCompose(t)+`"`+adminJSON+`}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("an admin account without background: %d %s", rec.Code, rec.Body)
	}
	waitForSetup(t)
	if slices.Contains(core.AllInstances(), "bg") {
		t.Error("a refused creation left an instance")
	}
}

func runnerCalls(log *dockerLog) int {
	n := 0
	log.mu.Lock()
	defer log.mu.Unlock()
	for _, c := range log.calls {
		if strings.Contains(c, "runner") {
			n++
		}
	}
	return n
}

// Created without a start, the account waits for the first Start in the
// dashboard; it is set up after that start has answered, once.
func TestAdminAccountIsSetUpAfterTheFirstStartFromTheDashboard(t *testing.T) {
	defer apiTestSetup(t)()
	log := recordDocker(answerUserUpdate("true"))
	if code, body := requestBackgroundCreate(t, adminJSON); code != http.StatusOK {
		t.Fatalf("create: %d %v", code, body)
	}
	waitForSetup(t)
	if st := setupState(t, "bg"); st["state"] != "none" || st["admin"] != "pending" {
		t.Fatalf("after the setup = %v", st)
	}
	if runnerCalls(log) != 0 || log.has("up -d") {
		t.Fatalf("started or set up before the click: %v", log.calls)
	}
	if rec := doRequest(t, "POST", "/api/instances/bg/start", ""); rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	waitForSetup(t)
	if st := setupState(t, "bg"); st["admin"] != "done" {
		t.Fatalf("after the start = %v", st)
	}
	if runnerCalls(log) != 1 {
		t.Errorf("runner calls after the first start: %v", log.calls)
	}
	doRequest(t, "POST", "/api/instances/bg/restart", "")
	waitForSetup(t)
	if runnerCalls(log) != 1 {
		t.Errorf("the account was set up twice: %v", log.calls)
	}
}

// A failed setup keeps the account for the start that follows; a refusal
// of the ELN does not make the start fail.
func TestAdminFailureAfterTheStartIsReportedNotTheStart(t *testing.T) {
	defer apiTestSetup(t)()
	recordDocker(answerUserUpdate("ERROR: Email has already been taken"))
	if code, body := requestBackgroundCreate(t, adminJSON); code != http.StatusOK {
		t.Fatalf("create: %d %v", code, body)
	}
	waitForSetup(t)
	rec := doRequest(t, "POST", "/api/instances/bg/start", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success"`) {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	waitForSetup(t)
	if st := setupState(t, "bg"); st["admin"] != "failed" || !strings.Contains(st["adminError"].(string), "already been taken") {
		t.Errorf("after the start = %v", st)
	}
}

// The held details go with the instance, and a server that has restarted
// knows none: the state then says nothing of an account.
func TestHeldAdminDetailsGoWithTheInstance(t *testing.T) {
	defer apiTestSetup(t)()
	recordDocker(answerUserUpdate("true"))
	if code, body := requestBackgroundCreate(t, adminJSON); code != http.StatusOK {
		t.Fatalf("create: %d %v", code, body)
	}
	waitForSetup(t)
	if rec := doRequest(t, "DELETE", "/api/instances/bg?force=true", ""); rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if state, _ := adminState("bg"); state != "" || adminWaiting("bg") {
		t.Errorf("held after the removal: %q", state)
	}
}

func TestSetupStateHasNoAdminWhenNoneWasGiven(t *testing.T) {
	defer apiTestSetup(t)()
	recordDocker(nil)
	if code, body := requestBackgroundCreate(t, ""); code != http.StatusOK {
		t.Fatalf("create: %d %v", code, body)
	}
	waitForSetup(t)
	if st := setupState(t, "bg"); st["admin"] != nil {
		t.Errorf("admin without an account given: %v", st)
	}
}
