package patch

import (
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/patchfeed"
)

// Local patches are the patches an admin adds from a file or a repository
// commit rather than from the feed. They end up on the same stack of
// commits as feed patches, and chemOrc does not check whether the two fit
// together: it keeps a trace of the local ones in the instance's section
// of chem_orc.yml (core.LocalPatchesKey) and warns before mixing them,
// leaving the admin to make sure they are compatible. `chemotion patch
// list` is what counts: reading it brings the trace up to date.

// LocalPatch is one entry of the trace: the commit in the app volume, its
// subject, where it came from (a file name, <repo-url>@<sha>, or
// core.LocalPatchSourceFound) and when chemOrc recorded it.
type LocalPatch struct {
	SHA     string `mapstructure:"sha" json:"sha" yaml:"sha"`
	Subject string `mapstructure:"subject" json:"subject" yaml:"subject"`
	Source  string `mapstructure:"source" json:"source" yaml:"source"`
	Added   string `mapstructure:"added" json:"added" yaml:"added"`
}

func localPatchesKey(givenName string) string {
	return core.JoinKey(core.InstancesWord, givenName, core.LocalPatchesKey)
}

// LocalPatches is the trace of an instance's local patches.
func LocalPatches(givenName string) []LocalPatch {
	var out []LocalPatch
	if err := core.Conf.UnmarshalKey(localPatchesKey(givenName), &out); err != nil {
		core.LogDebugErr(err, "The local patches of %s in %s are unreadable", givenName, core.DefaultConfigFilepath)
		return nil
	}
	return out
}

// setLocalPatches replaces the trace; an empty one removes the key. The
// caller writes the configuration.
func setLocalPatches(givenName string, patches []LocalPatch) {
	key := localPatchesKey(givenName)
	if len(patches) == 0 {
		if core.Conf.IsSet(key) {
			_ = core.Conf.Replace(key, nil)
		}
		return
	}
	list := make([]any, 0, len(patches))
	for _, p := range patches {
		list = append(list, map[string]any{"sha": p.SHA, "subject": p.Subject, "source": p.Source, "added": p.Added})
	}
	core.Conf.Set(key, list)
}

// sameCommit reports whether two (possibly abbreviated) SHAs name the same
// commit.
func sameCommit(a, b string) bool {
	return a != "" && b != "" && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a))
}

// isLocal reports whether a list entry is a local patch: in effect and not
// a feed patch.
func isLocal(p PatchEntry) bool {
	if p.Reverted {
		return false
	}
	_, _, _, feed := patchfeed.ParseSubject(p.Subject)
	return !feed
}

// sourceOf is where the image says a patch came from: its `from:` line is
// "<file> <sha>" for a file, "<repo-url> <sha>" for a commit.
func sourceOf(p PatchEntry) string {
	fields := strings.Fields(p.Source)
	switch {
	case len(fields) == 0:
		return core.LocalPatchSourceFound
	case len(fields) >= 2 && strings.Contains(fields[0], "://"):
		return fields[0] + "@" + fields[1]
	default:
		return fields[0]
	}
}

// syncLocalTrace brings the trace of an instance up to date with its
// patch list: a local patch not in the trace is added (as added if it is
// in addedNow, else as found), an entry whose commit is gone or reverted
// is dropped; both are logged. It reports whether the trace changed; the
// caller writes the configuration.
func syncLocalTrace(givenName string, list PatchList, addedNow map[string]bool) bool {
	trace := LocalPatches(givenName)
	now := time.Now().UTC().Format(time.RFC3339)
	var kept []LocalPatch
	changed := false
	for _, t := range trace {
		found := false
		for _, p := range list.Patches {
			if sameCommit(p.SHA, t.SHA) && isLocal(p) {
				found = true
				break
			}
		}
		if found {
			kept = append(kept, t)
			continue
		}
		changed = true
		core.LogDecision(givenName, "local patches").Str("choice", "drop").Str("sha", t.SHA).Str("subject", t.Subject).
			Str("reason", "no longer in effect in the app volume").Msgf("Dropped the local patch %s (%s) from the record of %s: it is gone or reverted", t.SHA, t.Subject, givenName)
	}
	for _, p := range list.Patches {
		if !isLocal(p) {
			continue
		}
		known := false
		for _, t := range kept {
			if sameCommit(p.SHA, t.SHA) {
				known = true
				break
			}
		}
		if known {
			continue
		}
		source := core.LocalPatchSourceFound
		if addedNow[p.SHA] {
			source = sourceOf(p)
		}
		kept = append(kept, LocalPatch{SHA: p.SHA, Subject: p.Subject, Source: source, Added: now})
		changed = true
		core.LogDecision(givenName, "local patches").Str("choice", "add").Str("sha", p.SHA).Str("subject", p.Subject).Str("source", source).
			Str("reason", map[bool]string{true: "added now", false: "found in the patch list"}[addedNow[p.SHA]]).
			Msgf("Recorded the local patch %s (%s) of %s", p.SHA, p.Subject, givenName)
	}
	if changed {
		setLocalPatches(givenName, kept)
	}
	return changed
}

// SyncLocalTrace brings the trace up to date after reading the patch
// list, and saves it when it changed (a read-only command saves it only
// while no other chemOrc process holds the configuration).
func SyncLocalTrace(givenName string, list PatchList) {
	if core.DryRun() {
		return
	}
	if syncLocalTrace(givenName, list, nil) {
		core.WriteConfigIfUnlocked("the local patches of " + givenName)
	}
}

// saveTraceAfterChange reads the patch list after a change, records the
// patches that are new since before (addedSince: their SHAs are not in
// before) with their source, and writes the configuration.
func saveTraceAfterChange(givenName string, before PatchList, recordNew bool) {
	if core.DryRun() {
		return
	}
	after, err := ListPatches(givenName)
	if err != nil {
		core.LogWarn(err, "Could not read the patches of %s after the change; the record of its local patches is updated at the next `instance settings patch list`.", givenName)
		return
	}
	added := map[string]bool{}
	if recordNew {
		for _, p := range after.Patches {
			isNew := true
			for _, q := range before.Patches {
				if sameCommit(p.SHA, q.SHA) {
					isNew = false
					break
				}
			}
			added[p.SHA] = isNew
		}
	}
	if syncLocalTrace(givenName, after, added) {
		if err := core.WriteConfig(false); err != nil {
			core.LogWarn(err, "Could not save the record of the local patches of %s", givenName)
		}
	}
	refreshInstanceState(givenName, after)
}

// refreshInstanceState works out again what the instance is offered, from
// the cached index, after its patches changed.
func refreshInstanceState(givenName string, list PatchList) {
	cached := readFeedCache()
	if cached == nil {
		return
	}
	eln := core.GetELNVersion(givenName)
	applied := FeedPatches(list)
	recordAssessment(givenName, eln, cached.Generated, cached.Assess(eln, applied), applied, len(LocalPatches(givenName)))
}
