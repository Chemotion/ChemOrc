package backup

import (
	"bufio"
	"bytes"
	"io"

	"github.com/Chemotion/chemOrc/core"
	vercompare "github.com/hashicorp/go-version"
)

// rdkitMolsCopy starts the COPY block of rdkit.mols in a plain pg_dump.
var rdkitMolsCopy = []byte("COPY rdkit.mols ")

// rdkitMolsRebuilt reports whether an instance of this ELN version rebuilds
// rdkit.mols after a restore (rebuildRdkitMols), so the dump's rows of it can
// be left out.
func rdkitMolsRebuilt(elnVersion string) bool {
	v, err := vercompare.NewVersion(elnVersion)
	since, errSince := vercompare.NewVersion(core.RdkitRebuildSince)
	return err == nil && errSince == nil && !v.LessThan(since)
}

// dropRdkitMolsRows streams r without the COPY block of rdkit.mols (its
// COPY line, its rows and the closing `\.`). A dump stores the table's mol
// column as CXSMILES text, which RDKit can't always read back: one such row
// fails the COPY, which stops the restore and rolls it back. The table is
// rebuilt from the samples afterwards.
func dropRdkitMolsRows(r io.Reader) io.ReadCloser {
	pr, pw := io.Pipe()
	done := make(chan struct{})
	core.Go(func() {
		defer close(done)
		br := bufio.NewReaderSize(r, 1<<16)
		skipping := false
		for {
			line, err := br.ReadBytes('\n')
			if len(line) > 0 {
				switch {
				case !skipping && bytes.HasPrefix(line, rdkitMolsCopy):
					skipping = true
				case skipping:
					if bytes.Equal(bytes.TrimRight(line, "\r\n"), []byte(`\.`)) {
						skipping = false
					}
				default:
					if _, werr := pw.Write(line); werr != nil {
						return // the reader was closed
					}
				}
			}
			if err == io.EOF {
				_ = pw.Close()
				return
			}
			if err != nil {
				_ = pw.CloseWithError(err)
				return
			}
		}
	})
	return &restrictFilter{PipeReader: pr, done: done}
}
