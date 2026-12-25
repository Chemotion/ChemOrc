package patchfeed

import (
	"fmt"
	"slices"
	"strings"
)

// Why a patch is not offered to an instance (Assessment.Reason). These are
// the words of the daily check's decision lines.
const (
	ReasonNotApplicable = "not applicable"
	ReasonFixedIn       = "fixed in"
	ReasonPrivate       = "private"
	ReasonSuperseded    = "superseded"
	ReasonUnknownSchema = "unknown schema"
	ReasonWithdrawn     = "withdrawn"
	ReasonApplied       = "applied"
)

// Assessment is what one feed patch means for one instance.
type Assessment struct {
	Entry *Entry `json:"entry"`
	// Applied is the version the instance has, 0 for none.
	Applied int `json:"applied"`
	// Offered: global, applicable, not superseded and not at its latest
	// version: the daily check offers it.
	Offered bool `json:"offered"`
	// Applicable: the ELN version is in Applies-To and below Fixed-In, the
	// schema is known, and it is neither withdrawn nor superseded. A
	// private patch can be applicable without being offered.
	Applicable bool `json:"applicable"`
	// Reason says why it is not offered ("" when it is); Detail adds the
	// version or the patch that supersedes it.
	Reason string `json:"reason,omitempty"`
	Detail string `json:"detail,omitempty"`
	// ChainSeverity is the highest severity of the patch and the offered
	// patches that require it.
	ChainSeverity string `json:"chainSeverity"`
	// Replaces are applied patches this one supersedes: applying it
	// reverts them first.
	Replaces []string `json:"replaces,omitempty"`
}

// Upgrade reports whether an older version is applied and a newer one
// is there.
func (a Assessment) Upgrade() bool { return a.Applied > 0 && a.Applied < a.Entry.Version }

// Status is the word `patch available` shows: applied, available, or the
// reason it isn't offered.
func (a Assessment) Status() string {
	switch {
	case a.Reason == ReasonSuperseded:
		return "superseded by " + a.Detail
	case a.Reason == ReasonWithdrawn:
		return ReasonWithdrawn
	case a.Applied > 0 && a.Applied >= a.Entry.Version:
		return ReasonApplied
	case a.Offered:
		return "available"
	case a.Reason == ReasonFixedIn:
		return "fixed in " + a.Detail
	default:
		return a.Reason
	}
}

// Applicable reports whether e applies to ELN version eln, and when it
// does not, why: withdrawn, unknown schema, not applicable, or fixed in
// (with the release).
func (idx *Index) Applicable(e *Entry, eln string) (ok bool, reason, detail string) {
	switch {
	case !e.KnownSchema():
		return false, ReasonUnknownSchema, fmt.Sprintf("schema %d", e.PatchSchema)
	case e.Withdrawn():
		return false, ReasonWithdrawn, ""
	case AtOrAfter(eln, e.FixedIn):
		return false, ReasonFixedIn, e.FixedIn
	case !MustParseRange(e.AppliesTo).Contains(eln):
		return false, ReasonNotApplicable, e.AppliesTo
	}
	if by := idx.SupersededBy(e.ID, eln); by != "" {
		return false, ReasonSuperseded, by
	}
	return true, "", ""
}

// RequirementMet reports whether requirement r of a patch is met on an
// instance of ELN version eln with the applied feed patches: applied at
// r.Version or later, contained in the release (Fixed-In), or replaced by
// an applied patch that supersedes it.
func (idx *Index) RequirementMet(r Requirement, eln string, applied map[string]int) bool {
	if applied[r.ID] >= r.Version {
		return true
	}
	if e := idx.Lookup(r.ID); e != nil && AtOrAfter(eln, e.FixedIn) {
		return true
	}
	return idx.AppliedReplacement(r.ID, applied) != ""
}

// Assess says what each patch of the index means for an instance of ELN
// version eln that has the applied feed patches (id → version), by id.
func (idx *Index) Assess(eln string, applied map[string]int) []Assessment {
	out := make([]Assessment, 0, len(idx.Patches))
	for i := range idx.Patches {
		e := &idx.Patches[i]
		a := Assessment{Entry: e, Applied: applied[e.ID], ChainSeverity: e.Severity}
		ok, reason, detail := idx.Applicable(e, eln)
		if by := idx.AppliedReplacement(e.ID, applied); ok && by != "" {
			ok, reason, detail = false, ReasonSuperseded, by
		}
		a.Applicable = ok
		switch {
		case !ok:
			a.Reason, a.Detail = reason, detail
		case a.Applied >= e.Version:
			a.Reason = ReasonApplied
		case e.Scope != ScopeGlobal:
			a.Reason = ReasonPrivate
		default:
			a.Offered = true
		}
		for _, s := range idx.Superseded(e) {
			if applied[s] > 0 {
				a.Replaces = append(a.Replaces, s)
			}
		}
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b Assessment) int { return strings.Compare(a.Entry.ID, b.Entry.ID) })
	// The severity of a chain: a patch takes the highest severity of the
	// offered patches that require it, directly or not.
	byID := map[string]*Assessment{}
	for i := range out {
		byID[out[i].Entry.ID] = &out[i]
	}
	for i := range out {
		if !out[i].Offered {
			continue
		}
		closure, err := idx.Closure(out[i].Entry.ID, eln)
		if err != nil {
			continue
		}
		for _, req := range closure {
			if r := byID[req.ID]; r != nil && SeverityRank(out[i].Entry.Severity) > SeverityRank(r.ChainSeverity) {
				r.ChainSeverity = out[i].Entry.Severity
			}
		}
	}
	return out
}

// TreeLine is one line of the dependency tree: an assessment and how deep
// it sits below the patches it requires.
type TreeLine struct {
	Assessment
	Depth int `json:"depth"`
	// State is Status() and IsUpgrade is Upgrade(), for the dashboard.
	State     string `json:"status"`
	IsUpgrade bool   `json:"upgrade"`
}

// Tree orders the assessments as a dependency tree: each patch indented
// under every shown patch it requires, roots and siblings by id. show
// selects what appears, eln is the version assessed; a patch whose requirements are all hidden is a
// root.
func (idx *Index) Tree(as []Assessment, eln string, show func(Assessment) bool) []TreeLine {
	shown := map[string]Assessment{}
	for _, a := range as {
		if show(a) {
			shown[a.Entry.ID] = a
		}
	}
	children := map[string][]string{}
	var roots []string
	for id, a := range shown {
		parents := 0
		for _, r := range idx.resolvedRequires(a.Entry, eln) {
			if _, ok := shown[r]; ok {
				children[r] = append(children[r], id)
				parents++
			}
		}
		if parents == 0 {
			roots = append(roots, id)
		}
	}
	slices.Sort(roots)
	var out []TreeLine
	var walk func(id string, depth int, path map[string]bool)
	walk = func(id string, depth int, path map[string]bool) {
		if path[id] {
			return // a loop; the check refuses those
		}
		a := shown[id]
		out = append(out, TreeLine{Assessment: a, Depth: depth, State: a.Status(), IsUpgrade: a.Upgrade()})
		path[id] = true
		kids := children[id]
		slices.Sort(kids)
		for _, k := range kids {
			walk(k, depth+1, path)
		}
		delete(path, id)
	}
	for _, r := range roots {
		walk(r, 0, map[string]bool{})
	}
	return out
}
