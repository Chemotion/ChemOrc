package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/Chemotion/chemOrc/core"
)

// archiveTestDump is a gzipped plain-format pg_dump that passes the dump
// verification of `manage archive` (header and completion trailer).
func archiveTestDump() []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte("--\n-- PostgreSQL database dump\n--\nSELECT 1;\n--\n-- PostgreSQL database dump complete\n--\n"))
	_ = w.Close()
	return b.Bytes()
}

// cliFakeContainerClock numbers the files cliFakeSnapshotContainers writes.
var cliFakeContainerClock atomic.Int64

// cliFakeSnapshotContainers stands in for the containers a snapshot runs
// (the same fake as engine's fakeSnapshotContainers) and reports whether args
// was one of them: `eln chemotion backup` writes backup-<stamp> files
// to <instance>/shared/backup, the busybox external tar writes its archive
// to the /out mount. instanceDir is used when the call has no dir.
func cliFakeSnapshotContainers(instanceDir string, args []string) bool {
	joined := strings.Join(args, " ")
	switch {
	case strings.Contains(joined, "eln chemotion backup"):
		backupDir := filepath.Join(instanceDir, "backup")
		_ = os.MkdirAll(backupDir, 0755)
		stamp := fmt.Sprintf("010101-%06d", cliFakeContainerClock.Add(1))
		if !strings.Contains(joined, "BACKUP_WHAT=data") {
			_ = os.WriteFile(filepath.Join(backupDir, "backup-"+stamp+core.SnapshotDBSuffix), cliFakeGz("-- "+core.PgDumpHeader+"\nSELECT 1;\n-- "+core.PgDumpTrailer+"\n"), 0644)
		}
		if !strings.Contains(joined, "BACKUP_WHAT=db") {
			_ = os.WriteFile(filepath.Join(backupDir, "backup-"+stamp+core.SnapshotDataSuffix), cliFakeTarGz(), 0644)
		}
		return true
	case strings.Contains(joined, core.ImageBusybox) && strings.Contains(joined, "-czf /out/"):
		outDir := ""
		for i, a := range args {
			if i > 0 && args[i-1] == "-v" && strings.HasSuffix(a, ":/out") {
				outDir = strings.TrimSuffix(a, ":/out")
			}
		}
		file := strings.SplitN(strings.SplitN(joined, "-czf /out/", 2)[1], " ", 2)[0]
		_ = os.WriteFile(filepath.Join(outDir, strings.Trim(file, "'")), cliFakeTarGz(), 0644)
		return true
	}
	return false
}

func cliFakeGz(content string) []byte {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	_, _ = gw.Write([]byte(content))
	_ = gw.Close()
	return buf.Bytes()
}

func cliFakeTarGz() []byte {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	_ = tw.WriteHeader(&tar.Header{Name: "x.txt", Mode: 0600, Size: 2})
	_, _ = tw.Write([]byte("x\n"))
	_ = tw.Close()
	_ = gw.Close()
	return buf.Bytes()
}
