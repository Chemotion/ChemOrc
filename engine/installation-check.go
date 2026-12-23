package engine

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// The installation's identity key (see InstallationWord in constants.go):
// made on the first run, kept in chem_orc.yml's `installation` section and
// copied to the work folder's InstallationFilename, every snapshot set and
// every restic archive. CheckInstallation runs at the start of every run and
// once a day (the hidden `system maintain check-installation`), and heals the
// copies:
//
//   - the key in chem_orc.yml missing or damaged: restored from the file;
//   - the file missing or damaged: written again from chem_orc.yml;
//   - the two differ: the one whose id the labels (InstallationLabel) of this
//     installation's containers, volumes and networks carry wins;
//   - both lost: the newest snapshot set's (then restic archive's) copy whose
//     id the labels carry;
//   - nothing usable: a new key, and the ids on the labels become
//     installation.previous_ids, so that cleanup still treats what carries
//     them as this installation's.
//
// Every key is a hybrid (InstallationKeyAlg); a key that is Ed25519 only is
// no key.
//
// Nothing leaves the machine unless telemetry is on.

// InstallationMode says what CheckInstallation may do.
type InstallationMode int

const (
	// InstallationAtStart is the check at the start of a run: it heals the
	// copies and, when none is usable, makes a key.
	InstallationAtStart InstallationMode = iota
	// InstallationDaily is the daily job's check: it heals the copies from
	// each other and from snapshot sets, but makes no key and reads no
	// restic archive (that runs a container); it says so in the log instead.
	InstallationDaily
)

// InstallationResult says what CheckInstallation found and did.
type InstallationResult struct {
	ID      string // the installation's id after the check, "" if it has none
	Created bool   // a new key was made
	Healed  bool   // a copy was written
}

// installationLabelFormat prints the projects and installation id of a
// container, volume or network (docker ps / volume ls / network ls).
var installationLabelFormat = core.ToSprintf(`{{.Label %q}}\t{{.Label %q}}\t{{.Label %q}}`,
	core.LabelProject, "net.chemotion.cli.project", core.InstallationLabel)

// installationLabelIDs counts, per installation id, the containers, volumes
// and networks of the given compose projects (instance folders) that carry
// InstallationLabel. A seam for tests.
var installationLabelIDs = func(projects map[string]bool) map[string]int {
	counts := map[string]int{}
	for _, list := range [][]string{{"ps", "-a"}, {"volume", "ls"}, {"network", "ls"}} {
		args := append(list, "--filter", "label="+core.InstallationLabel, "--format", installationLabelFormat)
		out, err := core.ExecCommand(nil, core.Virtualizer, args...)
		if err != nil {
			core.LogDebugErr(err, "Could not list the labels of the %s", strings.Join(list, " "))
			continue
		}
		for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
			parts := strings.Split(strings.TrimSpace(line), "\t")
			if len(parts) != 3 || parts[2] == "" {
				continue
			}
			if projects[parts[0]] || projects[parts[1]] {
				counts[parts[2]]++
			}
		}
	}
	return counts
}

// installationProjects are the compose projects of this work folder's
// instances: the folders chem_orc.yml names and those under instances/
// (chem_orc.yml may be what was lost).
func installationProjects() map[string]bool {
	projects := map[string]bool{}
	if instances, err := core.GetInstances(); err == nil {
		for _, inst := range instances {
			if inst.Name != "" {
				projects[inst.Name] = true
			}
		}
	}
	entries, _ := os.ReadDir(core.WorkPath(core.InstancesWord))
	for _, e := range entries {
		if e.IsDir() && !core.IsRemovedFolder(e.Name()) && !strings.HasPrefix(e.Name(), ".") {
			projects[e.Name()] = true
		}
	}
	return projects
}

// labelledIDs counts the installation ids on this work folder's resources;
// no Docker call when it has no instances.
func labelledIDs() map[string]int {
	projects := installationProjects()
	if len(projects) == 0 {
		return map[string]int{}
	}
	return installationLabelIDs(projects)
}

// snapshotInstallationKeys are the keys the snapshot sets carry (in each
// instance's backup/, also those kept aside of removed instances, and in
// the snapshot folders chosen elsewhere), newest file first; an encrypted
// copy when its backup key is here.
func snapshotInstallationKeys() []core.InstallationKey {
	patterns := []string{filepath.Join(core.WorkPath(core.InstancesWord), "*", core.InstanceBackupFolder, "*"+core.SnapshotInstallationSuffix)}
	if instances, err := core.GetInstances(); err == nil {
		for _, inst := range instances {
			if dir := inst.BackupFolders[core.BackupKindSnapshot]; dir != "" {
				patterns = append(patterns, filepath.Join(dir, "*"+core.SnapshotInstallationSuffix))
			}
		}
	}
	var paths []string
	for _, pattern := range patterns {
		plain, _ := filepath.Glob(pattern)
		encrypted, _ := filepath.Glob(pattern + core.BackupEncryptedSuffix)
		paths = append(append(paths, plain...), encrypted...)
	}
	type found struct {
		key core.InstallationKey
		mod int64
	}
	var all []found
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		content, err := backup.ReadSetFile(p)
		if err != nil {
			core.LogDebugErr(err, "Skipping the key copy %s", p)
			continue
		}
		key, _, err := core.ParseInstallationFile(content)
		if err != nil {
			core.LogDebugErr(err, "Skipping the damaged key copy %s", p)
			continue
		}
		all = append(all, found{key, info.ModTime().UnixNano()})
	}
	slices.SortStableFunc(all, func(a, b found) int { return cmp.Compare(b.mod, a.mod) })
	keys := make([]core.InstallationKey, 0, len(all))
	for _, f := range all {
		keys = append(keys, f.key)
	}
	return keys
}

// archiveInstallationKeys are the keys the restic archives of the
// instances carry, newest first per instance; reading them runs restic
// containers. A seam for tests.
var archiveInstallationKeys = func(accept func(id string) bool) []core.InstallationKey {
	var keys []core.InstallationKey
	names := core.AllInstances()
	slices.Sort(names)
	for _, name := range names {
		keys = append(keys, backup.ResticInstallationKeys(name, accept)...)
	}
	return keys
}

// pickRecovered is the first of keys whose id the labels carry (any, when
// nothing carries a label yet); ok is false when there is none.
func pickRecovered(keys []core.InstallationKey, labels map[string]int) (key core.InstallationKey, ok bool) {
	for _, k := range keys {
		if id := k.ID(); id != "" && (len(labels) == 0 || labels[id] > 0) {
			return k, true
		}
	}
	return key, false
}

// CheckInstallation checks the copies of the installation's key and heals
// them (see the top of this file). It writes only when this process may
// write chem_orc.yml (ConfigWritable) and never in a dry run; it makes a key
// only at the start of a run (mode), and only where chem_orc.yml can be
// written. The daily job does nothing in a folder without chem_orc.yml.
func CheckInstallation(mode InstallationMode) (res InstallationResult, err error) {
	configPath := core.Conf.ConfigFileUsed()
	configExists := core.ExistingFile(configPath)
	if mode == InstallationDaily && !configExists {
		core.LogDebug("No %s here: nothing to check.", core.DefaultConfigFilepath)
		return res, nil
	}
	write := !core.DryRun() && ConfigWritable()
	filePath := core.InstallationFilePath()

	cfgKey := core.CurrentInstallationKey()
	cfgSet := core.Conf.IsSet(core.JoinKey(core.InstallationWord, "key"))
	_, cfgID, cfgErr := cfgKey.Signer()
	fileKey, fileID, fileErr := core.ReadInstallationFile(filePath)
	fileMissing := errors.Is(fileErr, fs.ErrNotExist)

	var key core.InstallationKey
	previous := core.InstallationPreviousIDs()
	writeConf, writeFile := false, false
	choice, reason := "keep", "both copies agree" // for the decision line below
	switch {
	case cfgErr == nil && fileErr == nil && cfgID == fileID:
		key = cfgKey
		writeConf = core.Conf.GetString(core.JoinKey(core.InstallationWord, "id")) != cfgID
	case cfgErr == nil && fileErr == nil:
		labels := labelledIDs()
		// chem_orc.yml is the main copy: it wins a tie
		winner, winnerID, loserID, corrected := cfgKey, cfgID, fileID, filePath
		if labels[fileID] > labels[cfgID] {
			winner, winnerID, loserID, corrected = fileKey, fileID, cfgID, configPath
		}
		key, writeConf, writeFile = winner, true, true
		choice, reason = "keep "+winnerID, core.ToSprintf("the copies differ; %d resources carry %s, %d carry %s (%s wins a tie)", labels[winnerID], winnerID, labels[loserID], loserID, core.DefaultConfigFilepath)
		if labels[loserID] > 0 {
			previous = append(previous, loserID)
		}
		core.LogWarn(nil, "The installation keys in %s (id %s) and %s (id %s) differ. Kept id %s, which %d of this installation's containers, volumes and networks carry (%d carry %s); %s is corrected.",
			configPath, cfgID, filePath, fileID, winnerID, labels[winnerID], labels[loserID], loserID, corrected)
	case cfgErr == nil:
		key, writeConf, writeFile = cfgKey, core.Conf.GetString(core.JoinKey(core.InstallationWord, "id")) != cfgID, true
		choice, reason = "rewrite the copy", "the copy is damaged"
		if fileMissing {
			reason = "the copy is missing"
			core.LogInfo("Writing the copy %s of the installation key (id %s).", filePath, cfgID)
		} else {
			core.LogWarn(fileErr, "The copy %s of the installation key is damaged; writing it again from %s.", filePath, configPath)
		}
	case fileErr == nil:
		key, writeConf = fileKey, true
		choice, reason = "restore from the copy", "the key in "+core.DefaultConfigFilepath+" is missing"
		if cfgSet {
			reason = "the key in " + core.DefaultConfigFilepath + " is damaged"
			core.LogWarn(cfgErr, "The installation key in %s is damaged; restoring it (id %s) from %s.", configPath, fileID, filePath)
		} else {
			core.LogWarn(nil, "The installation key is missing from %s; restoring it (id %s) from %s.", configPath, fileID, filePath)
		}
	default:
		labels := labelledIDs()
		recovered, found := pickRecovered(snapshotInstallationKeys(), labels)
		from := "a snapshot set"
		// Archives only when resources carry an id: each read runs a
		// container, and without labels (a first run, also of a folder
		// from before the key) there is no key to find.
		if !found && len(labels) > 0 && mode == InstallationAtStart && !core.DryRun() {
			accept := func(id string) bool { return labels[id] > 0 }
			recovered, found = pickRecovered(archiveInstallationKeys(accept), labels)
			from = "a restic archive"
		}
		if found {
			key, writeConf, writeFile = recovered, true, true
			id := key.ID()
			choice, reason = "recover from "+from, "both copies were lost"
			core.LogWarn(nil, "Both copies of the installation key (%s and %s) were lost; restored it (id %s) from %s.", configPath, filePath, id, from)
			break
		}
		if mode != InstallationAtStart {
			if configExists && (cfgSet || len(labels) > 0) {
				core.LogWarn(nil, "No usable copy of the installation key was found; the next %s run makes a new one.", core.NameCLI)
			}
			return res, nil
		}
		if !write {
			core.LogDebug("This installation has no key yet; it is made by a run that may write %s.", core.DefaultConfigFilepath)
			return res, nil
		}
		newKey, id, errNew := core.NewInstallationKey()
		if errNew != nil {
			return res, errNew
		}
		key, writeConf, writeFile, res.Created = newKey, true, true, true
		choice, reason = "make a new key", "this installation has none yet"
		if len(labels) > 0 || cfgSet {
			reason = "no usable copy was found"
		}
		var old []string
		for labelled := range labels {
			old = append(old, labelled)
		}
		slices.Sort(old)
		previous = append(previous, old...)
		if len(old) > 0 || cfgSet {
			core.LogWarn(nil, "No usable copy of the installation key was found: made a new one (id %s). Containers, volumes and networks with the earlier id(s) %s stay this installation's (installation.previous_ids). If telemetry is on, it reports as a new installation.",
				id, strings.Join(old, ", "))
		} else {
			core.LogInfo("Made this installation's identity key; its id is %s.", id)
		}
	}
	res.ID = key.ID()

	// A copy that holds another key than the chosen one is aligned with it.
	if cfgErr == nil && cfgKey != key {
		writeConf = true
	}
	if fileErr == nil && fileKey != key {
		writeFile = true
	}

	if !writeConf && !writeFile {
		return res, nil
	}
	core.LogDecision("", "installation key").Str("choice", choice).Str("reason", reason).Str("id", res.ID).Str("alg", key.Alg).
		Bool("write_config", writeConf).Bool("write_copy", writeFile).Msgf("Installation key: %s (%s)", choice, reason)
	if !write {
		if !cfgSet || cfgErr != nil || cfgKey != key {
			// this run uses the recovered key; a later run writes it
			_ = core.SetInstallation(key, previous)
		}
		core.LogDebug("The installation key's copies are corrected by a later run that may write %s.", core.DefaultConfigFilepath)
		return res, nil
	}
	if writeConf {
		if err := core.SetInstallation(key, previous); err != nil {
			return res, err
		}
		if err := core.WriteConfig(!configExists); err != nil {
			return res, core.ToError("could not save the installation key in %s: %w", configPath, err)
		}
	}
	if writeFile {
		if err := core.WriteInstallationFile(filePath, key, false); err != nil {
			return res, core.ToError("could not write the copy %s of the installation key: %w", filePath, err)
		}
	}
	res.Healed = true
	return res, nil
}

// InstallationCopyForDump reads the copy of an installation key that a
// snapshot set keeps beside its database dump at dbPath (the dump's name
// with SnapshotInstallationSuffix): the key and its id; ok is false when
// the set has none or it is damaged.
func InstallationCopyForDump(dbPath string) (key core.InstallationKey, id string, ok bool) {
	path := backup.SetFileFor(dbPath, core.SnapshotInstallationSuffix)
	if path == "" {
		return key, "", false
	}
	content, err := backup.ReadSetFile(path)
	if err == nil {
		key, id, err = core.ParseInstallationFile(content)
	}
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			core.LogDebugErr(err, "Ignoring the key copy beside %s", dbPath)
		}
		return key, "", false
	}
	return key, id, true
}

// AdoptInstallation makes another installation's key (from a backup) this
// installation's, so that a site restored after a disaster keeps its
// identity. Only for a work folder without instances; the key it replaces
// stays a previous id (the proxy or Dozzle may carry it). Both copies are
// written at once; the key keeps its algorithm.
func AdoptInstallation(key core.InstallationKey) error {
	if len(core.AllInstances()) > 0 {
		return core.ToError("this installation already has instances; it keeps its own identity")
	}
	_, id, err := key.Signer()
	if err != nil {
		return err
	}
	current := core.InstallationID()
	if id == current {
		return nil
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would adopt the installation id %s (instead of %s)", id, current)
		return nil
	}
	previous := append(core.InstallationPreviousIDs(), current)
	if err := core.SetInstallation(key, previous); err != nil {
		return err
	}
	if err := core.WriteConfig(!core.ExistingFile(core.Conf.ConfigFileUsed())); err != nil {
		return err
	}
	if err := core.WriteInstallationFile(core.InstallationFilePath(), key, false); err != nil {
		return err
	}
	core.LogInfo("This installation now has the id %s of the backup's installation (it had %s).", id, current)
	return nil
}
