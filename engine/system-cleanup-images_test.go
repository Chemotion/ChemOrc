package engine

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/chigopher/pathlib"
)

// fakeImage is one image of imageDocker.
type fakeImage struct {
	id     string
	tags   []string
	label  string // ImageServiceLabel's value, "" for none
	size   int64
	inUse  bool // a container uses it
	failRm bool
}

// imageDocker answers the queries of image cleanup from images, and records
// every command (rm included) in calls. Any other command fails the test.
type imageDocker struct {
	t      *testing.T
	images []*fakeImage
	calls  []string
}

func (f *imageDocker) exec(_ io.Reader, name string, args ...string) ([]byte, error) {
	command := strings.Join(args, " ")
	f.calls = append(f.calls, command)
	has := func(prefix []string) bool {
		return len(args) >= len(prefix) && slices.Equal(args[:len(prefix)], prefix)
	}
	var out strings.Builder
	switch {
	case has(imageListArgs):
		for _, img := range f.images {
			out.WriteString(img.id + "\n")
		}
	case has(imageInspectArgs):
		for _, id := range args[len(imageInspectArgs):] {
			for _, img := range f.images {
				if img.id != id {
					continue
				}
				info := map[string]any{"Id": img.id, "RepoTags": img.tags, "RepoDigests": []string{}, "Size": img.size, "Created": "2025-01-01T00:00:00Z",
					"Config": map[string]any{"Labels": map[string]string{}}}
				if img.label != "" {
					info["Config"] = map[string]any{"Labels": map[string]string{core.ImageServiceLabel: img.label}}
				}
				line, _ := json.Marshal(info)
				out.Write(append(line, '\n'))
			}
		}
	case has(containerListArgs):
		for i, img := range f.images {
			if img.inUse {
				out.WriteString("container" + string(rune('a'+i)) + "\n")
			}
		}
	case has(containerImageArgs):
		for _, c := range args[len(containerImageArgs):] {
			out.WriteString(f.images[int(c[len(c)-1]-'a')].id + "\n")
		}
	case has([]string{"image", "rm"}):
		for _, a := range args[2:] {
			if strings.HasPrefix(a, "-") {
				f.t.Errorf("image rm with a flag: %s", command)
			}
		}
		for i, img := range f.images {
			if slices.Contains(args[2:], img.id) || (len(img.tags) > 0 && slices.Contains(args[2:], img.tags[0])) {
				if img.failRm {
					return nil, coretest.ErrStubFailed
				}
				f.images = slices.Delete(f.images, i, i+1)
				break
			}
		}
	default:
		f.t.Errorf("unexpected command: %s %s", name, command)
	}
	return []byte(out.String()), nil
}

// imageCleanupFixture is a work folder with chem_orc.yml (so the record is
// written), the embedded files read from the repository, no download, and
// imageDocker answering for Docker.
func imageCleanupFixture(t *testing.T, images ...*fakeImage) *imageDocker {
	t.Helper()
	coretest.CoreTestFixture(t)
	cfg := core.WorkDir.Join("chem_orc.yml").String()
	if err := os.WriteFile(cfg, []byte("version: 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(cfg)
	origFS, origExec, origDownload := config.DefaultConfigsFS, core.ExecCommand, imageHistoryDownload
	t.Cleanup(func() {
		config.DefaultConfigsFS, core.ExecCommand, imageHistoryDownload = origFS, origExec, origDownload
		resetImageHistory()
	})
	config.DefaultConfigsFS = os.DirFS("..")
	resetImageHistory()
	imageHistoryDownload = func(url, dest string) (pathlib.Path, error) {
		return pathlib.Path{}, core.ToError("offline")
	}
	docker := &imageDocker{t: t, images: images}
	core.ExecCommand = docker.exec
	return docker
}

// addInstance configures an instance and writes its compose.yml with the
// images given (service → image).
func addInstance(t *testing.T, givenName, internal, elnImage string, services map[string]string) {
	t.Helper()
	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "name"), internal)
	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "image"), elnImage)
	dir := core.WorkDir.Join(core.InstancesWord, internal).String()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("services:\n")
	for svc, image := range services {
		b.WriteString("  " + svc + ":\n    im" + "age: " + image + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, core.ComposeFilename), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

func candidateIDs(cs []ImageCandidate) (ids []string) {
	for _, c := range cs {
		ids = append(ids, c.ID)
	}
	return ids
}

func keptIDs(ks []KeptImage) (ids []string) {
	for _, k := range ks {
		ids = append(ids, k.ID)
	}
	return ids
}

// The cleanup rules over one host: tracked vs untracked, the container
// rule, what this installation references, the ID grouping, and images
// chemOrc can't attribute (never listed).
func TestImageCandidatesFollowTheRules(t *testing.T) {
	ref := func(s string) string { return s }
	docker := imageCleanupFixture(t,
		&fakeImage{id: "sha256:old", tags: []string{ref("ptrxyz/chemotion:eln-3.1.2")}, label: "eln", size: 3000},                         // tracked, stale
		&fakeImage{id: "sha256:cur", tags: []string{ref("complat/chemotion:eln-4.0.2")}, label: "eln", size: 4000},                        // referenced now
		&fakeImage{id: "sha256:lab", tags: []string{ref("complat/chemotion:eln-3.1.5")}, label: "eln", size: 2000},                        // labelled, untracked
		&fakeImage{id: "sha256:hst", tags: []string{ref("ptrxyz/chemotion:converter-1.5.0")}, size: 500},                                  // history only, no label
		&fakeImage{id: "sha256:ind", tags: []string{ref("epmlsop/indigo-service:1.35.0-rc.2")}, size: 500},                                // history only (indigo has no label)
		&fakeImage{id: "sha256:use", tags: []string{ref("ptrxyz/chemotion:db-3.1.2")}, label: "db", size: 700, inUse: true},               // a container uses it
		&fakeImage{id: "sha256:own", tags: []string{ref("myorg/app:1")}, size: 100},                                                       // not Chemotion
		&fakeImage{id: "sha256:usr", tags: []string{ref("nginx:alpine")}, size: 50, inUse: true},                                          // the user's stack
		&fakeImage{id: "sha256:two", tags: []string{ref("complat/chemotion:spectra-4.0.1"), ref("local/spectra:mine")}, label: "spectra"}, // one tag referenced
		&fakeImage{id: "sha256:dng", label: "eln", size: 10},                                                                              // untagged bakery build
	)
	addInstance(t, "main", "main-1", "complat/chemotion:eln-4.0.2", map[string]string{"eln": "complat/chemotion:eln-4.0.2", "spectra": "complat/chemotion:spectra-4.0.1"})
	if err := core.RecordImageRefs(map[string][]string{"ptrxyz/chemotion:eln-3.1.2": {"instance:main"}}, nil); err != nil {
		t.Fatal(err)
	}

	listing, err := ListImageCandidates()
	if err != nil {
		t.Fatal(err)
	}
	if got := candidateIDs(listing.Tracked); !slices.Equal(got, []string{"sha256:old"}) {
		t.Errorf("tracked = %v, want the stale recorded image only", got)
	}
	untracked := candidateIDs(listing.Untracked)
	for _, want := range []string{"sha256:lab", "sha256:hst", "sha256:ind", "sha256:dng"} {
		if !slices.Contains(untracked, want) {
			t.Errorf("untracked %v lacks %s", untracked, want)
		}
	}
	for _, never := range []string{"sha256:cur", "sha256:use", "sha256:own", "sha256:usr", "sha256:two"} {
		if slices.Contains(untracked, never) || slices.Contains(candidateIDs(listing.Tracked), never) {
			t.Errorf("%s is offered; it must stay", never)
		}
	}
	kept := keptIDs(listing.Kept)
	for _, want := range []string{"sha256:cur", "sha256:use", "sha256:two"} {
		if !slices.Contains(kept, want) {
			t.Errorf("kept %v lacks %s", kept, want)
		}
	}
	if slices.Contains(kept, "sha256:own") || slices.Contains(kept, "sha256:usr") {
		t.Errorf("images chemOrc can't attribute are listed as kept: %v", kept)
	}
	for _, c := range listing.Untracked {
		if c.ID == "sha256:ind" && !strings.Contains(c.Reason, "chemCLI 0.2") {
			t.Errorf("indigo's reason %q doesn't name chemCLI 0.2", c.Reason)
		}
	}
	if listing.History != "embedded" {
		t.Errorf("history source %q, want embedded (no download in tests)", listing.History)
	}
	for _, call := range docker.calls {
		if strings.Contains(call, "prune") || strings.Contains(call, "--force") || strings.Contains(call, " rm") {
			t.Errorf("listing ran %q", call)
		}
	}
	// The listing records the ID of what is referenced now.
	record, _ := core.ReadImageRecord()
	for _, e := range record.Images {
		if e.Ref == "complat/chemotion:eln-4.0.2" && !slices.Contains(e.IDs, "sha256:cur") {
			t.Errorf("the record lacks the ID of %s: %+v", e.Ref, e)
		}
	}
}

// A tag that moved on leaves the old image ours: the record's ID counts.
func TestImageCandidatesTrackByRecordedID(t *testing.T) {
	imageCleanupFixture(t,
		&fakeImage{id: "sha256:new", tags: []string{"complat/chemotion:eln-4.0.2"}, label: "eln"},
		&fakeImage{id: "sha256:prev", size: 9}, // the old image of the same tag, untagged now, no label
	)
	addInstance(t, "main", "main-1", "complat/chemotion:eln-4.0.2", map[string]string{"eln": "complat/chemotion:eln-4.0.2"})
	if err := core.RecordImageRefs(CurrentImageRefs(), map[string]string{"complat/chemotion:eln-4.0.2": "sha256:prev"}); err != nil {
		t.Fatal(err)
	}
	listing, err := ListImageCandidates()
	if err != nil {
		t.Fatal(err)
	}
	if got := candidateIDs(listing.Tracked); !slices.Equal(got, []string{"sha256:prev"}) {
		t.Errorf("tracked = %v, want the recorded old ID", got)
	}
}

// Air-gapped only: each service's previous_image and the previous ELN
// release's images stay.
func TestImageCandidatesKeepPreviousImagesAirgapped(t *testing.T) {
	for _, airgapped := range []bool{false, true} {
		imageCleanupFixture(t,
			&fakeImage{id: "sha256:prevsvc", tags: []string{"complat/chemotion:converter-3.9.9"}, label: "converter"},
		)
		addInstance(t, "main", "main-1", "complat/chemotion:eln-4.0.2", map[string]string{"eln": "complat/chemotion:eln-4.0.2"})
		core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "services", "converter"), map[string]any{"enabled": true, "previous_image": "complat/chemotion:converter-3.9.9"})
		core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), airgapped)
		listing, err := ListImageCandidates()
		if err != nil {
			t.Fatal(err)
		}
		offered := slices.Contains(candidateIDs(listing.Untracked), "sha256:prevsvc")
		if offered == airgapped {
			t.Errorf("airgapped=%t: previous_image offered=%t", airgapped, offered)
		}
	}
}

// Removal lists again: an image a container started using in between is
// skipped; a group with several tags is removed by its tags, a single one
// by ID; never prune, never --force; a dry run removes nothing.
func TestRemoveImagesChecksAgainAtRemoval(t *testing.T) {
	stale := &fakeImage{id: "sha256:old", tags: []string{"ptrxyz/chemotion:eln-3.1.2"}, label: "eln", size: 3000}
	multi := &fakeImage{id: "sha256:multi", tags: []string{"ptrxyz/chemotion:eln-3.1.1", "ptrxyz/chemotion:latest-old"}, label: "eln", size: 1000}
	racing := &fakeImage{id: "sha256:race", tags: []string{"ptrxyz/chemotion:spectra-3.1.2"}, label: "spectra", size: 500}
	docker := imageCleanupFixture(t, stale, multi, racing)

	listing, err := ListImageCandidates()
	if err != nil {
		t.Fatal(err)
	}
	if len(listing.Untracked) != 3 {
		t.Fatalf("untracked = %v", candidateIDs(listing.Untracked))
	}
	racing.inUse = true // a container started using it after the listing
	removed, freed, err := RemoveImages([]string{"sha256:old", "sha256:multi", "sha256:race", "sha256:unknown"})
	if err != nil {
		t.Fatal(err)
	}
	if freed != 4000 {
		t.Errorf("freed %d, want 4000", freed)
	}
	var rms []string
	for _, call := range docker.calls {
		if strings.HasPrefix(call, "image rm") {
			rms = append(rms, call)
		}
		if strings.Contains(call, "prune") || strings.Contains(call, "-f") && strings.HasPrefix(call, "image rm") {
			t.Errorf("ran %q", call)
		}
	}
	want := []string{"image rm sha256:old", "image rm ptrxyz/chemotion:eln-3.1.1 ptrxyz/chemotion:latest-old"}
	if !slices.Equal(rms, want) {
		t.Errorf("removals = %q, want %q", rms, want)
	}
	skipped := 0
	for _, r := range removed {
		if r.Error != "" {
			skipped++
		}
	}
	if skipped != 2 {
		t.Errorf("skipped %d, want the racing and the unknown image: %+v", skipped, removed)
	}

	// Dry run: the queries run, nothing is removed.
	docker.calls = nil
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false) })
	if _, freed, err := RemoveImages([]string{"sha256:race"}); err != nil || freed != 0 {
		t.Fatalf("dry run: freed %d, err %v", freed, err)
	}
	for _, call := range docker.calls {
		if strings.HasPrefix(call, "image rm") {
			t.Errorf("dry run ran %q", call)
		}
	}
}

// The cleanup queries, and only they, run in a dry run.
func TestImageCleanupQueriesRunInDryRun(t *testing.T) {
	for _, args := range [][]string{
		append([]string{}, imageListArgs...),
		append(append([]string{}, imageInspectArgs...), "sha256:a", "sha256:b"),
		append([]string{}, containerListArgs...),
		append(append([]string{}, containerImageArgs...), "c1"),
	} {
		if !core.IsDryRunQuery(core.Virtualizer, args) {
			t.Errorf("%v doesn't run in a dry run", args)
		}
	}
	for _, args := range [][]string{
		{"image", "rm", "sha256:a"},
		{"image", "ls"},
		{"ps", "-a"},
		{"image", "prune"},
	} {
		if core.IsDryRunQuery(core.Virtualizer, args) {
			t.Errorf("%v runs in a dry run", args)
		}
	}
}

// The record: written 0600 only with chem_orc.yml present, a new reference
// gets first and last day, a known one its referrers added, and nothing is
// written when nothing changed.
func TestImageRecord(t *testing.T) {
	imageCleanupFixture(t)
	addInstance(t, "main", "main-1", "complat/chemotion:eln-4.0.2", map[string]string{"eln": "complat/chemotion:eln-4.0.2", "db": "docker.io/library/postgres:16"})
	RecordImageReferences()
	info, err := os.Stat(core.ImageRecordPath())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", info.Mode().Perm())
	}
	record, _ := core.ReadImageRecord()
	refs := map[string]core.ImageRecordEntry{}
	for _, e := range record.Images {
		refs[e.Ref] = e
	}
	for _, want := range append([]string{"complat/chemotion:eln-4.0.2", "postgres:16"}, core.HelperImages...) {
		if _, ok := refs[want]; !ok {
			t.Errorf("record lacks %s: %v", want, record.Images)
		}
	}
	if e := refs["postgres:16"]; e.First == "" || e.Last == "" || !slices.Equal(e.By, []string{"instance:main"}) {
		t.Errorf("entry %+v", e)
	}
	before, _ := os.ReadFile(core.ImageRecordPath())
	_ = os.Chtimes(core.ImageRecordPath(), info.ModTime().Add(-3600e9), info.ModTime().Add(-3600e9))
	old, _ := os.Stat(core.ImageRecordPath())
	RecordImageReferences()
	after, _ := os.ReadFile(core.ImageRecordPath())
	now, _ := os.Stat(core.ImageRecordPath())
	if string(before) != string(after) || !now.ModTime().Equal(old.ModTime()) {
		t.Errorf("an unchanged record was written again")
	}
	// The instance stops referencing postgres:16: it stays in the record.
	addInstance(t, "main", "main-1", "complat/chemotion:eln-4.0.2", map[string]string{"eln": "complat/chemotion:eln-4.0.2"})
	RecordImageReferences()
	record, _ = core.ReadImageRecord()
	if !slices.ContainsFunc(record.Images, func(e core.ImageRecordEntry) bool { return e.Ref == "postgres:16" }) {
		t.Errorf("a no longer referenced image left the record")
	}
	// The one-off's answer is kept.
	if err := core.SetImageOneOff(core.ImageOneOffDeclined); err != nil {
		t.Fatal(err)
	}
	if record, _ = core.ReadImageRecord(); record.OneOff != core.ImageOneOffDeclined || len(record.Images) == 0 {
		t.Errorf("one-off %q, %d images", record.OneOff, len(record.Images))
	}
}

// The embedded history list reads, and names chemCLI 0.2's images, indigo
// among them (it has no label), and the past helper images.
func TestEmbeddedImageHistory(t *testing.T) {
	imageCleanupFixture(t)
	history, source := ImageHistory()
	if source != "embedded" {
		t.Errorf("source %q", source)
	}
	chemcli := 0
	for _, from := range history {
		if slices.Contains(from, "chemcli") {
			chemcli++
		}
	}
	if chemcli < 159 {
		t.Errorf("%d chemCLI 0.2 images, want at least 159", chemcli)
	}
	for _, want := range []string{"ptrxyz/chemotion:eln-1.5.0", "complat/chemotion:eln-4.0.2", "complat/dev:eln-4.0.1", "epmlsop/indigo-service:1.35.0-rc.2", "postgres:13"} {
		if _, ok := history[want]; !ok {
			t.Errorf("history lacks %s", want)
		}
	}
	// Only what an ELN compose file named: no helper,
	// proxy or Dozzle image.
	for _, never := range []string{core.ImageRestic, core.ImageBusybox, core.ImageDozzle, core.ImageNginx, core.ImageTraefik, "traefik:v2.10"} {
		if _, ok := history[never]; ok {
			t.Errorf("history names %s, which no ELN compose file did", never)
		}
	}
	if _, err := parseImageHistory([]byte("schema: 99\nimages: [{image: a/b:1}]\n")); err == nil {
		t.Error("a later schema was read")
	}
}

func TestNormaliseImageRef(t *testing.T) {
	for in, want := range map[string]string{
		"busybox":                    "busybox:" + core.ImageDefaultTag,
		"docker.io/library/nginx:1":  "nginx:1",
		"docker.io/complat/x:eln-1":  "complat/x:eln-1",
		"registry:5000/org/img":      "registry:5000/org/img:" + core.ImageDefaultTag,
		"complat/chemotion@sha256:0": "complat/chemotion@sha256:0",
		"":                           "",
	} {
		if got := core.NormaliseImageRef(in); got != want {
			t.Errorf("NormaliseImageRef(%q) = %q, want %q", in, got, want)
		}
	}
}

// Uninstall: the record read before it names the instances' images, which
// are unreferenced once the instances are gone; images of another
// installation (labelled, not in the record) are not offered, and a
// container's image stays.
func TestRecordedImagesAfterUninstall(t *testing.T) {
	docker := imageCleanupFixture(t,
		&fakeImage{id: "sha256:ours", tags: []string{"complat/chemotion:eln-4.0.2"}, label: "eln", size: 10},
		&fakeImage{id: "sha256:used", tags: []string{"complat/chemotion:db-4.0.1"}, label: "db", size: 20, inUse: true},
		&fakeImage{id: "sha256:theirs", tags: []string{"complat/chemotion:eln-3.1.5"}, label: "eln", size: 30},
	)
	addInstance(t, "main", "main-1", "complat/chemotion:eln-4.0.2", map[string]string{"eln": "complat/chemotion:eln-4.0.2", "db": "complat/chemotion:db-4.0.1"})
	RecordImageReferences()
	record, err := core.ReadImageRecord()
	if err != nil {
		t.Fatal(err)
	}
	// The uninstall: instances and the record go.
	core.Conf.Set(core.InstancesWord, map[string]any{})
	if err := os.RemoveAll(core.WorkDir.Join(core.InstancesWord).String()); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(core.ImageRecordPath())

	offered, err := RecordedImages(record)
	if err != nil {
		t.Fatal(err)
	}
	if got := candidateIDs(offered); !slices.Equal(got, []string{"sha256:ours"}) {
		t.Errorf("offered %v, want only this installation's unused image", got)
	}
	_, freed, err := RemoveRecordedImages(record, []string{"sha256:ours", "sha256:theirs"})
	if err != nil || freed != 10 {
		t.Errorf("freed %d, err %v", freed, err)
	}
	for _, call := range docker.calls {
		if strings.HasPrefix(call, "image rm") && call != "image rm sha256:ours" {
			t.Errorf("ran %q", call)
		}
	}
}

// General-purpose images (official library images, helper images) are
// candidates only when this installation's record tracks them; named only
// by the history list they are never listed, in use or not. Chemotion
// images of the history list (indigo) still are.
func TestGeneralImagesOnlyWhenTracked(t *testing.T) {
	imageCleanupFixture(t,
		&fakeImage{id: "sha256:nginx", tags: []string{"nginx:alpine"}, size: 1},
		&fakeImage{id: "sha256:bbox", tags: []string{"busybox:latest"}, size: 1},
		&fakeImage{id: "sha256:trfk", tags: []string{"traefik:v2.10"}, size: 1},
		&fakeImage{id: "sha256:pg13", tags: []string{"postgres:13"}, size: 1},
		&fakeImage{id: "sha256:restic", tags: []string{"restic/restic:latest"}, size: 1},
		&fakeImage{id: "sha256:debian", tags: []string{"debian:bookworm-slim"}, size: 1},
		&fakeImage{id: "sha256:pgau", tags: []string{"pgautoupgrade/pgautoupgrade:16-bookworm"}, size: 1},
		&fakeImage{id: "sha256:dev", tags: []string{"complat/dev:eln-4.0.1"}, size: 1},
		&fakeImage{id: "sha256:ind", tags: []string{"epmlsop/indigo-service:1.35.0-rc.2"}, size: 1},
	)
	if err := core.RecordImageRefs(map[string][]string{"postgres:13": {"instance:old"}}, nil); err != nil {
		t.Fatal(err)
	}
	listing, err := ListImageCandidates()
	if err != nil {
		t.Fatal(err)
	}
	if got := candidateIDs(listing.Tracked); !slices.Equal(got, []string{"sha256:pg13"}) {
		t.Errorf("tracked = %v, want the general image this installation used", got)
	}
	if got := candidateIDs(listing.Untracked); !slices.Equal(got, []string{"sha256:dev", "sha256:ind"}) {
		t.Errorf("untracked = %v, want the Chemotion repositories only", got)
	}
	if len(listing.Kept) != 0 {
		t.Errorf("kept lists %v", keptIDs(listing.Kept))
	}
}

// A third companion's images come from the registry like the proxy's and
// Dozzle's: what its compose file names is recorded under its name, and
// its image constants are always kept.
func TestCompanionImagesFromTheRegistry(t *testing.T) {
	imageCleanupFixture(t)
	fake := coretest.FakeCompanion(t)
	if err := fake.Dir().MkdirAll(); err != nil {
		t.Fatal(err)
	}
	if err := core.WorkDir.Join(fake.Folder, fake.ComposeFile).WriteFile([]byte("services:\n  tc:\n    image: example.org/testcompanion:0.9\n")); err != nil {
		t.Fatal(err)
	}
	refs := CurrentImageRefs()
	if by := refs["example.org/testcompanion:0.9"]; !slices.Equal(by, []string{fake.Name}) {
		t.Errorf("the companion's compose image is referenced by %v, want [%s]", by, fake.Name)
	}
	RecordImageReferences()
	record, _ := core.ReadImageRecord()
	if !slices.ContainsFunc(record.Images, func(e core.ImageRecordEntry) bool {
		return e.Ref == "example.org/testcompanion:0.9" && slices.Equal(e.By, []string{fake.Name})
	}) {
		t.Errorf("the record lacks the companion's image: %+v", record.Images)
	}
	kept := keptImageRefs(refs)
	for _, image := range []string{coretest.FakeCompanionImage, core.ImageDozzle, core.ImageTraefik} {
		if _, ok := kept[core.NormaliseImageRef(image)]; !ok {
			t.Errorf("%s is not kept: %v", image, kept)
		}
	}
}
