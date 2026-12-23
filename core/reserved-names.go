package core

import (
	"slices"
	"strings"
)

// ReservedNameGroup is a part of ReservedInstanceNames: names, and why they
// are kept. A name ending in "-" is a prefix.
type ReservedNameGroup struct {
	Why   string
	Names []string
}

// ReservedInstanceNames are the names no new instance may
// take, compared without regard to case: chemOrc's own folders and words,
// the pieces of a site's infrastructure, and the names of companions and
// ELN services that may come (each would want the name for its folder, its
// log stream or its /services/<name> path). Every companion's name is
// reserved too (CompanionNamed). An existing instance with such a name (a
// chemCLI 0.2 takeover may bring one) keeps working, with a warning; only
// new names are refused.
var ReservedInstanceNames = []ReservedNameGroup{
	{"a word or folder of chemOrc's own", []string{
		InstancesWord, "from-backup", "proxy", "dozzle", "backup", "archive", "logs", "payload", "orc", "chemorc", "system",
		"all", "default", "latest", "none", "selected"}},
	{"which marks a retired instance", []string{RetiredPrefix}},
	{"a part of the reverse proxy or the site's infrastructure", []string{
		"traefik", "nginx", "apache", "certbot", "goaccess", "pgadmin", "webdav", "sftp", "callhome", "telemetry"}},
	{"kept for data transfer (ShuttleBuilder)", []string{
		"shuttle", "shuttlebuilder", "drop", "inbox"}},
	{"kept for the ELN's services and the companions to come", []string{
		"services", "workbench", "browse", "spectra", "agent", "lab", "python", "pynb", "ipynb", "notebook", "mcp",
		"api", "auth", "desktop", "mobile", "local-ai", "openstats", "tlcrf",
		"ketcher", "nmrium", "chemspectra", "chemconverter", "converter", "chemscanner", "smartadd", "chemobile",
		"chemassistent", "assistant", "chemcrate"}},
}

// ReservedNameReason is why name is reserved for a new instance
// (ReservedInstanceNames, a companion's name), "" when it is not.
func ReservedNameReason(name string) string {
	lower := strings.ToLower(name)
	for _, group := range ReservedInstanceNames {
		for _, reserved := range group.Names {
			if strings.HasSuffix(reserved, "-") {
				if strings.HasPrefix(lower, reserved) {
					return "it starts with " + reserved + ", " + group.Why
				}
			} else if lower == reserved {
				return group.Why
			}
		}
	}
	for _, c := range Companions {
		if lower == strings.ToLower(c.Name) {
			return "the name of chemOrc's " + c.Name + " companion"
		}
	}
	return ""
}

// ReservedNameError is the refusal of a reserved name for a new instance,
// nil when name is not reserved.
func ReservedNameError(name string) error {
	if reason := ReservedNameReason(name); reason != "" {
		return ToError("%q is a reserved name (%s); choose another name for the new instance", name, reason)
	}
	return nil
}

// RefuseReservedName is ReservedNameError with a decision line in the log
// (what refused it). The places that take a new instance's name call it
// before they change anything.
func RefuseReservedName(name, what string) error {
	err := ReservedNameError(name)
	if err != nil {
		LogDecision("", "reserved name").Str("name", name).Str("choice", "refused").Str("by", what).
			Str("reason", ReservedNameReason(name)).Msgf("Refused %q as the name of a new instance (%s).", name, what)
	}
	return err
}

// NewInstanceNameValidate checks a name for a new instance of this work
// folder: InstanceNameFormValidate, and not taken here.
func NewInstanceNameValidate(name string) error {
	if err := InstanceNameFormValidate(name); err != nil {
		return err
	}
	if slices.Contains(AllInstances(), name) {
		return ToError("this value is already taken")
	}
	return nil
}

// InstanceNameFormValidate checks the form of an instance name: not empty, no
// `.`, `/`, `\` or `:`, no uppercase letter, not reserved
// (ReservedNameError). Whether it is taken is up to the work folder it goes
// to (a duplicate on another host is checked by the chemOrc there).
func InstanceNameFormValidate(name string) error {
	if err := TextValidate(name); err != nil {
		return err
	}
	for _, char := range []rune{'.', '/', '\\', ':'} {
		if strings.ContainsRune(name, char) {
			return ToError("cannot have `%c` in an instance name", char)
		}
	}
	if strings.ToLower(name) != name {
		return ToError("cannot have an uppercase letter")
	}
	return ReservedNameError(name)
}

// ReservedNamesWarning is the one warning about existing instances with a
// reserved name (names, with reasons, as ReservedInstancesInUse gives
// them): they keep working, and a restore by replacement under a new name
// is the way out.
func ReservedNamesWarning(names, reasons []string) string {
	listed := make([]string, len(names))
	for i, name := range names {
		listed[i] = name + " (" + reasons[i] + ")"
	}
	return ToSprintf("These instances have names %s reserves for its own use: %s. They keep working; to give one another name, restore it under a new one: `%s instance backup restore -n <name> --new-name <new name>`.",
		NameCLI, strings.Join(listed, ", "), CommandForCLI)
}

// ReservedInstancesInUse are the existing instances with a reserved name,
// sorted, with why each is reserved; retired instances (which chemOrc
// named itself, RetiredPrefix) are left out.
func ReservedInstancesInUse() (names, reasons []string) {
	all := AllInstances()
	slices.Sort(all)
	for _, givenName := range all {
		if InstanceRetired(givenName) != nil && strings.HasPrefix(givenName, RetiredPrefix) {
			continue
		}
		if reason := ReservedNameReason(givenName); reason != "" {
			names, reasons = append(names, givenName), append(reasons, reason)
		}
	}
	return names, reasons
}
