package engine

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
	vercompare "github.com/hashicorp/go-version"
)

// What a compose source list is for.
const (
	// ComposeForNew: creating an instance (or exporting a parcel): every
	// ELN version this chemOrc ships.
	ComposeForNew = "new"
	// ComposeForUpgrade: upgrading an instance: the built-in version and
	// the shipped versions not older than the instance's.
	ComposeForUpgrade = "upgrade"
)

// The kinds of ComposeSource.
const (
	// ComposeSourceBuiltIn: the compose file built into this chemOrc
	// (core.ComposeEmbedded); needs no network.
	ComposeSourceBuiltIn = "built-in"
	// ComposeSourcePinned: another ELN version this chemOrc supports, by
	// its pinned compose URL (core.ElnComposeURLs).
	ComposeSourcePinned = "pinned"
	// ComposeSourceNewer: a newer ELN found by the release check. Never
	// selectable: it needs a newer chemOrc first.
	ComposeSourceNewer = "newer"
	// ComposeSourceOwn: a compose file the user names (path or URL).
	ComposeSourceOwn = "own"
)

// ComposeSource is one entry of the list of compose sources for creating or
// upgrading an instance. Value is what goes into "use" (--use, the API's
// "use"); the own-file entry has none (the user gives it), nor has the
// not-selectable newer-ELN entry.
type ComposeSource struct {
	Kind       string `json:"kind"`
	Value      string `json:"value,omitempty"`
	Version    string `json:"version,omitempty"`
	Label      string `json:"label"`
	Current    bool   `json:"current,omitempty"`
	Selectable bool   `json:"selectable"`
}

// ComposeSourceList is the one list of compose sources the CLI menu, the
// flag defaults, the API and the dashboard use. Default is the Value
// chosen when nothing is named.
type ComposeSourceList struct {
	Default string          `json:"default"`
	Sources []ComposeSource `json:"sources"`
}

// Newer is the not-selectable entry for a newer ELN than this chemOrc
// ships, or nil.
func (l ComposeSourceList) Newer() *ComposeSource {
	for i := range l.Sources {
		if l.Sources[i].Kind == ComposeSourceNewer {
			return &l.Sources[i]
		}
	}
	return nil
}

// Selectable is the entries that can be chosen, in order.
func (l ComposeSourceList) Selectable() []ComposeSource {
	var out []ComposeSource
	for _, s := range l.Sources {
		if s.Selectable {
			out = append(out, s)
		}
	}
	return out
}

// ComposeSources lists the compose sources for purpose (ComposeForNew or
// ComposeForUpgrade) of an instance now at currentVersion ("" or unreadable
// for none). chemOrc installs only the ELN versions it ships: the built-in
// compose file first (the default), then the other versions of
// OrderVersions with a pinned URL (for an upgrade only those not older than
// currentVersion), then, when the release check found a newer ELN, a
// not-selectable entry saying to update chemOrc first, then the user's own
// file. The entry of currentVersion is marked Current. Pure: it reads the
// configuration only.
func ComposeSources(purpose, currentVersion string) ComposeSourceList {
	list := ComposeSourceList{Default: core.ComposeEmbedded}
	builtIn := core.LatestForThisCLIRelease
	now, errNow := vercompare.NewVersion(currentVersion)
	isCurrent := func(version string) bool {
		v, err := vercompare.NewVersion(version)
		return errNow == nil && err == nil && v.Equal(now)
	}
	withCurrent := func(label, version string) string {
		if isCurrent(version) {
			return label + " (current version)"
		}
		return label
	}
	builtInValue := core.ComposeEmbedded
	if config.DefaultConfigsFS == nil {
		// no embedded payload (only in tests): the pinned file of the
		// same version stands in
		builtInValue = core.ElnComposeURLs[builtIn]
		list.Default = builtInValue
	}
	list.Sources = append(list.Sources, ComposeSource{
		Kind:       ComposeSourceBuiltIn,
		Value:      builtInValue,
		Version:    builtIn,
		Label:      withCurrent(core.ToSprintf("ELN %s — built into this %s (no download)", builtIn, core.NameCLI), builtIn),
		Current:    isCurrent(builtIn),
		Selectable: true,
	})
	for _, version := range core.OrderVersions {
		url := core.ElnComposeURLs[version]
		if version == builtIn || url == "" || core.ELNBelowMinimum(version) {
			continue
		}
		planned, errPlanned := vercompare.NewVersion(version)
		if errPlanned != nil {
			continue
		}
		if purpose == ComposeForUpgrade && errNow == nil && planned.LessThan(now) {
			continue
		}
		list.Sources = append(list.Sources, ComposeSource{
			Kind:       ComposeSourcePinned,
			Value:      url,
			Version:    version,
			Label:      withCurrent(core.ToSprintf("ELN %s — supported by this %s (downloads its compose file)", version, core.NameCLI), version),
			Current:    isCurrent(version),
			Selectable: true,
		})
	}
	if latest := NewerELNThanShipped(); latest != "" {
		list.Sources = append(list.Sources, ComposeSource{
			Kind:    ComposeSourceNewer,
			Version: latest,
			Label:   core.ToSprintf("ELN %s is available — update %s first (`%s system maintain update`)", latest, core.NameCLI, core.CommandForCLI),
		})
	}
	list.Sources = append(list.Sources, ComposeSource{
		Kind:       ComposeSourceOwn,
		Label:      "A compose file of your own (path or URL)",
		Selectable: true,
	})
	return list
}

// NewerELNThanShipped is the ELN version the release check found when it is
// newer than every version this chemOrc ships, else "".
func NewerELNThanShipped() string {
	latest := core.Conf.GetString(core.JoinKey(core.StateWord, "latest_eln"))
	if latest == "" || core.ELNBelowMinimum(latest) {
		return ""
	}
	found, err := vercompare.NewVersion(latest)
	if err != nil {
		return ""
	}
	shipped := append([]string{core.LatestForThisCLIRelease}, core.OrderVersions...)
	for _, version := range shipped {
		if have, errHave := vercompare.NewVersion(version); errHave == nil && !found.GreaterThan(have) {
			return ""
		}
	}
	return latest
}

// ComposeSourceKindOf is the kind of the compose source use names:
// ComposeSourceBuiltIn, ComposeSourcePinned or ComposeSourceOwn.
func ComposeSourceKindOf(use string) string {
	switch {
	case use == core.ComposeEmbedded:
		return ComposeSourceBuiltIn
	case ComposeTargetVersion(use) != "":
		return ComposeSourcePinned
	}
	return ComposeSourceOwn
}

// composeSourceReason says, for the decision line of a create or an
// upgrade, why the compose file at use pins the version it does.
func composeSourceReason(use string) string {
	switch {
	case use == core.ComposeEmbedded:
		return "the compose file built into this " + core.NameCLI + " (ELN " + core.LatestForThisCLIRelease + ", no download)"
	case ComposeTargetVersion(use) != "":
		return "the pinned compose file of ELN " + ComposeTargetVersion(use) + ", a version this " + core.NameCLI + " supports (downloaded)"
	case core.ExistingFile(use):
		return "a compose file of your own, given by path; its version is read from its image"
	}
	return "a compose file of your own, given by URL; its version is read from its image"
}
