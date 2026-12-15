package engine

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
)

const registerTestEmail = "admin.REGISTERfake@example.org"

// registerReceiver is a stand-in receiver that records every request.
type registerReceiver struct {
	mu       sync.Mutex
	status   int // 0 means 200
	requests []*http.Request
	bodies   []string
}

func (r *registerReceiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method == http.MethodGet && req.URL.Path == core.TelemetryHealthPath {
		w.WriteHeader(http.StatusOK) // the health check is not part of what a test counts
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	body, _ := io.ReadAll(req.Body)
	r.requests = append(r.requests, req)
	r.bodies = append(r.bodies, string(body))
	if r.status != 0 {
		w.WriteHeader(r.status)
		_, _ = w.Write([]byte(`{"error":"not today: ` + string(body) + `"}`))
		return
	}
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func newRegisterReceiver(t *testing.T) *registerReceiver {
	t.Helper()
	rec := &registerReceiver{}
	srv := httptest.NewServer(rec)
	t.Cleanup(srv.Close)
	t.Setenv(core.TelemetryURLEnv, srv.URL+"/")
	return rec
}

// registerLog sends what chemOrc logs during the test to a buffer.
func registerLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	origLog, origBoth := core.ZLog, core.ZBoth
	core.ZLog = zerolog.New(&buf).Level(zerolog.TraceLevel)
	core.ZBoth = core.ZLog
	t.Cleanup(func() { core.ZLog, core.ZBoth = origLog, origBoth })
	return &buf
}

// The body is the address and nothing else: no install id, signature,
// version or other field, and it goes with telemetry off. chemOrc keeps the
// address neither in chem_orc.yml nor in the log.
func TestRegisterSendsTheAddressOnly(t *testing.T) {
	telemetryFixture(t)
	rec := newRegisterReceiver(t)
	log := registerLog(t)
	if TelemetryEnabled() {
		t.Fatal("the fixture has telemetry on")
	}

	res, err := RegisterForMailingList("  " + registerTestEmail + " ")
	if err != nil || res != RegisterSent {
		t.Fatalf("register = %v, %v", res, err)
	}
	if len(rec.requests) != 1 {
		t.Fatalf("the receiver saw %d requests", len(rec.requests))
	}
	req := rec.requests[0]
	if req.Method != http.MethodPost || req.URL.Path != core.RegisterPath || req.URL.RawQuery != "" {
		t.Errorf("request: %s %s?%s", req.Method, req.URL.Path, req.URL.RawQuery)
	}
	if want := `{"email":"` + registerTestEmail + `"}`; rec.bodies[0] != want {
		t.Errorf("body = %s, want exactly %s", rec.bodies[0], want)
	}
	for _, h := range []string{core.TelemetrySignatureHeader, core.TelemetrySignatureAlgHeader, "Cookie", "Authorization"} {
		if req.Header.Get(h) != "" {
			t.Errorf("the request carries %s", h)
		}
	}
	if req.Header.Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type = %q", req.Header.Get("Content-Type"))
	}

	// what is in memory, written out
	if err := core.WriteConfig(false); err != nil {
		t.Fatal(err)
	}
	conf, _ := os.ReadFile(core.Conf.ConfigFileUsed())
	if strings.Contains(string(conf), registerTestEmail) {
		t.Error("the address is in the configuration")
	}
	if strings.Contains(log.String(), registerTestEmail) {
		t.Errorf("the address is in the log:\n%s", log)
	}
	if !strings.Contains(log.String(), "Mailing-list registration delivered") {
		t.Errorf("the delivery is not logged:\n%s", log)
	}
}

// A refused or failed request is an error with RegisterNotSent, and the log
// still holds no address, even when the receiver's answer repeats it.
func TestRegisterFailureIsReportedNotLogged(t *testing.T) {
	telemetryFixture(t)
	rec := newRegisterReceiver(t)
	log := registerLog(t)
	rec.status = http.StatusTooManyRequests
	if res, err := RegisterForMailingList(registerTestEmail); err == nil || res != RegisterNotSent {
		t.Errorf("a refused request: %v, %v", res, err)
	} else if strings.Contains(err.Error(), registerTestEmail) {
		t.Errorf("the error repeats the address: %v", err)
	}
	t.Setenv(core.TelemetryURLEnv, "http://127.0.0.1:1") // nobody listens
	if res, err := RegisterForMailingList(registerTestEmail); err == nil || res != RegisterNotSent {
		t.Errorf("an unreachable receiver: %v, %v", res, err)
	}
	if strings.Contains(log.String(), registerTestEmail) {
		t.Errorf("the address is in the log:\n%s", log)
	}
}

// Nothing is sent air-gapped, without a receiver address, in a dry run or
// for an address that doesn't look like one.
func TestRegisterSendsNothingWhen(t *testing.T) {
	cases := map[string]struct {
		arrange func(t *testing.T)
		email   string
		result  RegisterResult
	}{
		"air-gapped":  {func(t *testing.T) { core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true) }, registerTestEmail, RegisterNotSent},
		"no receiver": {func(t *testing.T) { t.Setenv(core.TelemetryURLEnv, "") }, registerTestEmail, RegisterNotSent},
		"dry run": {func(t *testing.T) {
			core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
		}, registerTestEmail, RegisterDryRun},
		"not an address": {func(*testing.T) {}, "not-an-address", RegisterNotSent},
		"empty":          {func(*testing.T) {}, "", RegisterNotSent},
		"too long":       {func(*testing.T) {}, strings.Repeat("a", core.RegisterEmailMaxLength) + "@example.org", RegisterNotSent},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			telemetryFixture(t)
			rec := newRegisterReceiver(t)
			c.arrange(t)
			res, err := RegisterForMailingList(c.email)
			if res != c.result || (c.result == RegisterNotSent) != (err != nil) {
				t.Errorf("register = %v, %v; want %v", res, err, c.result)
			}
			if len(rec.requests) != 0 {
				t.Errorf("sent %d requests", len(rec.requests))
			}
		})
	}
}

// The question is due on a first run and again after every chemOrc upgrade
// until an address was delivered; not twice at one version, never when
// nothing could be sent, never once an address was delivered.
func TestRegisterOfferDue(t *testing.T) {
	telemetryFixture(t)
	newRegisterReceiver(t)
	if !RegisterOfferDue() {
		t.Fatal("not due on a first run")
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	if RegisterOfferDue() {
		t.Error("due air-gapped")
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), false)
	t.Setenv(core.TelemetryURLEnv, "")
	if RegisterOfferDue() {
		t.Error("due without a receiver")
	}
	newRegisterReceiver(t)
	if err := RecordRegisterAsked(); err != nil {
		t.Fatal(err)
	}
	if RegisterOfferDue() {
		t.Error("due twice at the same version")
	}
	orig := core.VersionCLI
	t.Cleanup(func() { core.VersionCLI = orig })
	core.VersionCLI = "99.0.0"
	if !RegisterOfferDue() {
		t.Error("not due again after an upgrade, with no address delivered")
	}
	if err := core.ValidateConfig(core.Conf.ConfigFileUsed()); err != nil {
		t.Errorf("the recorded answer is not schema-valid: %v", err)
	}
}

// A delivered address ends the question for good (the address itself is not
// kept); a failed delivery leaves it due after the next upgrade.
func TestRegisterDeliveredEndsTheQuestion(t *testing.T) {
	telemetryFixture(t)
	newRegisterReceiver(t)
	if err := RecordRegisterAsked(); err != nil {
		t.Fatal(err)
	}
	orig := core.VersionCLI
	t.Cleanup(func() { core.VersionCLI = orig })

	t.Setenv(core.TelemetryURLEnv, "http://127.0.0.1:1") // nothing listens
	if res, _ := RegisterForMailingList("a@example.org"); res != RegisterNotSent {
		t.Fatalf("result %v, want not sent", res)
	}
	if Registered() {
		t.Error("recorded as registered after a failed delivery")
	}
	core.VersionCLI = "99.0.0"
	if RegisterOfferDue() {
		t.Error("due while the receiver doesn't answer")
	}
	restore := SetTelemetryReceiverAnswersForTest(true)
	defer restore()
	if !RegisterOfferDue() {
		t.Error("not due after an upgrade following a failed delivery")
	}

	newRegisterReceiver(t)
	if res, err := RegisterForMailingList("a@example.org"); res != RegisterSent {
		t.Fatalf("result %v (%v), want sent", res, err)
	}
	if !Registered() {
		t.Error("not recorded as registered after delivery")
	}
	core.VersionCLI = "100.0.0"
	if RegisterOfferDue() {
		t.Error("due again after an address was delivered")
	}
	if content, _ := os.ReadFile(core.Conf.ConfigFileUsed()); strings.Contains(string(content), "a@example.org") {
		t.Error("the address was kept in the configuration")
	}
}
