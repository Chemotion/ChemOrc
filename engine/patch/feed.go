package patch

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/patchfeed"
	"github.com/rs/zerolog"
)

// The ELN patch feed (engine/patchfeed has the format): chemOrc downloads the
// index from its own repository's patches branch, keeps the last copy in
// the work folder, and applies a feed patch through `chemotion patch` like
// any patch file, after checking the file's sha256 against the index.
// Nothing here applies a patch on its own: the daily check only remembers
// what it would offer.

// ErrNoFeedIndex: there is no index to work with (none could be
// downloaded and no copy is cached, or the installation is air-gapped
// without a local feed).
var ErrNoFeedIndex = errors.New("no patch index is available")

// ErrFeedNotPublished: the feed has no index yet (the server answers 404
// for it), and no copy is cached. That is no failure: there is nothing to
// offer. Any other trouble with the index stays an error.
var ErrFeedNotPublished = errors.New("no patches published yet")

// errNotFound is what a 404 of the network is, for errors.Is.
var errNotFound = errors.New("not found")

// FeedIndex is an index and where it came from.
type FeedIndex struct {
	*patchfeed.Index
	// Source is the URL, "cache" or the local folder.
	Source string
	// Dir is the local folder the files are read from (--from); "" for the
	// feed on the network.
	Dir string
	// Fetched is when the copy was downloaded (the cache file's time).
	Fetched time.Time
}

// How LoadFeedIndex treats the cache.
const (
	// RefreshAlways downloads the index, falling back to the cache.
	RefreshAlways = iota
	// RefreshIfOld downloads it when the cache is older than
	// core.PatchFeedCacheMaxAge.
	RefreshIfOld
	// RefreshNever reads only the cache.
	RefreshNever
)

// feedGet downloads url, at most limit bytes. Tests stub it, or call
// netFeedGet with a local test server.
var feedGet = netFeedGet

// netFeedGet fetches the index with core.NetGetBytes (one time limit
// for the whole request) and a patch file with core.DownloadFile (which
// keeps an unfinished download out of the way); refused when air-gapped.
// In tests it only reaches a local server.
func netFeedGet(url string, limit int64) ([]byte, error) {
	if testing.Testing() && !localURL(url) {
		return nil, core.ToError("tests don't download %s; stub feedGet or use a local server", url)
	}
	if core.Airgapped() {
		return nil, core.ToError("this installation is air-gapped; not downloading %s", url)
	}
	if strings.HasSuffix(url, ".patch") {
		return downloadFeedFile(url, limit)
	}
	body, status, err := core.NetGetBytes(url, nil, limit+1)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		if status == http.StatusNotFound {
			return nil, core.ToError("%s answered %d: %w", url, status, errNotFound)
		}
		return nil, core.ToError("%s answered %d", url, status)
	}
	if int64(len(body)) > limit {
		return nil, core.ToError("%s is larger than %d bytes", url, limit)
	}
	return body, nil
}

// downloadFeedFile downloads a patch file into a temporary folder and
// reads it back; the caller checks its sha256.
func downloadFeedFile(url string, limit int64) ([]byte, error) {
	dir, err := os.MkdirTemp("", "chemorc-feed-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	dest := filepath.Join(dir, "download.patch")
	if _, err := core.DownloadFile(url, dest); err != nil {
		return nil, err
	}
	if info, err := os.Stat(dest); err == nil && info.Size() > limit {
		return nil, core.ToError("%s is larger than %d bytes", url, limit)
	}
	return os.ReadFile(dest)
}

// localURL: a test server on this machine.
func localURL(url string) bool {
	return strings.HasPrefix(url, "http://127.0.0.1:") || strings.HasPrefix(url, "http://localhost:")
}

func feedCachePath() string { return core.WorkDir.Join(core.PatchFeedCacheFilename).String() }

// offlineWarned keeps the warning about a failed download to one per run.
var (
	offlineMu     sync.Mutex
	offlineWarned bool
)

// readFeedCache is the cached index, nil when there is none or it is
// unreadable.
func readFeedCache() *FeedIndex {
	path := feedCachePath()
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	idx, err := patchfeed.ParseIndex(content)
	if err != nil {
		core.LogDebugErr(err, "The cached patch index %s is unreadable", path)
		return nil
	}
	fetched := time.Time{}
	if info, err := os.Stat(path); err == nil {
		fetched = info.ModTime()
	}
	return &FeedIndex{Index: idx, Source: "cache", Fetched: fetched}
}

// writeFeedCache keeps content as the cached index (not under --dry-run).
func writeFeedCache(content []byte) {
	if core.DryRun() {
		return
	}
	path := feedCachePath()
	tmp := path + ".new"
	if err := os.WriteFile(tmp, content, core.PrivateFileMode); err != nil {
		core.LogDebugErr(err, "Could not cache the patch index in %s", path)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		core.LogDebugErr(err, "Could not cache the patch index in %s", path)
	}
}

// LoadFeedIndex is the feed's index: downloaded (by mode), or the cached
// copy when the download fails, which it warns about once per run. When
// air-gapped it reads only the cache.
func LoadFeedIndex(mode int) (*FeedIndex, error) {
	cached := readFeedCache()
	if core.Airgapped() {
		if cached == nil {
			return nil, core.ToError("%w: this installation is air-gapped; copy the feed's %s and patch files onto this machine and give their folder with --from (see %s)", ErrNoFeedIndex, core.PatchFeedIndexFilename, core.AirgapGuideURL)
		}
		core.LogDecision("", "patch index").Str("choice", "cache").Str("reason", "air-gapped").Time("fetched", cached.Fetched).
			Msg("Using the cached patch index: the installation is air-gapped")
		return cached, nil
	}
	switch {
	case mode == RefreshNever:
		if cached == nil {
			return nil, core.ToError("%w: no copy is cached yet (`%s instance settings patch available` downloads it)", ErrNoFeedIndex, core.CommandForCLI)
		}
		return cached, nil
	case mode == RefreshIfOld && cached != nil && time.Since(cached.Fetched) < core.PatchFeedCacheMaxAge:
		core.LogDecision("", "patch index").Str("choice", "cache").Str("reason", "younger than "+core.PatchFeedCacheMaxAge.String()).
			Time("fetched", cached.Fetched).Msg("Using the cached patch index")
		return cached, nil
	}
	started := time.Now()
	var content []byte
	var err error
	if core.GitHubFailedThisRun() {
		// one wait for GitHub per run is enough
		err = core.ToError("GitHub did not answer earlier in this run")
		core.LogDecision("", "patch index").Str("choice", "no download").Str("reason", "GitHub failed earlier in this run").
			Msg("Not asking GitHub for the patch index again in this run")
	} else {
		content, err = feedGet(core.PatchFeedIndexURL, core.PatchFeedMaxIndexBytes)
	}
	var idx *patchfeed.Index
	if err == nil {
		idx, err = patchfeed.ParseIndex(content)
	}
	if err == nil {
		writeFeedCache(content)
		if !ReadFeedState().NotPublished.IsZero() {
			changeFeedState(func(s *FeedState) { s.NotPublished = time.Time{} })
		}
		core.LogDecision("", "patch index").Str("choice", "downloaded").Str("url", core.PatchFeedIndexURL).
			Time("generated", idx.Generated).Int("entries", len(idx.Patches)).Dur("took", time.Since(started)).
			Msgf("Downloaded the patch index (generated %s, %d patches)", idx.Generated.Format(time.RFC3339), len(idx.Patches))
		return &FeedIndex{Index: idx, Source: core.PatchFeedIndexURL, Fetched: time.Now()}, nil
	}
	if cached == nil && errors.Is(err, errNotFound) {
		core.LogDecision("", "patch index").Str("choice", "none").Str("reason", "not published yet").Msg("The patch feed has no index yet")
		changeFeedState(func(s *FeedState) { s.NotPublished = time.Now().UTC() })
		return nil, ErrFeedNotPublished
	}
	offlineMu.Lock()
	warn := !offlineWarned
	offlineWarned = true
	offlineMu.Unlock()
	if cached == nil {
		if warn {
			core.LogWarn(err, "Could not download the patch index from %s, and there is no copy of it yet.", core.PatchFeedIndexURL)
		}
		return nil, core.ToError("%w: %w", ErrNoFeedIndex, err)
	}
	if warn {
		core.LogWarn(err, "Could not download the patch index from %s; using the copy from %s.", core.PatchFeedIndexURL, cached.Fetched.Format("2006-01-02 15:04"))
	}
	core.LogDecision("", "patch index").Str("choice", "cache").Str("reason", "download failed: "+err.Error()).Time("fetched", cached.Fetched).
		Msg("Using the cached patch index")
	return cached, nil
}

// LoadLocalFeed reads a feed copied onto an air-gapped machine: index.yml
// in folder (or in its patches/ folder), with the patch files next to it.
// A copy newer than the cached index replaces it.
func LoadLocalFeed(folder string) (*FeedIndex, error) {
	dir := folder
	path := filepath.Join(dir, core.PatchFeedIndexFilename)
	if !core.ExistingFile(path) {
		dir = filepath.Join(folder, core.PatchFeedFolder)
		path = filepath.Join(dir, core.PatchFeedIndexFilename)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, core.ToError("there is no %s in %s (nor in its %s folder): %w", core.PatchFeedIndexFilename, folder, core.PatchFeedFolder, err)
	}
	idx, err := patchfeed.ParseIndex(content)
	if err != nil {
		return nil, core.ToError("%s: %w", path, err)
	}
	if cached := readFeedCache(); cached == nil || idx.Generated.After(cached.Generated) {
		writeFeedCache(content)
	}
	core.LogDecision("", "patch index").Str("choice", "local").Str("folder", dir).Time("generated", idx.Generated).Int("entries", len(idx.Patches)).
		Msgf("Using the patch index in %s (generated %s)", dir, idx.Generated.Format(time.RFC3339))
	return &FeedIndex{Index: idx, Source: dir, Dir: dir, Fetched: time.Now()}, nil
}

// readFeedFile is the content of e's file, from the local folder or the
// network, checked against the index's sha256.
func readFeedFile(fi *FeedIndex, e *patchfeed.Entry) ([]byte, error) {
	if !patchfeed.ValidFileName(e.File) {
		return nil, core.ToError("the index names the file %q for %s", e.File, e.ID)
	}
	var content []byte
	var err error
	where := core.PatchFeedRawURL + e.File
	if fi.Dir != "" {
		where = filepath.Join(fi.Dir, filepath.FromSlash(e.File))
		content, err = os.ReadFile(where)
	} else {
		content, err = feedGet(where, core.PatchFeedMaxFileBytes)
	}
	if err != nil {
		return nil, core.ToError("could not read %s v%d from %s: %w", e.ID, e.Version, where, err)
	}
	if sum := patchfeed.SHA256(content); sum != e.SHA256 {
		core.LogDecision("", "patch file").Str("choice", "refuse").Str("patch", e.ID).Str("want", e.SHA256).Str("got", sum).
			Str("reason", "sha256 mismatch").Msgf("Refusing %s v%d: its sha256 does not match the index", e.ID, e.Version)
		return nil, core.ToError("%s v%d from %s does not match the index (sha256 %s, the index says %s); it was not used", e.ID, e.Version, where, sum, e.SHA256)
	}
	return content, nil
}

// FeedPatches are the feed patches an instance has applied, by id: the
// entries of `chemotion patch list` whose subject is "<id> v<n>: …", not
// reverted (the highest version, if several are).
func FeedPatches(list PatchList) map[string]int {
	out := map[string]int{}
	for _, p := range list.Patches {
		if p.Reverted {
			continue
		}
		if id, v, _, ok := patchfeed.ParseSubject(p.Subject); ok && v > out[id] {
			out[id] = v
		}
	}
	return out
}

// feedEntryOf is the list entry that holds id (any version, not reverted).
func feedEntryOf(list PatchList, id string) (PatchEntry, int, bool) {
	for _, p := range list.Patches {
		if p.Reverted {
			continue
		}
		if pid, v, _, ok := patchfeed.ParseSubject(p.Subject); ok && pid == id {
			return p, v, true
		}
	}
	return PatchEntry{}, 0, false
}

// The state of the daily check: per instance, what it would offer. Kept in
// the work folder, not chem_orc.yml (the dashboard locks that).

// FeedOffer is a feed patch offered to an instance.
type FeedOffer struct {
	ID            string   `json:"id"`
	Version       int      `json:"version"`
	Applied       int      `json:"applied,omitempty"`
	Subject       string   `json:"subject"`
	Severity      string   `json:"severity"`
	ChainSeverity string   `json:"chainSeverity"`
	Advisory      string   `json:"advisory,omitempty"`
	Replaces      []string `json:"replaces,omitempty"`
}

// InstanceFeedState is what the last check found for one instance.
type InstanceFeedState struct {
	ELN          string         `json:"eln"`
	Checked      time.Time      `json:"checked"`
	Offers       []FeedOffer    `json:"offers"`
	Applied      map[string]int `json:"applied"`
	LocalPatches int            `json:"localPatches"`
}

// FeedState is the file's content.
type FeedState struct {
	Generated time.Time                    `json:"generated"`
	Instances map[string]InstanceFeedState `json:"instances"`
	// NotPublished is when the feed was last found to have no index yet
	// (zero: it has one, or was never asked).
	NotPublished time.Time `json:"notPublished,omitzero"`
}

func feedStatePath() string { return core.WorkDir.Join(core.PatchFeedStateFilename).String() }

// ReadFeedState reads what the checks found; an empty state when there is
// none.
func ReadFeedState() FeedState {
	state := FeedState{Instances: map[string]InstanceFeedState{}}
	content, err := os.ReadFile(feedStatePath())
	if err != nil {
		return state
	}
	if err := json.Unmarshal(content, &state); err != nil {
		core.LogDebugErr(err, "%s is unreadable; starting it again", core.PatchFeedStateFilename)
		return FeedState{Instances: map[string]InstanceFeedState{}}
	}
	if state.Instances == nil {
		state.Instances = map[string]InstanceFeedState{}
	}
	return state
}

// changeFeedState changes the state under a lock on the file (checks of
// several processes can end at once). Nothing under --dry-run.
func changeFeedState(change func(*FeedState)) {
	if core.DryRun() {
		return
	}
	file, err := os.OpenFile(feedStatePath(), os.O_RDWR|os.O_CREATE, core.PrivateFileMode)
	if err != nil {
		core.LogDebugErr(err, "Could not open %s", core.PatchFeedStateFilename)
		return
	}
	defer file.Close()
	if err := core.LockFileBlocking(file); err != nil {
		core.LogDebugErr(err, "Could not lock %s", core.PatchFeedStateFilename)
		return
	}
	defer func() { _ = core.UnlockFile(file) }()
	state := FeedState{Instances: map[string]InstanceFeedState{}}
	if content, err := io.ReadAll(file); err == nil && len(content) > 0 {
		_ = json.Unmarshal(content, &state)
	}
	if state.Instances == nil {
		state.Instances = map[string]InstanceFeedState{}
	}
	change(&state)
	content, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return
	}
	if err := file.Truncate(0); err == nil {
		if _, err := file.WriteAt(content, 0); err != nil {
			core.LogDebugErr(err, "Could not write %s", core.PatchFeedStateFilename)
		}
	}
}

// offersOf are the offered patches of an assessment.
func offersOf(as []patchfeed.Assessment) []FeedOffer {
	offers := []FeedOffer{}
	for _, a := range as {
		if !a.Offered {
			continue
		}
		offers = append(offers, FeedOffer{ID: a.Entry.ID, Version: a.Entry.Version, Applied: a.Applied, Subject: a.Entry.Subject,
			Severity: a.Entry.Severity, ChainSeverity: a.ChainSeverity, Advisory: a.Entry.Advisory, Replaces: a.Replaces})
	}
	return offers
}

// recordAssessment remembers what the instance is offered.
func recordAssessment(givenName, eln string, generated time.Time, as []patchfeed.Assessment, applied map[string]int, local int) {
	changeFeedState(func(s *FeedState) {
		s.Generated = generated
		s.Instances[givenName] = InstanceFeedState{ELN: eln, Checked: time.Now().UTC(), Offers: offersOf(as), Applied: applied, LocalPatches: local}
	})
}

// FeedPatchesLost names the feed patches an instance had applied when it
// was last checked: an upgrade or a reset of its app volume loses them.
func FeedPatchesLost(givenName string) []string {
	st, ok := ReadFeedState().Instances[givenName]
	if !ok {
		return nil
	}
	var out []string
	for id, v := range st.Applied {
		out = append(out, core.ToSprintf("%s v%d", id, v))
	}
	sort.Strings(out)
	return out
}

// AfterFreshAppVolume is called when an instance's app volume starts
// fresh (an upgrade, `instance maintain reset`): its local-patch trace is
// cleared, and what it is offered is worked out again from the cached
// index for its (new) ELN version, with nothing applied. It reports
// whether the trace changed; the caller writes the configuration then.
func AfterFreshAppVolume(givenName string) (traceChanged bool) {
	if lost := LocalPatches(givenName); len(lost) > 0 {
		core.LogDecision(givenName, "local patches").Str("choice", "clear").Int("count", len(lost)).
			Str("reason", "the app volume starts fresh").Msgf("Cleared the record of %d local patch(es) of %s: its app volume starts fresh", len(lost), givenName)
		setLocalPatches(givenName, nil)
		traceChanged = true
	}
	cached := readFeedCache()
	eln := core.GetELNVersion(givenName)
	if cached == nil {
		changeFeedState(func(s *FeedState) { delete(s.Instances, givenName) })
		return traceChanged
	}
	as := cached.Assess(eln, map[string]int{})
	recordAssessment(givenName, eln, cached.Generated, as, map[string]int{}, 0)
	if offers := offersOf(as); len(offers) > 0 {
		var ids []string
		for _, o := range offers {
			ids = append(ids, o.ID)
		}
		core.LogInstance(givenName, zerolog.InfoLevel).Strs("offered", ids).
			Msgf("Feed patches for ELN %s of %s: %s (`%s instance settings patch available`).", eln, givenName, strings.Join(ids, ", "), core.CommandForCLI)
	}
	return traceChanged
}

// ForgetFeedState drops an instance from the state (it was removed).
func ForgetFeedState(givenName string) {
	changeFeedState(func(s *FeedState) { delete(s.Instances, givenName) })
}

// CriticalLine is the warning for one critical feed patch of an instance.
type CriticalLine struct {
	Instance string `json:"instance"`
	ID       string `json:"id"`
	Subject  string `json:"subject"`
	Message  string `json:"message"`
}

// CriticalPatches are the critical warnings the last checks left: a
// global, applicable patch of severity critical that an existing,
// not-retired instance does not have at its latest version. Patches that
// are critical only through their chain show as critical in the lists,
// but the line names the critical patch, whose `add --feed` brings them.
func CriticalPatches() []CriticalLine {
	state := ReadFeedState()
	names := make([]string, 0, len(state.Instances))
	for name := range state.Instances {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []CriticalLine
	for _, name := range names {
		if !core.Conf.IsSet(core.JoinKey(core.InstancesWord, name)) || core.IsRetired(name) {
			continue
		}
		for _, o := range state.Instances[name].Offers {
			if o.Severity != patchfeed.SeverityCritical {
				continue
			}
			out = append(out, CriticalLine{Instance: name, ID: o.ID, Subject: o.Subject,
				Message: core.ToSprintf("CRITICAL patch %s for %s: %s. Apply: %s instance settings patch add --feed %s --name %s", o.ID, name, o.Subject, core.CommandForCLI, o.ID, name)})
		}
	}
	return out
}

// InstanceOffers is what the last check offered the instance, and how many
// local patches it had; ok is false when it was never checked.
func InstanceOffers(givenName string) (offers []FeedOffer, localPatches int, checked time.Time, ok bool) {
	st, ok := ReadFeedState().Instances[givenName]
	return st.Offers, st.LocalPatches, st.Checked, ok
}

// FeedNotPublished tells whether the last check found that the feed has no
// index yet.
func FeedNotPublished() bool {
	return !ReadFeedState().NotPublished.IsZero()
}

// FeedIndexCached is the cached patch index, nil when there is none.
func FeedIndexCached() *FeedIndex {
	fi, err := LoadFeedIndex(RefreshNever)
	if err != nil {
		return nil
	}
	return fi
}

// ParseFeedSubject reads "<id> v<n>: …", the subject of an applied feed
// patch.
func ParseFeedSubject(subject string) (id string, version int, ok bool) {
	id, version, _, ok = patchfeed.ParseSubject(subject)
	return
}
