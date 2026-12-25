package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// UserExists checks if a Chemotion user with the specified email exists. A
// failed lookup is an error: "not found" must never be guessed from it.
func UserExists(givenName, email string) (exists bool, err error) {
	payload, errPayload := json.Marshal(map[string]string{"email": email})
	if errPayload != nil {
		return false, errPayload
	}
	rubyScript := "require 'json'; data = JSON.parse(STDIN.read); user = User.find_by(email: data['email']); puts user ? user.email : 'nil'"
	output, err := compose.RunRailsCommand(givenName, core.PrimaryService, rubyScript, payload)
	if err != nil {
		return false, err
	}
	if output == "nil" {
		return false, nil
	}
	if strings.Contains(output, email) {
		return true, nil
	}
	return false, &core.OpError{Op: "rails user lookup", OpID: core.CurrentOpID(), Instance: givenName, Output: core.RedactSecrets(core.OutputExcerpt([]byte(output))), Err: core.ToError("output not understood")}
}

// CreateUser registers a new user account in Chemotion.
func CreateUser(givenName, email, firstname, lastname, typeOfUser, abbreviation, password string) (err error) {
	done := core.ActionStart("user new", givenName)
	defer func() { done(err, recover()) }()
	payloadMap := map[string]string{
		"email":             email,
		"password":          password,
		"first_name":        firstname,
		"last_name":         lastname,
		"type":              typeOfUser,
		"name_abbreviation": abbreviation,
	}
	payload, errPayload := json.Marshal(payloadMap)
	if errPayload != nil {
		return errPayload
	}
	rubyScript := "require 'json'; data = JSON.parse(STDIN.read); user = User.new(data); puts user.save ? 'true' : 'ERROR: ' + user.errors.full_messages.join(', ')"
	outputStr, errCmd := compose.RunRailsCommand(givenName, core.PrimaryService, rubyScript, payload)
	if errCmd != nil {
		return errCmd
	}
	output := strings.SplitSeq(outputStr, "\n")
	var msg string
	for line := range output {
		if strings.Contains(line, "ERROR") || strings.Contains(line, "exception") {
			err = core.ToError("user creation failed: %s", line)
		}
		if line == "true" && err == nil {
			msg = "User created successfully."
		}
	}
	if err == nil && msg == "" {
		err = core.ToError("the ELN did not confirm that the user was created: %s", core.OutputExcerpt([]byte(outputStr)))
	}
	if err == nil {
		core.LogInfo("%s", msg)
	} else {
		core.LogWarn(err, "Failed to create the user")
	}
	return
}

// userFinderScript is put in front of every script that acts on an existing
// user. It reads {"user": key, ...} from stdin; key is an email address (it
// has an "@") or an abbreviation. An email is matched as given, else in lower
// case (the ELN stores it so); an abbreviation as given, else regardless of
// case. Only people and admins count: groups are not users to manage here.
// When not exactly one user matches, it prints {"found": [...]} and ends;
// otherwise `user` is the one found and the script goes on. The key is never
// part of the script text.
const userFinderScript = "require 'json'; data = JSON.parse(STDIN.read); key = data['user'].to_s.strip; " +
	"people = User.where(type: %w[Person Admin]); " +
	"found = if key.include?('@'); " +
	"people.where(email: key).to_a.presence || people.where(email: key.downcase).to_a; " +
	"else; " +
	"people.where(name_abbreviation: key).to_a.presence || people.where('LOWER(name_abbreviation) = ?', key.downcase).to_a; " +
	"end; " +
	"shown = ->(list) { list.map { |u| { id: u.id, email: u.email, abbr: u.name_abbreviation, name: [u.first_name, u.last_name].join(' ') } } }; " +
	"unless found.size == 1; puts({ found: shown.(found) }.to_json); exit; end; " +
	"user = found.first; "

// UserRef names one user of an instance.
type UserRef struct {
	ID           int    `json:"id"`
	Email        string `json:"email"`
	Abbreviation string `json:"abbr"`
	Name         string `json:"name"`
}

// String shows who the user is: name, email address and abbreviation.
func (u UserRef) String() string {
	s := strings.TrimSpace(u.Name + " <" + u.Email + ">")
	if u.Abbreviation != "" {
		s += " (" + u.Abbreviation + ")"
	}
	return s
}

// WithoutEmails is err for the log: the same text with every e-mail address
// replaced, for the error itself goes on to the user, who gave the address.
func WithoutEmails(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(core.WithoutEmails(err.Error()))
}

// logName names the user for the log: never the name or the e-mail address.
func (u UserRef) logName() string {
	if u.Abbreviation != "" {
		return u.Abbreviation
	}
	return core.ToSprintf("with the id %d", u.ID)
}

// ErrUserNotFound is what a lookup that matched no user wraps.
var ErrUserNotFound = errors.New("no such user")

// UserNotFoundError says which key matched no user of which instance.
type UserNotFoundError struct{ Key, Instance string }

func (e *UserNotFoundError) Error() string {
	return fmt.Sprintf("no user with the email address or abbreviation %q was found in instance %s", e.Key, e.Instance)
}

// Is makes errors.Is(err, ErrUserNotFound) true.
func (e *UserNotFoundError) Is(target error) bool { return target == ErrUserNotFound }

// AmbiguousUserError is a key that matches several users; nothing is done
// then, and the matches are listed.
type AmbiguousUserError struct {
	Key     string
	Matches []UserRef
}

func (e *AmbiguousUserError) Error() string {
	list := make([]string, len(e.Matches))
	for i, m := range e.Matches {
		list[i] = m.String()
	}
	return fmt.Sprintf("%q matches several users: %s; use the email address of one of them", e.Key, strings.Join(list, "; "))
}

// UserKeyValidate accepts what names an existing user: an email address or
// an abbreviation.
func UserKeyValidate(input string) error {
	input = strings.TrimSpace(input)
	if strings.Contains(input, "@") {
		// what the ELN has: looser than for a new user (an apostrophe, a
		// name that is not ASCII); it goes to the ELN on standard input
		local, domain, _ := strings.Cut(input, "@")
		if local == "" || !strings.Contains(domain, ".") || strings.ContainsFunc(input, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			return core.ToError("please input a valid email address")
		}
		return nil
	}
	return core.NameValidate(input)
}

// userReply is the one JSON line a script that starts with userFinderScript
// prints.
type userReply struct {
	Found   []UserRef         `json:"found"`
	Result  string            `json:"result"`
	Details map[string]string `json:"details"`
}

// runUserScript finds the user the key names and runs body for it (body sees
// `user` and ends with a puts of {found:, result:, details:}). It returns
// ErrUserNotFound or an *AmbiguousUserError when the key does not name
// exactly one user. extra goes to the script by stdin with the key.
func runUserScript(givenName, key string, extra map[string]any, body string) (userReply, error) {
	input := map[string]any{"user": key}
	maps.Copy(input, extra)
	payload, err := json.Marshal(input)
	if err != nil {
		return userReply{}, err
	}
	output, err := compose.RunRailsCommand(givenName, core.PrimaryService, userFinderScript+body, payload)
	if err != nil {
		return userReply{}, err
	}
	var reply userReply
	if err := json.Unmarshal([]byte(output), &reply); err != nil {
		return userReply{}, &core.OpError{Op: "rails user lookup", OpID: core.CurrentOpID(), Instance: givenName, Output: core.RedactSecrets(core.OutputExcerpt([]byte(output))), Err: core.ToError("output not understood")}
	}
	by := "abbreviation"
	if strings.Contains(key, "@") {
		by = "email"
	}
	core.LogDecision(givenName, "user lookup").Str("by", by).Int("matches", len(reply.Found)).Msg("Looked up a user")
	switch len(reply.Found) {
	case 1:
		return reply, nil
	case 0:
		return reply, &UserNotFoundError{Key: key, Instance: givenName}
	}
	return reply, &AmbiguousUserError{Key: key, Matches: reply.Found}
}

// ErrUserRejected is what a change the ELN's own checks refused (a taken
// e-mail address, a short password) wraps; the text is the ELN's reason.
var ErrUserRejected = errors.New("the ELN refused the change")

type userRejectedError struct{ text string }

func (e *userRejectedError) Error() string        { return e.text }
func (e *userRejectedError) Is(target error) bool { return target == ErrUserRejected }

// scriptFailure turns a result line that starts with ERROR into an error.
func scriptFailure(result string) error {
	if strings.HasPrefix(strings.TrimSpace(result), "ERROR") {
		return &userRejectedError{text: result}
	}
	if strings.Contains(result, "ERROR") || strings.Contains(result, "exception") {
		return core.ToError("%s", result)
	}
	return nil
}

// FindUser looks up the user an email address or abbreviation names.
func FindUser(givenName, key string) (UserRef, error) {
	reply, err := runUserScript(givenName, key, nil, "puts({ found: shown.([user]) }.to_json)")
	if err != nil {
		return UserRef{}, err
	}
	return reply.Found[0], nil
}

// UpdateUser changes the details of the user the key names and says whom it
// changed.
func UpdateUser(givenName, key string, updates map[string]any) (ref UserRef, err error) {
	done := core.ActionStart("user update", givenName)
	defer func() { done(WithoutEmails(err), recover()) }()
	// A new e-mail address takes effect at once, as the ELN's admin does it
	// when it reconfirms one: through the model (its checks still run), not
	// left waiting as unconfirmed.
	reply, err := runUserScript(givenName, key, map[string]any{"updates": updates},
		"user.skip_reconfirmation! if data['updates'].key?('email') && user.respond_to?(:skip_reconfirmation!); "+
			"result = user.update(data['updates']) ? 'true' : 'ERROR: ' + user.errors.full_messages.join(', '); "+
			"puts({ found: shown.([user]), result: result }.to_json)")
	if err != nil {
		core.LogWarn(WithoutEmails(err), "Failed to update the user")
		return UserRef{}, err
	}
	ref = reply.Found[0]
	if err = scriptFailure(reply.Result); err != nil {
		err = core.ToError("user detail modification failed: %w", err)
		core.LogWarn(WithoutEmails(err), "Failed to update the user %s", ref.logName())
		return ref, err
	}
	core.LogInfo("User %s updated successfully.", ref.logName())
	return ref, nil
}

// GetUserDetails reads the details of the user the key names: firstname,
// lastname, fullname, email, abbreviation and type.
func GetUserDetails(givenName, key string) (details map[string]string, err error) {
	reply, err := runUserScript(givenName, key, nil,
		"puts({ found: shown.([user]), details: { firstname: user.first_name, lastname: user.last_name, type: user.type, twofactor: user.otp_required_for_login ? 'on' : 'off' } }.to_json)")
	if err != nil {
		return nil, err
	}
	ref := reply.Found[0]
	return map[string]string{
		"firstname":    reply.Details["firstname"],
		"lastname":     reply.Details["lastname"],
		"fullname":     ref.Name,
		"email":        ref.Email,
		"abbreviation": ref.Abbreviation,
		"type":         reply.Details["type"],
		"twofactor":    reply.Details["twofactor"],
	}, nil
}

// SortedKeys lists the keys of a details map in a fixed order.
func SortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// UnlockUser unlocks the user the key names, if the account is locked, and
// says whom it looked at and whether it was locked.
func UnlockUser(givenName, key string) (ref UserRef, wasLocked bool, err error) {
	done := core.ActionStart("user unlock", givenName)
	defer func() { done(WithoutEmails(err), recover()) }()
	reply, err := runUserScript(givenName, key, nil,
		"result = 'already'; if user.locked_at; result = user.update(locked_at: nil) ? 'unlocked' : 'ERROR: ' + user.errors.full_messages.join(', '); end; "+
			"puts({ found: shown.([user]), result: result }.to_json)")
	if err != nil {
		core.LogWarn(WithoutEmails(err), "Failed to unlock the user")
		return UserRef{}, false, err
	}
	ref = reply.Found[0]
	if err = scriptFailure(reply.Result); err != nil {
		core.LogWarn(WithoutEmails(err), "Failed to unlock the user %s", ref.logName())
		return ref, false, err
	}
	if reply.Result == "unlocked" {
		core.LogInfo("User %s unlocked successfully.", ref.logName())
		return ref, true, nil
	}
	core.LogInfo("User %s is already in an unlocked state.", ref.logName())
	return ref, false, nil
}

// resetTwoFactorBody switches two-factor sign-in off for `user` as the ELN's
// own page does, through its model and the model's checks, and drops the
// secret, so that a lost phone's codes stop working even if the user turns it
// on again (the ELN reuses an existing secret when it makes a new QR code).
// A secret the ELN can't decrypt any more, since its key changed, is dropped
// by the ELN's own method first: the model could not be saved with it.
const resetTwoFactorBody = "result = 'off'; if user.otp_required_for_login; " +
	"user.send(:discard_undecryptable_otp_secret!) if user.respond_to?(:discard_undecryptable_otp_secret!, true); " +
	"result = user.update(otp_required_for_login: false, otp_secret: nil, otp_backup_codes: nil, consumed_timestep: nil) ? 'reset' : 'ERROR: ' + user.errors.full_messages.join(', '); end; " +
	"puts({ found: shown.([user]), result: result }.to_json)"

// ResetTwoFactor switches two-factor sign-in off for the user the key names
// and drops the secret and the backup codes. It says whom it looked at and
// whether the user had two-factor sign-in on. The password, API tokens and
// open sessions are not touched.
func ResetTwoFactor(givenName, key string) (ref UserRef, wasOn bool, err error) {
	done := core.ActionStart("user reset-2fa", givenName)
	defer func() { done(WithoutEmails(err), recover()) }()
	reply, err := runUserScript(givenName, key, nil, resetTwoFactorBody)
	if err != nil {
		core.LogWarn(WithoutEmails(err), "Failed to reset two-factor sign-in of the user")
		return UserRef{}, false, err
	}
	ref = reply.Found[0]
	if err = scriptFailure(reply.Result); err != nil {
		core.LogWarn(WithoutEmails(err), "Failed to reset two-factor sign-in of the user %s", ref.logName())
		return ref, false, err
	}
	wasOn = reply.Result == "reset"
	core.LogInfo("Two-factor sign-in of the user %s: it was on: %t, it is off now.", ref.logName(), wasOn)
	return ref, wasOn, nil
}

// TwoFactorResetMessage says what ResetTwoFactor did to the user.
func TwoFactorResetMessage(ref UserRef, wasOn bool) string {
	if !wasOn {
		return fmt.Sprintf("%s doesn't use two-factor sign-in; nothing to reset.", ref)
	}
	return fmt.Sprintf("Two-factor sign-in of %s is off. They sign in with their password only, and can turn it on again in their profile.", ref)
}

// DeleteUser destroys the user the key names and says whom it deleted.
func DeleteUser(givenName, key string) (ref UserRef, err error) {
	done := core.ActionStart("user delete", givenName)
	defer func() { done(WithoutEmails(err), recover()) }()
	reply, err := runUserScript(givenName, key, nil,
		"result = user.destroy ? '@deleted' : 'ERROR: ' + user.errors.full_messages.join(', '); "+
			"puts({ found: shown.([user]), result: result }.to_json)")
	if err != nil {
		core.LogWarn(WithoutEmails(err), "Failed to delete the user")
		return UserRef{}, err
	}
	ref = reply.Found[0]
	if reply.Result != "@deleted" {
		err = &core.OpError{Op: "rails user delete", OpID: core.CurrentOpID(), Instance: givenName, Output: core.RedactSecrets(core.OutputExcerpt([]byte(reply.Result))), Err: core.ToError("the ELN did not delete the user")}
		core.LogWarn(WithoutEmails(err), "Failed to delete the user %s", ref.logName())
		return ref, err
	}
	core.LogInfo("User %s deleted successfully.", ref.logName())
	return ref, nil
}
