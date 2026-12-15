package patchfeed

import (
	"fmt"
	"strings"

	vercompare "github.com/hashicorp/go-version"
)

// Range is an Applies-To value: comparisons joined by commas, all of which
// must hold (">=4.0.2, <4.0.4"), or Withdrawn. Versions are compared as
// release tags; a pre-release (4.0.3-rc1) is in the range only when one of
// its comparisons names a pre-release of the same release.
type Range struct {
	raw       string
	withdrawn bool
	parts     []comparison
}

type comparison struct {
	op      string
	version *vercompare.Version
}

var comparisonOps = []string{">=", "<=", "!=", ">", "<", "="}

// ParseRange reads an Applies-To value.
func ParseRange(s string) (Range, error) {
	s = strings.TrimSpace(s)
	if s == Withdrawn {
		return Range{raw: s, withdrawn: true}, nil
	}
	if s == "" {
		return Range{}, fmt.Errorf("an empty range")
	}
	r := Range{raw: s}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		op := ""
		for _, o := range comparisonOps {
			if strings.HasPrefix(part, o) {
				op = o
				break
			}
		}
		if op == "" {
			return Range{}, fmt.Errorf("%q is not a comparison such as >=4.0.2", part)
		}
		text := strings.TrimSpace(strings.TrimPrefix(part, op))
		if !releasePattern.MatchString(text) {
			return Range{}, fmt.Errorf("%q is not an ELN version", text)
		}
		v, err := vercompare.NewVersion(text)
		if err != nil {
			return Range{}, err
		}
		r.parts = append(r.parts, comparison{op: op, version: v})
	}
	return r, nil
}

// MustParseRange is ParseRange for values already checked; an unreadable
// one is a range that holds no version.
func MustParseRange(s string) Range {
	r, err := ParseRange(s)
	if err != nil {
		return Range{raw: s, withdrawn: true}
	}
	return r
}

// Withdrawn reports whether the range is Withdrawn: no version.
func (r Range) Withdrawn() bool { return r.withdrawn }

func (r Range) String() string { return r.raw }

// Contains reports whether the ELN version v ("4.0.2" or "v4.0.2") is in
// the range. An unreadable version is in no range.
func (r Range) Contains(v string) bool {
	if r.withdrawn || !releasePattern.MatchString(v) {
		return false
	}
	version, err := vercompare.NewVersion(v)
	if err != nil {
		return false
	}
	prereleaseNamed := version.Prerelease() == ""
	for _, c := range r.parts {
		cmp := version.Compare(c.version)
		ok := false
		switch c.op {
		case ">=":
			ok = cmp >= 0
		case "<=":
			ok = cmp <= 0
		case ">":
			ok = cmp > 0
		case "<":
			ok = cmp < 0
		case "=":
			ok = cmp == 0
		case "!=":
			ok = cmp != 0
		}
		if !ok {
			return false
		}
		if c.version.Prerelease() != "" && c.version.Core().Equal(version.Core()) {
			prereleaseNamed = true
		}
	}
	return prereleaseNamed
}

// AtOrAfter reports whether ELN version v is release or later (both
// readable); a Fixed-In check: the release contains the fix.
func AtOrAfter(v, release string) bool {
	if release == "" {
		return false
	}
	a, errA := vercompare.NewVersion(v)
	b, errB := vercompare.NewVersion(release)
	if errA != nil || errB != nil {
		return false
	}
	return !a.LessThan(b)
}

// ValidRelease reports whether v reads as an ELN release version.
func ValidRelease(v string) bool {
	return releasePattern.MatchString(v)
}
