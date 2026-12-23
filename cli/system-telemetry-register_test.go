package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

const registerCLIEmail = "someone.REGISTERcli@example.org"

// registerStandIn is a receiver that records the bodies POSTed to it.
type registerStandIn struct {
	mu     sync.Mutex
	status int
	bodies []string
}

func (r *registerStandIn) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.URL.Path == core.TelemetryHealthPath {
		return // the health check is not part of what a test counts
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	b, _ := io.ReadAll(req.Body)
	r.bodies = append(r.bodies, req.Method+" "+req.URL.Path+" "+string(b))
	if r.status != 0 {
		w.WriteHeader(r.status)
		return
	}
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (r *registerStandIn) sent() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.bodies...)
}

// registerAsking prepares a run that is asked the mailing-list question (and
// not the telemetry one): a terminal, a receiver, an unasked question, and a
// prompter that counts the questions, answers yes or no and gives email.
func registerAsking(t *testing.T, yes bool, email string) (asked *int, receiver *registerStandIn) {
	t.Helper()
	pretendTerminal(t)
	receiver = &registerStandIn{}
	srv := httptest.NewServer(receiver)
	t.Cleanup(srv.Close)
	t.Setenv(core.TelemetryURLEnv, srv.URL)
	core.Conf.Set(telemetryStateKey("register_asked_version"), "")
	core.Conf.Set(telemetryStateKey("registered"), false)
	n := 0
	prompter = stubPrompter{confirmFn: func() bool { n++; return yes }, stringFn: func() string { return email }}
	return &n, receiver
}

// registerLeftNoTrace fails if the address is in chem_orc.yml or the log.
func registerLeftNoTrace(t *testing.T) {
	t.Helper()
	for _, f := range []string{core.Conf.ConfigFileUsed(), core.LogPath(core.LogFilename)} {
		content, _ := os.ReadFile(f)
		if strings.Contains(string(content), registerCLIEmail) {
			t.Errorf("the address is in %s", f)
		}
	}
}

func TestRegisterAskedOnceDefaultNo(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	asked, receiver := registerAsking(t, false, registerCLIEmail)

	out, _ := runCapture("system", "instances")
	if *asked != 1 || !strings.Contains(out, "Chemotion ELN mailing list") {
		t.Fatalf("asked %d times\n%s", *asked, out)
	}
	if len(receiver.sent()) != 0 {
		t.Errorf("a no sent %v", receiver.sent())
	}
	if core.Conf.GetString(telemetryStateKey("register_asked_version")) != core.VersionCLI {
		t.Error("the answer was not recorded")
	}
	_ = runCLI(t, "system", "instances")
	if *asked != 1 {
		t.Errorf("asked twice at one version (%d)", *asked)
	}
	// with no address delivered, asked again after an upgrade
	orig := core.VersionCLI
	t.Cleanup(func() { core.VersionCLI = orig })
	core.VersionCLI = "99.0.0"
	core.Conf.Set(telemetryStateKey("asked_version"), core.VersionCLI) // the telemetry question is not the subject here
	_ = runCLI(t, "system", "instances")
	if *asked != 2 {
		t.Errorf("not asked again after an upgrade (%d)", *asked)
	}
}

// Yes and an address: the address alone is sent, and kept nowhere.
func TestRegisterYesSendsTheAddressOnly(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	asked, receiver := registerAsking(t, true, registerCLIEmail)
	out, err := runCapture("system", "instances")
	if err != nil || *asked != 1 {
		t.Fatalf("asked %d, err %v\n%s", *asked, err, out)
	}
	want := "POST " + core.RegisterPath + ` {"email":"` + registerCLIEmail + `"}`
	if got := receiver.sent(); len(got) != 1 || got[0] != want {
		t.Errorf("the receiver got %q, want %q", got, want)
	}
	if !strings.Contains(out, "Thank you") {
		t.Errorf("no confirmation:\n%s", out)
	}
	registerLeftNoTrace(t)
}

// Yes, then an empty address, is a no.
func TestRegisterEmptyAddressIsNo(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	asked, receiver := registerAsking(t, true, "")
	_ = runCLI(t, "system", "instances")
	if *asked != 1 || len(receiver.sent()) != 0 {
		t.Errorf("asked %d, sent %v", *asked, receiver.sent())
	}
	if core.Conf.GetString(telemetryStateKey("register_asked_version")) == "" {
		t.Error("the answer was not recorded")
	}
}

// The first run asks both questions, telemetry first; a no to telemetry
// doesn't stop the mailing-list question.
func TestRegisterAskedAfterTelemetry(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	_, receiver := registerAsking(t, false, registerCLIEmail)
	core.Conf.Set(telemetryStateKey("asked_version"), "")
	var questions []string
	prompter = questionLogPrompter{stubPrompter{stringFn: func() string { return registerCLIEmail }}, &questions}
	_ = runCLI(t, "system", "instances")
	if len(questions) != 2 || !strings.Contains(questions[0], "report") || !strings.Contains(questions[1], "mailing list") {
		t.Errorf("questions: %q", questions)
	}
	if len(receiver.sent()) != 0 || engine.TelemetryEnabled() {
		t.Errorf("no and no: sent %v, telemetry %v", receiver.sent(), engine.TelemetryEnabled())
	}
}

// questionLogPrompter answers every confirmation with its default and records
// the questions.
type questionLogPrompter struct {
	stubPrompter
	questions *[]string
}

func (p questionLogPrompter) Confirm(msg string, def bool) (bool, error) {
	*p.questions = append(*p.questions, msg)
	return def, nil
}

func TestRegisterNeverAskedWhen(t *testing.T) {
	cases := map[string]func(t *testing.T){
		"quiet": func(t *testing.T) {},
		"air-gapped": func(t *testing.T) {
			core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
		},
		"no receiver": func(t *testing.T) { t.Setenv(core.TelemetryURLEnv, "") },
		"no terminal": func(t *testing.T) { stdioIsTerminal = func() bool { return false } },
		"the dashboard holds the configuration": func(t *testing.T) {
			lock, err := core.AcquireGUILock()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(lock.Unlock)
		},
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			asked, receiver := registerAsking(t, true, registerCLIEmail)
			arrange(t)
			args := []string{"system", "instances"}
			if name == "quiet" {
				args = append([]string{"-q"}, args...)
			}
			out, _ := runCapture(args...)
			if *asked != 0 || len(receiver.sent()) != 0 {
				t.Errorf("asked %d times, sent %v", *asked, receiver.sent())
			}
			if strings.Contains(out, "mailing list") {
				t.Errorf("it spoke of the mailing list:\n%s", out)
			}
			if name == "the dashboard holds the configuration" {
				core.ReleaseConfigLock()
			}
		})
	}
}

// A receiver that fails costs the question one line, never its command; the
// explicit command fails.
func TestRegisterFailureDoesNotFailTheCommand(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	asked, receiver := registerAsking(t, true, registerCLIEmail)
	receiver.status = http.StatusInternalServerError
	out, err := runCapture("system", "instances")
	if err != nil || *asked != 1 {
		t.Fatalf("err %v, asked %d\n%s", err, *asked, out)
	}
	if !strings.Contains(out, "could not be sent") || !strings.Contains(out, "system telemetry register") {
		t.Errorf("no line saying it can be tried again:\n%s", out)
	}
	if core.Conf.GetBool(telemetryStateKey("registered")) {
		t.Error("recorded as registered after a failed delivery")
	}
	if !strings.Contains(out, "instances") {
		t.Errorf("the command did not go on:\n%s", out)
	}
	// the explicit command fails, saying how to try again
	if _, err := runCapture("system", "telemetry", "register", "--email", registerCLIEmail); err == nil || !strings.Contains(err.Error(), "try again") {
		t.Errorf("register with a failing receiver: %v, want an error saying how to try again", err)
	}
	registerLeftNoTrace(t)
}

func TestRegisterCommand(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	_, receiver := registerAsking(t, false, "")
	prompter = stubPrompter{confirmFn: func() bool { t.Error("prompted"); return false }}

	// quiet needs --email
	if _, err := runCapture("-q", "system", "telemetry", "register"); err == nil {
		t.Error("quiet register without --email succeeded")
	}
	if _, err := runCapture("-q", "system", "telemetry", "register", "--email", "not-an-address"); err == nil {
		t.Error("an address that is none was accepted")
	}
	if _, err := runCapture("-q", "system", "telemetry", "register", "--email", registerCLIEmail); err != nil {
		t.Errorf("register: %v", err)
	}
	if got := receiver.sent(); len(got) != 1 || !strings.HasSuffix(got[0], `{"email":"`+registerCLIEmail+`"}`) {
		t.Errorf("the receiver got %q", got)
	}
	// telemetry stays off: registering is separate
	if engine.TelemetryEnabled() {
		t.Error("registering turned telemetry on")
	}
	registerLeftNoTrace(t)

	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	if _, err := runCapture("-q", "system", "telemetry", "register", "--email", registerCLIEmail); err == nil {
		t.Error("an air-gapped installation registered")
	}
	if len(receiver.sent()) != 1 {
		t.Errorf("sent %v", receiver.sent())
	}
}

// Interactively the command asks for the address, and the answer is not
// logged.
func TestRegisterCommandAsksForTheAddress(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	_, receiver := registerAsking(t, false, registerCLIEmail)
	if err := runCLI(t, "system", "telemetry", "register"); err != nil {
		t.Fatal(err)
	}
	if len(receiver.sent()) != 1 {
		t.Errorf("sent %v", receiver.sent())
	}
	if !unloggedAnswer(registerEmailPrompt) || !unloggedAnswer(registerEmailPrompt+" (empty: skip)") || unloggedAnswer("Instance name:") {
		t.Error("unloggedAnswer does not single out the address prompt")
	}
	registerLeftNoTrace(t)
}

// A dry run sends nothing.
func TestRegisterCommandDryRun(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	_, receiver := registerAsking(t, false, "")
	out, err := runCapture("--dry-run", "system", "telemetry", "register", "--email", registerCLIEmail)
	if err != nil || len(receiver.sent()) != 0 {
		t.Errorf("dry run: %v, sent %v", err, receiver.sent())
	}
	if !strings.Contains(out, "nothing was sent") {
		t.Errorf("the dry run does not say so:\n%s", out)
	}
}
