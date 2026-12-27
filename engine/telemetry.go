package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/patch"
	vercompare "github.com/hashicorp/go-version"
)

// Telemetry: with the user's consent chemOrc reports, once a month, how many
// instances it manages, their ELN versions and how many users each running
// instance has and how many were active, and each instance's address. The wire format and
// the receiver's checks are telemetry contract v1, in the receiver's
// CONTRACT.md; what users are told is docs/reference/privacy-telemetry.md. Air-gap
// wins over consent, always.
//
// State lives in cli_state.telemetry of chem_orc.yml (schema-declared), set
// by the value-honouring setters below and never bound with Conf.BindPFlag
// (see PersistAirgap for why). The key that signs reports and its id (the
// install_id) are the installation's (engine/installation-check.go): they exist from
// the first run, but leave the machine only in a report, so only with consent.
//
// Contract v1: the key and the signature are the installation key's, a
// hybrid of ML-DSA-44 and Ed25519 (its components' concatenated); the
// X-Telemetry-Signature-Alg header names that algorithm; install_id is the
// installation's id, the id of the whole public key.

const telemetryMonthLayout = "2006-01"

// telemetryVersionPattern is what the receiver accepts as a version string.
var telemetryVersionPattern = regexp.MustCompile(`^[0-9A-Za-z.+-]{1,32}$`)

// TelemetryInstance is one instance in a report: its ELN version and, only
// for a running instance, the number of users who signed in within
// ActiveUserMonths months and the number of its users all told (both
// null otherwise), and its address as the
// administrator configured it: scheme, host and port, no path, query or
// credentials ("" when it can't be read). Whether the address is reachable
// from the internet is for the receiver's operators to find out.
type TelemetryInstance struct {
	ElnVersion  string `json:"eln_version"`
	ActiveUsers *int   `json:"active_users"`
	TotalUsers  *int   `json:"total_users"`
	Address     string `json:"address"`
}

// TelemetryReport is the body of POST TelemetryReportPath. The field order
// is the contract's.
type TelemetryReport struct {
	InstallID      string              `json:"install_id"`
	PublicKey      string              `json:"public_key"`
	ChemOrcVersion string              `json:"chemorc_version"`
	OS             string              `json:"os"`
	Arch           string              `json:"arch"`
	ReportedAt     string              `json:"reported_at"`
	Nonce          string              `json:"nonce"`
	Instances      []TelemetryInstance `json:"instances"`
	// TestInstall marks a test installation's report (TelemetryTestInstall);
	// left out of the body otherwise.
	TestInstall bool `json:"test_install,omitempty"`
}

// telemetryWithdrawal is the body of POST TelemetryWithdrawPath: the report's envelope
// without instances, plus the event.
type telemetryWithdrawal struct {
	InstallID      string `json:"install_id"`
	PublicKey      string `json:"public_key"`
	ChemOrcVersion string `json:"chemorc_version"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	ReportedAt     string `json:"reported_at"`
	Nonce          string `json:"nonce"`
	Event          string `json:"event"`
}

func telemetryKey(name string) string {
	return core.JoinKey(core.StateWord, core.TelemetryWord, name)
}

// TelemetryEnabled reports whether the user has consented.
func TelemetryEnabled() bool { return core.Conf.GetBool(telemetryKey("enabled")) }

// TelemetryTestInstall reports whether this is a test installation, whose
// reports the receiver keeps out of its statistics: chem_orc.yml's
// cli_state.telemetry.test_install, or TelemetryTestInstallEnv set to a true
// value for this run.
func TelemetryTestInstall() bool {
	if v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(core.TelemetryTestInstallEnv))); err == nil && v {
		return true
	}
	return core.Conf.GetBool(telemetryKey(core.TelemetryTestInstallKey))
}

// telemetryBuiltInURL is core.TelemetryURL; a variable so that tests can
// stand for a build without a receiver address.
var telemetryBuiltInURL = core.TelemetryURL

// TelemetryEndpoint is the receiver's base address: the environment override
// if set, else TelemetryURL; "" means nothing is sent.
func TelemetryEndpoint() string {
	url := strings.TrimSpace(os.Getenv(core.TelemetryURLEnv))
	if url == "" {
		url = telemetryBuiltInURL
	}
	return strings.TrimRight(url, "/")
}

// TelemetryUnavailable says why nothing can be sent from here now, "" if it
// can: air-gapped, no receiver address, or a receiver that doesn't answer
// (yet). The last is checked only when the first two pass.
func TelemetryUnavailable() string {
	switch {
	case core.Airgapped():
		return "this installation is air-gapped"
	case TelemetryEndpoint() == "":
		return "this build has no receiver address"
	case !telemetryReceiverAnswers(TelemetryEndpoint()):
		return "the receiver does not answer yet"
	}
	return ""
}

// telemetryReceiverAnswers reports whether the receiver at endpoint answers
// its health check; asked once per run and endpoint. A variable for tests.
var telemetryReceiverAnswers = probeTelemetryReceiver

// SetTelemetryReceiverAnswersForTest makes every receiver answer (or not)
// without asking it; for tests of other packages. It returns the restore.
func SetTelemetryReceiverAnswersForTest(up bool) (restore func()) {
	orig := telemetryReceiverAnswers
	telemetryReceiverAnswers = func(string) bool { return up }
	return func() { telemetryReceiverAnswers = orig }
}

var (
	receiverProbeMu sync.Mutex
	receiverProbed  = map[string]receiverAnswer{}
)

// receiverAnswer is what the receiver answered, and when.
type receiverAnswer struct {
	up bool
	at time.Time
}

// probeTelemetryReceiver asks the receiver at endpoint whether it answers,
// at most once per TelemetryProbeTTL (a dashboard runs for days and must
// notice a receiver that comes online). The lock is not held while asking.
func probeTelemetryReceiver(endpoint string) bool {
	now := telemetryNow()
	receiverProbeMu.Lock()
	cached, ok := receiverProbed[endpoint]
	receiverProbeMu.Unlock()
	if ok && now.Sub(cached.at) < core.TelemetryProbeTTL {
		return cached.up
	}
	up, why := checkTelemetryReceiver(endpoint)
	receiverProbeMu.Lock()
	receiverProbed[endpoint] = receiverAnswer{up: up, at: now}
	receiverProbeMu.Unlock()
	choice := "available"
	if !up {
		choice = "unavailable"
	}
	core.LogDecision("", "telemetry receiver").Str("choice", choice).Str("reason", why).Msgf("The telemetry receiver %s: %s.", endpoint, why)
	return up
}

func checkTelemetryReceiver(endpoint string) (up bool, why string) {
	if err := telemetryRequestAllowed(endpoint); err != nil {
		return false, err.Error()
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), core.TelemetryProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+core.TelemetryHealthPath, nil)
	if err != nil {
		return false, err.Error()
	}
	resp, err := core.NetClient().Do(req)
	if err != nil {
		return false, core.ToSprintf("no answer within %s (%v)", time.Since(start).Round(time.Millisecond), err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, core.TelemetryMaxAnswerBytes))
	if resp.StatusCode != http.StatusOK {
		return false, core.ToSprintf("its health check answered %d", resp.StatusCode)
	}
	return true, core.ToSprintf("its health check answered in %s", time.Since(start).Round(time.Millisecond))
}

// telemetryRequestAllowed keeps tests on local servers: a test never reaches
// the real receiver.
func telemetryRequestAllowed(url string) error {
	if testing.Testing() && !strings.HasPrefix(url, "http://127.0.0.1:") && !strings.HasPrefix(url, "http://localhost:") {
		return core.ToError("tests don't contact %s; use a local server", url)
	}
	return nil
}

// telemetryNow is the clock; a variable for tests.
var telemetryNow = time.Now

func telemetryMonth() string { return telemetryNow().UTC().Format(telemetryMonthLayout) }

// persistTelemetry writes chem_orc.yml (creating it on a first run), like
// PersistAirgap.
func persistTelemetry() error {
	return core.WriteConfig(!core.ExistingFile(core.Conf.ConfigFileUsed()))
}

// telemetrySetter sets one state value and, if it changed, persists it.
func telemetrySetter(name string, value any) error {
	key := telemetryKey(name)
	if core.Conf.IsSet(key) && core.Conf.Get(key) == value {
		return nil
	}
	core.Conf.Set(key, value)
	return persistTelemetry()
}

// --- identity ---------------------------------------------------------

// telemetrySigner is what signs a report: the installation's key (the
// installation section of chem_orc.yml, engine/installation-check.go) and its id.
type telemetrySigner struct {
	*core.Signer
	id string
}

// telemetryPrivateKey is the installation's key: telemetry signs with it.
func telemetryPrivateKey() (telemetrySigner, error) {
	signer, id, err := core.CurrentInstallationKey().Signer()
	if err != nil {
		return telemetrySigner{}, core.ToError("no valid installation key in %s", core.Conf.ConfigFileUsed())
	}
	return telemetrySigner{signer, id}, nil
}

// newTelemetryKey makes a throwaway key, as a new installation gets, for an
// example report.
func newTelemetryKey() (telemetrySigner, error) {
	key, id, err := core.NewInstallationKey()
	if err != nil {
		return telemetrySigner{}, err
	}
	signer, _, err := key.Signer()
	return telemetrySigner{signer, id}, err
}

// TelemetryInstallID is this installation's id, "" until a key exists.
func TelemetryInstallID() string { return core.InstallationID() }

// --- the report -------------------------------------------------------

// telemetryUsersScript prints the two counts of telemetryUserCounts, both
// over the same people and admins (not groups or devices, which are users
// of the ELN's model too).
func telemetryUsersScript() string {
	return core.ToSprintf("u = User.where(deleted_at: nil, type: %%w[Person Admin]); "+
		"puts \"#{u.where('current_sign_in_at > :t OR last_sign_in_at > :t', t: %d.months.ago).count} #{u.count}\"",
		core.ActiveUserMonths)
}

// telemetryUserCounts counts, in a running instance, the users who signed
// in within ActiveUserMonths months and the people and admins it has
// all told (deleted users not counted); both nil when it can't be told. A
// seam for tests.
var telemetryUserCounts = func(name string) (active, total *int) {
	running, err := patch.ELNRunning(name) // never starts a container
	if err != nil || !running {
		return nil, nil
	}
	out, err := compose.RunRailsCommand(name, core.PrimaryService, telemetryUsersScript(), nil)
	if err != nil {
		return nil, nil
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	fields := strings.Fields(lines[len(lines)-1])
	if len(fields) != 2 {
		return nil, nil
	}
	a, errA := strconv.Atoi(fields[0])
	n, errN := strconv.Atoi(fields[1])
	if errA != nil || errN != nil || a < 0 || n < 0 {
		return nil, nil
	}
	return &a, &n
}

// telemetryAddress reduces an instance's configured address to scheme, host
// and port; anything else in it (path, query, credentials) stays home. It is
// "" when the address is not an http(s) URL with a host.
func telemetryAddress(configured string) string {
	u, err := url.Parse(strings.TrimSpace(configured))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func telemetryInstances() []TelemetryInstance {
	names := core.AllInstances()
	slices.Sort(names)
	out := make([]TelemetryInstance, 0, len(names))
	for _, name := range names {
		version := core.ElnVersionFromImage(core.Conf.GetString(core.JoinKey(core.InstancesWord, name, "image")))
		if !telemetryVersionPattern.MatchString(version) {
			version = core.TelemetryUnknownVersion
		}
		active, total := telemetryUserCounts(name)
		out = append(out, TelemetryInstance{ElnVersion: version, ActiveUsers: active, TotalUsers: total,
			Address: telemetryAddress(core.Conf.GetString(core.JoinKey(core.InstancesWord, name, "accessAddress")))})
	}
	return out
}

func telemetryNonce() (string, error) {
	b := make([]byte, core.TelemetryNonceBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// telemetryEnvelope fills what a report and a withdrawal share.
func telemetryEnvelope(key telemetrySigner) (id, pubB64, version, goos, goarch, at, nonce string, err error) {
	nonce, err = telemetryNonce()
	return key.id, base64.StdEncoding.EncodeToString(key.PublicKey()), core.VersionCLI,
		runtime.GOOS, runtime.GOARCH, telemetryNow().UTC().Format(time.RFC3339), nonce, err
}

// TelemetrySignature is the signature of a report or withdrawal: what goes
// in the TelemetrySignatureHeader (base64) and TelemetrySignatureAlgHeader.
type TelemetrySignature struct {
	Value string
	Alg   string
}

// signTelemetry marshals v and signs the exact bytes: the body and its
// signature.
func signTelemetry(v any, key telemetrySigner) (body []byte, signature TelemetrySignature, err error) {
	if body, err = json.Marshal(v); err != nil {
		return nil, signature, err
	}
	sig, err := key.Sign(body)
	if err != nil {
		return nil, signature, err
	}
	return body, TelemetrySignature{Value: base64.StdEncoding.EncodeToString(sig), Alg: key.Alg()}, nil
}

// buildTelemetryReport makes a signed report with a fresh nonce.
func buildTelemetryReport(priv telemetrySigner) (body []byte, signature TelemetrySignature, err error) {
	id, pub, version, goos, goarch, at, nonce, err := telemetryEnvelope(priv)
	if err != nil {
		return nil, signature, err
	}
	return signTelemetry(TelemetryReport{
		InstallID: id, PublicKey: pub, ChemOrcVersion: version, OS: goos, Arch: goarch,
		ReportedAt: at, Nonce: nonce, Instances: telemetryInstances(),
		TestInstall: TelemetryTestInstall(),
	}, priv)
}

// TelemetryPreview is the exact body that a report sent now would have, and
// its signature. Without the installation's key (made on the first run that
// may write chem_orc.yml) it uses a throwaway one (example: true). It sends
// and stores nothing.
func TelemetryPreview() (body []byte, signature TelemetrySignature, example bool, err error) {
	priv, err := telemetryPrivateKey()
	if err != nil {
		if priv, err = newTelemetryKey(); err != nil {
			return nil, signature, false, err
		}
		example = true
	}
	body, signature, err = buildTelemetryReport(priv)
	return body, signature, example, err
}

// telemetryRedactedFields matches the members of the report's JSON that the
// preview hides: the public key and the nonce.
var telemetryRedactedFields = regexp.MustCompile(`("(?:public_key|nonce)"\s*:\s*)"[^"]*"`)

// TelemetryPreviewDisplay is the preview body as shown to people: the public
// key and the nonce (random, new for every report, no use to read) replaced
// by core.TelemetryPreviewRedacted. What is sent is unchanged.
func TelemetryPreviewDisplay(body []byte) []byte {
	return telemetryRedactedFields.ReplaceAll(body, []byte(`${1}"`+core.TelemetryPreviewRedacted+`"`))
}

// --- sending ----------------------------------------------------------

// postTelemetry POSTs a signed body to the receiver and returns the HTTP
// status; an error only when no answer came.
func postTelemetry(path string, body []byte, signature TelemetrySignature) (status int, answer string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), core.TelemetryTimeout)
	defer cancel()
	if err := telemetryRequestAllowed(TelemetryEndpoint()); err != nil {
		return 0, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, TelemetryEndpoint()+path, bytes.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(core.TelemetrySignatureHeader, signature.Value)
	req.Header.Set(core.TelemetrySignatureAlgHeader, signature.Alg)
	resp, err := core.NetClient().Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, core.TelemetryMaxAnswerBytes))
	return resp.StatusCode, strings.TrimSpace(string(b)), nil
}

// TelemetrySendResult says what SendTelemetry did.
type TelemetrySendResult int

const (
	TelemetrySkipped   TelemetrySendResult = iota // nothing sent: off, air-gapped, no endpoint, dry run or not due
	TelemetryDelivered                            // the receiver accepted it, or already had today's report
	TelemetryDeferred                             // the receiver does not answer or is limited (429, 503): not sent, tried again at the next run
)

// telemetrySkipReason says why nothing may be sent now, "" if it may.
func telemetrySkipReason() string {
	switch {
	case core.Airgapped():
		return "this installation is air-gapped"
	case TelemetryEndpoint() == "":
		return "no telemetry endpoint is configured in this build"
	case core.DryRun():
		return "dry run"
	}
	return ""
}

// TelemetryDue reports whether this month's report has not gone out.
func TelemetryDue() bool {
	return core.Conf.GetString(telemetryKey("last_sent")) != telemetryMonth()
}

// SendTelemetry sends the monthly report if telemetry is on, may be sent and
// this month's report has not gone out. Without an instance there is nothing
// to report yet. force skips these last two checks.
// 200 (also the answer when the receiver already has today's report) counts
// as delivered and sets last_sent; 429 and 503 (the receiver is limited)
// keep last_sent without counting a failure, so the next daily run tries
// again; anything else counts a failure, keeps last_sent and returns an
// error. A failed write of the new state is only logged: the
// next run retries.
func SendTelemetry(force bool) (TelemetrySendResult, error) {
	return sendTelemetry(force, telemetryRecord)
}

// sendTelemetry is SendTelemetry with record run for each change of the
// telemetry state it ends with (telemetryRecord applies it at once).
func sendTelemetry(force bool, record func(change func() error)) (TelemetrySendResult, error) {
	if !TelemetryEnabled() {
		core.LogDebug("Telemetry is off; nothing to send.")
		return TelemetrySkipped, nil
	}
	if reason := telemetrySkipReason(); reason != "" {
		core.LogDecision("", "telemetry").Str("choice", "skip").Str("reason", reason).Msgf("Telemetry not sent: %s.", reason)
		return TelemetrySkipped, nil
	}
	if !force && len(core.AllInstances()) == 0 {
		core.LogDecision("", "telemetry").Str("choice", "skip").Str("reason", "no instance").Msg("Telemetry not sent: there is no instance to report about yet.")
		return TelemetrySkipped, nil
	}
	if !force && !TelemetryDue() {
		core.LogDebug("Telemetry for %s has been sent already.", telemetryMonth())
		return TelemetrySkipped, nil
	}
	if !telemetryReceiverAnswers(TelemetryEndpoint()) {
		core.LogDecision("", "telemetry").Str("choice", "defer").Str("reason", "receiver unavailable").Msg("Telemetry not sent: the receiver does not answer yet; the next daily run tries again.")
		return TelemetryDeferred, nil
	}
	priv, err := telemetryPrivateKey()
	if err != nil {
		return TelemetrySkipped, err
	}
	body, signature, err := buildTelemetryReport(priv)
	if err != nil {
		return TelemetrySkipped, err
	}
	core.LogDebug("Sending the telemetry report, signed with %s.", signature.Alg)
	status, answer, err := postTelemetry(core.TelemetryReportPath, body, signature)
	switch {
	case err == nil && (status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable):
		core.LogDecision("", "telemetry").Str("choice", "defer").Int("status", status).Msg("The telemetry receiver asked to try later; the report is sent again at the next daily run.")
		return TelemetryDeferred, nil
	case err == nil && status == http.StatusOK:
		record(func() error {
			if err := telemetrySetter("failures", 0); err != nil {
				return err
			}
			return telemetrySetter("last_sent", telemetryMonth())
		})
		core.LogInfo("Telemetry report delivered (%d).", status)
		return TelemetryDelivered, nil
	case err == nil:
		err = core.ToError("the receiver answered %d %s", status, answer)
	}
	core.LogWarn(err, "Telemetry report not delivered; it is tried again at the next run.")
	record(func() error {
		return telemetrySetter("failures", core.Conf.GetInt(telemetryKey("failures"))+1)
	})
	return TelemetrySkipped, err
}

// telemetryRecord runs a state change whose persisting may fail without
// harm (the dashboard holds the configuration): it is logged and the next run
// retries.
func telemetryRecord(change func() error) {
	if err := change(); err != nil {
		if errors.Is(err, core.ErrConfigLocked) || errors.Is(err, core.ErrNoLock) {
			core.LogDebug("Telemetry state not saved: %v", err)
		} else {
			core.LogWarn(err, "Could not save the telemetry state.")
		}
	}
}

// --- consent ----------------------------------------------------------

// EnableTelemetry records consent: makes sure the installation has its key
// (CheckInstallation), turns telemetry on, notes the version that was asked about and installs the daily
// job. An air-gapped installation refuses. If only the job can't be
// installed, consent stays recorded and the error says so.
func EnableTelemetry() error {
	if core.Airgapped() {
		return core.ToError("this installation is air-gapped (cli_state.airgap): it never sends telemetry")
	}
	if _, err := telemetryPrivateKey(); err != nil {
		if _, err := CheckInstallation(InstallationAtStart); err != nil {
			return err
		}
		if _, err := telemetryPrivateKey(); err != nil {
			return err
		}
	}
	core.Conf.Set(telemetryKey("enabled"), true)
	core.Conf.Set(telemetryKey("asked_version"), core.VersionCLI)
	core.Conf.Set(telemetryKey("failures"), 0)
	if err := persistTelemetry(); err != nil {
		return err
	}
	if err := SetTelemetrySchedule(true); err != nil {
		return core.ToError("telemetry is enabled, but its daily job could not be installed: %w", err)
	}
	return nil
}

// DisableTelemetry withdraws consent: it sends the withdrawal notice (when
// sending is allowed; a failed notice is logged and never blocks), turns
// telemetry off and removes the daily job. It reports whether the notice was
// delivered. The key stays, so a later enable is the same install.
func DisableTelemetry() (noticeDelivered bool, err error) {
	if TelemetryEnabled() {
		noticeDelivered = sendTelemetryWithdrawal()
	}
	if err = telemetrySetter("enabled", false); err != nil {
		return noticeDelivered, err
	}
	if errSched := SetTelemetrySchedule(false); errSched != nil {
		core.LogWarn(errSched, "Could not remove the daily telemetry job.")
	}
	return noticeDelivered, nil
}

func sendTelemetryWithdrawal() bool {
	reason := telemetrySkipReason()
	if reason == "" && !telemetryReceiverAnswers(TelemetryEndpoint()) {
		reason = "the receiver does not answer"
	}
	if reason != "" {
		core.LogDebug("Telemetry withdrawal notice not sent: %s.", reason)
		return false
	}
	priv, err := telemetryPrivateKey()
	if err != nil {
		core.LogWarn(err, "Telemetry withdrawal notice not sent.")
		return false
	}
	id, pub, version, goos, goarch, at, nonce, err := telemetryEnvelope(priv)
	if err == nil {
		var body []byte
		var signature TelemetrySignature
		body, signature, err = signTelemetry(telemetryWithdrawal{
			InstallID: id, PublicKey: pub, ChemOrcVersion: version, OS: goos, Arch: goarch,
			ReportedAt: at, Nonce: nonce, Event: "withdrawn",
		}, priv)
		if err == nil {
			var status int
			var answer string
			if status, answer, err = postTelemetry(core.TelemetryWithdrawPath, body, signature); err == nil && status != http.StatusOK {
				err = core.ToError("the receiver answered %d %s", status, answer)
			}
		}
	}
	if err != nil {
		core.LogWarn(err, "Telemetry withdrawal notice not delivered; telemetry is turned off all the same.")
		return false
	}
	return true
}

// TelemetryExplained says what the monthly report holds, before anything is
// asked.
var TelemetryExplained = core.ToSprintf("%s can report, once a month, how many instances you run, their ELN versions, each instance's address, "+
	"how many users each has and how many were active in the last %d months. No instance names, computer names, user names or e-mail addresses are sent.", core.NameCLI, core.ActiveUserMonths)

// TelemetryConsentDue reports whether the user should be asked: telemetry is
// off, the installation isn't air-gapped, and they were never asked or
// chemOrc is newer than when they were. The caller adds what only it knows
// (quiet mode, a terminal, the configuration lock). No receiver that
// answers, no question: asking for consent to send to nowhere would only
// confuse users. The receiver is asked last, only when the question is due.
func TelemetryConsentDue() bool {
	if TelemetryEnabled() || core.Airgapped() || TelemetryEndpoint() == "" {
		return false
	}
	return askedBefore(core.Conf.GetString(telemetryKey("asked_version"))) && TelemetryUnavailable() == ""
}

// askedBefore reports whether a question last asked at version asked is due
// again: never asked, or chemOrc is newer now.
func askedBefore(asked string) bool {
	if asked == "" {
		return true
	}
	current, errC := vercompare.NewVersion(core.VersionCLI)
	before, errA := vercompare.NewVersion(asked)
	return errC == nil && errA == nil && current.GreaterThan(before)
}

// RecordTelemetryAsked notes that the user was asked at this version.
func RecordTelemetryAsked() error {
	return telemetrySetter("asked_version", core.VersionCLI)
}

// ConfigWritable reports whether this process may write chem_orc.yml now: it
// holds the configuration lock, or nobody else does (the dashboard doesn't).
func ConfigWritable() bool {
	if core.HoldsConfigLock() {
		return true
	}
	lock, err := core.AcquireGUILock()
	if err != nil {
		return false
	}
	lock.Unlock()
	return true
}

// TelemetryFailureNoticeDue reports whether sends failed TelemetryFailureNotice
// times in a row; TelemetryFailureNoticeShown then starts the count again, so
// the line is said once and not at every command.
func TelemetryFailureNoticeDue() bool {
	return TelemetryEnabled() && core.Conf.GetInt(telemetryKey("failures")) >= core.TelemetryFailureNotice
}

func TelemetryFailureNoticeShown() {
	telemetryRecord(func() error { return telemetrySetter("failures", 0) })
}

// --- status -----------------------------------------------------------

// TelemetryState is what `system telemetry status` and the dashboard show.
type TelemetryState struct {
	Enabled           bool   `json:"enabled"`
	Airgapped         bool   `json:"airgapped"`
	EndpointSet       bool   `json:"endpointSet"`
	InstallID         string `json:"installId"`
	LastSent          string `json:"lastSent"`
	Failures          int    `json:"failures"`
	AskedVersion      string `json:"askedVersion"`
	ScheduleSupported bool   `json:"scheduleSupported"`
	ScheduleInstalled bool   `json:"scheduleInstalled"`
	KeyAlg            string `json:"keyAlg"`      // the installation key's signature algorithm, "" without a key
	TestInstall       bool   `json:"testInstall"` // reports are marked as a test installation's
	// ReceiverSilent: telemetry is on, but the receiver doesn't answer its
	// health check, so reports wait (asked only while telemetry is on).
	ReceiverSilent bool `json:"receiverSilent"`
}

// GetTelemetryState reads the state; it never sends and never runs a container.
func GetTelemetryState() TelemetryState {
	key := core.CurrentInstallationKey()
	if key.ID() == "" {
		key.Alg = ""
	}
	st := TelemetryState{
		KeyAlg:            key.Alg,
		Enabled:           TelemetryEnabled(),
		Airgapped:         core.Airgapped(),
		EndpointSet:       TelemetryEndpoint() != "",
		InstallID:         TelemetryInstallID(),
		LastSent:          core.Conf.GetString(telemetryKey("last_sent")),
		Failures:          core.Conf.GetInt(telemetryKey("failures")),
		AskedVersion:      core.Conf.GetString(telemetryKey("asked_version")),
		TestInstall:       TelemetryTestInstall(),
		ScheduleSupported: core.Sched.Supported(),
	}
	if st.ScheduleSupported {
		st.ScheduleInstalled, _ = TelemetryScheduleInstalled()
	}
	st.ReceiverSilent = st.Enabled && !st.Airgapped && st.EndpointSet && !telemetryReceiverAnswers(TelemetryEndpoint())
	return st
}

// --- Windows: no cron, so the first command of a month sends ------------

var (
	telemetryGOOS = runtime.GOOS
	telemetryBG   sync.WaitGroup
	// telemetryBGChanges are the state changes a background send ended
	// with: it must not write chem_orc.yml beside the command that runs
	// meanwhile, so WaitTelemetryBackground applies them once it ended.
	telemetryBGMu      sync.Mutex
	telemetryBGChanges []func() error
)

func deferTelemetryChange(change func() error) {
	telemetryBGMu.Lock()
	defer telemetryBGMu.Unlock()
	telemetryBGChanges = append(telemetryBGChanges, change)
}

// applyDeferredTelemetryChanges records what a background send ended with.
func applyDeferredTelemetryChanges() {
	telemetryBGMu.Lock()
	changes := telemetryBGChanges
	telemetryBGChanges = nil
	telemetryBGMu.Unlock()
	for _, change := range changes {
		telemetryRecord(change)
	}
}

// StartTelemetryBackgroundSend, on a platform without cron (Windows), sends
// the monthly report in the background when telemetry is on and this month's
// is due. It returns at once and never fails the command; WaitTelemetryBackground
// gives it a short while at exit, and then saves what the send
// changed in the telemetry state.
func StartTelemetryBackgroundSend() {
	if telemetryGOOS != "windows" || !TelemetryEnabled() || !TelemetryDue() || telemetrySkipReason() != "" {
		return
	}
	telemetryBG.Go(func() {
		defer func() { _ = recover() }() // a failed send must never fail the command
		_, _ = sendTelemetry(false, deferTelemetryChange)
	})
}

// WaitTelemetryBackground waits up to d for a background send to end.
func WaitTelemetryBackground(d time.Duration) {
	done := make(chan struct{})
	go func() { telemetryBG.Wait(); close(done) }()
	select {
	case <-done:
		applyDeferredTelemetryChanges()
	case <-time.After(d):
		core.LogDebug("The background telemetry send was still running at exit; it is tried again next time.")
	}
}
