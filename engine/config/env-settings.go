package config

import (
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// The catalogue of the ELN's settings in .env: what each does in plain words,
// and which values the ELN understands. The dashboard's form and the questions
// of `instance settings config set .env` are built from it. It describes the
// ELN's own code (not its .env.production.example, which leaves settings out
// and lists some that do nothing); tools/envsettings compares the two for a
// new ELN release.

// Kinds of a setting: how it is asked for.
const (
	EnvSwitch = "switch" // on or off
	EnvChoice = "choice" // one of Choices
	EnvNumber = "number" // a whole number from Min to Max
	EnvText   = "text"
	EnvSecret = "secret" // text that is never shown
)

// EnvOption is one value of a choice.
type EnvOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// EnvSetting describes one variable of .env.
type EnvSetting struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Help  string `json:"help"`
	Kind  string `json:"kind"`
	// Choices are the values of a choice; On and Off what a switch writes.
	Choices []EnvOption `json:"choices,omitempty"`
	On      string      `json:"on"`
	Off     string      `json:"off"`
	// isOn tells how the ELN reads a switch; set is false for a variable
	// the file doesn't set.
	isOn func(value string, set bool) bool
	// Min, Max and Unit are a number's; Default is the number the ELN uses
	// when the variable is not set. An empty number is written as the
	// default: some the ELN can't start with when they are empty.
	Min     int    `json:"min,omitempty"`
	Max     int    `json:"max,omitempty"`
	Unit    string `json:"unit,omitempty"`
	Default string `json:"default,omitempty"`
	// Example shows what a text looks like; check finds what is wrong with one.
	Example string `json:"example,omitempty"`
	check   func(value string) string
}

// EnvGroup is a group of settings, as one page of the form.
type EnvGroup struct {
	Name     string       `json:"name"`
	Title    string       `json:"title"`
	Help     string       `json:"help"`
	TestMail bool         `json:"testMail,omitempty"` // the group a test e-mail can be sent from
	Settings []EnvSetting `json:"settings"`
}

// EnvSettingValue is a setting with what the instance's .env has for it.
type EnvSettingValue struct {
	EnvSetting
	// Set: the file sets the variable. Value is its text; never a secret's
	// (HasValue says that there is one). Enabled is a switch's position.
	Set      bool   `json:"set"`
	Value    string `json:"value"`
	HasValue bool   `json:"hasValue"`
	Enabled  bool   `json:"enabled"`
	// Problem: the ELN does not understand the value there now. It stays as
	// it is until it is changed.
	Problem string `json:"problem,omitempty"`
}

// EnvGroupValues is a group with its settings' values.
type EnvGroupValues struct {
	Name     string            `json:"name"`
	Title    string            `json:"title"`
	Help     string            `json:"help"`
	TestMail bool              `json:"testMail,omitempty"`
	Settings []EnvSettingValue `json:"settings"`
}

// EnvNote is something to know about a variable of the file that the form
// doesn't set, or about settings that don't go together.
type EnvNote struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// EnvSettings is what the form shows for an instance.
type EnvSettings struct {
	Groups []EnvGroupValues `json:"groups"`
	// Managed are the variables chemOrc sets itself for the containers; a
	// value in .env has no effect.
	Managed []EnvNote `json:"managed"`
	// Warnings are settings that don't go together or do nothing.
	Warnings []EnvNote `json:"warnings"`
}

var (
	onlyTrue  = func(value string, _ bool) bool { return value == "true" }
	notFalse  = func(value string, set bool) bool { return !set || value == "true" }
	scheduled = []EnvOption{
		{"", "Once a week, at the weekend"},
		{"0 2 * * *", "Every night at 2:00"},
		{"0 2 * * 6", "Every Saturday at 2:00"},
		{"0 2 1 * *", "On the first day of the month at 2:00"},
		{"disabled", "Never"},
	}
)

// Names of the variables chemOrc itself looks at.
const (
	EnvMailAddress  = "SMTP_ADDRESS"
	EnvMailPassword = "SMTP_PASSWORD"
	EnvMailOff      = "DISABLE_MAIL_DELIVERY"
	EnvMailSender   = "DEVISE_SENDER"
	EnvMailPort     = "SMTP_PORT"
	EnvMailUser     = "SMTP_USERNAME"
	EnvMailTLS      = "SMTP_TLS"
	envConfirm      = "DEVISE_ALLOW_UNCONFIRMED"
	envNoSignUp     = "DEVISE_DISABLED_SIGN_UP"
)

// EnvCatalogue are the settings, in the order they are shown.
var EnvCatalogue = []EnvGroup{
	{Name: "accounts", Title: "Accounts and sign-up", Help: "Who can get an account in the ELN.", Settings: []EnvSetting{
		{Name: envNoSignUp, Title: "People can create an account themselves", Kind: EnvSwitch, On: "", Off: "true",
			isOn: func(v string, _ bool) bool { return v != "true" },
			Help: "On: the sign-in page has a link to register. Off: only an administrator creates accounts."},
		{Name: "DEVISE_NEW_ACCOUNT_INACTIVE", Title: "An administrator has to activate new accounts", Kind: EnvSwitch, On: "true", Off: "false", isOn: onlyTrue,
			Help: "On: somebody who registers can sign in only after an administrator has activated the account."},
		{Name: envConfirm, Title: "People have to confirm their e-mail address", Kind: EnvChoice,
			Help:    "The ELN sends a link to the address. This needs working e-mail; without it, people are locked out.",
			Choices: []EnvOption{{"", "No"}, {"0", "Before they first sign in"}, {"1", "Within 1 day"}, {"3", "Within 3 days"}, {"7", "Within 7 days"}, {"14", "Within 14 days"}, {"30", "Within 30 days"}},
			check:   wholeNumber(0, 3650)},
	}},
	{Name: "mail", Title: "E-mail", Help: "The mail server the ELN sends its e-mails through: confirmations, forgotten passwords, notifications. Your IT department knows these values.", TestMail: true, Settings: []EnvSetting{
		{Name: EnvMailOff, Title: "Send e-mails", Kind: EnvSwitch, On: "", Off: "true", isOn: func(v string, _ bool) bool { return strings.TrimSpace(v) == "" },
			Help: "Off: the ELN sends nothing, whatever is set below. It also sends nothing while no mail server is set."},
		{Name: EnvMailAddress, Title: "Mail server", Kind: EnvText, Example: "smtp.example.org", check: hostName, Help: "The name of the server that sends e-mails (SMTP), without a port."},
		{Name: EnvMailPort, Title: "Port", Kind: EnvNumber, Min: 1, Max: 65535, Default: "25", check: mailPort, Help: "Usually 587, or 25 inside an organisation. The ELN can't use port 465."},
		{Name: EnvMailSender, Title: "Sender's address", Kind: EnvText, Example: "eln@example.org", check: mailAddress, Help: "The address the e-mails come from. Many servers only accept one that belongs to the user name below."},
		{Name: EnvMailUser, Title: "User name", Kind: EnvText, Help: "Leave it empty when the server needs no sign-in."},
		{Name: EnvMailPassword, Title: "Password", Kind: EnvSecret, Help: "The password of that user."},
		{Name: "SMTP_AUTH", Title: "How the ELN signs in", Kind: EnvChoice, Choices: []EnvOption{{"", "The usual way (plain)"}, {"plain", "Plain"}, {"login", "Login"}, {"cram_md5", "CRAM-MD5"}},
			Help: "Change it only when your mail server asks for it."},
		{Name: EnvMailTLS, Title: "Encrypt the connection", Kind: EnvSwitch, On: "true", Off: "false",
			isOn: func(v string, _ bool) bool { return v == "" || strings.Contains(v, "true") },
			Help: "On: the connection is encrypted when the server offers it (STARTTLS). Keep this on."},
		{Name: "SMTP_SSL_MODE", Title: "Check the server's certificate", Kind: EnvChoice, Choices: []EnvOption{{"", "Yes"}, {"peer", "Yes (peer)"}, {"none", "No"}},
			Help: "\"No\" is for a server inside your organisation whose certificate the ELN doesn't know. Anybody in between could then read the password."},
		{Name: "SMTP_DOMAIN", Title: "Name the ELN gives to the server", Kind: EnvText, Example: "eln.example.org", check: hostName, Help: "Empty: the host name of the ELN's address. Some servers expect a certain name (HELO)."},
		{Name: "SMTP_OPEN_TIMEOUT", Title: "Wait for the connection", Kind: EnvNumber, Min: 1, Max: 600, Default: "10", Unit: "seconds", Help: "How long the ELN waits for the server to accept the connection."},
		{Name: "SMTP_READ_TIMEOUT", Title: "Wait for an answer", Kind: EnvNumber, Min: 1, Max: 600, Default: "30", Unit: "seconds", Help: "How long the ELN waits for each answer. Raise it when the server is slow and e-mails fail."},
	}},
	{Name: "appearance", Title: "Appearance", Help: "What users see.", Settings: []EnvSetting{
		{Name: "APPLICATION_TITLE", Title: "Title", Kind: EnvText, Example: "Chemotion", Help: "The title in the browser's tab. Empty: Chemotion."},
		{Name: "WORKSHOP_GUIDE_TITLE", Title: "Title of the workshop guide", Kind: EnvText, Example: "Workshop Guide", Help: "Only used when the ELN has a workshop guide."},
	}},
	{Name: "notifications", Title: "Notifications", Help: "The messages behind the bell in the ELN.", Settings: []EnvSetting{
		{Name: "MESSAGE_ENABLE", Title: "Look for new messages while people work", Kind: EnvSwitch, On: "true", Off: "false", isOn: notFalse, Help: "Off: people see new messages only after they load the page again."},
		{Name: "MESSAGE_AUTO_INTERNAL", Title: "Look every", Kind: EnvNumber, Min: 500, Max: 3600000, Default: "6000", Unit: "milliseconds", Help: "Raise it when many people work at once and the server is slow. 6000 is every 6 seconds."},
		{Name: "MESSAGE_IDLE_TIME", Title: "Stop looking after", Kind: EnvNumber, Min: 5, Max: 86400, Default: "12", Unit: "seconds", Help: "The ELN stops looking when somebody has done nothing for this long, and goes on when they come back."},
	}},
	{Name: "jobs", Title: "Background jobs", Help: "Work the ELN does by itself. Choose a time when few people work.", Settings: []EnvSetting{
		{Name: "CRON_CONFIG_PC_CID", Title: "Look up molecules at PubChem", Kind: EnvChoice, Choices: scheduled, Help: "Adds PubChem's number and safety data to new molecules. Needs the internet."},
		{Name: "CRON_CONFIG_REFRESH_ELEMENT_TAG", Title: "Refresh the labels of samples and reactions", Kind: EnvChoice, Choices: scheduled, Help: "Brings the labels up to date that say in which collections an entry is. It takes long in a large ELN."},
		{Name: "CRON_CONFIG_DISK_USAGE", Title: "Count the space each user needs", Kind: EnvChoice, Choices: scheduled, Help: "Updates the space shown to each user."},
	}},
	{Name: "experts", Title: "For experts", Help: "Services few ELNs use. Leave them empty if you don't know them.", Settings: []EnvSetting{
		{Name: "DATA_CITE_BASE_URI", Title: "DataCite: address", Kind: EnvText, Example: "https://api.test.datacite.org", check: webAddress, Help: "For registering DOIs of devices and research plans."},
		{Name: "DATA_CITE_PREFIX", Title: "DataCite: prefix", Kind: EnvText, Example: "10.12345", Help: "The DOI prefix of your organisation."},
		{Name: "DATA_CITE_API_USERNAME", Title: "DataCite: user name", Kind: EnvText, Help: "The repository account at DataCite."},
		{Name: "DATA_CITE_API_PASSWORD", Title: "DataCite: password", Kind: EnvSecret, Help: "The password of that account."},
		{Name: "DATA_CITE_DEVICE_PREFIX", Title: "DataCite: start of a device's DOI", Kind: EnvText, Example: "DEVICE-", Help: "Comes after the prefix."},
		{Name: "DATA_CITE_RESEARCH_PLAN_PREFIX", Title: "DataCite: start of a research plan's DOI", Kind: EnvText, Example: "RP-", Help: "Comes after the prefix."},
		{Name: "DATA_CITE_DEVICE_PUBLISHER", Title: "DataCite: publisher of devices", Kind: EnvText, Example: "Example University", Help: "Named as the publisher in the DOI's data."},
		{Name: "DATA_CITE_DEVICE_CREATOR", Title: "DataCite: creator of devices", Kind: EnvText, Example: "Example University", Help: "Named as the creator in the DOI's data."},
		{Name: "SENTRY_BACKEND_DSN", Title: "Sentry: address", Kind: EnvText, Example: "https://key@sentry.example.org/1", check: webAddress, Help: "The ELN's errors are sent there, for a Sentry server of your own. Error reports can hold your users' data."},
		{Name: "SENTRY_BACKEND_SAMPLE_RATE", Title: "Sentry: share of requests measured", Kind: EnvText, Example: "0.1", check: share, Help: "From 0 (none) to 1 (all)."},
		{Name: "NMRDB_URL_1H", Title: "Simulated 1H NMR spectra: address", Kind: EnvText, check: webAddress, Help: "The service that simulates them. Structures are sent there. Empty: no simulation."},
		{Name: "NMRDB_URL_13C", Title: "Simulated 13C NMR spectra: address", Kind: EnvText, check: webAddress, Help: "The service that simulates them. Structures are sent there. Empty: no simulation."},
		{Name: "OPENBABEL_SVG_TIMEOUT_SECONDS", Title: "Give up drawing a structure after", Kind: EnvNumber, Min: 1, Max: 600, Default: "5", Unit: "seconds", Help: "Another program then draws it. Raise it only when pictures of large structures are missing."},
		{Name: "OPENBABEL_CANONICAL_SMILES_TIMEOUT_SECONDS", Title: "Give up the SMILES of a structure after", Kind: EnvNumber, Min: 1, Max: 600, Default: "20", Unit: "seconds", Help: "Matters for metal clusters, whose SMILES can take very long."},
		{Name: "NOVNC_SECRET", Title: "Secret shared with the noVNC server", Kind: EnvSecret, Help: "For devices that are operated through the ELN. The noVNC server has the same one."},
	}},
}

// envManaged are the variables chemOrc sets for the containers, which win
// over .env.
var envManaged = []EnvNote{
	{"PUBLIC_URL", "The ELN's address. Change it with the instance's address."},
	{"SECRET_KEY_BASE", "Made by chemOrc for each instance."},
	{"OTP_SECRET_KEY", "Made by chemOrc for each instance. It opens the users' two-factor sign-ins."},
}

// envNoEffect are variables people find in older guides and examples.
var envNoEffect = []EnvNote{
	{"SMTP_HOST", "does nothing in this ELN. The mail server is set with " + EnvMailAddress + "."},
	{"CRON_CONFIG_PC_LCSS", "does nothing any more. The job is part of the one set with CRON_CONFIG_PC_CID."},
	{"SENTRY_FRONTEND_DSN", "has no effect here: the ELN's image was built without it."},
	{"SENTRY_FRONTEND_SAMPLE_RATE", "has no effect here: the ELN's image was built without it."},
}

// Checks of a value that is not empty; each returns what is wrong, or "".

func wholeNumber(low, high int) func(string) string {
	return func(v string) string {
		n, err := strconv.Atoi(v)
		if err != nil || n < low || n > high {
			return fmt.Sprintf("has to be a whole number from %d to %d", low, high)
		}
		return ""
	}
}

var hostNamePattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)

func hostName(v string) string {
	if strings.Contains(v, "://") || strings.ContainsAny(v, ":/") {
		return "has to be a name only, without https:// and without a port"
	}
	if !hostNamePattern.MatchString(v) {
		return "is not the name of a server"
	}
	return ""
}

func mailPort(v string) string {
	if v == "465" {
		return "can't be 465: the ELN can't use the kind of encryption that port needs. Ask for the port for STARTTLS, usually 587"
	}
	return ""
}

func mailAddress(v string) string {
	if _, err := mail.ParseAddress(v); err != nil {
		return "is not a complete e-mail address"
	}
	return ""
}

func webAddress(v string) string {
	if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
		return "has to start with http:// or https://"
	}
	return ""
}

func share(v string) string {
	if f, err := strconv.ParseFloat(v, 64); err != nil || f < 0 || f > 1 {
		return "has to be a number from 0 to 1, with a point"
	}
	return ""
}

// FindEnvSetting is the catalogue's setting called name.
func FindEnvSetting(name string) (EnvSetting, bool) {
	for _, g := range EnvCatalogue {
		for _, s := range g.Settings {
			if s.Name == name {
				return s, true
			}
		}
	}
	return EnvSetting{}, false
}

// Problem is what is wrong with a value for the setting, or "". An empty
// value is always fine.
func (s EnvSetting) Problem(value string) string {
	if value == "" {
		return ""
	}
	if strings.ContainsAny(value, "\r\n") {
		return "has to be on one line"
	}
	switch s.Kind {
	case EnvSwitch:
		if s.Name != EnvMailOff && value != s.On && value != s.Off && value != "true" && value != "false" {
			return "is neither on nor off"
		}
	case EnvChoice:
		for _, c := range s.Choices {
			if c.Value == value {
				return ""
			}
		}
		if strings.HasPrefix(s.Name, "CRON_CONFIG_") {
			return "" // a schedule of one's own
		}
		if s.check != nil {
			return s.check(value)
		}
		return "is not one of the values the ELN knows"
	case EnvNumber:
		if problem := wholeNumber(s.Min, s.Max)(value); problem != "" {
			return problem
		}
	}
	if s.check != nil {
		return s.check(value)
	}
	return ""
}

// envSettingsOf is the form for the variables of a .env file.
func envSettingsOf(values map[string]string) EnvSettings {
	out := EnvSettings{Managed: envManaged, Warnings: EnvWarnings(values)}
	for _, g := range EnvCatalogue {
		group := EnvGroupValues{Name: g.Name, Title: g.Title, Help: g.Help, TestMail: g.TestMail}
		for _, s := range g.Settings {
			value, set := values[s.Name]
			v := EnvSettingValue{EnvSetting: s, Set: set, Value: value, HasValue: value != "", Problem: s.Problem(value)}
			if s.Kind == EnvSwitch {
				v.Enabled = s.isOn(value, set)
			}
			if s.Kind == EnvSecret {
				v.Value = ""
			}
			group.Settings = append(group.Settings, v)
		}
		out.Groups = append(out.Groups, group)
	}
	return out
}

// EnvMailWorks says whether the ELN sends e-mails with these variables.
func EnvMailWorks(values map[string]string) bool {
	return strings.TrimSpace(values[EnvMailAddress]) != "" && strings.TrimSpace(values[EnvMailOff]) == ""
}

// EnvWarnings are the variables that do nothing, and settings that don't go
// together.
func EnvWarnings(values map[string]string) []EnvNote {
	warnings := []EnvNote{}
	add := func(name, text string) { warnings = append(warnings, EnvNote{name, text}) }
	if values[envConfirm] != "" && !EnvMailWorks(values) {
		add(envConfirm, "People have to confirm their e-mail address, but the ELN sends no e-mails. New users can't sign in, or not for long.")
	}
	if EnvMailWorks(values) && values[EnvMailSender] == "" {
		add(EnvMailSender, "The ELN sends e-mails, but has no sender's address. Most servers refuse them.")
	}
	if EnvMailWorks(values) && (values[EnvMailUser] == "") != (values[EnvMailPassword] == "") {
		add(EnvMailUser, "The mail server's user name and password go together; one of them is missing.")
	}
	for _, n := range append(append([]EnvNote{}, envManaged...), envNoEffect...) {
		if _, set := values[n.Name]; !set {
			continue
		}
		text := n.Name + " " + n.Text
		if _, managed := noteOf(envManaged, n.Name); managed {
			text = n.Name + " in this file has no effect: chemOrc sets it. " + n.Text
		}
		add(n.Name, text)
	}
	return warnings
}

func noteOf(notes []EnvNote, name string) (EnvNote, bool) {
	for _, n := range notes {
		if n.Name == name {
			return n, true
		}
	}
	return EnvNote{}, false
}

// GetEnvValues are the variables the instance's .env sets (its own copy, else
// the image's file).
func GetEnvValues(givenName string) (map[string]string, error) {
	raw, err := GetStructuredConfig(givenName, envKind)
	if err != nil {
		return nil, err
	}
	values := make(map[string]string, len(raw))
	for k, v := range raw {
		values[k] = fmt.Sprint(v)
	}
	return values, nil
}

// OwnEnvValues are the variables of the instance's own .env; false when it has
// none. Unlike GetEnvValues it never looks into the image, which can take long.
func OwnEnvValues(givenName string) (map[string]string, bool) {
	path, err := GetConfigPath(givenName, envFile)
	if err != nil || !hasPulledIn(givenName, path) {
		return nil, false
	}
	values, err := GetEnvValues(givenName)
	return values, err == nil
}

// GetEnvSettings is what the form shows for an instance.
func GetEnvSettings(givenName string) (EnvSettings, error) {
	values, err := GetEnvValues(givenName)
	if err != nil {
		return EnvSettings{}, err
	}
	return envSettingsOf(values), nil
}

// CheckEnvSettings checks values for settings of the catalogue and returns
// them as they are written: without spaces around them, an empty number as
// the ELN's default. Every problem is named.
func CheckEnvSettings(values map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(values))
	var problems []string
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		s, ok := FindEnvSetting(name)
		if !ok {
			problems = append(problems, name+" is not one of these settings")
			continue
		}
		value := values[name]
		if s.Kind != EnvSecret {
			value = strings.TrimSpace(value)
		}
		if value == "" && s.Kind == EnvNumber {
			value = s.Default
		}
		if problem := s.Problem(value); problem != "" {
			problems = append(problems, fmt.Sprintf("%s (%s) %s", s.Title, name, problem))
			continue
		}
		out[name] = value
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrEnvSetting, strings.Join(problems, "; "))
	}
	return out, nil
}

// ErrEnvSetting is the error of values that can't be used.
var ErrEnvSetting = fmt.Errorf("the settings can't be used")

// SetEnvSettings checks values and writes those that differ from what the
// file has; nothing is written when one of them can't be used. A variable the
// file doesn't set and that stays empty is not added.
func SetEnvSettings(givenName string, values map[string]string) (changed bool, err error) {
	now, err := GetEnvValues(givenName)
	if err != nil {
		return false, err
	}
	// a value that stays is not checked: one the ELN doesn't understand is
	// kept until it is changed
	differ := map[string]string{}
	for name, value := range values {
		if current, set := now[name]; !set || current != value {
			differ[name] = value
		}
	}
	if values, err = CheckEnvSettings(differ); err != nil {
		return false, err
	}
	for _, g := range EnvCatalogue {
		for _, s := range g.Settings {
			value, given := values[s.Name]
			current, set := now[s.Name]
			if !given || value == current && set || !set && s.isUnset(value) {
				continue
			}
			one, err := SetStructuredConfigValue(givenName, envKind, s.Name, value, "")
			if err != nil {
				return changed, core.ToError("could not save %s: %w", s.Name, err)
			}
			changed = changed || one
		}
	}
	return changed, nil
}

// isUnset: writing value would change nothing for the ELN while the variable
// is not set.
func (s EnvSetting) isUnset(value string) bool {
	switch s.Kind {
	case EnvSwitch:
		return s.isOn(value, true) == s.isOn("", false)
	case EnvNumber:
		return value == s.Default
	}
	return value == ""
}

// EnvCatalogueNames are the variables the catalogue describes.
func EnvCatalogueNames() []string {
	var names []string
	for _, g := range EnvCatalogue {
		for _, s := range g.Settings {
			names = append(names, s.Name)
		}
	}
	return names
}

// EnvManagedNames are the variables chemOrc sets for the containers.
func EnvManagedNames() []string {
	names := make([]string, len(envManaged))
	for i, n := range envManaged {
		names[i] = n.Name
	}
	return names
}

// EnvNoEffectNames are the variables older guides mention that do nothing in
// this ELN.
func EnvNoEffectNames() []string {
	names := make([]string, len(envNoEffect))
	for i, n := range envNoEffect {
		names[i] = n.Name
	}
	return names
}
