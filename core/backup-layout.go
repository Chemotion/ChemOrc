package core

import (
	"strings"
)

// InstanceBackupDir is the folder of an instance's snapshot sets: the one
// chem_orc.yml records for it (BackupFoldersKey), else
// instances/<internal>/backup (relative to the work folder, as WorkDir is).
func InstanceBackupDir(internal string) string {
	if dir := chosenBackupFolder(internal, BackupKindSnapshot); dir != "" {
		return dir
	}
	return DefaultBackupFolder(internal, BackupKindSnapshot)
}

// InstanceArchiveDir is the folder of an instance's restic repository: the
// one chem_orc.yml records for it, else instances/<internal>/archive.
func InstanceArchiveDir(internal string) string {
	if dir := chosenBackupFolder(internal, BackupKindArchive); dir != "" {
		return dir
	}
	return DefaultBackupFolder(internal, BackupKindArchive)
}

// DefaultBackupFolder is where the backups of kind (BackupKindSnapshot,
// BackupKindArchive) of an instance are kept when no folder is chosen for
// them: in the instance's folder.
func DefaultBackupFolder(internal, kind string) string {
	if kind == BackupKindArchive {
		return WorkPath(InstancesWord, internal, InstanceArchiveFolder)
	}
	return WorkPath(InstancesWord, internal, InstanceBackupFolder)
}

// BackupMountSourceOf is the host folder compose.orc.yml mounts at
// BackupMountTarget for the instance whose internal name is internal: the
// snapshot folder chosen for it, else BackupMountSource (relative to the
// instance's folder).
func BackupMountSourceOf(internal string) string {
	if dir := chosenBackupFolder(internal, BackupKindSnapshot); dir != "" {
		return dir
	}
	return BackupMountSource
}

// BackupFolderKey is the key of chem_orc.yml that records the folder of the
// backups of kind of the instance givenName.
func BackupFolderKey(givenName, kind string) string {
	return JoinKey(InstancesWord, givenName, BackupFoldersKey, kind)
}

// BackupFolderChosen: chem_orc.yml records a folder of its own for the
// backups of kind of the instance whose internal name is internal.
func BackupFolderChosen(internal, kind string) bool {
	return chosenBackupFolder(internal, kind) != ""
}

// ChosenBackupFolders are the folders chem_orc.yml records for the backups
// of the instance whose internal name is internal, by kind; empty when it
// keeps them in its own folder.
func ChosenBackupFolders(internal string) map[string]string {
	chosen := map[string]string{}
	for _, kind := range []string{BackupKindSnapshot, BackupKindArchive} {
		if folder := chosenBackupFolder(internal, kind); folder != "" {
			chosen[kind] = folder
		}
	}
	return chosen
}

// chosenBackupFolder is the folder chem_orc.yml records for the backups of
// kind of the instance whose internal name is internal; "" when there is
// none (or no such instance, e.g. one being made).
func chosenBackupFolder(internal, kind string) string {
	instances, err := GetInstances()
	if err != nil {
		return ""
	}
	for _, inst := range instances {
		if inst.Name == internal {
			return inst.BackupFolders[kind]
		}
	}
	return ""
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
