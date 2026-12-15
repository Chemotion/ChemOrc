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
	instanceDir := core.WorkDir.Join(core.InstancesWord, name).String()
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
// file system that holds dir (where it is written) can't take it.
func requireSnapshotSpace(givenName, what, dir string, withData bool) error {
	return core.RequireFreeSpace(givenName, what, dir, estimateSnapshotBytes(givenName, withData))
}
