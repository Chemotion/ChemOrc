package engine

import (
	"bytes"
	"crypto/ed25519"
	"crypto/mldsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/spf13/viper"
)

// telemetryServer is a stand-in receiver that checks what the contract (v3)
// says the real one checks: the algorithm, the install id, the signature
// over the exact body bytes, the time window and the nonce.
type telemetryServer struct {
	t       *testing.T
	mu      sync.Mutex
	status  int // the answer; 0 means 200
	reports []TelemetryReport
	raw     [][]byte
	paths   []string
	algs    []string
	notices []map[string]any
	nonces  map[string]bool
}

func newTelemetryServer(t *testing.T) (*telemetryServer, *httptest.Server) {
	t.Helper()
	ts := &telemetryServer{t: t, nonces: map[string]bool{}}
	srv := httptest.NewServer(ts)
	t.Cleanup(srv.Close)
	t.Setenv(core.TelemetryURLEnv, srv.URL+"/") // trailing slash: trimmed
	return ts, srv
}

func (s *telemetryServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == core.TelemetryHealthPath {
		w.WriteHeader(http.StatusOK) // the health check is not part of what a test counts
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	s.paths = append(s.paths, r.Method+" "+r.URL.Path)
	if r.Header.Get("Content-Type") != "application/json" {
		s.t.Errorf("Content-Type = %q", r.Header.Get("Content-Type"))
	}
	var env struct {
		InstallID  string `json:"install_id"`
		PublicKey  string `json:"public_key"`
		ReportedAt string `json:"reported_at"`
		Nonce      string `json:"nonce"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		s.t.Errorf("body is not JSON: %v", err)
	}
	alg := r.Header.Get(core.TelemetrySignatureAlgHeader)
	s.algs = append(s.algs, alg)
	pub, err := base64.StdEncoding.DecodeString(env.PublicKey)
	if err != nil {
		s.t.Fatalf("public_key is not base64: %q", env.PublicKey)
	}
	// the id is the whole key's, or, for a key upgraded from Ed25519, its
	// Ed25519 half's
	ids := []string{core.InstallationIDFor(pub)}
	if alg == core.SignatureAlgMLDSA44Ed25519 && len(pub) > ed25519.PublicKeySize {
		ids = append(ids, core.InstallationIDFor(pub[len(pub)-ed25519.PublicKeySize:]))
	}
	if !slices.Contains(ids, env.InstallID) || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(env.InstallID) {
		s.t.Errorf("install_id = %q, want one of %q (32 lowercase hex)", env.InstallID, ids)
	}
	sig, err := base64.StdEncoding.DecodeString(r.Header.Get(core.TelemetrySignatureHeader))
	if err != nil || core.VerifySignature(alg, pub, body, sig) != nil {
		s.t.Errorf("the %q signature does not verify over the exact body", alg)
	}
	at, err := time.Parse(time.RFC3339, env.ReportedAt)
	if err != nil || !strings.HasSuffix(env.ReportedAt, "Z") || time.Since(at) > 24*time.Hour || time.Until(at) > 24*time.Hour {
		s.t.Errorf("reported_at %q is not a UTC time within 24 h", env.ReportedAt)
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil || len(nonce) != 16 {
		s.t.Errorf("nonce is not 16 base64 bytes: %q", env.Nonce)
	}
	if s.nonces[env.Nonce] {
		s.t.Errorf("nonce %q was used twice", env.Nonce)
	}
	s.nonces[env.Nonce] = true
	s.raw = append(s.raw, body)
	if r.URL.Path == core.TelemetryWithdrawPath {
		var n map[string]any
		_ = json.Unmarshal(body, &n)
		s.notices = append(s.notices, n)
	} else {
		var rep TelemetryReport
		if err := json.Unmarshal(body, &rep); err != nil {
			s.t.Errorf("report does not parse: %v", err)
		}
		s.reports = append(s.reports, rep)
	}
	status := s.status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	if status == http.StatusOK {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	} else {
		_, _ = w.Write([]byte(`{"error":"no"}`))
	}
}

// telemetryFixture is the baseline config with the crontab and the active
// user query stubbed: alpha runs with 7 active users, beta is down.
func telemetryFixture(t *testing.T) (crontab *string) {
	t.Helper()
	coretest.ConfigBaselineFixture(t)
	cron := ""
	restore := core.SetCrontabMocksForTest(
		func() (string, error) { return cron, nil },
		func(c string) error { cron = c; return nil },
	)
	t.Cleanup(restore)
	origUsers := telemetryUserCounts
	telemetryUserCounts = func(name string) (*int, *int) {
		if name == "alpha" {
			a, n := 7, 20
			return &a, &n
		}
		return nil, nil
	}
	t.Cleanup(func() { telemetryUserCounts = origUsers })
	return &cron
}

func TestTelemetryEnableSendRecordsLastSent(t *testing.T) {
	cron := telemetryFixture(t)
	srv, _ := newTelemetryServer(t)

	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	if !TelemetryEnabled() || TelemetryInstallID() == "" {
		t.Fatal("enable left telemetry off or without an identity")
	}
	if !strings.Contains(*cron, "TELEMETRY") || !strings.Contains(*cron, "'system' 'telemetry' 'send' '-q'") {
		t.Errorf("enable did not install the daily job:\n%s", *cron)
	}
	res, err := SendTelemetry(false)
	if err != nil || res != TelemetryDelivered {
		t.Fatalf("send = %v, %v", res, err)
	}
	if len(srv.reports) != 1 || srv.paths[0] != "POST "+core.TelemetryReportPath {
		t.Fatalf("receiver saw %v", srv.paths)
	}
	rep := srv.reports[0]
	if rep.ChemOrcVersion != core.VersionCLI || rep.OS == "" || rep.Arch == "" {
		t.Errorf("envelope incomplete: %+v", rep)
	}
	// a new installation's key is the hybrid, its id that of the whole key
	pub, _ := base64.StdEncoding.DecodeString(rep.PublicKey)
	if srv.algs[0] != core.SignatureAlgMLDSA44Ed25519 || len(pub) != mldsa.MLDSA44PublicKeySize+ed25519.PublicKeySize || rep.InstallID != core.InstallationIDFor(pub) {
		t.Errorf("signed with %q, a key of %d bytes, id %s", srv.algs[0], len(pub), rep.InstallID)
	}
	if len(rep.Instances) != 2 || rep.Instances[0].ElnVersion != "4.0.2" || rep.Instances[0].ActiveUsers == nil || *rep.Instances[0].ActiveUsers != 7 ||
		rep.Instances[1].ElnVersion != "2.1.0" || rep.Instances[1].ActiveUsers != nil {
		t.Errorf("instances = %+v", rep.Instances)
	}
	if !bytes.Contains(srv.raw[0], []byte(`"active_users":null,"total_users":null`)) {
		t.Errorf("a down instance must report null: %s", srv.raw[0])
	}
	if got := core.Conf.GetString(telemetryKey("last_sent")); got != telemetryMonth() {
		t.Errorf("last_sent = %q, want %q", got, telemetryMonth())
	}
	// This month's report has gone out: the daily job sends nothing more.
	if res, _ := SendTelemetry(false); res != TelemetrySkipped || len(srv.reports) != 1 {
		t.Errorf("a second send in the month went out (%d reports)", len(srv.reports))
	}
}

func TestTelemetryAnswers(t *testing.T) {
	for _, c := range []struct {
		status    int
		delivered bool
		failures  int
	}{
		{http.StatusOK, true, 0},               // also the answer when today's report is there already
		{http.StatusTooManyRequests, false, 0}, // limited: tried again tomorrow, not a failure
		{http.StatusServiceUnavailable, false, 0},
		{http.StatusBadRequest, false, 1},
		{http.StatusUnauthorized, false, 1},
		{http.StatusRequestEntityTooLarge, false, 1},
		{http.StatusInternalServerError, false, 1},
	} {
		telemetryFixture(t)
		srv, _ := newTelemetryServer(t)
		srv.status = c.status
		if err := EnableTelemetry(); err != nil {
			t.Fatal(err)
		}
		res, err := SendTelemetry(false)
		if c.delivered != (err == nil && res == TelemetryDelivered) {
			t.Errorf("%d: delivered = %v (err %v)", c.status, res == TelemetryDelivered, err)
		}
		if got := core.Conf.GetString(telemetryKey("last_sent")) != ""; got != c.delivered {
			t.Errorf("%d: last_sent set = %t, want %t", c.status, got, c.delivered)
		}
		if got := core.Conf.GetInt(telemetryKey("failures")); got != c.failures {
			t.Errorf("%d: failures = %d, want %d", c.status, got, c.failures)
		}
	}
}

func TestTelemetryFailuresCountAndReset(t *testing.T) {
	telemetryFixture(t)
	srv, hs := newTelemetryServer(t)
	srv.status = http.StatusInternalServerError
	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	if TelemetryFailureNoticeDue() {
		t.Fatal("notice due before any failure")
	}
	for i := 1; i <= core.TelemetryFailureNotice; i++ {
		if _, err := SendTelemetry(false); err == nil {
			t.Fatal("a 500 must be an error")
		}
		if got := core.Conf.GetInt(telemetryKey("failures")); got != i {
			t.Fatalf("failures after %d sends = %d", i, got)
		}
	}
	if !TelemetryFailureNoticeDue() {
		t.Error("no notice after 3 consecutive failures")
	}
	TelemetryFailureNoticeShown()
	if TelemetryFailureNoticeDue() {
		t.Error("the notice repeats after it was shown")
	}
	// a receiver that doesn't answer its health check is waited for: no
	// failure counted, the next run tries again
	srv.status = 0
	before := core.Conf.GetInt(telemetryKey("failures"))
	t.Setenv(core.TelemetryURLEnv, "http://127.0.0.1:1")
	if res, err := SendTelemetry(false); err != nil || res != TelemetryDeferred || core.Conf.GetInt(telemetryKey("failures")) != before {
		t.Errorf("unreachable receiver: %v, err %v, failures %d", res, err, core.Conf.GetInt(telemetryKey("failures")))
	}
	// a success clears the count
	t.Setenv(core.TelemetryURLEnv, hs.URL)
	if _, err := SendTelemetry(false); err != nil || core.Conf.GetInt(telemetryKey("failures")) != 0 {
		t.Errorf("success: err %v, failures %d", err, core.Conf.GetInt(telemetryKey("failures")))
	}
}

func TestTelemetryWithdraw(t *testing.T) {
	cron := telemetryFixture(t)
	srv, _ := newTelemetryServer(t)
	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	id := TelemetryInstallID()
	delivered, err := DisableTelemetry()
	if err != nil || !delivered {
		t.Fatalf("disable = %v, %v", delivered, err)
	}
	if TelemetryEnabled() {
		t.Error("still enabled")
	}
	if strings.Contains(*cron, "TELEMETRY") {
		t.Errorf("the daily job stayed:\n%s", *cron)
	}
	if len(srv.notices) != 1 || srv.paths[0] != "POST "+core.TelemetryWithdrawPath {
		t.Fatalf("receiver saw %v", srv.paths)
	}
	n := srv.notices[0]
	if n["event"] != "withdrawn" || n["install_id"] != id {
		t.Errorf("notice = %v", n)
	}
	if _, has := n["instances"]; has {
		t.Error("the notice carries instances")
	}
	if TelemetryInstallID() != id {
		t.Error("the key must stay so a later enable is the same install")
	}
}

func TestTelemetryWithdrawFailureNeverBlocksDisabling(t *testing.T) {
	telemetryFixture(t)
	srv, _ := newTelemetryServer(t)
	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	srv.status = http.StatusInternalServerError
	delivered, err := DisableTelemetry()
	if err != nil || delivered || TelemetryEnabled() {
		t.Errorf("500: delivered %v, err %v, enabled %v", delivered, err, TelemetryEnabled())
	}

	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	t.Setenv(core.TelemetryURLEnv, "http://127.0.0.1:1")
	if delivered, err = DisableTelemetry(); err != nil || delivered || TelemetryEnabled() {
		t.Errorf("unreachable: delivered %v, err %v, enabled %v", delivered, err, TelemetryEnabled())
	}
}

func TestTelemetryNeverSendsAirgappedOrWithoutEndpoint(t *testing.T) {
	telemetryFixture(t)
	srv, _ := newTelemetryServer(t)
	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}

	t.Setenv(core.TelemetryURLEnv, "")
	builtIn := telemetryBuiltInURL
	telemetryBuiltInURL = "" // a build without a receiver address
	t.Cleanup(func() { telemetryBuiltInURL = builtIn })
	if res, err := SendTelemetry(true); res != TelemetrySkipped || err != nil {
		t.Errorf("empty URL: %v, %v", res, err)
	}
	if TelemetryEndpoint() != "" || GetTelemetryState().EndpointSet {
		t.Error("the endpoint should be empty")
	}
	if _, err := DisableTelemetry(); err != nil { // no notice either, but it disables
		t.Fatal(err)
	}
	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}

	t.Setenv(core.TelemetryURLEnv, "http://127.0.0.1:1") // would fail if tried
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	failures := core.Conf.GetInt(telemetryKey("failures"))
	if res, err := SendTelemetry(true); res != TelemetrySkipped || err != nil {
		t.Errorf("air-gapped: %v, %v", res, err)
	}
	if core.Conf.GetInt(telemetryKey("failures")) != failures {
		t.Error("air-gapped send was attempted")
	}
	if err := EnableTelemetry(); err == nil {
		t.Error("an air-gapped installation can enable telemetry")
	}
	if len(srv.paths) != 0 {
		t.Errorf("the receiver was called %v times unexpectedly: %v", len(srv.paths), srv.paths)
	}
}

func TestTelemetryDryRunSendsNothing(t *testing.T) {
	telemetryFixture(t)
	srv, _ := newTelemetryServer(t)
	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	if res, _ := SendTelemetry(true); res != TelemetrySkipped || len(srv.paths) != 0 {
		t.Errorf("dry run sent: %v", srv.paths)
	}
}

func TestTelemetryPreviewIsTheBodyThatWouldBeSent(t *testing.T) {
	telemetryFixture(t)
	body, sig, example, err := TelemetryPreview()
	if err != nil || !example {
		t.Fatalf("before enabling: example %v err %v", example, err)
	}
	if core.Conf.GetString(core.JoinKey(core.InstallationWord, "key")) != "" {
		t.Fatal("preview stored a key")
	}
	var rep TelemetryReport
	if err := json.Unmarshal(body, &rep); err != nil || len(rep.Instances) != 2 || sig.Value == "" || sig.Alg != core.InstallationKeyAlg {
		t.Fatalf("preview body %s, alg %q (%v)", body, sig.Alg, err)
	}

	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	body, sig, example, err = TelemetryPreview()
	if err != nil || example {
		t.Fatalf("after enabling: example %v err %v", example, err)
	}
	_ = json.Unmarshal(body, &rep)
	pub, _ := base64.StdEncoding.DecodeString(rep.PublicKey)
	raw, _ := base64.StdEncoding.DecodeString(sig.Value)
	signer, _, _ := core.CurrentInstallationKey().Signer()
	if rep.InstallID != TelemetryInstallID() || sig.Alg != core.InstallationKeyAlg || !bytes.Equal(pub, signer.PublicKey()) ||
		core.VerifySignature(sig.Alg, pub, body, raw) != nil {
		t.Error("preview is not signed by the install's key")
	}
	// either half changed, and the signature fails
	for _, i := range []int{0, len(raw) - 1} {
		bad := bytes.Clone(raw)
		bad[i] ^= 1
		if core.VerifySignature(sig.Alg, pub, body, bad) == nil {
			t.Errorf("a signature changed at byte %d verified", i)
		}
	}
	if !strings.HasPrefix(string(body), `{"install_id":"`) || !strings.Contains(string(body), `"instances":[{"eln_version":"4.0.2","active_users":7,"total_users":20,"address":"http://localhost:4000"},`) {
		t.Errorf("field order differs from the contract: %s", body)
	}
}

func TestTelemetryUserCountsQuery(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	orig := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = orig })
	var calls []string
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if strings.Contains(strings.Join(args, " "), "ps --status running") {
			if strings.Contains(dir, "alpha") {
				return []byte("eln\ndb\n"), nil
			}
			return nil, nil // beta is down
		}
		if strings.Contains(strings.Join(args, " "), "rails runner") {
			return []byte("boot noise\n12 40\n"), nil
		}
		t.Errorf("unexpected command %v", args)
		return nil, nil
	}
	if active, total := telemetryUserCounts("alpha"); active == nil || *active != 12 || total == nil || *total != 40 {
		t.Errorf("alpha = %v, %v", active, total)
	}
	if active, total := telemetryUserCounts("beta"); active != nil || total != nil {
		t.Errorf("beta (down) = %v, %v, want null", active, total)
	}
	for _, c := range calls {
		if strings.Contains(c, " up") || strings.Contains(c, " start") {
			t.Errorf("telemetry started a container: %s", c)
		}
		if strings.Contains(c, "rails runner") && !strings.Contains(c, "6.months.ago") {
			t.Errorf("not the 6-month query: %s", c)
		}
		if strings.Contains(c, "rails runner") && !strings.Contains(c, "type: %w[Person Admin]") {
			t.Errorf("the total counts more than people and admins: %s", c)
		}
	}
}

func TestTelemetryConsentDue(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	t.Setenv(core.TelemetryURLEnv, "")
	builtIn := telemetryBuiltInURL
	telemetryBuiltInURL = ""
	t.Cleanup(func() { telemetryBuiltInURL = builtIn })
	if TelemetryConsentDue() {
		t.Error("no endpoint: nothing to consent to, not due")
	}
	t.Setenv(core.TelemetryURLEnv, "https://telemetry.example.org")
	if TelemetryConsentDue() {
		t.Error("a receiver that doesn't answer: nothing to consent to, not due")
	}
	t.Cleanup(SetTelemetryReceiverAnswersForTest(true))
	if !TelemetryConsentDue() {
		t.Error("first run: due")
	}
	if err := RecordTelemetryAsked(); err != nil {
		t.Fatal(err)
	}
	if TelemetryConsentDue() {
		t.Error("asked at this version, off: not due")
	}
	orig := core.VersionCLI
	t.Cleanup(func() { core.VersionCLI = orig })
	core.VersionCLI = "99.0.0"
	if !TelemetryConsentDue() {
		t.Error("newer chemOrc than when asked: due again")
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	if TelemetryConsentDue() {
		t.Error("air-gapped: never due")
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), false)
	core.Conf.Set(telemetryKey("enabled"), true)
	if TelemetryConsentDue() {
		t.Error("already on: not due")
	}
}

// The state round-trips through chem_orc.yml, passes the schema, and keeps
// the rest of the file.
func TestConfigRoundTrip_Telemetry(t *testing.T) {
	telemetryFixture(t)
	configRoundTrip(t, func() error { return EnableTelemetry() },
		func(t *testing.T, onDisk *viper.Viper) {
			if !onDisk.GetBool(telemetryKey("enabled")) {
				t.Error("enabled not on disk")
			}
			seed, err := base64.StdEncoding.DecodeString(onDisk.GetString(core.JoinKey(core.InstallationWord, "key")))
			if err != nil || len(seed) != core.SignatureSeedBytes || onDisk.GetString(core.JoinKey(core.InstallationWord, "alg")) != core.InstallationKeyAlg {
				t.Errorf("key on disk is not a 32-byte base64 seed of %s: %v", core.InstallationKeyAlg, err)
			}
			if onDisk.GetString(telemetryKey("asked_version")) != core.VersionCLI {
				t.Error("asked_version not recorded")
			}
			if got := onDisk.GetString(core.JoinKey(core.StateWord, core.SelectorWord)); got != "alpha" {
				t.Errorf("selected instance changed to %q", got)
			}
		},
		assertBaselineInstancesIntact)
}

func TestConfigRoundTrip_TelemetrySentAndDisabled(t *testing.T) {
	telemetryFixture(t)
	_, _ = newTelemetryServer(t)
	configRoundTrip(t, func() error {
		if err := EnableTelemetry(); err != nil {
			return err
		}
		if _, err := SendTelemetry(false); err != nil {
			return err
		}
		_, err := DisableTelemetry()
		return err
	}, func(t *testing.T, onDisk *viper.Viper) {
		if onDisk.GetBool(telemetryKey("enabled")) {
			t.Error("still enabled on disk")
		}
		if onDisk.GetString(telemetryKey("last_sent")) != telemetryMonth() {
			t.Errorf("last_sent on disk = %q", onDisk.GetString(telemetryKey("last_sent")))
		}
		if onDisk.GetString(core.JoinKey(core.InstallationWord, "key")) == "" {
			t.Error("key lost on disable")
		}
	}, assertBaselineInstancesIntact)
}

func TestTelemetryCronJob(t *testing.T) {
	cron := telemetryFixture(t)
	*cron = "MAILTO=me\n0 1 * * * echo keep\n"
	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(*cron, "echo keep") || strings.Count(*cron, "BEGIN CHEMORC TELEMETRY") != 1 {
		t.Fatalf("crontab:\n%s", *cron)
	}
	if on, _ := TelemetryScheduleInstalled(); !on {
		t.Error("not reported as installed")
	}
	before := *cron
	if err := SetTelemetrySchedule(true); err != nil || *cron != before {
		t.Error("installing twice must not change the crontab")
	}
	line := regexp.MustCompile(`(?m)^(\d+) (\d+) \* \* \* cd `).FindStringSubmatch(*cron)
	if line == nil {
		t.Fatalf("not a daily job:\n%s", *cron)
	}
	if !strings.Contains(*cron, core.InvokedByEnv+"="+core.IfaceCron) {
		t.Error("the job does not run as cron")
	}
	if _, err := DisableTelemetry(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(*cron, "TELEMETRY") || !strings.Contains(*cron, "echo keep") {
		t.Errorf("crontab after disable:\n%s", *cron)
	}
}

func TestTelemetryBackgroundSend(t *testing.T) {
	telemetryFixture(t)
	srv, _ := newTelemetryServer(t)
	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	origGOOS := telemetryGOOS
	t.Cleanup(func() { telemetryGOOS = origGOOS })

	telemetryGOOS = "linux" // cron does it
	StartTelemetryBackgroundSend()
	WaitTelemetryBackground(time.Second)
	if len(srv.paths) != 0 {
		t.Fatal("sent in the background off Windows")
	}
	telemetryGOOS = "windows"
	StartTelemetryBackgroundSend()
	WaitTelemetryBackground(5 * time.Second)
	if len(srv.paths) != 1 {
		t.Fatalf("background sends = %d", len(srv.paths))
	}
	StartTelemetryBackgroundSend() // this month's has gone out
	WaitTelemetryBackground(time.Second)
	if len(srv.paths) != 1 {
		t.Error("sent twice in a month")
	}
}

func TestTelemetryBackgroundWaitIsBounded(t *testing.T) {
	telemetryBG.Add(1)
	defer telemetryBG.Done()
	start := time.Now()
	WaitTelemetryBackground(50 * time.Millisecond)
	if time.Since(start) > 2*time.Second {
		t.Error("the wait at exit is not bounded")
	}
}

func TestTelemetryReportsTheConfiguredAddress(t *testing.T) {
	telemetryFixture(t)
	key := func(name string) string { return core.JoinKey(core.InstancesWord, name, "accessAddress") }
	core.Conf.Set(key("alpha"), "https://eln.example.org:8443/some/path?token=abc#frag")
	core.Conf.Set(key("beta"), "https://user:pw@eln.example.org")
	reps := map[string]TelemetryInstance{}
	for _, in := range telemetryInstances() {
		reps[in.Address] = in
	}
	if _, ok := reps["https://eln.example.org:8443"]; !ok {
		t.Errorf("address with path and query not reduced to scheme, host and port: %+v", reps)
	}
	if _, ok := reps["https://eln.example.org"]; !ok {
		t.Errorf("credentials were not dropped: %+v", reps)
	}
	body, _, _, err := TelemetryPreview()
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"some/path", "token", "frag", "user:pw"} {
		if strings.Contains(string(body), leak) {
			t.Errorf("preview leaks %q: %s", leak, body)
		}
	}
	if !strings.Contains(string(body), `"address":"https://eln.example.org:8443"`) {
		t.Errorf("preview lacks the address: %s", body)
	}
}

func TestTelemetryAddressIsTheConfiguredOneInASentReport(t *testing.T) {
	telemetryFixture(t)
	ts, _ := newTelemetryServer(t)
	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	if _, err := SendTelemetry(false); err != nil {
		t.Fatal(err)
	}
	if len(ts.reports) == 0 {
		t.Fatal("nothing was sent")
	}
	got := map[string]bool{}
	for _, in := range ts.reports[len(ts.reports)-1].Instances {
		got[in.Address] = true
	}
	if !got["http://localhost:4000"] || !got["https://eln.example.org"] {
		t.Errorf("sent addresses %v differ from the configured ones", got)
	}
}

func TestTelemetryAddressUnreadableIsEmpty(t *testing.T) {
	for _, in := range []string{"", "eln.example.org", "ftp://x", "http://", "://bad"} {
		if got := telemetryAddress(in); got != "" {
			t.Errorf("telemetryAddress(%q) = %q, want empty", in, got)
		}
	}
}

// The privacy statement lists the address among what is sent, not among what
// never is.
func TestPrivacyStatementNamesTheAddress(t *testing.T) {
	b, err := os.ReadFile("../docs/reference/privacy-telemetry.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	if !strings.Contains(doc, "| `address` (per instance) |") {
		t.Error("the privacy statement has no row for the address")
	}
	_, never, _ := strings.Cut(doc, "**Never sent:**")
	never, _, _ = strings.Cut(never, "\n\n")
	if strings.Contains(never, "web addresses") {
		t.Errorf("web addresses are listed as never sent: %s", never)
	}
}

// A test installation marks its reports with test_install, from chem_orc.yml
// or, for one run, from the environment; other reports don't carry the field.
func TestTelemetryMarksATestInstallation(t *testing.T) {
	telemetryFixture(t)
	t.Setenv(core.TelemetryTestInstallEnv, "")
	body, _, _, err := TelemetryPreview()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "test_install") || GetTelemetryState().TestInstall {
		t.Errorf("an ordinary installation's report carries test_install: %s", body)
	}

	core.Conf.Set(telemetryKey(core.TelemetryTestInstallKey), true)
	body, _, _, _ = TelemetryPreview()
	if !strings.HasSuffix(string(body), `,"test_install":true}`) || !GetTelemetryState().TestInstall {
		t.Errorf("chem_orc.yml's mark is not in the report: %s", body)
	}

	core.Conf.Set(telemetryKey(core.TelemetryTestInstallKey), false)
	for value, want := range map[string]bool{"1": true, "true": true, "0": false, "no": false} {
		t.Setenv(core.TelemetryTestInstallEnv, value)
		body, _, _, _ = TelemetryPreview()
		if got := strings.Contains(string(body), `"test_install":true`); got != want {
			t.Errorf("%s=%q: marked %v, want %v", core.TelemetryTestInstallEnv, value, got, want)
		}
	}
}

func TestTelemetryPreviewDisplayRedactsOnlyThePublicKeyAndNonce(t *testing.T) {
	sent := `{"install_id":"abc","public_key":"QUJDRA==","version":"3.0","nonce":"bm9uY2Vub25jZQ==","instances":[]}`
	body := []byte(sent)
	got := string(TelemetryPreviewDisplay(body))
	r := core.TelemetryPreviewRedacted
	want := `{"install_id":"abc","public_key":"` + r + `","version":"3.0","nonce":"` + r + `","instances":[]}`
	if got != want {
		t.Errorf("display = %s, want %s", got, want)
	}
	if string(body) != sent {
		t.Error("the body that is sent was changed")
	}
}

// While telemetry is on and the receiver doesn't answer its health check,
// nothing is sent and the state says reports wait; once it answers, they go.
func TestTelemetryWaitsForTheReceiver(t *testing.T) {
	telemetryFixture(t)
	srv, _ := newTelemetryServer(t)
	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	restore := SetTelemetryReceiverAnswersForTest(false)
	if res, err := SendTelemetry(false); res != TelemetryDeferred || err != nil || len(srv.reports) != 0 {
		t.Errorf("silent receiver: %v, %v, %d reports", res, err, len(srv.reports))
	}
	if !GetTelemetryState().ReceiverSilent || RegisterAvailable() || core.Conf.GetInt(telemetryKey("failures")) != 0 {
		t.Errorf("silent receiver: state %+v, register available %t", GetTelemetryState(), RegisterAvailable())
	}
	restore()
	if res, err := SendTelemetry(false); res != TelemetryDelivered || err != nil || len(srv.reports) != 1 {
		t.Errorf("answering receiver: %v, %v, %d reports", res, err, len(srv.reports))
	}
	if GetTelemetryState().ReceiverSilent {
		t.Error("the state says the answering receiver is silent")
	}
}

// A dashboard runs for days: the receiver's answer is asked again once
// TelemetryProbeTTL has passed, so a receiver that comes online is noticed.
func TestTelemetryReceiverIsAskedAgainLater(t *testing.T) {
	telemetryFixture(t)
	up := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !up {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(srv.Close)
	clock := time.Now()
	origNow := telemetryNow
	t.Cleanup(func() { telemetryNow = origNow })
	telemetryNow = func() time.Time { return clock }
	if probeTelemetryReceiver(srv.URL) {
		t.Fatal("a receiver that answers 503 counted as answering")
	}
	up = true
	if probeTelemetryReceiver(srv.URL) {
		t.Error("asked again at once, before the cached answer expired")
	}
	clock = clock.Add(core.TelemetryProbeTTL + time.Minute)
	if !probeTelemetryReceiver(srv.URL) {
		t.Error("not asked again after the cached answer expired")
	}
}

// A background send leaves the telemetry state to be saved by the command
// itself once the send ended: it doesn't write chem_orc.yml beside it.
func TestTelemetryBackgroundSendDefersItsStateChanges(t *testing.T) {
	telemetryFixture(t)
	srv, _ := newTelemetryServer(t)
	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	if result, err := sendTelemetry(false, deferTelemetryChange); err != nil || result != TelemetryDelivered {
		t.Fatalf("send = %v, %v", result, err)
	}
	if len(srv.paths) != 1 {
		t.Fatalf("sends = %d", len(srv.paths))
	}
	if !TelemetryDue() {
		t.Fatal("the state was recorded while the command may still run")
	}
	applyDeferredTelemetryChanges()
	if TelemetryDue() {
		t.Error("the delivery was not recorded afterwards")
	}
}

// Active and total users are counted over the same kinds of user.
func TestTelemetryUsersScriptCountsTheSameUsers(t *testing.T) {
	script := telemetryUsersScript()
	if !strings.HasPrefix(script, "u = User.where(deleted_at: nil, type: %w[Person Admin]); ") {
		t.Errorf("the base of both counts: %s", script)
	}
	if strings.Count(script, "type:") != 1 || !strings.Contains(script, "u.where('current_sign_in_at") || !strings.Contains(script, "#{u.count}") {
		t.Errorf("both counts must come from u: %s", script)
	}
}
