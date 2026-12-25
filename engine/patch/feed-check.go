package patch

import (
	"errors"
	"slices"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/patchfeed"
	"github.com/rs/zerolog"
)

// AvailableReport is what the feed means for one instance: the dependency
// tree of the patches shown, and the local patches next to them.
type AvailableReport struct {
	Instance      string               `json:"instance"`
	ELN           string               `json:"eln"`
	Source        string               `json:"source"`
	Generated     time.Time            `json:"generated"`
	Lines         []patchfeed.TreeLine `json:"lines"`
	LocalPatches  []LocalPatch         `json:"localPatches"`
	UnknownSchema int                  `json:"unknownSchema"`
	// NotPublished: the feed has no index yet; there is nothing to list.
	NotPublished bool `json:"notPublished,omitempty"`
}

// shownByDefault: what `patch available` lists without --all: the offered
// patches and those the instance has.
func shownByDefault(a patchfeed.Assessment) bool { return a.Offered || a.Applied > 0 }

// AvailablePatches downloads the index (from, a local copy of the feed,
// when given; the cache when that fails or the installation is
// air-gapped), reads the instance's patches and assesses the feed for it.
// all shows private, superseded, withdrawn and inapplicable patches too,
// each with its reason. The result is remembered for the status line and
// the dashboard.
func AvailablePatches(givenName string, all bool, from string) (*AvailableReport, error) {
	if _, err := patchInstanceDir(givenName); err != nil {
		return nil, err
	}
	var fi *FeedIndex
	var err error
	if from != "" {
		fi, err = LoadLocalFeed(from)
	} else {
		fi, err = LoadFeedIndex(RefreshAlways)
	}
	if errors.Is(err, ErrFeedNotPublished) {
		return &AvailableReport{Instance: givenName, ELN: core.GetELNVersion(givenName), Lines: []patchfeed.TreeLine{}, LocalPatches: LocalPatches(givenName), NotPublished: true}, nil
	}
	if err != nil {
		return nil, err
	}
	list, err := ListPatches(givenName)
	if err != nil {
		return nil, err
	}
	SyncLocalTrace(givenName, list)
	report := assessInstance(givenName, fi, list)
	show := shownByDefault
	if all {
		show = func(patchfeed.Assessment) bool { return true }
	}
	report.Lines = fi.Tree(fi.Assess(report.ELN, FeedPatches(list)), report.ELN, show)
	return report, nil
}

// assessInstance assesses the feed for an instance, logs the decision line
// (what is offered, and why each other patch is not) and remembers it.
func assessInstance(givenName string, fi *FeedIndex, list PatchList) *AvailableReport {
	eln := core.GetELNVersion(givenName)
	applied := FeedPatches(list)
	as := fi.Assess(eln, applied)
	report := &AvailableReport{Instance: givenName, ELN: eln, Source: fi.Source, Generated: fi.Generated, LocalPatches: LocalPatches(givenName)}
	var offered, have, skipped []string
	for _, a := range as {
		switch {
		case a.Offered:
			offered = append(offered, core.ToSprintf("%s v%d (%s)", a.Entry.ID, a.Entry.Version, a.ChainSeverity))
		case a.Applied > 0 && a.Reason == patchfeed.ReasonApplied:
			have = append(have, core.ToSprintf("%s v%d", a.Entry.ID, a.Applied))
		default:
			why := a.Reason
			if a.Detail != "" {
				why += " " + a.Detail
			}
			skipped = append(skipped, a.Entry.ID+": "+why)
		}
		if a.Reason == patchfeed.ReasonUnknownSchema {
			report.UnknownSchema++
		}
	}
	core.LogDecision(givenName, "patch feed").Str("eln", eln).Time("generated", fi.Generated).Int("entries", len(fi.Patches)).
		Strs("offered", offered).Strs("applied", have).Strs("skipped", skipped).Int("local_patches", len(report.LocalPatches)).
		Msgf("Feed patches for %s: %d offered, %d applied, %d not offered", givenName, len(offered), len(have), len(skipped))
	recordAssessment(givenName, eln, fi.Generated, as, applied, len(report.LocalPatches))
	return report
}

// DailyFeedCheck is the patch part of the daily check: it downloads the
// index (the cache when that fails) and, for each instance that runs ELN 4
// or later, works out which global patches apply and are missing or
// behind, and remembers that for the status line and the dashboard. It
// never applies anything. An instance that is not running is not read (its
// patches would need a container started for the purpose); it is checked
// when it runs, and by `instance settings patch available`.
func DailyFeedCheck() {
	started := time.Now()
	var eligible []string
	for _, name := range core.AllInstances() {
		eln := core.GetELNVersion(name)
		switch {
		case core.IsRetired(name):
			core.LogDecision(name, "patch feed check").Str("choice", "skip").Str("reason", "retired").Msg("Not checking the patches of a retired instance")
		case eln == "unknown" || !patchfeed.ValidRelease(eln) || core.ELNBelowMinimum(eln):
			core.LogDecision(name, "patch feed check").Str("choice", "skip").Str("eln", eln).Str("reason", "not a readable ELN 4 release").
				Msg("Not checking the patches of an instance whose ELN version is unreadable or below 4")
		default:
			eligible = append(eligible, name)
		}
	}
	if len(eligible) == 0 {
		return
	}
	fi, err := LoadFeedIndex(RefreshAlways)
	if err != nil {
		return // LoadFeedIndex has warned
	}
	unknown := 0
	for _, e := range fi.Patches {
		if !e.KnownSchema() {
			unknown++
		}
	}
	if unknown > 0 {
		core.LogInstance("", zerolog.InfoLevel).Int("unknown_schema", unknown).
			Msgf("%d patch(es) of the feed use a newer schema; a newer %s is needed to see them (`%s system maintain update`).", unknown, core.NameCLI, core.CommandForCLI)
	}
	slices.Sort(eligible)
	for _, name := range eligible {
		running, err := ELNRunning(name)
		if err != nil || !running {
			reason := "eln is not running"
			if err != nil {
				reason = err.Error()
			}
			core.LogDecision(name, "patch feed check").Str("choice", "skip").Str("reason", reason).
				Msg("Not reading the patches of an instance whose eln does not run")
			continue
		}
		list, err := ListPatches(name)
		if err != nil {
			core.LogDebugErr(err, "Could not read the patches of %s for the daily check", name)
			continue
		}
		SyncLocalTrace(name, list)
		assessInstance(name, fi, list)
	}
	for _, c := range CriticalPatches() {
		core.LogInstance(c.Instance, zerolog.DebugLevel).Str("patch", c.ID).Msg(c.Message)
	}
	core.LogDecision("", "patch feed check").Strs("instances", eligible).Dur("took", time.Since(started)).Msg("Checked the patch feed")
}
