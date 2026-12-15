package backup

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// composeArchiveMemberLimit caps what ReadComposeArchive reads of one
// member: compose files are small, and a damaged or foreign archive must
// not fill the memory.
const composeArchiveMemberLimit = 16 << 20

// WriteComposeArchive writes the compose archive of an instance to dest,
// which must not exist yet: a gzipped tar, private (SnapshotFileMode),
// holding the instance's compose files (InstanceComposeFiles, as they are,
// those that exist) and ComposeConfigFilename, the output of `docker
// compose config` in the instance folder — what Compose actually runs. A
// failing `config` is logged with its reason and the archive is written
// without it; only a failure to write the archive itself is an error. The
// files hold the instance's keys: nothing of their content is logged.
func WriteComposeArchive(givenName, instanceDir, dest string) error {
	if _, err := os.Lstat(dest); err == nil {
		return core.ToError("%s already exists", dest)
	}
	members := map[string][]byte{}
	var order []string
	for _, file := range core.InstanceComposeFiles {
		content, err := os.ReadFile(filepath.Join(instanceDir, file))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return core.ToError("could not read %s of %s: %w", file, givenName, err)
		}
		members[file] = content
		order = append(order, file)
	}
	if config, err := ComposeConfig(instanceDir, filepath.Dir(dest)); err != nil {
		core.LogWarn(err, "Could not record `%s compose config` of %s; the compose archive %s holds the compose files without it", core.Virtualizer, givenName, filepath.Base(dest))
	} else {
		members[core.ComposeConfigFilename] = config
		order = append(order, core.ComposeConfigFilename)
	}

	if err := writeTarGz(dest, order, members); err != nil {
		return err
	}
	logger := core.WithInstance(givenName)
	logger.Info().Str("file", filepath.Base(dest)).Int("members", len(order)).
		Bool("config", members[core.ComposeConfigFilename] != nil).Msg("Stored the compose files with the backup")
	return nil
}

// writeTarGz writes members (in order) as a private gzipped tar at dest,
// through a partial file renamed into place.
func writeTarGz(dest string, order []string, members map[string][]byte) error {
	partial := partialPath(dest)
	f, err := os.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, core.SnapshotFileMode)
	if err != nil {
		return err
	}
	written := false
	defer func() {
		if !written {
			_ = os.Remove(partial)
		}
	}()
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	for _, name := range order {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: core.SnapshotFileMode, Size: int64(len(members[name])), Typeflag: tar.TypeReg}); err != nil {
			_ = f.Close()
			return err
		}
		if _, err := tw.Write(members[name]); err != nil {
			_ = f.Close()
			return err
		}
	}
	for _, closer := range []io.Closer{tw, gw, f} {
		if err := closer.Close(); err != nil {
			_ = f.Close()
			return err
		}
	}
	if err := os.Rename(partial, dest); err != nil {
		return err
	}
	written = true
	return os.Chmod(dest, core.SnapshotFileMode)
}

// WriteLogsArchive writes the last ContainerLogTail lines of the log of
// each container of givenName (stopped ones too), redacted, as
// <service>.log in a private gzipped tar at dest. written is false, and
// nothing is written, when the instance has no container. A log that
// can't be read is left out with a warning.
func WriteLogsArchive(givenName, dest string) (written bool, err error) {
	if core.DryRun() {
		return false, nil
	}
	if _, err := os.Lstat(dest); err == nil {
		return false, core.ToError("%s already exists", dest)
	}
	containers, err := core.ServiceContainers(givenName, false)
	if err != nil {
		return false, err
	}
	members := map[string][]byte{}
	var order []string
	for _, c := range containers {
		out, err := core.ExecCommand(nil, core.Virtualizer, "logs", "--tail", strconv.Itoa(core.ContainerLogTail), "--timestamps", c.ID)
		if err != nil {
			core.LogWarn(err, "Could not read the log of %s of %s for the backup", c.Service, givenName)
			continue
		}
		name := c.Service + ".log"
		if _, dup := members[name]; dup {
			name = c.Service + "-" + c.ID + ".log"
		}
		members[name] = []byte(core.RedactText(string(out)))
		order = append(order, name)
	}
	if len(order) == 0 {
		return false, nil
	}
	if err := writeTarGz(dest, order, members); err != nil {
		return false, err
	}
	logger := core.WithInstance(givenName)
	logger.Info().Str("file", filepath.Base(dest)).Int("members", len(order)).Int("lines", core.ContainerLogTail).
		Msg("Stored the tails of the containers' logs with the backup")
	return true, nil
}

// ComposeConfig is the output of `docker compose config` for the instance
// folder dir. Compose writes it to a file (--output) in a private scratch
// folder under scratchParent, so its warnings on stderr stay out of it and
// the resolved file, with the instance's keys, never passes through the
// command log.
func ComposeConfig(dir, scratchParent string) ([]byte, error) {
	scratch, err := os.MkdirTemp(scratchParent, ".compose-config-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	out := filepath.Join(scratch, core.ComposeConfigFilename)
	if abs, errAbs := filepath.Abs(out); errAbs == nil {
		out = abs
	}
	// made first, private: Compose keeps the mode of a file it overwrites
	if err := os.WriteFile(out, nil, core.SnapshotFileMode); err != nil {
		return nil, err
	}
	if _, err := core.ExecCommandDir(dir, nil, core.Virtualizer, "compose", "config", "--output", out); err != nil {
		return nil, err
	}
	content, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	if len(content) == 0 {
		return nil, core.ToError("`%s compose config` wrote nothing", core.Virtualizer)
	}
	return content, nil
}

// ReadComposeArchive reads a compose archive (WriteComposeArchive): its
// members by name.
func ReadComposeArchive(path string) (map[string][]byte, error) {
	f, err := OpenSetFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return nil, core.ToError("%s is not a compose archive: %w", path, err)
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	members := map[string][]byte{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return members, nil
		}
		if err != nil {
			return nil, core.ToError("%s is damaged: %w", path, err)
		}
		if hdr.Typeflag != tar.TypeReg || strings.Contains(hdr.Name, "/") {
			continue
		}
		content, err := io.ReadAll(io.LimitReader(tr, composeArchiveMemberLimit+1))
		if err != nil {
			return nil, core.ToError("%s is damaged: %w", path, err)
		}
		if len(content) > composeArchiveMemberLimit {
			return nil, core.ToError("%s: %s is too large for a compose file", path, hdr.Name)
		}
		members[hdr.Name] = content
	}
}

// setSuffixes are the suffixes of a snapshot set's files, longest first.
var setSuffixes = []string{
	".data" + core.SnapshotDataSuffix, core.SnapshotResticPasswordSuffix, core.SnapshotSettingsSuffix, core.SnapshotFolderSuffix,
	core.SnapshotComposeSuffix, core.SnapshotLogsSuffix, core.SnapshotDataSuffix, core.SnapshotInstallationSuffix, core.SnapshotSecretsSuffix, core.SnapshotDBSuffix,
	core.BackupManifestSuffix,
}

// ComposeArchiveForFile is the compose archive of the snapshot set of file
// (any file of the set: its dump, its data archive …), plain or encrypted;
// "" when the set has none or the name is not one of a set's.
func ComposeArchiveForFile(file string) string {
	return SetFileFor(file, core.SnapshotComposeSuffix)
}
