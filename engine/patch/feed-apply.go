package patch

import (
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/patchfeed"
)

// Applying a feed patch (`instance settings patch add --feed <id>`): the
// plan resolves the id against the index, works out the requirements that
// are missing and the order, and what must be reverted first (an older
// version, a patch this one supersedes); applying it checks each file's
// sha256, takes one snapshot, and runs the steps through `chemotion patch`
// until one fails.

// What the admin must agree to before a change (ConfirmationNeeded.Kind).
const (
	ConfirmRequires     = "requires"      // missing requirements are applied too
	ConfirmPrivate      = "private"       // the patch is private, meant for a particular site
	ConfirmLocalPatches = "local-patches" // the instance has local patches next to feed patches
	ConfirmFeedPatches  = "feed-patches"  // a local patch goes next to feed patches
)

// LocalPatchesWarning is what chemOrc says before it mixes local and feed
// patches.
const LocalPatchesWarning = "chemOrc does not check whether they work together with feed patches — make sure of that yourself before going on."

// ConfirmationNeeded is a change that needs the admin's agreement first:
// interactively it is asked once; a non-interactive run gives Flag.
type ConfirmationNeeded struct {
	Kind    string   `json:"kind"`
	Message string   `json:"message"`
	Items   []string `json:"items"`
	Flag    string   `json:"flag,omitempty"`
}

func (e *ConfirmationNeeded) Error() string {
	msg := e.Message
	if len(e.Items) > 0 {
		msg += " (" + strings.Join(e.Items, "; ") + ")"
	}
	if e.Flag != "" {
		msg += "; give --" + e.Flag + " to go on"
	}
	return msg
}

// FeedOptions are the admin's answers for ApplyFeedPlan.
type FeedOptions struct {
	WithRequires        bool // apply the missing requirements too
	LocalPatchesChecked bool // the local patches were checked against the feed patches
	PrivateConfirmed    bool // apply a private patch
}

// FeedStep is one patch to apply, with what is reverted right before it.
type FeedStep struct {
	Entry *patchfeed.Entry `json:"entry"`
	// Reverts are the commits reverted first: an older version of the
	// patch, or a patch it supersedes ("<sha> <id> v<n>").
	Reverts  []FeedRevert `json:"reverts,omitempty"`
	Required bool         `json:"required"`
	content  []byte
}

// FeedRevert is a commit reverted before a step.
type FeedRevert struct {
	SHA  string `json:"sha"`
	What string `json:"what"`
}

// FeedPlan is what `add --feed` will do.
type FeedPlan struct {
	Instance      string           `json:"instance"`
	ELN           string           `json:"eln"`
	Target        *patchfeed.Entry `json:"target"`
	ChainSeverity string           `json:"chainSeverity"`
	Steps         []FeedStep       `json:"steps"`
	// Missing are the requirements that are applied too ("<id> v<n>").
	Missing      []string     `json:"missing"`
	Private      bool         `json:"private"`
	LocalPatches []LocalPatch `json:"localPatches"`
	Source       string       `json:"source"`
	index        *FeedIndex
	before       PatchList
	fetched      bool
}

// Confirmations are what the admin must agree to for this plan.
func (p *FeedPlan) Confirmations() []*ConfirmationNeeded {
	var out []*ConfirmationNeeded
	if len(p.Missing) > 0 {
		out = append(out, &ConfirmationNeeded{Kind: ConfirmRequires, Flag: "with-requires", Items: p.Missing,
			Message: core.ToSprintf("%s requires patches %s does not have yet; they are applied first, in this order", p.Target.ID, p.Instance)})
	}
	if p.Private {
		out = append(out, &ConfirmationNeeded{Kind: ConfirmPrivate, Items: []string{p.Target.ID},
			Message: core.ToSprintf("%s is a private patch: it is meant for a particular installation, which the maintainers told to apply it", p.Target.ID)})
	}
	if len(p.LocalPatches) > 0 {
		out = append(out, &ConfirmationNeeded{Kind: ConfirmLocalPatches, Flag: "local-patches-checked", Items: describeLocal(p.LocalPatches),
			Message: "This instance has local patches. " + LocalPatchesWarning})
	}
	return out
}

func describeLocal(patches []LocalPatch) []string {
	var out []string
	for _, l := range patches {
		out = append(out, l.SHA+" "+l.Subject+" (from "+l.Source+")")
	}
	return out
}

// Describe is the plan as lines for the admin: the index, the patch, and
// each step.
func (p *FeedPlan) Describe() []string {
	lines := []string{core.ToSprintf("Patch index: %s (generated %s).", p.Source, p.index.Generated.Format("2006-01-02 15:04"))}
	t := p.Target
	what := core.ToSprintf("%s v%d (%s, %s): %s", t.ID, t.Version, p.ChainSeverity, t.Scope, t.Subject)
	if t.Advisory != "" {
		what += " — " + t.Advisory
	}
	lines = append(lines, core.ToSprintf("Patch for %s (ELN %s): %s", p.Instance, p.ELN, what))
	if t.Migrations {
		lines = append(lines, "It adds database migrations; reverting it later does not undo them.")
	}
	for i, s := range p.Steps {
		for _, r := range s.Reverts {
			lines = append(lines, core.ToSprintf("  %d. revert %s (%s)", i+1, r.What, r.SHA))
		}
		role := ""
		if s.Required {
			role = " (required)"
		}
		lines = append(lines, core.ToSprintf("  %d. apply %s v%d%s: %s, sha256 %s", i+1, s.Entry.ID, s.Entry.Version, role, s.Entry.File, s.Entry.SHA256))
	}
	return lines
}

// PlanFeedPatch works out what applying feed patch id to the instance
// takes, and refuses what cannot be applied. It changes nothing. from is
// a local copy of the feed (air-gapped installations), "" for the
// network.
func PlanFeedPatch(givenName, id, from string) (_ *FeedPlan, err error) {
	started := time.Now()
	id = strings.ToUpper(strings.TrimSpace(id))
	if !patchfeed.ValidID(id) {
		return nil, core.ToError("%q is not a patch id CP-YYYY-NNNN", id)
	}
	if _, err := patchInstanceDir(givenName); err != nil {
		return nil, err
	}
	var fi *FeedIndex
	switch {
	case from != "":
		fi, err = LoadLocalFeed(from)
	case core.Airgapped():
		err = core.ToError("%w: this installation is air-gapped; copy the feed's %s and the patch files onto this machine and give their folder with --from (see %s)", ErrNoFeedIndex, core.PatchFeedIndexFilename, core.AirgapGuideURL)
	default:
		fi, err = LoadFeedIndex(RefreshIfOld)
	}
	if err != nil {
		return nil, err
	}
	e := fi.Lookup(id)
	if e == nil {
		return nil, core.ToError("%s is not in the patch index (generated %s)", id, fi.Generated.Format("2006-01-02 15:04"))
	}
	eln := core.GetELNVersion(givenName)
	if ok, reason, detail := fi.Applicable(e, eln); !ok {
		core.LogDecision(givenName, "feed patch").Str("choice", "refuse").Str("patch", id).Str("reason", reason).Str("detail", detail).
			Msgf("Refusing %s for %s: %s", id, givenName, reason)
		return nil, refusal(e, givenName, eln, reason, detail)
	}
	list, err := ListPatches(givenName)
	if err != nil {
		return nil, err
	}
	SyncLocalTrace(givenName, list)
	applied := FeedPatches(list)
	if by := fi.AppliedReplacement(id, applied); by != "" {
		return nil, core.ToError("%s is applied to %s, which supersedes %s", by, givenName, id)
	}
	if applied[id] >= e.Version && !core.DryRun() {
		return nil, core.ToError("%s v%d is already applied to %s", id, applied[id], givenName)
	}
	closure, err := fi.Closure(id, eln)
	if err != nil {
		return nil, core.ToError("cannot work out what %s requires: %w", id, err)
	}
	// the patches to apply: the target and each requirement not met,
	// following the requirements of those only
	needed := map[string]bool{id: true}
	for _, c := range slices.Backward(closure) { // dependants before their requirements

		if !needed[c.ID] {
			continue
		}
		for _, r := range c.Requires {
			if fi.RequirementMet(r, eln, applied) {
				continue
			}
			repl := fi.Replacement(r.ID, eln)
			req := fi.Lookup(repl)
			if req == nil {
				return nil, core.ToError("%s requires %s, which is not in the patch index", c.ID, r.ID)
			}
			if repl == r.ID && req.Version < r.Version {
				return nil, core.ToError("%s requires %s, but the index has only v%d", c.ID, r, req.Version)
			}
			if ok, reason, detail := fi.Applicable(req, eln); !ok && reason != patchfeed.ReasonSuperseded {
				return nil, core.ToError("%s requires %s, which cannot be applied to ELN %s: %s %s", c.ID, r, eln, reason, detail)
			}
			needed[repl] = true
		}
	}
	plan := &FeedPlan{Instance: givenName, ELN: eln, Target: e, ChainSeverity: e.Severity, Private: e.Scope == patchfeed.ScopePrivate,
		LocalPatches: LocalPatches(givenName), Source: fi.Source, index: fi, before: list}
	for _, a := range fi.Assess(eln, applied) {
		if a.Entry.ID == id && a.ChainSeverity != "" {
			plan.ChainSeverity = a.ChainSeverity
		}
	}
	for _, c := range closure {
		if !needed[c.ID] {
			continue
		}
		step := FeedStep{Entry: c, Required: c.ID != id}
		if old, v, ok := feedEntryOf(list, c.ID); ok {
			step.Reverts = append(step.Reverts, FeedRevert{SHA: old.SHA, What: core.ToSprintf("%s v%d", c.ID, v)})
		}
		for _, s := range fi.Superseded(c) {
			if old, v, ok := feedEntryOf(list, s); ok {
				step.Reverts = append(step.Reverts, FeedRevert{SHA: old.SHA, What: core.ToSprintf("%s v%d, which %s supersedes", s, v, c.ID)})
			}
		}
		if step.Required {
			plan.Missing = append(plan.Missing, core.ToSprintf("%s v%d", c.ID, c.Version))
		}
		plan.Steps = append(plan.Steps, step)
	}
	var steps []string
	for _, s := range plan.Steps {
		steps = append(steps, core.ToSprintf("%s v%d", s.Entry.ID, s.Entry.Version))
	}
	core.LogDecision(givenName, "feed patch").Str("choice", "plan").Str("patch", id).Int("version", e.Version).Str("eln", eln).
		Strs("steps", steps).Strs("missing", plan.Missing).Bool("private", plan.Private).Int("local_patches", len(plan.LocalPatches)).
		Str("index", fi.Source).Dur("took", time.Since(started)).Msgf("Plan for %s on %s: %s", id, givenName, strings.Join(steps, ", "))
	return plan, nil
}

// refusal says why e does not apply.
func refusal(e *patchfeed.Entry, givenName, eln, reason, detail string) error {
	switch reason {
	case patchfeed.ReasonUnknownSchema:
		return core.ToError("%s uses trailer schema %d, which this chemOrc does not know; update chemOrc to apply it", e.ID, e.PatchSchema)
	case patchfeed.ReasonWithdrawn:
		return core.ToError("%s was withdrawn by the maintainers", e.ID)
	case patchfeed.ReasonSuperseded:
		return core.ToError("%s is superseded by %s; apply that instead (`%s instance settings patch add --feed %s`)", e.ID, detail, core.CommandForCLI, detail)
	case patchfeed.ReasonFixedIn:
		return core.ToError("%s does not apply to %s: ELN %s already contains the fix (fixed in %s)", e.ID, givenName, eln, detail)
	default:
		return core.ToError("%s does not apply to %s: it is for ELN %s, %s runs ELN %s", e.ID, givenName, e.AppliesTo, givenName, eln)
	}
}

// Fetch reads every step's file and checks its sha256 against the index.
// Under --dry-run a file on the network is not downloaded; one in a local
// folder is checked.
func (p *FeedPlan) Fetch() error {
	if p.fetched {
		return nil
	}
	for i := range p.Steps {
		e := p.Steps[i].Entry
		if core.DryRun() && p.index.Dir == "" {
			core.LogInfo("[DRY-RUN] would download %s%s and check its sha256 %s", core.PatchFeedRawURL, e.File, e.SHA256)
			continue
		}
		content, err := readFeedFile(p.index, e)
		if err != nil {
			return err
		}
		p.Steps[i].content = content
		core.LogDecision(p.Instance, "patch file").Str("choice", "accept").Str("patch", e.ID).Int("version", e.Version).Str("sha256", e.SHA256).
			Msgf("%s v%d matches the index", e.ID, e.Version)
	}
	p.fetched = true
	return nil
}

// FeedSnapshot takes the snapshot before a feed patch is applied and
// returns its stamp (a seam for tests).
var FeedSnapshot = func(givenName string) (string, error) {
	set, err := backup.TakeSnapshot(givenName, core.PortionFull)
	return set.Stamp, err
}

// ApplyFeedPlan applies the plan: it refuses what the admin has not agreed
// to, checks the files, takes one snapshot and runs the steps in order. A
// step that fails stops it; the error names the snapshot as the way back.
func ApplyFeedPlan(p *FeedPlan, opts FeedOptions) (_ string, err error) {
	done := core.ActionStart("patch add feed", p.Instance)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("patching of " + p.Instance)(&err)
	for _, c := range p.Confirmations() {
		agreed := map[string]bool{ConfirmRequires: opts.WithRequires, ConfirmPrivate: opts.PrivateConfirmed, ConfirmLocalPatches: opts.LocalPatchesChecked}[c.Kind]
		if !agreed {
			return "", c
		}
		core.LogDecision(p.Instance, "feed patch").Str("choice", "agreed").Str("confirmation", c.Kind).Strs("items", c.Items).Msg(c.Message)
	}
	if err := p.Fetch(); err != nil {
		return "", err
	}
	if core.DryRun() {
		for _, line := range p.Describe() {
			core.LogInfo("[DRY-RUN] %s", line)
		}
		core.LogInfo("[DRY-RUN] would take a snapshot of %s and apply the steps above", p.Instance)
		return "", nil
	}
	core.LogInfo("Taking a snapshot of %s before applying %s...", p.Instance, p.Target.ID)
	stamp, err := FeedSnapshot(p.Instance)
	if err != nil {
		return "", core.ToError("the snapshot before patching failed, nothing was patched: %w", err)
	}
	wayBack := core.ToSprintf("the snapshot %s taken before is the way back (`%s instance backup restore --name %s`)", stamp, core.CommandForCLI, p.Instance)
	var outputs []string
	defer func() { saveTraceAfterChange(p.Instance, p.before, false) }()
	for i, s := range p.Steps {
		if err := core.Interrupted(); err != nil {
			return strings.Join(outputs, "\n"), core.ToError("stopped before step %d: %w; %s", i+1, err, wayBack)
		}
		for _, r := range s.Reverts {
			started := time.Now()
			out, err := runChemotionPatch(p.Instance, "revert", r.SHA)
			outputs = append(outputs, out)
			if err != nil {
				return strings.Join(outputs, "\n"), core.ToError("step %d, reverting %s, failed: %w; %s", i+1, r.What, err, wayBack)
			}
			core.LogDecision(p.Instance, "feed patch").Str("choice", "reverted").Str("sha", r.SHA).Str("what", r.What).Dur("took", time.Since(started)).
				Msgf("Reverted %s of %s", r.What, p.Instance)
		}
		started := time.Now()
		name := strings.ReplaceAll(s.Entry.File, "/", "-")
		out, err := addStaged(p.Instance, []stagedFile{{name: name, content: s.content}}, true)
		outputs = append(outputs, out)
		if err != nil {
			return strings.Join(outputs, "\n"), core.ToError("step %d, applying %s v%d, failed: %w; %s", i+1, s.Entry.ID, s.Entry.Version, err, wayBack)
		}
		core.LogDecision(p.Instance, "feed patch").Str("choice", "applied").Str("patch", s.Entry.ID).Int("version", s.Entry.Version).
			Str("sha256", s.Entry.SHA256).Dur("took", time.Since(started)).Msgf("Applied %s v%d to %s", s.Entry.ID, s.Entry.Version, p.Instance)
	}
	return strings.Join(outputs, "\n"), nil
}

// dependantsOf are the applied feed patches that require id (directly,
// or through the patch it supersedes), by the cached index; ok is false
// when there is no index to tell.
func dependantsOf(id string, applied map[string]int) (deps []string, ok bool) {
	fi, err := LoadFeedIndex(RefreshNever)
	if err != nil {
		return nil, false
	}
	for other, v := range applied {
		if other == id {
			continue
		}
		e := fi.Lookup(other)
		if e == nil {
			continue
		}
		for _, r := range e.Requires {
			if r.ID == id || fi.Replacement(r.ID, "") == id {
				deps = append(deps, core.ToSprintf("%s v%d", other, v))
				break
			}
		}
	}
	return deps, true
}
