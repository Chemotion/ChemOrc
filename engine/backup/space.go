package backup

import (
	"os"

	"github.com/Chemotion/chemOrc/core"
)

// mountBytes is the size of what a service of the instance mounts at target:
// a Docker volume is measured, a bind-mounted folder summed; 0 when it is
// not known.
func mountBytes(instanceDir, name, service, target string) uint64 {
	key, err := serviceMount(instanceDir, service, target)
	if err != nil || key == "" {
		return 0
	}
	source, isVolume, err := resticVolumeSource(instanceDir, name, key)
	if err != nil {
		return 0
	}
	if isVolume {
		return uint64(core.VolumeBytes(source))
	}
	return core.DirBytes(source)
}

// estimateSnapshotBytes is the most a snapshot (or an archive) of the
// instance adds: its database, its user data (when withData) and its folder
// without the backups, uncompressed, as an upper bound.
func estimateSnapshotBytes(givenName string, withData bool) uint64 {
	name := core.GetInternalName(givenName)
	instanceDir := core.WorkPath(core.InstancesWord, name)
	need := mountBytes(instanceDir, name, core.ServiceDB, core.PostgresDataDir)
	if withData {
		need += mountBytes(instanceDir, name, core.PrimaryService, core.ElnDataDir)
		if _, err := os.Stat(instanceDir); err == nil {
			need += core.DirBytes(instanceDir, core.BackupExcludedFolders...)
		}
	}
	return need
}

// requireSnapshotSpace refuses a snapshot or an archive (what) when the
// file system that holds dir (where it is written) can't take it; when the
// instance's snapshots are encrypted (twoCopies: not an archive) the estimate
// is doubled, for the plain and the encrypted copy that exist side by side.
func requireSnapshotSpace(givenName, what, dir string, withData, twoCopies bool) error {
	need := estimateSnapshotBytes(givenName, withData)
	if twoCopies && EncryptionOf(givenName).Enabled {
		// a file is encrypted beside its plain copy before that goes
		need *= 2
	}
	return core.RequireFreeSpace(givenName, what, dir, need)
}
