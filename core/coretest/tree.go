package coretest

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"
)

// TreeEntry is what SnapshotTree records per path: enough to notice any
// create/delete, content change, or permission change.
type TreeEntry struct {
	Mode fs.FileMode
	Size int64  // 0 for directories (their reported size is fs-dependent)
	Hash string // sha256 of content; link target for symlinks; "" for dirs
}

// SnapshotTree walks root and returns every path beneath it (slash-separated,
// relative to root) with its mode, size and content hash.
func SnapshotTree(t *testing.T, root string) map[string]TreeEntry {
	t.Helper()
	snap := map[string]TreeEntry{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || rel == "." {
			return err
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		e := TreeEntry{Mode: info.Mode()}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			e.Hash, err = os.Readlink(p)
		case info.Mode().IsRegular():
			var data []byte
			if data, err = os.ReadFile(p); err == nil {
				sum := sha256.Sum256(data)
				e.Size, e.Hash = info.Size(), hex.EncodeToString(sum[:])
			}
		}
		snap[filepath.ToSlash(rel)] = e
		return err
	})
	if err != nil {
		t.Fatalf("failed to snapshot %s: %v", root, err)
	}
	return snap
}

// DiffTrees returns one human-readable line per created, modified or deleted
// path between two snapshots, sorted, skipping paths matching any allow
// pattern (path.Match syntax against the slash-separated relative path).
func DiffTrees(before, after map[string]TreeEntry, allow []string) []string {
	allowed := func(p string) bool {
		for _, pat := range allow {
			if ok, _ := path.Match(pat, p); ok {
				return true
			}
		}
		return false
	}
	var out []string
	for p, b := range before {
		if allowed(p) {
			continue
		}
		if a, ok := after[p]; !ok {
			out = append(out, "deleted:  "+p)
		} else if a != b {
			out = append(out, "modified: "+p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok && !allowed(p) {
			out = append(out, "created:  "+p)
		}
	}
	slices.Sort(out)
	return out
}
