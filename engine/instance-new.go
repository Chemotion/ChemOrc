package engine

import (
	"encoding/json"
	"os"
	"strconv"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/chigopher/pathlib"
	"github.com/spf13/viper"
)

// GetFreshPort gets a fresh port not assigned to other instances
func GetFreshPort() (port uint64) {
	existingPorts := core.AllPorts()
	var firstPort uint64
	if assigned := core.Conf.GetInt(core.JoinKey(core.StateWord, "first_port")); assigned == 0 {
		firstPort = core.FirstInstancePort
		core.Conf.Set(core.JoinKey(core.StateWord, "first_port"), firstPort)
	} else {
		firstPort = uint64(assigned)
	}
	for i := firstPort; i <= core.MaxPort; i++ {
		if core.ElementInSlice(i, &existingPorts) == -1 {
			port = i
			break
		}
	}
	return
}

// checkNewInstancePort refuses a port a new instance is asked for when
// another instance of this installation has it or something listens on it.
// An instance that replaces another (DetailKeepsPort) may take over the
// port of the one it replaces: that one is off by then, or retired.
func checkNewInstancePort(details map[string]string, port uint64) error {
	if details[DetailKeepsPort] == "true" {
		return nil
	}
	if insts, err := core.GetInstances(); err == nil {
		for other, inst := range insts {
			if inst.Port == port && other != details["givenName"] {
				return core.ToError("port %d is taken by the instance %s of this work folder", port, other)
			}
		}
	}
	if err := core.CheckPortAvailable(int(port)); err != nil {
		return core.ToError("%w", err)
	}
	return nil
}

// InstanceCreate runs creation of a new instance
func InstanceCreate(details map[string]string) (err error) {
	done := core.ActionStart("instance new", details["name"])
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("creation of " + details["givenName"])(&err)
	// the folder name becomes a path, and a failed creation removes it
	if err := core.NamePartValidate(details["name"]); err != nil {
		return core.ToError("the instance's folder name: %w", err)
	}
	if details[DetailKeepsName] != "true" {
		if err := core.RefuseReservedName(details["givenName"], "instance new"); err != nil {
			return err
		}
	}
	pro, add, port := core.SplitAddress(details["accessAddress"])
	details["protocol"], details["address"] = pro, add
	keptPort, keptBind := uint64(0), details[DetailKeptBind]
	if kept := details[DetailKeptPort]; kept != "" {
		keptPort, _ = strconv.ParseUint(kept, 10, 16)
	}
	if port == 0 {
		if keptPort != 0 {
			port = keptPort
		} else {
			port = GetFreshPort()
		}
		if details["address"] == "localhost" {
			details["accessAddress"] += core.ToSprintf(":%d", port)
		}
	} else {
		// before any file or container is made
		if err := checkNewInstancePort(details, port); err != nil {
			return err
		}
		if details["address"] == "localhost" {
			core.LogWarn(nil, "You suggested a port while running on localhost. We strongly recommend that you use the default schema i.e. do not assign a specific port.")
		}
	}
	details["port"] = strconv.FormatUint(port, 10)
	if warning := core.PlainHTTPWarningFor(details["accessAddress"]); warning != "" {
		core.LogWarn(nil, "%s", warning)
	}
	core.LogDecision(details["givenName"], "compose source").Str("choice", ComposeSourceKindOf(details["use"])).
		Str("to", ComposeTargetVersion(details["use"])).Str("compose", details["use"]).Str("reason", composeSourceReason(details["use"])).
		Msg("Compose file of the new instance")
	if core.DryRun() {
		// Nothing below is safe to simulate: it downloads or copies the compose
		// file, creates the instance folder and writes chem_orc.yml.
		core.LogInfo("[DRY-RUN] would create instance %s (%s) at %s on port %s from %s", details["givenName"], details["name"], details["accessAddress"], details["port"], details["use"])
		return nil
	}
	var composeFile pathlib.Path
	if details["use"] == core.ComposeEmbedded {
		dest := core.WorkDir.Join(core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.ComposeFilename))
		content, err := config.GetEmbeddedCompose()
		if err != nil {
			return core.ToError("Failed to load embedded compose template: %w", err)
		}
		if err := os.WriteFile(dest.String(), []byte(content), 0644); err == nil {
			composeFile = *dest
		} else {
			return core.ToError("Failed to write embedded compose template to disk: %w", err)
		}
	} else if core.ExistingFile(details["use"]) {
		dest := core.WorkDir.Join(core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.ComposeFilename))
		if err := core.CopyFile(details["use"], dest.String()); err == nil {
			composeFile = *dest
		} else {
			return core.ToError("Failed to copy the suggested compose file %s: %w", details["use"], err)
		}
	} else {
		var errDownload error
		composeFile, errDownload = core.DownloadFile(details["use"], core.WorkDir.Join(core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.ComposeFilename)).String())
		if errDownload != nil {
			return core.ToError("Download failed: %w", errDownload)
		}
	}
	if prepared, errRead := core.ReadYAML(composeFile.String()); errRead == nil {
		if err := core.RefuseImageBelowMinimum(prepared.GetString(core.JoinKey("services", core.PrimaryService, "image")), "create an instance with"); err != nil {
			composeFile.Remove()
			return err
		}
	}
	exposeErr := core.ChangeExposedPort(composeFile.String(), details["port"])
	if keptPort != 0 && keptPort == port {
		// published as the replaced instance was, bind address included
		exposeErr = core.CarryOverExposure(composeFile.String(), keptBind, details["port"])
	}
	if err := exposeErr; err != nil {
		composeFile.Remove()
		return core.ToError("Failed to update the downloaded compose file: %w", err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, details["givenName"], "port"), port)
	for _, key := range []string{"name", "accessAddress"} {
		core.Conf.Set(core.JoinKey(core.InstancesWord, details["givenName"], key), details[key])
	}
	// Until the instance is fully created and saved, a failure takes it back
	// out of the in-memory config: in the long-running dashboard the next
	// unrelated WriteConfig would otherwise persist a half-created instance.
	created, selectedBefore := false, core.CurrentInstance
	composeReached := false
	creatingDone := core.MarkInstanceCreating(details["givenName"])
	core.ZLog.Debug().Str("instance", details["givenName"]).Msg("The instance is marked as being created: lists and switches leave it out until it is made")
	defer func() {
		creatingDone()
		if !created {
			forgetInstance(details["givenName"])
			core.SetCurrentInstance(selectedBefore)
			removeFailedInstanceFolder(details["name"], composeReached)
		}
	}()
	core.LogInfo("Creating a new instance of %s called %s.", core.NameCLI, details["name"])
	if err := core.WorkDir.Join(core.InstancesWord, details["name"]).MkdirAll(); err == nil {
		if errRename := composeFile.Rename(core.WorkDir.Join(core.InstancesWord, details["name"], core.ComposeFilename)); errRename != nil {
			return core.ToError("Failed to move the prepared compose file into instance folder %s: %w", details["name"], errRename)
		}
		// The admin's file copied from the instance this one is made from
		// (prepareCopiedCompose); else EnsureComposeLayout makes an empty one.
		if admin := details[DetailAdminCompose]; admin != "" {
			dest := core.WorkDir.Join(core.InstancesWord, details["name"], core.AdminComposeFilename).String()
			if errCopy := core.CopyFileMode(admin, dest, core.PrivateFileMode); errCopy != nil {
				return core.ToError("Failed to put the copied %s into instance folder %s: %w", core.AdminComposeFilename, details["name"], errCopy)
			}
		}
		// Create host directories before starting containers to prevent Docker daemon from creating them as root-owned
		for _, folder := range core.InstanceHostFolders {
			if errMk := os.MkdirAll(core.WorkDir.Join(core.InstancesWord, details["name"], folder).String(), 0755); errMk != nil {
				return core.ToError("Unable to create host folder %s for new instance: %w", folder, errMk)
			}
		}
	} else {
		return core.ToError("Unable to create folder to store instances of %s: %w", core.NameProject, err)
	}

	// The service model: every service of compose.yml on, except what the
	// instance this one is made from had (DetailServiceModel).
	if err := setInitialServiceModels(details); err != nil {
		return err
	}
	if errWriteOverride := compose.WriteOverrideCompose(details["givenName"], details); errWriteOverride == nil {
		core.LogInfo("Written compose files %s and %s in the above steps.", core.ComposeFilename, core.OrcComposeFilename)
	} else {
		return core.ToError("Failed to write the extended compose file to its respective folder: %w", errWriteOverride)
	}
	instanceDir := core.WorkDir.Join(core.InstancesWord, details["name"]).String()
	// Before Compose makes anything: a copied admin file may claim what
	// another instance claims (CheckClashes); a shared named volume
	// refuses, as a restore would write into the other's data.
	if err := compose.CheckClashes(details["givenName"]); err != nil {
		return core.ToError("Refusing to create %s: %w", details["givenName"], err)
	}
	// The images first: cancelled here, nothing of the instance exists yet.
	if err := core.PullMissing(details["givenName"], instanceDir); err != nil {
		return core.ToError("Failed to download the images of %s: %w", details["givenName"], err)
	}
	if err := core.Interrupted(); err != nil {
		return err
	}
	composeReached = true
	if err := core.CallVirtualizerDir(instanceDir, []string{"compose", "up", "--no-start"}); err != nil {
		return core.ToError("Failed to setup an instance of %s: %w", core.NameProject, err)
	}
	if err := core.Interrupted(); err != nil {
		return err
	}
	var firstRun bool
	selectorKey := core.JoinKey(core.StateWord, core.SelectorWord)
	if !core.ExistingFile(core.Conf.ConfigFileUsed()) && core.CurrentInstance == "" {
		firstRun = true
		core.SetCurrentInstance(details["givenName"])
	} else if core.CurrentInstance == "" && core.Conf.GetString(selectorKey) == "" {
		// Nothing selected, though chem_orc.yml exists: e.g. only cli_state
		// was written so far (`--airgap` on the first command persists it
		// before the instance is made). Select the new instance, as on a
		// first run; otherwise the next command fails "The active instance
		// '' is not defined".
		core.SetCurrentInstance(details["givenName"])
		core.Conf.Set(selectorKey, core.CurrentInstance)
		defer func() {
			if !created {
				core.Conf.Set(selectorKey, "")
			}
		}()
	}
	compose := viper.New()
	compose.SetConfigFile(composeFile.String())
	compose.ReadInConfig()
	core.Conf.Set(core.JoinKey(core.InstancesWord, details["givenName"], "image"), compose.GetString(core.JoinKey("services", "eln", "image")))
	if err := core.WriteConfig(firstRun); err != nil {
		return core.ToError("Failed to write config file: %w", err)
	}
	created = true
	// The first instance makes this an installation: from now on the daily
	// check of its identity key runs (uninstall removes it again).
	EnsureInstallationSchedule()
	return nil
}

// forgetInstance removes an instance from the in-memory config only (callers
// decide whether to write). It deletes the raw map key, so other instances
// keep every key exactly as loaded.
func forgetInstance(givenName string) {
	_ = core.Conf.Replace(core.JoinKey(core.InstancesWord, givenName), nil) // a map of maps: can't fail
}

// removeFailedInstanceFolder takes away what a failed InstanceCreate left:
// the Docker resources a partly failed `compose up --no-start` made (when it
// was reached) and the instance folder. The folder's name carries a new unique
// suffix, so this call created it and nothing else is in it. Without this a
// failed create would leave instances/<name>/ behind with no config entry
// pointing at it.
func removeFailedInstanceFolder(name string, composeReached bool) {
	if name == "" || core.DryRun() {
		return
	}
	dir := core.WorkDir.Join(core.InstancesWord, name)
	if exists, _ := dir.Exists(); !exists {
		return
	}
	if composeReached {
		if err := core.CallVirtualizerDir(dir.String(), []string{"compose", "down", "--volumes", "--remove-orphans", "--timeout", core.StopTimeoutSeconds}); err != nil {
			core.LogWarn(err, "Could not remove the Docker resources of the failed instance %s; `%s system maintain cleanup` lists leftovers.", name, core.CommandForCLI)
		}
		compose.RemoveProjectNetworks(name)
	}
	if err := os.RemoveAll(dir.String()); err != nil {
		core.LogWarn(err, "Could not remove the folder %s of the failed instance.", dir.String())
	}
}

// setInitialServiceModels puts the service model of a new instance into
// Conf (compose.InitialServiceModels): its compose.yml is in its folder.
func setInitialServiceModels(details map[string]string) error {
	givenName := details["givenName"]
	doc, err := core.ReadYamlNode(core.WorkDir.Join(core.InstancesWord, details["name"], core.ComposeFilename).String())
	if err != nil {
		return core.ToError("cannot read the services of %s: %w", givenName, err)
	}
	var carried map[string]core.ServiceModel
	if raw := details[DetailServiceModel]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &carried); err != nil {
			return core.ToError("unreadable service model to carry over: %w", err)
		}
	}
	for service, m := range compose.InitialServiceModels(givenName, core.FindMapValue(doc.Content[0], "services"), carried) {
		core.SetServiceModel(givenName, service, m)
	}
	// per-link networks carry over like the services (shared is the default)
	if details[DetailNetworks] == core.NetworksPerLink {
		core.SetInstanceNetworks(givenName, core.NetworksPerLink)
		core.LogDecision(givenName, "networks").Str("choice", core.NetworksPerLink).Str("reason", "the instance it is made from").
			Msgf("%s has per-link networks, as the instance it is made from", givenName)
	}
	// and so do minimal privileges (standard is the default)
	if details[DetailPrivileges] == core.PrivilegesMinimal {
		core.SetInstancePrivileges(givenName, core.PrivilegesMinimal)
		core.LogDecision(givenName, "privileges").Str("choice", core.PrivilegesMinimal).Str("reason", "the instance it is made from").
			Msgf("%s has minimal privileges, as the instance it is made from", givenName)
	}
	// a carried pin must suit this instance's ELN release
	_, err = compose.ReconcilePins(givenName, false)
	return err
}
