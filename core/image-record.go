package core

import (
	"encoding/json"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
)

// The record of the images this installation referenced (GitHub #45): not a log of pulls (Compose, `docker run` and parcels pull
// in many places), but every image any of chemOrc's compose files or
// helper constants named while this installation used them. An image stays
// in the record after nothing references it any more: that is what "ours,
// now stale" means to `system maintain cleanup`. ImageRecordFilename, a
// private file in the work folder (JSON, under a file lock like
// CronFailuresFilename: the dashboard may hold chem_orc.yml's lock); not
// part of snapshots (the images aren't either); uninstall removes it. It
// also keeps the answer to the one-off cleanup at the move to 3.0.

// ImageRecordEntry is one image reference: as Docker lists it
// (NormaliseImageRef), the image IDs it was seen with, the first and last
// day (YYYY-MM-DD) something of this installation referenced it, and what
// (ImageByInstance + ":" + instance, a companion's Name, ImageByHelper).
type ImageRecordEntry struct {
	Ref   string   `json:"ref"`
	IDs   []string `json:"ids,omitempty"`
	First string   `json:"first"`
	Last  string   `json:"last"`
	By    []string `json:"by"`
}

// ImageRecord is the file: its schema, the one-off's answer
// (ImageOneOff*, "" while not asked) and when, and the images.
type ImageRecord struct {
	Schema     int                `json:"schema"`
	OneOff     string             `json:"one_off,omitempty"`
	OneOffTime string             `json:"one_off_time,omitempty"`
	Images     []ImageRecordEntry `json:"images"`
}

// ImageRecordPath is the record's path in the work folder.
func ImageRecordPath() string { return WorkDir.Join(ImageRecordFilename).String() }

// imageRecordDay is today as the record keeps it; tests replace it.
var imageRecordDay = func() string { return time.Now().Format(time.DateOnly) }

// ReadImageRecord reads the record; a missing file is an empty record. An
// unreadable one is empty too (with a debug line): it is rebuilt from what
// is referenced next, which loses only the stale entries.
func ReadImageRecord() (ImageRecord, error) {
	content, err := os.ReadFile(ImageRecordPath())
	if os.IsNotExist(err) {
		return ImageRecord{Schema: ImageRecordSchema}, nil
	}
	if err != nil {
		return ImageRecord{Schema: ImageRecordSchema}, err
	}
	return parseImageRecord(content), nil
}

func parseImageRecord(content []byte) ImageRecord {
	record := ImageRecord{Schema: ImageRecordSchema}
	if strings.TrimSpace(string(content)) == "" {
		return record
	}
	if err := json.Unmarshal(content, &record); err != nil {
		LogDebugErr(err, "%s is unreadable; starting it again", ImageRecordFilename)
		return ImageRecord{Schema: ImageRecordSchema}
	}
	record.Schema = ImageRecordSchema
	return record
}

// UpdateImageRecord runs change on the record under a lock on the file and
// writes it back (0600) when change reports a change. A dry run writes
// nothing; neither does a work folder without chem_orc.yml (nothing is
// installed there).
func UpdateImageRecord(change func(*ImageRecord) bool) error {
	if DryRun() || !ExistingFile(Conf.ConfigFileUsed()) {
		return nil
	}
	file, err := os.OpenFile(ImageRecordPath(), os.O_RDWR|os.O_CREATE, PrivateFileMode)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := LockFileBlocking(file); err != nil {
		return err
	}
	defer func() { _ = UnlockFile(file) }()
	_ = file.Chmod(PrivateFileMode)
	hideDotFile(ImageRecordPath())
	content, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	record := parseImageRecord(content)
	if !change(&record) && len(content) > 0 {
		return nil
	}
	sort.Slice(record.Images, func(i, j int) bool { return record.Images[i].Ref < record.Images[j].Ref })
	out, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	if err := file.Truncate(0); err != nil {
		return err
	}
	_, err = file.WriteAt(append(out, '\n'), 0)
	return err
}

// RecordImageRefs adds what refs names (image reference → what references
// it) to the record: a new reference gets today as first and last day, a
// known one today as its last day and any new referrer. ids (reference →
// image ID, when known) are added to the entries' IDs. It writes only when
// something changed, so running it at every start costs a read.
func RecordImageRefs(refs map[string][]string, ids map[string]string) error {
	if len(refs) == 0 && len(ids) == 0 {
		return nil
	}
	today := imageRecordDay()
	return UpdateImageRecord(func(record *ImageRecord) bool {
		changed := false
		index := map[string]int{}
		for i, e := range record.Images {
			index[e.Ref] = i
		}
		for ref, by := range refs {
			i, ok := index[ref]
			if !ok {
				record.Images = append(record.Images, ImageRecordEntry{Ref: ref, First: today, Last: today})
				i = len(record.Images) - 1
				index[ref] = i
				changed = true
				LogDecision("", "image recorded").Str("image", ref).Strs("by", by).Msgf("Recording %s as referenced by this installation", ref)
			}
			e := &record.Images[i]
			if e.Last != today {
				e.Last, changed = today, true
			}
			for _, b := range by {
				if !slices.Contains(e.By, b) {
					e.By = append(e.By, b)
					sort.Strings(e.By)
					changed = true
				}
			}
		}
		for ref, id := range ids {
			if i, ok := index[ref]; ok && id != "" && !slices.Contains(record.Images[i].IDs, id) {
				record.Images[i].IDs = append(record.Images[i].IDs, id)
				changed = true
			}
		}
		return changed
	})
}

// SetImageOneOff keeps the answer to the one-off cleanup (ImageOneOff*).
func SetImageOneOff(answer string) error {
	return UpdateImageRecord(func(record *ImageRecord) bool {
		record.OneOff, record.OneOffTime = answer, time.Now().Format(time.RFC3339)
		return true
	})
}

// NormaliseImageRef writes an image reference as `docker image ls` and
// RepoTags show it: without the default registry's ImageDefaultRegistry
// and ImageLibraryPrefix, with ":" + ImageDefaultTag when it names neither
// a tag nor a digest. "" stays "".
func NormaliseImageRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	ref = strings.TrimPrefix(ref, ImageDefaultRegistry)
	ref = strings.TrimPrefix(ref, ImageLibraryPrefix)
	if strings.Contains(ref, "@") {
		return ref
	}
	if !strings.Contains(ref[strings.LastIndex(ref, "/")+1:], ":") {
		ref += ":" + ImageDefaultTag
	}
	return ref
}
