package core

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// FreeSpace is the space, in bytes, left for the current user on the file
// system that holds dir; a variable so that tests can fake it.
var FreeSpace = freeSpaceOS

// HumanBytes writes a byte count in binary units ("1.5 GiB").
func HumanBytes(n uint64) string {
	const unit = 1024
	if n < unit {
		return ToSprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return ToSprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// existingParent is dir, or the nearest of its parents that exists: a folder
// still to be made lives on the file system of the one that holds it.
func existingParent(dir string) string {
	for d := dir; ; {
		if _, err := os.Stat(d); err == nil {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return dir
		}
		d = parent
	}
}

// WithMargin is need plus the safety margin the preflights add.
func WithMargin(need uint64) uint64 {
	return need + need/100*DiskMarginPercent + DiskMarginBytes
}

// RequireFreeSpace refuses a step (what) that needs about need bytes when the
// file system holding dir (the folder it writes to) has less free; the
// margin is added to need. The decision is logged either way. When the free
// space can't be told, it warns and lets the step go on.
func RequireFreeSpace(givenName, what, dir string, need uint64) error {
	required := WithMargin(need)
	checked := existingParent(dir)
	free, err := FreeSpace(checked)
	if err != nil {
		LogWarn(err, "Could not tell the free space in %s for %s; going on", checked, what)
		return nil
	}
	if free < required {
		LogDecision(givenName, "free space").Str("choice", "refused").Str("step", what).Str("path", checked).
			Uint64("free", free).Uint64("need", required).Msg("Not enough free space")
		return ToError("not enough free space for %s: %s needed (the estimate %s plus a safety margin), %s free in %s", what, HumanBytes(required), HumanBytes(need), HumanBytes(free), checked)
	}
	LogDecision(givenName, "free space").Str("choice", "enough").Str("step", what).Str("path", checked).
		Uint64("free", free).Uint64("need", required).
		Msgf("%s free in %s, about %s needed for %s.", HumanBytes(free), checked, HumanBytes(required), what)
	return nil
}

// DirBytes is the size of the files under dir, without the top-level folders
// named in skip; what can't be read counts as 0.
func DirBytes(dir string, skip ...string) uint64 {
	var total uint64
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && filepath.Dir(p) == filepath.Clean(dir) && slices.Contains(skip, d.Name()) {
			return filepath.SkipDir
		}
		if d.Type().IsRegular() {
			if info, errInfo := d.Info(); errInfo == nil {
				total += uint64(info.Size())
			}
		}
		return nil
	})
	return total
}

// VolumeBytes is the size of a Docker volume, measured by a busybox `du`
// (a query: it reads only); 0 when it can't be measured.
func VolumeBytes(volume string) int64 {
	out, err := ExecCommand(nil, Virtualizer, "run", "--rm", "-v", volume+":/v:ro", ImageBusybox, "du", "-sk", "/v")
	if err != nil {
		LogDebugErr(err, "Could not measure the volume %s", volume)
		return 0
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return 0
	}
	kb, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return 0
	}
	return kb * 1024
}
