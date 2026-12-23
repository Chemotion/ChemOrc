package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// Registering for the mailing list: on request, chemOrc sends one e-mail
// address, and nothing else, to the receiver telemetry uses
// (TelemetryEndpoint() + RegisterPath). Its operators add it to the Chemotion
// ELN mailing list and then delete it. The request is not linked to the
// installation or to telemetry: no install id, no signature, no chemOrc
// version, no other field; it works with telemetry off. chemOrc stores the
// address nowhere and never writes it to the log (docs/reference/privacy-telemetry.md).

// registration is the whole body of POST RegisterPath.
type registration struct {
	Email string `json:"email"`
}

// The state of the mailing-list question, beside telemetry's: the chemOrc
// version it was last asked at, and whether an address was delivered. Until
// one was, the question comes back after every chemOrc upgrade; the address
// itself is never kept.
const (
	registerAskedVersionName = "register_asked_version"
	registeredName           = "registered"
)

// RegisterExplained says what registering does, before anything is asked.
const RegisterExplained = "You can register an e-mail address for the Chemotion ELN mailing list. " +
	"Only the address is sent, to the chemOrc developers, who add it to the list and do not store it anywhere else. " +
	"It is not linked to this installation or to telemetry. You unsubscribe through the list itself."

// RegisterEmailValidate accepts what looks like an e-mail address; nothing is
// looked up.
func RegisterEmailValidate(email string) error {
	if len(email) > core.RegisterEmailMaxLength {
		return core.ToError("an e-mail address has at most %d characters", core.RegisterEmailMaxLength)
	}
	return core.EmailValidate(email)
}

// RegisterUnavailable says why no registration can be sent from here now,
// "" if it can (TelemetryUnavailable: the same receiver).
func RegisterUnavailable() string { return TelemetryUnavailable() }

// RegisterAvailable reports whether a registration can be sent from this
// installation (not air-gapped, a receiver address set).
func RegisterAvailable() bool { return RegisterUnavailable() == "" }

// Registered reports whether an address was delivered from this
// installation (the address itself is not kept).
func Registered() bool { return core.Conf.GetBool(telemetryKey(registeredName)) }

// RegisterOfferDue reports whether the mailing-list question is to be asked:
// no address was delivered yet, a registration could be sent, and it was
// never asked or chemOrc is newer than when it was. The caller adds what only
// it knows (quiet mode, a terminal, a dry run, the configuration lock).
func RegisterOfferDue() bool {
	if Registered() || !askedBefore(core.Conf.GetString(telemetryKey(registerAskedVersionName))) {
		return false
	}
	return RegisterAvailable()
}

// RecordRegisterAsked notes that the question was asked at this version,
// whatever the answer.
func RecordRegisterAsked() error {
	return telemetrySetter(registerAskedVersionName, core.VersionCLI)
}

// RegisterResult says what RegisterForMailingList did.
type RegisterResult int

const (
	RegisterSent    RegisterResult = iota // the receiver accepted the address
	RegisterDryRun                        // a dry run: nothing was sent
	RegisterNotSent                       // it could not be sent; the error says why
)

// RegisterForMailingList sends email, alone, to the receiver. An address that
// doesn't look like one, an air-gapped installation and a build without a
// receiver address are errors with RegisterNotSent; so is a failed request,
// after which the question comes back with the next chemOrc upgrade. A
// delivered address is recorded as delivered (not the address). A dry run
// sends nothing. The address is never logged.
func RegisterForMailingList(email string) (RegisterResult, error) {
	email = strings.TrimSpace(email)
	if err := RegisterEmailValidate(email); err != nil {
		return RegisterNotSent, err
	}
	if reason := RegisterUnavailable(); reason != "" {
		core.LogDecision("", "mailing list registration").Str("choice", "skip").Str("reason", reason).Msgf("Mailing-list registration not sent: %s.", reason)
		return RegisterNotSent, core.ToError("%s: nothing can be sent", reason)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would send an e-mail address for the mailing list; nothing is sent.")
		return RegisterDryRun, nil
	}
	body, err := json.Marshal(registration{Email: email})
	if err != nil {
		return RegisterNotSent, err
	}
	core.LogDecision("", "mailing list registration").Str("choice", "send").Msg("Sending an e-mail address for the mailing list (the address is not logged).")
	if err := postRegistration(body, email); err != nil {
		core.LogWarn(err, "Mailing-list registration not delivered.")
		return RegisterNotSent, err
	}
	core.LogInfo("Mailing-list registration delivered.")
	if err := telemetrySetter(registeredName, true); err != nil {
		core.LogWarn(err, "Could not note that the mailing-list registration was delivered; chemOrc may ask again after an upgrade.")
	}
	return RegisterSent, nil
}

// postRegistration POSTs body to the receiver; an error unless it answered
// 200. An answer that repeats the address has it redacted.
func postRegistration(body []byte, email string) error {
	ctx, cancel := context.WithTimeout(context.Background(), core.RegisterTimeout)
	defer cancel()
	if err := telemetryRequestAllowed(TelemetryEndpoint()); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, TelemetryEndpoint()+core.RegisterPath, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := core.NetClient().Do(req) // proxy settings and connect limits; RegisterTimeout bounds the whole request
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, core.TelemetryMaxAnswerBytes))
	if resp.StatusCode != http.StatusOK {
		return core.ToError("the receiver answered %d %s", resp.StatusCode, strings.ReplaceAll(strings.TrimSpace(string(answer)), email, core.Redacted))
	}
	return nil
}
