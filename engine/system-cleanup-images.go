package engine

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	"go.yaml.in/yaml/v3"
)

// Image cleanup (GitHub #45). `system maintain cleanup` and
// the dashboard's cleanup view offer images in two groups:
//   - tracked: in the record (core.ImageRecord) and no longer referenced
//     by this installation: "this installation's, no longer used",
//     selected by default;
//   - untracked: Chemotion images this installation didn't use (they carry
//     ImageServiceLabel, or the history list names them): another chemOrc
//     folder, chemCLI 0.2, or pulled by hand; not selected by default, and
//     a warning before the final yes.
//
// Nothing else is ever listed. What always stays, checked again at removal
// time: an image any container on the host uses (`docker ps -a`, running or
// stopped, any project); what this installation references now (its
// compose files, the matrix rows of its ELN versions, the helper and proxy
// image constants); on an air-gapped installation, each service's
// previous_image and the previous ELN release's images. Images are grouped
// by ID: a group goes only if none of its tags is kept. Removal is by ID
// (or by its tags when it has several: Docker refuses an ID with several
// tags without --force), never `prune`, never --force.

// ImageCandidate is one image (an image ID and every tag it carries) that
// cleanup may offer. Reason says why it is offered.
type ImageCandidate struct {
	ID      string   `json:"id"`
	Refs    []string `json:"refs"`
	Size    int64    `json:"size"`
	Created string   `json:"created"`
	Tracked bool     `json:"tracked"`
	// General: a general-purpose image (an official library image such as
	// postgres or nginx, or one only chemOrc's helpers named): other
	// software on the host may use it too.
	General bool   `json:"general"`
	Reason  string `json:"reason"`
}

// ImageCleanup is what ListImageCandidates found: the tracked and untracked
// candidates, the Chemotion images kept (with why) and where the history
// list came from (its URL or "embedded").
type ImageCleanup struct {
	Tracked   []ImageCandidate `json:"tracked"`
	Untracked []ImageCandidate `json:"untracked"`
	Kept      []KeptImage      `json:"kept"`
	History   string           `json:"history"`
}

// KeptImage is a Chemotion image (tracked, labelled or in the history list)
// that is not offered, and why.
type KeptImage struct {
	ID     string   `json:"id"`
	Refs   []string `json:"refs"`
	Reason string   `json:"reason"`
}

// Size is the bytes the candidates free together.
func ImagesSize(candidates []ImageCandidate) (size int64) {
	for _, c := range candidates {
		size += c.Size
	}
	return size
}

// imageInfo is what cleanup reads of an image (`docker image inspect`).
type imageInfo struct {
	ID          string   `json:"Id"`
	RepoTags    []string `json:"RepoTags"`
	RepoDigests []string `json:"RepoDigests"`
	Size        int64    `json:"Size"`
	Created     string   `json:"Created"`
	Config      struct {
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
}

// The Docker queries of image cleanup. They only look, so they also run in
// a dry run (core.DryRunQueries), which lists without removing.
var (
	imageListArgs          = []string{"image", "ls", "--no-trunc", "--format", "{{.ID}}"}
	imageInspectArgs       = []string{"image", "inspect", "--format", "{{json .}}"}
	containerListArgs      = []string{"ps", "-a", "-q", "--no-trunc"}
	containerImageArgs     = []string{"container", "inspect", "--format", "{{.Image}}"}
	imageCleanupQueryShape = [][]string{imageListArgs, imageInspectArgs, containerListArgs, containerImageArgs}
)

func init() {
	core.DryRunQueries = append(core.DryRunQueries, imageCleanupQueryShape...)
}

// hostImages lists every image of the host (tagged or not, but not the
// intermediate layers of a build).
func hostImages() ([]imageInfo, error) {
	out, err := core.ExecCommand(nil, core.Virtualizer, imageListArgs...)
	if err != nil {
		return nil, err
	}
	var ids []string
	for id := range strings.FieldsSeq(string(out)) {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var images []imageInfo
	for batch := range slices.Chunk(ids, core.ImageQueryBatch) {
		out, err = core.ExecCommand(nil, core.Virtualizer, append(append([]string{}, imageInspectArgs...), batch...)...)
		if err != nil {
			return nil, err
		}
		for line := range strings.SplitSeq(string(out), "\n") {
			if line = strings.TrimSpace(line); line == "" {
				continue
			}
			var info imageInfo
			if err := json.Unmarshal([]byte(line), &info); err != nil {
				return nil, core.ToError("unreadable `docker image inspect` output: %w", err)
			}
			images = append(images, info)
		}
	}
	return images, nil
}

// imagesInUse are the image IDs of every container on the host, running or
// stopped, of any project. An error means nothing can be removed safely.
func imagesInUse() (map[string]bool, error) {
	out, err := core.ExecCommand(nil, core.Virtualizer, containerListArgs...)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	containers := strings.Fields(string(out))
	if len(containers) == 0 {
		return used, nil
	}
	for batch := range slices.Chunk(containers, core.ImageQueryBatch) {
		out, err = core.ExecCommand(nil, core.Virtualizer, append(append([]string{}, containerImageArgs...), batch...)...)
		if err != nil {
			return nil, err
		}
		for id := range strings.FieldsSeq(string(out)) {
			used[id] = true
		}
	}
	return used, nil
}

// composeFileImages are the images a compose file's services name
// (normalised; references with a variable left out). A missing or
// unreadable file names none.
func composeFileImages(path string) (images []string) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc struct {
		Services map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(content, &doc); err != nil {
		core.LogDebugErr(err, "Can't read the images of %s", path)
		return nil
	}
	for _, svc := range doc.Services {
		if svc.Image != "" && !strings.Contains(svc.Image, "$") {
			images = append(images, core.NormaliseImageRef(svc.Image))
		}
	}
	return images
}

// CurrentImageRefs are the images this installation references now, each
// with what references it: every instance's compose files (all three, the
// admin's included), every companion's (core.Companions, under its
// name), and the helper images chemOrc runs itself.
func CurrentImageRefs() map[string][]string {
	refs := map[string][]string{}
	add := func(by string, images ...string) {
		for _, image := range images {
			if image = core.NormaliseImageRef(image); image != "" && !slices.Contains(refs[image], by) {
				refs[image] = append(refs[image], by)
			}
		}
	}
	instances, _ := core.GetInstances()
	for givenName, inst := range instances {
		if inst.Name == "" {
			continue
		}
		for _, file := range core.InstanceComposeFiles {
			add(core.ImageByInstance+":"+givenName, composeFileImages(core.WorkPath(core.InstancesWord, inst.Name, file))...)
		}
	}
	for _, c := range core.Companions {
		add(c.Name, composeFileImages(c.ComposePath())...)
	}
	add(core.ImageByHelper, core.HelperImages...)
	return refs
}

// RecordImageReferences adds what this installation references now to the
// record (core.RecordImageRefs). The CLI runs it before and after every
// command, the dashboard around every change, so that an image a command
// stops referencing is in the record from before. Failures are logged at
// debug: the record is a help, never a reason to fail a command.
func RecordImageReferences() {
	if err := core.RecordImageRefs(CurrentImageRefs(), nil); err != nil {
		core.LogDebugErr(err, "Could not update %s", core.ImageRecordFilename)
	}
}

// currentImageConstants are the helper and companion images of this
// chemOrc (HelperImages, each companion's Images): always kept, whether or
// not this installation uses them now.
func currentImageConstants() []string {
	return append(slices.Clone(core.HelperImages), core.CompanionImages()...)
}

// keptImageRefs are the references cleanup never offers, each with why:
// what this installation references now, the matrix rows of its
// instances' ELN versions, the helper and companion image constants, and on an
// air-gapped installation each service's previous_image and the previous
// ELN release's images (a rollback can't pull there).
func keptImageRefs(current map[string][]string) map[string]string {
	kept := map[string]string{}
	keep := func(reason string, images ...string) {
		for _, image := range images {
			if image = core.NormaliseImageRef(image); image != "" {
				if _, ok := kept[image]; !ok {
					kept[image] = reason
				}
			}
		}
	}
	for ref := range current {
		keep("this installation uses it", ref)
	}
	keep("a current helper or companion image of "+core.NameCLI, currentImageConstants()...)
	airgapped := core.Airgapped()
	for _, givenName := range core.AllInstances() {
		version := core.GetELNVersion(givenName)
		keep("the service matrix of ELN "+version+" ("+givenName+")", compose.MatrixImages(version)...)
		if !airgapped {
			continue
		}
		models, _ := core.ServiceModels(givenName)
		for _, m := range models {
			keep("the previous image of a service of "+givenName+" (air-gapped)", m.PreviousImage)
		}
		if previous := compose.PreviousMatrixVersion(version); previous != "" {
			keep("the previous ELN release "+previous+" of "+givenName+" (air-gapped)", compose.MatrixImages(previous)...)
		}
	}
	return kept
}

// The history list (payload/image-history.yml): every image chemCLI 0.2
// and chemOrc ever named, with the sources that named it.
type imageHistoryFile struct {
	Schema int `yaml:"schema"`
	Images []struct {
		Image string   `yaml:"image"`
		From  []string `yaml:"from"`
	} `yaml:"images"`
}

// parseImageHistory reads a history list: image → sources.
func parseImageHistory(content []byte) (map[string][]string, error) {
	var file imageHistoryFile
	if err := yaml.Unmarshal(content, &file); err != nil {
		return nil, core.ToError("unreadable %s: %w", core.ImageHistoryFilename, err)
	}
	if file.Schema != core.ImageHistorySchema {
		return nil, core.ToError("%s has schema %d; this %s reads schema %d", core.ImageHistoryFilename, file.Schema, core.NameCLI, core.ImageHistorySchema)
	}
	history := map[string][]string{}
	for _, e := range file.Images {
		if ref := core.NormaliseImageRef(e.Image); ref != "" {
			history[ref] = e.From
		}
	}
	if len(history) == 0 {
		return nil, core.ToError("%s names no image", core.ImageHistoryFilename)
	}
	return history, nil
}

// imageHistoryDownload fetches the latest release's history list
// (core.DownloadFile). Tests never download: they stub it.
var imageHistoryDownload = func(url, dest string) (string, error) {
	if testing.Testing() {
		return "", core.ToError("tests don't download %s; stub imageHistoryDownload", url)
	}
	return core.DownloadFile(url, dest)
}

var (
	imageHistoryMu     sync.Mutex
	imageHistoryCache  map[string][]string
	imageHistorySource string
)

// resetImageHistory forgets the history list of this process (tests).
func resetImageHistory() {
	imageHistoryMu.Lock()
	defer imageHistoryMu.Unlock()
	imageHistoryCache, imageHistorySource = nil, ""
}

// ImageHistory is the history list, read once per process: the latest
// release's (it names everything an older one does, and what was released
// since), joined with the embedded one; the embedded one alone when the
// latest can't be fetched (no network, air-gapped, a dry run, unreadable).
// source is the URL or "embedded". A decision line says which.
func ImageHistory() (history map[string][]string, source string) {
	imageHistoryMu.Lock()
	defer imageHistoryMu.Unlock()
	if imageHistoryCache != nil {
		return imageHistoryCache, imageHistorySource
	}
	history = map[string][]string{}
	if content, err := config.GetEmbeddedFile(core.ImageHistoryPayloadPath); err == nil {
		if embedded, err := parseImageHistory(content); err == nil {
			history = embedded
		} else {
			core.LogWarn(err, "The embedded image history list is unreadable")
		}
	}
	source = "embedded"
	url := core.ImageHistoryURL
	reason := ""
	switch {
	case core.Airgapped():
		reason = "air-gapped"
	case core.DryRun():
		reason = "dry run"
	default:
		dest := core.WorkPath(core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.ImageHistoryFilename))
		file, err := imageHistoryDownload(url, dest)
		if err == nil {
			var content []byte
			if content, err = os.ReadFile(file); err == nil {
				var fetched map[string][]string
				if fetched, err = parseImageHistory(content); err == nil {
					for ref, from := range fetched {
						history[ref] = append(history[ref], from...)
					}
					source = url
				}
			}
		}
		_ = os.Remove(dest)
		if err != nil {
			reason = err.Error()
		}
	}
	event := core.LogDecision("", "image history list").Str("choice", source).Int("images", len(history))
	if reason != "" {
		event = event.Str("reason", reason)
	}
	event.Msgf("Using the image history list: %s", source)
	imageHistoryCache, imageHistorySource = history, source
	return history, source
}

// chemotionRepo reports whether ref is in one of Chemotion's own
// repositories (core.ChemotionImageRepos); everything else the history
// list names (postgres, nginx, busybox, pgautoupgrade, …) is general-purpose.
func chemotionRepo(ref string) bool {
	return slices.ContainsFunc(core.ChemotionImageRepos, func(prefix string) bool { return strings.HasPrefix(ref, prefix) })
}

// ListImageCandidates sorts the host's images (see the head of this file).
// It reads the host's images and containers fresh every time: removal
// checks with it again. An error reading the containers is an error: then
// nothing can be offered safely.
func ListImageCandidates() (ImageCleanup, error) {
	record, err := core.ReadImageRecord()
	if err != nil {
		core.LogDebugErr(err, "Could not read %s", core.ImageRecordFilename)
	}
	return listImageCandidates(record, true)
}

// listImageCandidates sorts the host's images against record; with
// remember, the IDs of the images referenced now go into the record.
func listImageCandidates(record core.ImageRecord, remember bool) (result ImageCleanup, err error) {
	images, err := hostImages()
	if err != nil {
		return result, core.ToError("cannot list the images: %w", err)
	}
	used, err := imagesInUse()
	if err != nil {
		return result, core.ToError("cannot list the containers, so no image can be offered safely: %w", err)
	}
	current := CurrentImageRefs()
	kept := keptImageRefs(current)
	trackedRefs, trackedIDs := map[string]bool{}, map[string]bool{}
	for _, e := range record.Images {
		// An ID the record saw counts even for a reference used now: the tag
		// may have moved on (a re-pulled tag), leaving the old image ours.
		for _, id := range e.IDs {
			trackedIDs[id] = true
		}
		if _, now := current[e.Ref]; !now {
			trackedRefs[e.Ref] = true
		}
	}
	history, source := ImageHistory()
	result.History = source
	seenIDs := map[string]string{} // referenced ref -> ID, for the record

	for _, img := range images {
		refs := imageRefs(img)
		for _, ref := range refs {
			if _, now := current[ref]; now {
				seenIDs[ref] = img.ID
			}
		}
		label := img.Config.Labels[core.ImageServiceLabel]
		tracked := trackedIDs[img.ID]
		var historyFrom []string
		inHistory := false
		for _, ref := range refs {
			if trackedRefs[ref] {
				tracked = true
			}
			if from, ok := history[ref]; ok {
				inHistory = true
				historyFrom = append(historyFrom, from...)
			}
		}
		if !tracked && label == "" && !inHistory {
			continue // not attributable to Chemotion: never listed, never logged
		}
		general := !slices.ContainsFunc(refs, chemotionRepo)
		if !tracked && label == "" && general {
			// Only the history list names it, and it isn't Chemotion's own
			// (postgres, nginx, busybox …): other software's as much as
			// ours, never listed unless this installation used it.
			continue
		}
		keepReason := ""
		if used[img.ID] {
			keepReason = "a container uses it"
		} else {
			for _, ref := range refs {
				if reason, ok := kept[ref]; ok {
					keepReason = reason
					break
				}
			}
		}
		if keepReason != "" {
			result.Kept = append(result.Kept, KeptImage{ID: img.ID, Refs: refs, Reason: keepReason})
			core.LogDecision("", "image kept").Str("id", img.ID).Strs("refs", refs).Str("reason", keepReason).Msgf("Keeping image %s: %s", shortImageID(img.ID), keepReason)
			continue
		}
		c := ImageCandidate{ID: img.ID, Refs: refs, Size: img.Size, Created: img.Created, Tracked: tracked, General: general && label == ""}
		switch {
		case tracked:
			c.Reason = "this installation used it; nothing references it now"
		case label != "":
			c.Reason = "a Chemotion image (" + core.ImageServiceLabel + "=" + label + ") this installation didn't use"
		default:
			c.Reason = "named by " + strings.Join(sources(historyFrom), " and ") + "; this installation didn't use it"
		}
		if c.Tracked {
			result.Tracked = append(result.Tracked, c)
		} else {
			result.Untracked = append(result.Untracked, c)
		}
		core.LogDecision("", "image offered").Str("id", img.ID).Strs("refs", refs).Bool("tracked", tracked).Int64("bytes", img.Size).Str("reason", c.Reason).
			Msgf("Offering image %s for removal: %s", shortImageID(img.ID), c.Reason)
	}
	sortCandidates(result.Tracked)
	sortCandidates(result.Untracked)
	if remember && len(seenIDs) > 0 {
		if err := core.RecordImageRefs(current, seenIDs); err != nil {
			core.LogDebugErr(err, "Could not update %s", core.ImageRecordFilename)
		}
	}
	return result, nil
}

// sources names the history list's sources for people.
func sources(from []string) (names []string) {
	words := map[string]string{"chemcli": "chemCLI 0.2", "chemorc": "an earlier " + core.NameCLI}
	for _, f := range from {
		name := words[f]
		if name == "" {
			name = f
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		names = []string{"the image history list"}
	}
	return names
}

// imageRefs are an image's tags and digests, normalised and sorted; an
// untagged image has none.
func imageRefs(img imageInfo) (refs []string) {
	for _, ref := range append(append([]string{}, img.RepoTags...), img.RepoDigests...) {
		if ref = core.NormaliseImageRef(ref); ref != "" && !strings.HasPrefix(ref, "<none>") && !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	slices.Sort(refs)
	return refs
}

// tags are the references of refs that name a tag (not a digest).
func tags(refs []string) (out []string) {
	for _, ref := range refs {
		if !strings.Contains(ref, "@") {
			out = append(out, ref)
		}
	}
	return out
}

func sortCandidates(cs []ImageCandidate) {
	slices.SortStableFunc(cs, func(a, b ImageCandidate) int {
		return strings.Compare(strings.Join(a.Refs, ",")+a.ID, strings.Join(b.Refs, ",")+b.ID)
	})
}

// shortImageID is an image ID as `docker image ls` shows it.
func shortImageID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		id = id[:12]
	}
	return id
}

// ImageName is how a candidate is shown: its tags, or its short ID when it
// has none.
func ImageName(c ImageCandidate) string {
	if t := tags(c.Refs); len(t) > 0 {
		return strings.Join(t, ", ")
	}
	return "<untagged> " + shortImageID(c.ID)
}

// RemovedImage is one image removal's outcome.
type RemovedImage struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Error string `json:"error,omitempty"`
}

// RemoveImages removes the images ids names (IDs of candidates), after
// listing again: an ID that is no longer a candidate (a container started
// using it, something references it now, it is gone) is skipped with a
// decision line. It never removes in a dry run. freed is the size of the
// images removed.
func RemoveImages(ids []string) (removed []RemovedImage, freed int64, err error) {
	return removeImages(ids, ListImageCandidates)
}

// RemoveRecordedImages is RemoveImages for the tracked images of record, a
// record read before uninstall removed the file: what uninstall offers.
func RemoveRecordedImages(record core.ImageRecord, ids []string) (removed []RemovedImage, freed int64, err error) {
	return removeImages(ids, func() (ImageCleanup, error) {
		listing, err := listImageCandidates(record, false)
		listing.Untracked = nil
		return listing, err
	})
}

// removeImages removes the candidates of list (run again now) that ids
// names.
func removeImages(ids []string, list func() (ImageCleanup, error)) (removed []RemovedImage, freed int64, err error) {
	done := core.ActionStart("image cleanup", "")
	defer func() { done(err, recover()) }()
	if len(ids) == 0 {
		return nil, 0, nil
	}
	listing, err := list()
	if err != nil {
		return nil, 0, err
	}
	candidates := map[string]ImageCandidate{}
	for _, c := range append(append([]ImageCandidate{}, listing.Tracked...), listing.Untracked...) {
		candidates[c.ID] = c
	}
	seen := map[string]bool{}
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		again := seen[id]
		seen[id] = true
		return again
	})
	defer core.ProgressCount("Removing image", len(ids)+1, len(ids), "")
	for i, id := range ids {
		c, ok := candidates[id]
		if !ok {
			core.LogDecision("", "image not removed").Str("id", id).Str("reason", "no longer a candidate").
				Msgf("Not removing image %s: it is no longer a candidate (in use, referenced again, or gone)", shortImageID(id))
			removed = append(removed, RemovedImage{ID: id, Name: shortImageID(id), Error: "no longer a candidate"})
			continue
		}
		name := ImageName(c)
		if core.DryRun() {
			core.LogInfo("[DRY-RUN] Would remove the image %s (%s)", name, core.HumanBytes(uint64(c.Size)))
			continue
		}
		core.ProgressCount("Removing image", i+1, len(ids), name)
		// By ID; an image with several tags is removed by its tags, which
		// Docker accepts without --force and which removes the image with
		// its last tag.
		args := []string{"image", "rm", c.ID}
		if t := tags(c.Refs); len(t) > 1 {
			args = append([]string{"image", "rm"}, t...)
		}
		if _, errRm := core.ExecCommand(nil, core.Virtualizer, args...); errRm != nil {
			core.LogWarn(errRm, "Could not remove the image %s", name)
			removed = append(removed, RemovedImage{ID: c.ID, Name: name, Size: c.Size, Error: errRm.Error()})
			continue
		}
		freed += c.Size
		removed = append(removed, RemovedImage{ID: c.ID, Name: name, Size: c.Size})
		core.LogDecision("", "image removed").Str("id", c.ID).Strs("refs", c.Refs).Int64("bytes", c.Size).Bool("tracked", c.Tracked).
			Msgf("Removed image %s (%s)", name, core.HumanBytes(uint64(c.Size)))
	}
	core.LogDecision("", "image cleanup").Int("asked", len(ids)).Int64("bytes_freed", freed).Msgf("Image cleanup freed %s", core.HumanBytes(uint64(freed)))
	return removed, freed, nil
}

// RecordedImages are the tracked candidates of record, a record read
// before uninstall removed the file: once the instances are gone, every
// image they used is unreferenced. What uninstall offers.
func RecordedImages(record core.ImageRecord) ([]ImageCandidate, error) {
	listing, err := listImageCandidates(record, false)
	return listing.Tracked, err
}

// StaleImagesNote is the one info line after an upgrade or a service
// version change: how many of this installation's images (and how many
// bytes) are no longer used. "" when there are none or they can't be
// listed.
func StaleImagesNote() string {
	listing, err := ListImageCandidates()
	if err != nil || len(listing.Tracked) == 0 {
		return ""
	}
	return core.ToSprintf("%d image(s) (%s) are no longer used; `%s system maintain cleanup` can remove them.",
		len(listing.Tracked), core.HumanBytes(uint64(ImagesSize(listing.Tracked))), core.CommandForCLI)
}
