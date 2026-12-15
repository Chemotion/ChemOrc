package core

import (
	"strings"
)

// InstanceBackupDir is the folder of an instance's snapshot sets,
// instances/<internal>/backup (relative to the work folder, as WorkDir is).
func InstanceBackupDir(internal string) string {
	return WorkDir.Join(InstancesWord, internal, InstanceBackupFolder).String()
}

// InstanceArchiveDir is the folder of an instance's restic repository,
// instances/<internal>/archive.
func InstanceArchiveDir(internal string) string {
	return WorkDir.Join(InstancesWord, internal, InstanceArchiveFolder).String()
}

// AllInstancesCronName names the crontab blocks of the "all instances"
// backup schedule: one per installation, as several work folders may share
// a crontab.
func AllInstancesCronName() string {
	if id := InstallationID(); id != "" {
		return AllInstancesCronPrefix + id
	}
	return strings.TrimSuffix(AllInstancesCronPrefix, "-")
}
