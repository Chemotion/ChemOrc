package engine

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/webtool"
	"github.com/spf13/viper"
)

// GetFreshPort gets a fresh port not assigned to other instances and free
// on this host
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
		if core.ElementInSlice(i, &existingPorts) == -1 && toolOrProxyOwner(int(i)) == "" && core.CheckPortAvailable(int(i)) == nil {
			port = i
			break
		}
	}
	return
}

// checkNewInstancePort refuses a port a new instance is asked for when
// another instance of this installation has it, a web tool or the reverse
// proxy is set to it, or something listens on it.
// An instance that replaces another (KeepsPort) may take over the
// port of the one it replaces: that one is off by then, or retired.
func checkNewInstancePort(details *NewInstance, port uint64) error {
	if details.KeepsPort {
		return nil
	}
	if insts, err := core.GetInstances(); err == nil {
		for other, inst := range insts {
			if inst.Port == port && other != details.GivenName {
				return core.ToError("port %d is taken by the instance %s of this work folder", port, other)
			}
		}
	}
	if owner := toolOrProxyOwner(int(port)); owner != "" {
		return core.ToError("port %d belongs to %s of this work folder", port, owner)
	}
	if err := core.CheckPortAvailable(int(port)); err != nil {
		return core.ToError("%w", err)
	}
	return nil
}

// toolOrProxyOwner names the web tool or the reverse proxy the host port is
// configured for, running or not; "" when it is neither's.
func toolOrProxyOwner(port int) string {
	if owner := webtool.ToolOwner(port, nil); owner != "" {
		return owner
	}
	return webtool.ProxyOwner(port)
}

// CheckNewInstancePort says why a new instance can't take the host port: it
// is another instance's of this installation, a web tool's or the reverse
// proxy's, or something listens on it.
func CheckNewInstancePort(port uint64) error {
	return checkNewInstancePort(&NewInstance{}, port)
}

// InstanceCreate runs creation of a new instance
func InstanceCreate(details *NewInstance) (err error) {
	done := core.ActionStart("instance new", details.Name)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("creation of " + details.GivenName)(&err)
	if err := checkNewNames(details); err != nil {
		return err
	}
	port, kept, err := assignPort(details)
	if err != nil {
		return err
	}
	if warning := core.PlainHTTPWarningFor(details.AccessAddress); warning != "" {
		core.LogWarn(nil, "%s", warning)
	}
	core.LogDecision(details.GivenName, "compose source").Str("choice", ComposeSourceKindOf(details.Use)).
		Str("to", ComposeTargetVersion(details.Use)).Str("compose", details.Use).Str("reason", composeSourceReason(details.Use)).
		Msg("Compose file of the new instance")
	if core.DryRun() {
		// Nothing below is safe to simulate: it downloads or copies the compose
		// file, creates the instance folder and writes chem_orc.yml.
		core.LogInfo("[DRY-RUN] would create instance %s (%s) at %s on port %d from %s", details.GivenName, details.Name, details.AccessAddress, details.Port, details.Use)
		return nil
	}
	composeFile, err := fetchComposeFile(details.Use)
	if err != nil {
		return err
	}
	if err := prepareNewCompose(details, composeFile, kept); err != nil {
		return err
	}
	registerNewInstance(details, port)
	// Until the instance is fully created and saved, a failure takes it back
	// out of the in-memory config: in the long-running dashboard the next
	// unrelated WriteConfig would otherwise persist a half-created instance.
	created, selectedBefore := false, core.CurrentInstance
	composeReached := false
	creatingDone := core.MarkInstanceCreating(details.GivenName)
	core.ZLog.Debug().Str("instance", details.GivenName).Msg("The instance is marked as being created: lists and switches leave it out until it is made")
	defer func() {
		creatingDone()
		if !created {
			forgetInstance(details.GivenName)
			core.SetCurrentInstance(selectedBefore)
			removeFailedInstanceFolder(details.Name, composeReached)
		}
	}()
	core.LogInfo("Creating a new instance of %s called %s.", core.NameCLI, details.Name)
	composeFile, err = makeInstanceFolder(details, composeFile)
	if err != nil {
		return err
	}
	if err := configureNewInstance(details); err != nil {
		return err
	}
	if details.DeferSetup {
		// The caller downloads the images and makes the containers
		// meanwhile or later (InstanceSetup); starting the instance does
		// both too.
		core.LogDecision(details.GivenName, "images").Str("choice", "later").Msg("The images of the new instance are downloaded after it is created")
	} else {
		// The images first: cancelled here, nothing of the instance exists yet.
		instanceDir := core.WorkPath(core.InstancesWord, details.Name)
		if err := downloadInstanceImages(details.GivenName, instanceDir); err != nil {
			return err
		}
		composeReached = true
		if err := makeInstanceContainers(instanceDir); err != nil {
			return err
		}
	}
	firstRun, unselect := selectIfNoneIs(details.GivenName)
	defer func() {
		if !created {
			unselect()
		}
	}()
	recordImage(details.GivenName, composeFile)
	if err := core.WriteConfig(firstRun); err != nil {
		return core.ToError("Failed to write config file: %w", err)
	}
	created = true
	if !details.DeferSetup {
		// Writes chem_orc.yml, so only once that has the finished instance;
		// its ELN reads the files when it starts.
		compose.SyncElnFiles(details.GivenName)
	}
	// The first instance makes this an installation: from now on the daily
	// check of its identity key runs (uninstall removes it again).
	EnsureInstallationSchedule()
	return nil
}

// checkNewNames refuses a work folder Docker Compose can't work in, and a
// folder name or a given name an instance can't have.
func checkNewNames(details *NewInstance) error {
	// Docker Compose reads the path of a compose file as an address, where
	// "%" starts a code of two digits: in such a folder every command fails
	if dir, err := filepath.Abs(core.WorkDir); err == nil {
		if _, err := url.PathUnescape(dir); err != nil {
			return core.ToError("no instance can run in %s: Docker Compose can't work in a folder with %q in its path. Move %s to another folder", dir, "%", core.NameCLI)
		}
	}
	// the folder name becomes a path, and a failed creation removes it
	if err := core.NamePartValidate(details.Name); err != nil {
		return core.ToError("the instance's folder name: %w", err)
	}
	if !details.KeepsName {
		return core.RefuseReservedName(details.GivenName, "instance new")
	}
	return nil
}

// assignPort decides the host port of a new instance, before any file or
// container is made: the one its address names, else the one of the instance
// it replaces, else a fresh one. It completes details (the port, and the port
// of an address at localhost). kept says that it is the port of the replaced
// instance.
func assignPort(details *NewInstance) (port uint64, kept bool, err error) {
	_, address, port := core.SplitAddress(details.AccessAddress)
	if port == 0 {
		if details.KeptPort != 0 {
			port = details.KeptPort
		} else {
			port = GetFreshPort()
		}
		if port == 0 {
			return 0, false, core.ToError("no free port was found for the new instance; give its address with a port")
		}
		if address == "localhost" {
			details.AccessAddress += core.ToSprintf(":%d", port)
		}
	} else {
		if err := checkNewInstancePort(details, port); err != nil {
			return 0, false, err
		}
		if address == "localhost" {
			core.LogWarn(nil, "You suggested a port while running on localhost. We strongly recommend that you use the default schema i.e. do not assign a specific port.")
		}
	}
	details.Port = port
	return port, details.KeptPort != 0 && details.KeptPort == port, nil
}

// prepareNewCompose refuses a fetched compose file with an ELN below
// MinimumELNVersion, warns of one newer than chemOrc ships, and publishes it at the port of details: kept, as the
// replaced instance was, bind address included. A failure removes the file.
func prepareNewCompose(details *NewInstance, composeFile string, kept bool) error {
	if prepared, errRead := core.ReadYAML(composeFile); errRead == nil {
		image := prepared.GetString(core.JoinKey("services", core.PrimaryService, "image"))
		if err := core.RefuseImageBelowMinimum(image, "create an instance with"); err != nil {
			os.Remove(composeFile)
			return err
		}
		core.WarnNewerELN(details.GivenName, image)
	}
	port := strconv.FormatUint(details.Port, 10)
	err := core.ChangeExposedPort(composeFile, port)
	if kept {
		err = core.CarryOverExposure(composeFile, details.KeptBind, port)
	}
	if err != nil {
		os.Remove(composeFile)
		return core.ToError("Failed to update the downloaded compose file: %w", err)
	}
	return nil
}

// registerNewInstance puts the new instance into the configuration in
// memory; forgetInstance takes it out again.
func registerNewInstance(details *NewInstance, port uint64) {
	core.Conf.Set(core.JoinKey(core.InstancesWord, details.GivenName, "port"), port)
	core.Conf.Set(core.JoinKey(core.InstancesWord, details.GivenName, "name"), details.Name)
	core.Conf.Set(core.JoinKey(core.InstancesWord, details.GivenName, "accessAddress"), details.AccessAddress)
	if details.NoProxy != nil && *details.NoProxy {
		// before compose.orc.yml is written: its PUBLIC_URL follows it
		core.Conf.Set(core.JoinKey(core.InstancesWord, details.GivenName, core.NoProxyKey), true)
		core.LogDecision(details.GivenName, "proxy routing").Str("choice", "own port").
			Msg("The new instance is kept out of chemOrc's reverse proxy: it is reached at its own port")
	}
}

// makeInstanceFolder makes the folder of a new instance with its host
// folders, and moves the prepared compose file and the admin's one into it. It
// returns where the compose file is now. When it can't be moved it is removed;
// removeFailedInstanceFolder takes the folder away again.
func makeInstanceFolder(details *NewInstance, composeFile string) (composeInInstance string, err error) {
	if err := core.MkdirAllDefault(core.WorkPath(core.InstancesWord, details.Name)); err != nil {
		os.Remove(composeFile)
		return "", core.ToError("Unable to create folder to store instances of %s: %w", core.NameProject, err)
	}
	composeInInstance = core.WorkPath(core.InstancesWord, details.Name, core.ComposeFilename)
	if errRename := core.RenamePath(composeFile, composeInInstance); errRename != nil {
		os.Remove(composeFile)
		return "", core.ToError("Failed to move the prepared compose file into instance folder %s: %w", details.Name, errRename)
	}
	// The admin's file copied from the instance this one is made from
	// (prepareCopiedCompose); else EnsureComposeLayout makes an empty one.
	if admin := details.AdminCompose; admin != "" {
		dest := core.WorkPath(core.InstancesWord, details.Name, core.AdminComposeFilename)
		if errCopy := core.CopyFileMode(admin, dest, core.PrivateFileMode); errCopy != nil {
			return "", core.ToError("Failed to put the copied %s into instance folder %s: %w", core.AdminComposeFilename, details.Name, errCopy)
		}
	}
	// Create host directories before starting containers to prevent Docker daemon from creating them as root-owned
	for _, folder := range core.InstanceHostFolders {
		if errMk := os.MkdirAll(core.WorkPath(core.InstancesWord, details.Name, folder), 0755); errMk != nil {
			return "", core.ToError("Unable to create host folder %s for new instance: %w", folder, errMk)
		}
	}
	return composeInInstance, nil
}

// configureNewInstance sets the service model of a new instance, writes its
// compose.orc.yml, and refuses the instance when it would share a volume with
// another one. Docker has made nothing of it yet.
func configureNewInstance(details *NewInstance) error {
	// The service model: every service of compose.yml on, except what the
	// instance this one is made from had (ServiceModel).
	if err := setInitialServiceModels(details); err != nil {
		return err
	}
	if err := compose.WriteOverrideCompose(details.GivenName, details.orcInput()); err != nil {
		return core.ToError("Failed to write the extended compose file to its respective folder: %w", err)
	}
	core.LogInfo("Written compose files %s and %s in the above steps.", core.ComposeFilename, core.OrcComposeFilename)
	// Before Compose makes anything: a copied admin file may claim what
	// another instance claims (CheckClashes); a shared named volume
	// refuses, as a restore would write into the other's data.
	if err := compose.CheckClashes(details.GivenName); err != nil {
		return core.ToError("Refusing to create %s: %w", details.GivenName, err)
	}
	return nil
}

// selectIfNoneIs selects a new instance when no instance is selected.
// firstRun says that there is no chem_orc.yml yet, and unselect takes back
// what the configuration in memory was told of the selection.
func selectIfNoneIs(givenName string) (firstRun bool, unselect func()) {
	unselect = func() {}
	selectorKey := core.JoinKey(core.StateWord, core.SelectorWord)
	if !core.ExistingFile(core.Conf.ConfigFileUsed()) && core.CurrentInstance == "" {
		core.SetCurrentInstance(givenName)
		return true, unselect
	}
	if core.CurrentInstance == "" && core.Conf.GetString(selectorKey) == "" {
		// Nothing selected, though chem_orc.yml exists: e.g. only cli_state
		// was written so far (`--airgap` on the first command persists it
		// before the instance is made). Select the new instance, as on a
		// first run; otherwise the next command fails "The active instance
		// '' is not defined".
		core.SetCurrentInstance(givenName)
		core.Conf.Set(selectorKey, core.CurrentInstance)
		unselect = func() { core.Conf.Set(selectorKey, "") }
	}
	return false, unselect
}

// recordImage puts the eln image of a compose file into the configuration in
// memory.
func recordImage(givenName, composeFile string) {
	compose := viper.New()
	compose.SetConfigFile(composeFile)
	compose.ReadInConfig()
	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "image"), compose.GetString(core.JoinKey("services", "eln", "image")))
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
	dir := core.WorkPath(core.InstancesWord, name)
	if exists, _ := core.PathExists(dir); !exists {
		return
	}
	if composeReached {
		if err := core.CallVirtualizerDir(dir, []string{"compose", "down", "--volumes", "--remove-orphans", "--timeout", core.StopTimeoutSeconds}); err != nil {
			core.LogWarn(err, "Could not remove the Docker resources of the failed instance %s; `%s system maintain cleanup` lists leftovers.", name, core.CommandForCLI)
		}
		compose.RemoveProjectNetworks(name)
	}
	if err := os.RemoveAll(dir); err != nil {
		core.LogWarn(err, "Could not remove the folder %s of the failed instance.", dir)
	}
}

// setInitialServiceModels puts the service model of a new instance into
// Conf (compose.InitialServiceModels): its compose.yml is in its folder.
func setInitialServiceModels(details *NewInstance) error {
	givenName := details.GivenName
	doc, err := core.ReadYamlNode(core.WorkPath(core.InstancesWord, details.Name, core.ComposeFilename))
	if err != nil {
		return core.ToError("cannot read the services of %s: %w", givenName, err)
	}
	var carried map[string]core.ServiceModel
	if raw := details.ServiceModel; raw != "" {
		if err := json.Unmarshal([]byte(raw), &carried); err != nil {
			return core.ToError("unreadable service model to carry over: %w", err)
		}
	}
	for service, m := range compose.InitialServiceModels(givenName, core.FindMapValue(doc.Content[0], "services"), carried) {
		core.SetServiceModel(givenName, service, m)
	}
	// per-link networks carry over like the services (shared is the default)
	if details.Networks == core.NetworksPerLink {
		core.SetInstanceNetworks(givenName, core.NetworksPerLink)
		core.LogDecision(givenName, "networks").Str("choice", core.NetworksPerLink).Str("reason", "the instance it is made from").
			Msgf("%s has per-link networks, as the instance it is made from", givenName)
	}
	// and so do minimal privileges (standard is the default)
	if details.Privileges == core.PrivilegesMinimal {
		core.SetInstancePrivileges(givenName, core.PrivilegesMinimal)
		core.LogDecision(givenName, "privileges").Str("choice", core.PrivilegesMinimal).Str("reason", "the instance it is made from").
			Msgf("%s has minimal privileges, as the instance it is made from", givenName)
	}
	// a carried pin must suit this instance's ELN release
	_, err = compose.ReconcilePins(givenName, false)
	return err
}
