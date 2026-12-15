package coretest

// This file is part of the chemCLI 0.2 takeover, which is deprecated: remove
// it once chemOrc is the standard (docs/developer-guide.md, "Removing the
// chemCLI takeover").

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/chigopher/pathlib"
)

// The chemCLI 0.2.33 fixture of the takeover tests (engine/takeover/testdata/chemcli-0.2.33,
// described in engine/takeover/chemcli_test.go): its two instances' internal names.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/developer-guide.md, "Removing the chemCLI takeover").
const (
	ChemCLIFixtureMain   = "main-6ea3802f"   // ELN 4.0.2, upgraded from 3.1.4
	ChemCLIFixtureLegacy = "legacy-2b7c9e1f" // ELN 3.1.4
	// ELN 4.0.2, behind the site's own Traefik: routing labels and an
	// external network added by hand to its docker-compose.cli.yml
	ChemCLIFixtureProxied = "proxied-91c4d2ab"
)

// ChemCLIFixtureTime is the time of every file CopyChemCLIFixture copies.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/developer-guide.md, "Removing the chemCLI takeover").
var ChemCLIFixtureTime = time.Date(2025, 11, 30, 9, 8, 7, 0, time.Local)

// ChemCLIFolder makes WorkDir (CoreTestFixture) a copy of the chemCLI
// fixture at src (relative to the calling test's package).
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/developer-guide.md, "Removing the chemCLI takeover").
func ChemCLIFolder(t *testing.T, src string) string {
	t.Helper()
	CoreTestFixture(t)
	dir := core.WorkDir.String()
	CopyChemCLIFixture(t, src, dir)
	return dir
}

// CopyChemCLIFixture copies the chemCLI fixture at src into dir, with the
// modes chemCLI's files have on a site: git keeps only the x bit.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/developer-guide.md, "Removing the chemCLI takeover").
func CopyChemCLIFixture(t *testing.T, src, dir string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		// a fixed time: what goes by a file's time (the stamp of a moved
		// backup) is the same in every run
		return os.Chtimes(target, ChemCLIFixtureTime, ChemCLIFixtureTime)
	})
	if err != nil {
		t.Fatal(err)
	}
	for rel, mode := range map[string]os.FileMode{
		"backup.sh": 0o755,
		filepath.Join(core.InstancesWord, ChemCLIFixtureMain, "shared/pullin/.env"):   0o600,
		filepath.Join(core.InstancesWord, ChemCLIFixtureLegacy, "shared/pullin/.env"): 0o640,
	} {
		if err := os.Chmod(filepath.Join(dir, rel), mode); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

// StubChemCLIUpstream serves chemCLI's upstream compose files
// (ChemCLIComposeURLPrefix + commit + …) through the download seam from
// <dir>/<commit>.yml, and the compose assets of chemCLI releases
// (ChemCLIReleaseComposeURLPrefix + tag + …) from <dir>/release-<tag>.yml.
// The download of an ELN version in the returned set fails, as without
// network.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/developer-guide.md, "Removing the chemCLI takeover").
func StubChemCLIUpstream(t *testing.T, dir string) map[string]bool {
	t.Helper()
	down := map[string]bool{}
	origDownload := core.DownloadFile
	t.Cleanup(func() { core.DownloadFile = origDownload })
	core.DownloadFile = func(fileURL, location string) (pathlib.Path, error) {
		file := strings.TrimSuffix(strings.TrimPrefix(fileURL, core.ChemCLIComposeURLPrefix), core.ChemCLIComposeURLSuffix) + ".yml"
		for version, c := range core.ChemCLIComposeCommits {
			if c+".yml" == file && down[version] {
				return pathlib.Path{}, errors.New("stubbed download failed: no network")
			}
		}
		if tag, ok := strings.CutPrefix(fileURL, core.ChemCLIReleaseComposeURLPrefix); ok {
			tag = strings.TrimSuffix(tag, core.ChemCLIReleaseComposeURLSuffix)
			for version, c := range core.ChemCLIReleaseComposeTags {
				if c == tag && down[version] {
					return pathlib.Path{}, errors.New("stubbed download failed: no network")
				}
			}
			file = "release-" + tag + ".yml"
		}
		content, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			return pathlib.Path{}, err
		}
		if err := os.WriteFile(location, content, 0o644); err != nil {
			return pathlib.Path{}, err
		}
		return *pathlib.NewPath(location), nil
	}
	return down
}
