// Package patchfeed is the format of the ELN patch feed: the trailer block
// in a patch's commit message, the index file chemOrc downloads, the
// version ranges, the dependency closure and apply order, scope and
// superseding. chemOrc (engine/patch) and the maintainers' tool
// (tools/patchfeed) both use it, so they read the feed the same way.
//
// A feed patch is `git format-patch -1` of one commit on top of an ELN
// release. Its message is
//
//	CP-2026-0007 v2: Escape the sample name in the export file name
//
//	<body>
//
//	Patch-Schema: 1
//	Patch-Id: CP-2026-0007
//	...
//	Scope: global
//	Signed-off-by: ...          (after Scope: ignored)
//
// The block starts with the line Patch-Schema: and ends with the line
// Scope:. Inside it every line is one known key, in the order of
// TrailerKeys, at most once; anything else is an error, never skipped.
package patchfeed

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// SchemaVersion is the trailer schema this package reads; IndexSchema the
// layout of the index file.
const (
	SchemaVersion = 1
	IndexSchema   = 1
)

// The trailer keys, in the order the block lists them.
const (
	KeySchema          = "Patch-Schema"
	KeyID              = "Patch-Id"
	KeyVersion         = "Patch-Version"
	KeyAppliesTo       = "Applies-To"
	KeyFixedIn         = "Fixed-In"
	KeySeverity        = "Severity"
	KeyAdvisory        = "Advisory"
	KeyUpstream        = "Upstream"
	KeyRequires        = "Requires"
	KeySupersedes      = "Supersedes"
	KeyMigrations      = "Migrations"
	KeyRequiresRestart = "Requires-Restart"
	KeyScope           = "Scope"
)

// TrailerKeys are the keys of schema 1 in their order; requiredKeys must
// be present.
var (
	TrailerKeys  = []string{KeySchema, KeyID, KeyVersion, KeyAppliesTo, KeyFixedIn, KeySeverity, KeyAdvisory, KeyUpstream, KeyRequires, KeySupersedes, KeyMigrations, KeyRequiresRestart, KeyScope}
	requiredKeys = map[string]bool{KeySchema: true, KeyID: true, KeyVersion: true, KeyAppliesTo: true, KeySeverity: true, KeyMigrations: true, KeyRequiresRestart: true, KeyScope: true}
)

// Severities, from the most to the least urgent. The first four are
// security levels in the meaning of the advisory; bugfix has no security
// impact.
const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityMedium   = "medium"
	SeverityLow      = "low"
	SeverityBugfix   = "bugfix"
)

// Severities lists them from the most urgent down.
var Severities = []string{SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow, SeverityBugfix}

// SeverityRank is higher for a more urgent severity; 0 for an unknown one.
func SeverityRank(s string) int {
	for i, v := range Severities {
		if v == s {
			return len(Severities) - i
		}
	}
	return 0
}

// IsSecurity reports whether s is a security severity (not bugfix).
func IsSecurity(s string) bool {
	return SeverityRank(s) > SeverityRank(SeverityBugfix)
}

// Scopes: a global patch is offered to every installation where it
// applies; a private one only to the site that names it.
const (
	ScopeGlobal  = "global"
	ScopePrivate = "private"
)

// Withdrawn is the Applies-To of a version that withdraws its patch.
const Withdrawn = "none"

var (
	idPattern       = regexp.MustCompile(`^CP-(\d{4})-(\d{4})$`)
	subjectPattern  = regexp.MustCompile(`^(CP-\d{4}-\d{4}) v([1-9][0-9]*): (.+)$`)
	versionPattern  = regexp.MustCompile(`^[1-9][0-9]*$`)
	requirePattern  = regexp.MustCompile(`^(CP-\d{4}-\d{4}) v([1-9][0-9]*)$`)
	advisoryPattern = regexp.MustCompile(`^GHSA-[a-z0-9]{4}-[a-z0-9]{4}-[a-z0-9]{4}$`)
	upstreamPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+@[0-9a-f]{40}$`)
	releasePattern  = regexp.MustCompile(`^v?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)
	trailerLine     = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9-]*): (\S.*)$`)
)

// SubjectMaxRest is the longest the subject may be after "<id> v<n>: ".
const SubjectMaxRest = 72

// ValidID reports whether id has the form CP-YYYY-NNNN (NNNN from 0001).
func ValidID(id string) bool {
	m := idPattern.FindStringSubmatch(id)
	return m != nil && m[2] != "0000"
}

// ParseSubject splits a subject "CP-2026-0007 v2: Escape ..." into the id,
// the version and the rest; ok is false when it does not have that form.
// `chemotion patch list` shows this subject for an applied patch, which is
// how chemOrc recognises feed patches.
func ParseSubject(subject string) (id string, version int, rest string, ok bool) {
	m := subjectPattern.FindStringSubmatch(strings.TrimSpace(subject))
	if m == nil {
		return "", 0, "", false
	}
	v, err := strconv.Atoi(m[2])
	if err != nil {
		return "", 0, "", false
	}
	return m[1], v, m[3], true
}

// Requirement is a patch that must be applied first, at least at Version.
type Requirement struct {
	ID      string `yaml:"id" json:"id"`
	Version int    `yaml:"version" json:"version"`
}

func (r Requirement) String() string { return fmt.Sprintf("%s v%d", r.ID, r.Version) }

// Trailers is the block of one patch version.
type Trailers struct {
	Schema          int
	ID              string
	Version         int
	AppliesTo       string
	FixedIn         string
	Severity        string
	Advisory        string
	Upstream        string
	Requires        []Requirement
	Supersedes      []string
	Migrations      bool
	RequiresRestart bool
	Scope           string
}

// Message is a parsed commit message: the subject (split into id, version
// and the rest), the body before the block and the block.
type Message struct {
	Subject     string
	SubjectID   string
	SubjectVer  int
	SubjectRest string
	Body        string
	Trailers    Trailers
	// UnknownSchema is set when Patch-Schema names a schema this package
	// does not know: the other keys are not read then.
	UnknownSchema bool
}

// ParseMessage reads a commit message. It returns every problem it finds
// (an empty list means the message is valid for schema 1); the Message is
// filled as far as it could be read. A message whose schema is unknown
// yields one problem and UnknownSchema.
func ParseMessage(message string) (Message, []string) {
	var msg Message
	var problems []string
	lines := strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return msg, []string{"the message is empty"}
	}
	msg.Subject = strings.TrimSpace(lines[0])
	if id, v, rest, ok := ParseSubject(msg.Subject); ok {
		msg.SubjectID, msg.SubjectVer, msg.SubjectRest = id, v, rest
		if n := len([]rune(rest)); n > SubjectMaxRest {
			problems = append(problems, fmt.Sprintf("the subject after %q has %d characters, at most %d", id+" v"+strconv.Itoa(v)+": ", n, SubjectMaxRest))
		}
	} else {
		problems = append(problems, fmt.Sprintf("the subject %q does not start with \"CP-YYYY-NNNN v<n>: \"", msg.Subject))
	}
	start := -1
	for i := 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], KeySchema+":") {
			start = i
			break
		}
	}
	if start == -1 {
		problems = append(problems, "there is no trailer block: no line starts with "+KeySchema+":")
		return msg, problems
	}
	if start < 2 || strings.TrimSpace(lines[start-1]) != "" {
		problems = append(problems, "the trailer block must be a paragraph of its own: put a blank line before "+KeySchema+":")
	}
	end := -1
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], KeyScope+":") {
			end = i
			break
		}
	}
	if end == -1 {
		problems = append(problems, "the trailer block does not end with a "+KeyScope+": line")
		end = len(lines) - 1
	}
	msg.Body = strings.TrimSpace(strings.Join(lines[1:start], "\n"))
	values := map[string]string{}
	last := -1
	for _, line := range lines[start : end+1] {
		if strings.TrimSpace(line) == "" {
			problems = append(problems, "the trailer block holds a blank line")
			continue
		}
		m := trailerLine.FindStringSubmatch(line)
		if m == nil || line != strings.TrimRight(line, " \t") {
			problems = append(problems, fmt.Sprintf("the line %q is not \"Key: value\"", line))
			continue
		}
		key, value := m[1], m[2]
		pos := keyPosition(key)
		if pos == -1 {
			problems = append(problems, fmt.Sprintf("unknown key %q", key))
			continue
		}
		if _, seen := values[key]; seen {
			problems = append(problems, fmt.Sprintf("the key %s is repeated", key))
			continue
		}
		if pos < last {
			problems = append(problems, fmt.Sprintf("the key %s is out of order (the order is %s)", key, strings.Join(TrailerKeys, ", ")))
		}
		last = pos
		values[key] = value
	}
	if s, ok := values[KeySchema]; ok && s != strconv.Itoa(SchemaVersion) {
		msg.UnknownSchema = true
		if n, err := strconv.Atoi(s); err == nil {
			msg.Trailers.Schema = n
		}
		return msg, append(problems, fmt.Sprintf("unknown schema %q (this version reads %d)", s, SchemaVersion))
	}
	for _, key := range TrailerKeys {
		if _, ok := values[key]; !ok && requiredKeys[key] {
			problems = append(problems, "the key "+key+" is missing")
		}
	}
	t, valueProblems := readTrailers(values)
	msg.Trailers = t
	problems = append(problems, valueProblems...)
	if msg.SubjectID != "" && t.ID != "" && (msg.SubjectID != t.ID || msg.SubjectVer != t.Version) {
		problems = append(problems, fmt.Sprintf("the subject says %s v%d, the trailers %s v%d", msg.SubjectID, msg.SubjectVer, t.ID, t.Version))
	}
	return msg, problems
}

func keyPosition(key string) int {
	for i, k := range TrailerKeys {
		if k == key {
			return i
		}
	}
	return -1
}

// readTrailers checks and converts each value.
func readTrailers(values map[string]string) (Trailers, []string) {
	var t Trailers
	var problems []string
	bad := func(key, value, want string) {
		problems = append(problems, fmt.Sprintf("%s: %q is not %s", key, value, want))
	}
	if v, ok := values[KeySchema]; ok {
		t.Schema, _ = strconv.Atoi(v)
	}
	if v, ok := values[KeyID]; ok {
		if ValidID(v) {
			t.ID = v
		} else {
			bad(KeyID, v, "CP-YYYY-NNNN (NNNN from 0001)")
		}
	}
	if v, ok := values[KeyVersion]; ok {
		if versionPattern.MatchString(v) {
			t.Version, _ = strconv.Atoi(v)
		} else {
			bad(KeyVersion, v, "a version number 1, 2, …")
		}
	}
	if v, ok := values[KeyAppliesTo]; ok {
		if _, err := ParseRange(v); err != nil {
			bad(KeyAppliesTo, v, "a version range like \">=4.0.2, <4.0.4\", or "+Withdrawn)
		} else {
			t.AppliesTo = v
		}
	}
	if v, ok := values[KeyFixedIn]; ok {
		if releasePattern.MatchString(v) {
			t.FixedIn = strings.TrimPrefix(v, "v")
		} else {
			bad(KeyFixedIn, v, "an ELN version like 4.0.4")
		}
	}
	if v, ok := values[KeySeverity]; ok {
		if SeverityRank(v) > 0 {
			t.Severity = v
		} else {
			bad(KeySeverity, v, "one of "+strings.Join(Severities, ", "))
		}
	}
	if v, ok := values[KeyAdvisory]; ok {
		if advisoryPattern.MatchString(v) {
			t.Advisory = v
		} else {
			bad(KeyAdvisory, v, "a GitHub advisory id GHSA-xxxx-xxxx-xxxx")
		}
	}
	if v, ok := values[KeyUpstream]; ok {
		if upstreamPattern.MatchString(v) {
			t.Upstream = v
		} else {
			bad(KeyUpstream, v, "<owner>/<repo>@<40-hex sha>")
		}
	}
	if v, ok := values[KeyRequires]; ok {
		seen := map[string]bool{}
		for _, part := range strings.Split(v, ",") {
			m := requirePattern.FindStringSubmatch(strings.TrimSpace(part))
			if m == nil || !ValidID(m[1]) {
				bad(KeyRequires, strings.TrimSpace(part), "\"CP-YYYY-NNNN v<n>\"")
				continue
			}
			if seen[m[1]] {
				problems = append(problems, fmt.Sprintf("%s names %s twice", KeyRequires, m[1]))
				continue
			}
			seen[m[1]] = true
			n, _ := strconv.Atoi(m[2])
			t.Requires = append(t.Requires, Requirement{ID: m[1], Version: n})
		}
	}
	if v, ok := values[KeySupersedes]; ok {
		seen := map[string]bool{}
		for _, part := range strings.Split(v, ",") {
			id := strings.TrimSpace(part)
			if !ValidID(id) {
				bad(KeySupersedes, id, "a patch id CP-YYYY-NNNN")
				continue
			}
			if seen[id] {
				problems = append(problems, fmt.Sprintf("%s names %s twice", KeySupersedes, id))
				continue
			}
			seen[id] = true
			t.Supersedes = append(t.Supersedes, id)
		}
	}
	if v, ok := values[KeyMigrations]; ok {
		switch v {
		case "yes":
			t.Migrations = true
		case "no":
		default:
			bad(KeyMigrations, v, "yes or no")
		}
	}
	if v, ok := values[KeyRequiresRestart]; ok {
		if v == "yes" {
			t.RequiresRestart = true
		} else {
			bad(KeyRequiresRestart, v, "yes (the only value of schema 1)")
		}
	}
	if v, ok := values[KeyScope]; ok {
		if v == ScopeGlobal || v == ScopePrivate {
			t.Scope = v
		} else {
			bad(KeyScope, v, ScopeGlobal+" or "+ScopePrivate)
		}
	}
	return t, problems
}
