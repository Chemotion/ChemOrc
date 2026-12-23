package engine

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
)

// withComposeVersions runs a test with OrderVersions/ElnComposeURLs as
// given, the embedded payload present or not, and state.latest_eln set to
// latestEln ("" leaves it unset).
func withComposeVersions(t *testing.T, order []string, urls map[string]string, embedded bool, latestEln string) {
	t.Helper()
	origConf, origFS := core.Conf, config.DefaultConfigsFS
	origOrder, origURLs := core.OrderVersions, core.ElnComposeURLs
	t.Cleanup(func() {
		core.Conf, config.DefaultConfigsFS = origConf, origFS
		core.OrderVersions, core.ElnComposeURLs = origOrder, origURLs
	})
	core.Conf = core.NewSafeViper()
	if latestEln != "" {
		core.Conf.Set(core.JoinKey(core.StateWord, "latest_eln"), latestEln)
	}
	config.DefaultConfigsFS = nil
	if embedded {
		config.DefaultConfigsFS = fstest.MapFS{"payload/compose.yml": &fstest.MapFile{Data: []byte("services: {}\n")}}
	}
	if order != nil {
		core.OrderVersions, core.ElnComposeURLs = order, urls
	}
}

func sourceSummary(l ComposeSourceList) []string {
	var out []string
	for _, s := range l.Sources {
		entry := s.Kind + ":" + s.Version
		if s.Current {
			entry += ":current"
		}
		if !s.Selectable {
			entry += ":not-selectable"
		}
		out = append(out, entry)
	}
	return out
}

// The list: the built-in file first (the default, "embedded"), the other
// shipped versions with a pinned URL (for an upgrade only those not older
// than the instance's, its own marked current), a newer ELN than this
// chemOrc ships as a not-selectable note, the own file last. The pinned URL
// of the built-in version is never offered next to it.
func TestComposeSources(t *testing.T) {
	builtIn := core.LatestForThisCLIRelease
	order := []string{"4.0.1", builtIn, "4.0.3"}
	urls := map[string]string{
		"4.0.1": "https://example.org/4.0.1.yml",
		builtIn: "https://example.org/" + builtIn + ".yml",
		"4.0.3": "https://example.org/4.0.3.yml",
	}
	for _, tc := range []struct {
		name, purpose, current, latest string
		order                          []string
		want                           []string
	}{
		{"new, shipped versions only", ComposeForNew, "", "", nil,
			[]string{"built-in:" + builtIn, "own:"}},
		{"new, every pinned version", ComposeForNew, "", "", order,
			[]string{"built-in:" + builtIn, "pinned:4.0.1", "pinned:4.0.3", "own:"}},
		{"upgrade from 4.0.1: current marked, nothing older", ComposeForUpgrade, "4.0.1", "", order,
			[]string{"built-in:" + builtIn, "pinned:4.0.1:current", "pinned:4.0.3", "own:"}},
		{"upgrade from the built-in version", ComposeForUpgrade, builtIn, "", order,
			[]string{"built-in:" + builtIn + ":current", "pinned:4.0.3", "own:"}},
		{"upgrade from newer than built-in: built-in not selectable", ComposeForUpgrade, "4.0.3", "", order,
			[]string{"built-in:" + builtIn + ":not-selectable", "pinned:4.0.3:current", "own:"}},
		{"upgrade from ELN 3: every version", ComposeForUpgrade, "3.1.5", "", order,
			[]string{"built-in:" + builtIn, "pinned:4.0.1", "pinned:4.0.3", "own:"}},
		{"upgrade from an unreadable version: every version", ComposeForUpgrade, "unknown", "", order,
			[]string{"built-in:" + builtIn, "pinned:4.0.1", "pinned:4.0.3", "own:"}},
		{"newer ELN found: a note, never selectable", ComposeForUpgrade, "3.1.5", "4.9.0", nil,
			[]string{"built-in:" + builtIn, "newer:4.9.0:not-selectable", "own:"}},
		{"newer ELN found for a new instance", ComposeForNew, "", "4.9.0", nil,
			[]string{"built-in:" + builtIn, "newer:4.9.0:not-selectable", "own:"}},
		{"release check found the built-in version: no note", ComposeForNew, "", builtIn, nil,
			[]string{"built-in:" + builtIn, "own:"}},
		{"release check found a shipped pinned version: no note", ComposeForNew, "", "4.0.3", order,
			[]string{"built-in:" + builtIn, "pinned:4.0.1", "pinned:4.0.3", "own:"}},
		{"release check found ELN 3: no note", ComposeForNew, "", "3.9.0", nil,
			[]string{"built-in:" + builtIn, "own:"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withComposeVersions(t, tc.order, urls, true, tc.latest)
			list := ComposeSources(tc.purpose, tc.current)
			if got := sourceSummary(list); strings.Join(got, " ") != strings.Join(tc.want, " ") {
				t.Errorf("sources = %v, want %v", got, tc.want)
			}
			if list.Sources[0].Value != core.ComposeEmbedded {
				t.Errorf("first = %q, want %q", list.Sources[0].Value, core.ComposeEmbedded)
			}
			if def := list.Find(list.Default); def == nil || !def.Selectable {
				t.Errorf("default %q is not a selectable source", list.Default)
			}
			for _, s := range list.Sources {
				if s.Kind == ComposeSourcePinned && s.Version == builtIn {
					t.Errorf("the built-in version is offered again by its pinned URL: %+v", s)
				}
				if s.Value == core.LatestReleaseComposeURL {
					t.Errorf("the latest release's compose file is offered: %+v", s)
				}
				if s.Kind == ComposeSourcePinned && s.Value != urls[s.Version] {
					t.Errorf("pinned %s = %q, want %q", s.Version, s.Value, urls[s.Version])
				}
				if s.Current != strings.Contains(s.Label, "(current version)") {
					t.Errorf("current marking and label disagree: %+v", s)
				}
			}
			for _, s := range list.Selectable() {
				if s.Kind == ComposeSourceNewer {
					t.Errorf("a newer ELN is selectable: %+v", s)
				}
			}
			if newer := list.Newer(); (newer != nil) != (tc.latest == "4.9.0") {
				t.Errorf("Newer() = %+v", newer)
			} else if newer != nil && (!strings.Contains(newer.Label, "4.9.0") || !strings.Contains(newer.Label, "system maintain update") || newer.Value != "") {
				t.Errorf("newer entry = %+v", newer)
			}
		})
	}
}

// The labels say what the user gets in plain words.
func TestComposeSourcesLabels(t *testing.T) {
	withComposeVersions(t, nil, nil, true, "")
	list := ComposeSources(ComposeForNew, "")
	if got := list.Sources[0].Label; !strings.Contains(got, "ELN "+core.LatestForThisCLIRelease) || !strings.Contains(got, "no download") {
		t.Errorf("built-in label = %q", got)
	}
	if got := list.Sources[len(list.Sources)-1]; got.Kind != ComposeSourceOwn || got.Value != "" || got.Label != "A compose file of your own (path or URL)" {
		t.Errorf("own entry = %+v", got)
	}
}

// Without the embedded payload (tests only) the pinned file of the built-in
// version stands in.
func TestComposeSourcesWithoutEmbedded(t *testing.T) {
	withComposeVersions(t, nil, nil, false, "")
	list := ComposeSources(ComposeForNew, "")
	want := core.ElnComposeURLs[core.LatestForThisCLIRelease]
	if list.Default != want || list.Sources[0].Value != want {
		t.Errorf("default = %q, first = %+v, want %q", list.Default, list.Sources[0], want)
	}
}

func TestComposeSourceKindOf(t *testing.T) {
	for use, want := range map[string]string{
		core.ComposeEmbedded:                              ComposeSourceBuiltIn,
		core.ElnComposeURLs[core.LatestForThisCLIRelease]: ComposeSourcePinned,
		core.LatestReleaseComposeURL:                      ComposeSourceOwn,
		"/home/me/compose.yml":                            ComposeSourceOwn,
		"https://example.org/compose.yml":                 ComposeSourceOwn,
	} {
		if got := ComposeSourceKindOf(use); got != want {
			t.Errorf("ComposeSourceKindOf(%q) = %q, want %q", use, got, want)
		}
	}
	if got := composeSourceReason(core.ComposeEmbedded); !strings.Contains(got, "no download") {
		t.Errorf("reason of the built-in file = %q", got)
	}
}

// ELN 3.1.5's compose file is embedded for the takeover only: it is never
// offered for an install, upgrade or rollback.
func TestChemCLIComposeNotOffered(t *testing.T) {
	for _, purpose := range []string{ComposeForNew, ComposeForUpgrade} {
		for _, s := range ComposeSources(purpose, "3.1.4").Sources {
			if strings.Contains(s.Label, "3.1.5") || strings.Contains(s.Version, "3.1.5") || strings.Contains(s.Value, "chemcli") || strings.Contains(s.Value, core.ChemCLIComposeCommits["3.1.5"]) {
				t.Errorf("ELN 3.1.5 offered: %+v", s)
			}
		}
	}
	for _, version := range core.OrderVersions {
		if core.ELNBelowMinimum(version) {
			t.Errorf("OrderVersions offers ELN %s", version)
		}
	}
	for version := range core.ElnComposeURLs {
		if core.ELNBelowMinimum(version) {
			t.Errorf("ElnComposeURLs offers ELN %s", version)
		}
	}
}
