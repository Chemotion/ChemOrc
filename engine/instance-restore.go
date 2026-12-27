package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// restoreStagingName is the name a data archive is staged under in a new
// instance's backup folder (its /backup) while InstanceRestore extracts it.
const restoreStagingName = "restore-staging" + core.SnapshotDataSuffix

// settingsCarried are the keys of a settings file InstanceRestore puts into
// the new instance's section of chem_orc.yml after creating it (the
// retention of its backups among them: the sets brought along are pruned
// by the rules they were kept by); its name,
// address, port and image are the new instance's own, and its services and
// networks, privileges and proxy routing go in through the details
// (applySettingsDetails).
// settingsCarriedSameAddress go only to an instance at the same address:
// the Shibboleth id names it, and the IdP knows it by its address.
var (
	settingsCarried            = []string{"config", core.LocalPatchesKey, core.ShibbolethEnabledKey, core.BackupRetentionKey, core.BackupRetentionPlacesKey}
	settingsCarriedSameAddress = []string{"shibboleth_app_id", core.ShibbolethRegistrationKey}
)

// resolveBackupPath turns a backup path given by the user (relative, or a
// symbolic link) into the absolute path of the file itself.
func resolveBackupPath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return p
}

// setFileFor is the file with suffix of the snapshot set of dump (a path
// ending in SnapshotDBSuffix, encrypted or not), plain or encrypted; ""
// when there is none.
func setFileFor(dump, suffix string) string {
	if !strings.HasSuffix(backup.PlainName(dump), core.SnapshotDBSuffix) {
		return ""
	}
	return backup.SetFileFor(dump, suffix)
}

// readRestoreSettings reads the settings file of a restore:
// details.SettingsFile, else the one of the dump's set; nil when there is
// none (a dump from elsewhere).
func readRestoreSettings(details *NewInstance, db string) (map[string]any, error) {
	if details.NoSettings {
		return nil, nil
	}
	path := details.SettingsFile
	if path == "" {
		path = setFileFor(db, core.SnapshotSettingsSuffix)
	}
	if path == "" {
		return nil, nil
	}
	settings, err := backup.ReadSettingsFile(resolveBackupPath(path))
	if err != nil {
		return nil, core.ToError("could not read the settings stored with the backup: %w", err)
	}
	core.LogDecision(details.GivenName, "settings").Str("choice", "snapshot").Str("file", filepath.Base(path)).
		Msgf("%s takes its settings (services, networks, configuration) from %s.", details.GivenName, filepath.Base(path))
	return settings, nil
}

// applySettingsDetails puts the service model, the networks and privileges
// settings and the proxy routing (carryRoutingDetail) of a settings file
// into details, for InstanceCreate; they win over what the set's
// compose.orc.yml says (prepareCopiedCompose).
func applySettingsDetails(details *NewInstance, settings map[string]any) {
	if services, ok := settings["services"].(map[string]any); ok && len(services) > 0 {
		if encoded, err := json.Marshal(services); err == nil {
			details.ServiceModel = string(encoded)
		}
	}
	if networks, ok := settings["networks"].(string); ok && networks != "" {
		details.Networks = networks
	}
	if privileges, ok := settings["privileges"].(string); ok && privileges != "" {
		details.Privileges = privileges
	}
	carryRoutingDetail(details, settings)
}

// carryRoutingDetail keeps the new instance out of the reverse proxy when
// the settings say so and it has the address they were taken at: the choice
// was made for that address. A caller that gives NoProxy decides
// itself. It goes in through the details, not after the creation, because
// compose.orc.yml (PUBLIC_URL) follows it.
func carryRoutingDetail(details *NewInstance, settings map[string]any) {
	if noProxy, _ := settings[core.NoProxyKey].(bool); !noProxy || details.NoProxy != nil {
		return
	}
	givenName := details.GivenName
	if !settingsOfAddress(settings, details.AccessAddress) {
		core.LogDecision(givenName, "proxy routing").Str("choice", "not carried").Str("reason", "another address").
			Msgf("The instance of the backup was kept out of the reverse proxy; %s has another address, so that is not carried.", givenName)
		return
	}
	details.NoProxy = new(true)
	core.LogDecision(givenName, "proxy routing").Str("choice", "carried").Str("reason", "the same address").
		Msgf("%s is kept out of the reverse proxy, as the instance of the backup was at this address.", givenName)
}

// settingsOfAddress says whether the settings were taken at accessAddress.
func settingsOfAddress(settings map[string]any, accessAddress string) bool {
	old, _ := settings["accessaddress"].(string)
	return old != "" && old == accessAddress
}

// carryEncryption gives the new instance givenName the backup encryption
// record of its settings (record) when the key it names is in this work
// folder's credentials file; without the key there, its snapshots would be
// encrypted to a key nobody here holds, so the record is left out (one
// decision line either way). It reports whether it set the record.
func carryEncryption(givenName, internal string, record any) bool {
	section, ok := record.(map[string]any)
	if !ok {
		return false
	}
	enabled, _ := section["enabled"].(bool)
	keyID, _ := section["key_id"].(string)
	recipient, _ := section["recipient"].(string)
	if recipient == "" || keyID == "" {
		return false
	}
	// the new instance keeps a copy of the key in its own entry
	if known, err := backup.ShareKey(internal, keyID); err != nil || !known {
		reason := "its key is not here"
		if err != nil {
			reason = err.Error()
		}
		core.LogDecision(givenName, "backup encryption").Str("choice", "not carried").Str("key_id", keyID).Str("reason", reason).
			Msgf("%s does not take over the backup encryption of the backup (key %s: %s); switch it on with `instance backup encryption on` if wanted.", givenName, keyID, reason)
		return false
	}
	algorithm, _ := section["algorithm"].(string)
	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, core.BackupEncryptionKey), backup.EncryptionRecord(backup.EncryptionSettings{Enabled: enabled, Algorithm: algorithm, Recipient: recipient, KeyID: keyID}))
	core.LogDecision(givenName, "backup encryption").Str("choice", "carried").Bool("enabled", enabled).Str("key_id", keyID).
		Msgf("%s takes over the backup encryption of the backup (on: %v, key %s).", givenName, enabled, keyID)
	return true
}

// applySettingsCarried puts settingsCarried of a settings file into the
// new instance's section of chem_orc.yml, and settingsCarriedSameAddress
// when it has the address the settings were taken at.
func applySettingsCarried(givenName, internal, accessAddress string, settings map[string]any) error {
	changed := false
	keys := settingsCarried
	if settingsOfAddress(settings, accessAddress) {
		keys = append(append([]string{}, keys...), settingsCarriedSameAddress...)
	}
	for _, key := range keys {
		if v, ok := settings[key]; ok && v != nil {
			core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, key), v)
			changed = true
		}
	}
	if carryEncryption(givenName, internal, settings[core.BackupEncryptionKey]) {
		changed = true
	}
	if !changed {
		return nil
	}
	return core.WriteConfig(false)
}

// InstanceRestore creates a new instance (details, as for InstanceCreate) and
// restores into it a database dump (db), a data archive (data) and, if
// folder is not "", the folder part of a snapshot (compose files, .env,
// shared/, services/: RestoreFolderInto). The settings of the set (its
// section of chem_orc.yml: services, networks, configuration) are carried
// (SettingsFile).
//
// Every file is checked before the instance is created. The dump is loaded
// in one transaction (backup.RestoreDBFromFile). Any failure
// after the instance was created removes it again, so a failed restore
// leaves no half-restored instance behind. Under --dry-run nothing is
// created or written.
func InstanceRestore(details *NewInstance, db string, data string, folder string) (err error) {
	done := core.ActionStart("instance restore", details.Name)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("restore into " + details.GivenName)(&err)
	if !details.KeepsName {
		if err := core.RefuseReservedName(details.GivenName, "instance restore"); err != nil {
			return err
		}
	}
	db, data = resolveBackupPath(db), resolveBackupPath(data)
	if folder != "" {
		folder = resolveBackupPath(folder)
	}
	if err := checkRestoreFiles(details, db, data, folder); err != nil {
		return err
	}
	settings, err := readRestoreSettings(details, db)
	if err != nil {
		return err
	}
	if err := takeBackupKeys(details, db); err != nil {
		return err
	}

	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would create instance %s and restore %s, %s and %q into it", details.GivenName, db, data, folder)
		return nil
	}

	if err := core.Interrupted(); err != nil {
		return err
	}
	// The compose files of the backup's own instance: its ELN release and
	// the admin's file (prepareCopiedCompose).
	scratch, err := os.MkdirTemp(core.WorkDir, ".restore-compose-")
	if err != nil {
		return core.ToError("cannot prepare the compose files: %w", err)
	}
	defer os.RemoveAll(scratch)
	if err := prepareCopiedCompose(details, db, scratch); err != nil {
		return err
	}
	applySettingsDetails(details, settings)

	if err := InstanceCreate(details); err != nil {
		return core.ToError("Failed to create an instance to restore the files into: %w", err)
	}
	core.LogInfo("Successfully created a new production instance. Now restoring the backup into it")
	givenName, name := details.GivenName, details.Name
	instanceDir := core.WorkPath(core.InstancesWord, name)
	defer func() {
		if err == nil {
			return
		}
		core.LogWarn(err, "Restoration process failed; removing the partially-created instance %s. Check LOG!", givenName)
		// a new instance has no backups of its own to keep
		if _, errRemove := RemoveInstance(givenName, true, true); errRemove != nil {
			err = core.ToError("%w; removing the partially-created instance %s also failed: %w", err, givenName, errRemove)
		} else {
			ForgetSelectedInstance(givenName) // creation may have selected it
		}
	}()

	if err := applySettingsCarried(givenName, name, details.AccessAddress, settings); err != nil {
		return core.ToError("Restoration process failed: could not carry the settings: %w", err)
	}

	// The folder first: the configuration the ELN reads when it starts.
	if folder != "" {
		if err := backup.RestoreFolderInto(givenName, folder); err != nil {
			return core.ToError("Restoration process failed: %w", err)
		}
		// compose.orc.yml again, for what the folder brought (.env)
		if err := compose.WriteOverrideCompose(givenName, details.orcInput()); err != nil {
			return core.ToError("Restoration process failed: %w", err)
		}
	}

	if err := core.Interrupted(); err != nil {
		return core.ToError("Restoration process failed: %w", err)
	}
	if err := backup.RestoreDBFromFile(givenName, db); err != nil {
		return core.ToError("Restoration process failed: %w", err)
	}

	if err := core.Interrupted(); err != nil {
		return core.ToError("Restoration process failed: %w", err)
	}
	// The instance's data volume is new and empty.
	core.LogInfo("Restoring user data files...")
	staged, err := stageDataArchive(name, data)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(staged) }()
	if err := extractStagedData(givenName, instanceDir, filepath.Base(staged)); err != nil {
		return err
	}
	core.LogInfo("User data files restored successfully.")
	if err := core.Interrupted(); err != nil {
		return core.ToError("Restoration process failed: %w", err)
	}

	if errStop := core.CallVirtualizerDir(instanceDir, []string{"compose", "stop", "--timeout", core.StopTimeoutSeconds}); errStop != nil {
		core.LogWarn(errStop, "Could not stop %s after the restore", givenName)
	}
	core.LogInfo("Restoration completed successfully. Once switched on, `%s` can be found at: %s", givenName, details.AccessAddress)
	return nil
}

// checkRestoreFiles refuses the files of a restore that are missing, damaged,
// or can't be opened with the keys that are here.
func checkRestoreFiles(details *NewInstance, db, data, folder string) error {
	for _, f := range []string{db, data, folder} {
		if f != "" && !core.ExistingFile(f) {
			return core.ToError("backup file %s does not exist", f)
		}
	}
	// An encrypted set opens only with its key: missing or wrong, nothing
	// is changed (the caller may ask for it and try again).
	if err := backup.RequireKeys(db, data, folder, details.SettingsFile, details.SecretsFile, details.ComposeArchive,
		setFileFor(db, core.SnapshotSettingsSuffix), setFileFor(db, core.SnapshotSecretsSuffix), setFileFor(db, core.SnapshotComposeSuffix)); err != nil {
		return err
	}
	// and every encrypted file is read to its end, before anything is stopped
	if err := backup.VerifyEncryptedFiles(db, data, folder, details.SettingsFile, details.SecretsFile, details.ComposeArchive,
		setFileFor(db, core.SnapshotSettingsSuffix), setFileFor(db, core.SnapshotSecretsSuffix), setFileFor(db, core.SnapshotComposeSuffix)); err != nil {
		return err
	}
	core.LogInfo("Verifying the backup files...")
	if err := backup.VerifyPgDump(db); err != nil {
		return core.ToError("the database dump %s cannot be restored: %w", db, err)
	}
	for _, f := range []string{data, folder} {
		if f == "" {
			continue
		}
		if err := backup.VerifyBackupFile(f); err != nil {
			return core.ToError("the archive %s cannot be restored: %w", f, err)
		}
	}
	// an archive RestoreFolderInto would refuse is refused before an
	// instance is made for it
	if folder != "" {
		if err := backup.CheckFolderArchive(details.GivenName, folder); err != nil {
			return err
		}
	}
	return nil
}

// takeBackupKeys puts the keys the dump was made with into details: those of
// details.SecretsFile, else of the file of the dump's own snapshot set. Keys a
// caller put into details already win. Without OTP_SECRET_KEY the new instance
// gets a new one, and the ELN then wipes every user's 2FA.
func takeBackupKeys(details *NewInstance, db string) error {
	secretsPath := details.SecretsFile
	if secretsPath == "" {
		secretsPath = backup.SecretsPathForDump(db)
	}
	if secretsPath != "" {
		secretsPath = resolveBackupPath(secretsPath)
		secrets, err := backup.LoadBackupSecrets(secretsPath)
		if err != nil {
			return core.ToError("could not read the backup's keys from %s: %w", secretsPath, err)
		}
		backup.ApplyBackupSecrets(&details.Keys, secrets)
		core.LogInfo("Using the keys stored with the backup (%s).", filepath.Base(secretsPath))
	}
	if details.Keys.OTPSecretKey == "" {
		core.LogWarn(nil, "The backup carries no %s: %s gets a new one, and every user who set up two-factor authentication loses it and has to enrol again.", backup.SecretOTPKey, details.GivenName)
	}
	return nil
}

// stageDataArchive puts a private copy of the archive data into the backup
// folder of the instance whose folder is name, and returns where it is: the
// data is extracted by a one-off eln container, which sees that folder as
// /backup. The caller removes the copy.
func stageDataArchive(name, data string) (staged string, err error) {
	backupDir := core.InstanceBackupDir(name)
	if err := os.MkdirAll(backupDir, 0755); err != nil {
		return "", core.ToError("Restoration process failed: could not create %s: %w", backupDir, err)
	}
	core.ClaimFolder(backupDir)
	staged = filepath.Join(backupDir, restoreStagingName)
	_ = os.Remove(staged)
	// an encrypted archive is decrypted into the staged copy, streamed
	if err := backup.DecryptSetFileTo(data, staged, core.SnapshotFileMode); err != nil {
		_ = os.Remove(staged)
		return "", core.ToError("Restoration process failed: could not stage %s: %w", data, err)
	}
	return staged, nil
}

// extractStagedData extracts the staged data archive (stageDataArchive) into
// the data volume of the instance whose folder is instanceDir.
func extractStagedData(givenName, instanceDir, archive string) error {
	extract := core.ToSprintf("tar tf /backup/%s >/dev/null && tar xz --exclude=.version --directory /chemotion/data/ < /backup/%s", archive, archive)
	timed := core.TimeStep(givenName, "data restore")
	err := core.CallVirtualizerDir(instanceDir, compose.ElnOneOffArgv([]string{"--entrypoint", "/bin/bash"}, "-c", extract))
	timed(err)
	if err != nil {
		return core.ToError("Restoration process failed: user data restoration failed: %w", err)
	}
	return nil
}
