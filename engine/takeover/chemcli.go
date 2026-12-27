package takeover

// This file is part of the chemCLI 0.2 takeover, which is deprecated: remove
// it once chemOrc is the standard (docs/development/removing-the-takeover.md, "Removing the
// chemCLI takeover").

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/viper"
	"go.yaml.in/yaml/v3"
)

// The takeover of a chemCLI 0.2 folder. chemOrc takes the folder
// over in place: every compose file keeps its absolute path, because bind
// mounts resolve against it and Compose records the working folder on every
// container, while the data is in named volumes. Instance folders are never
// moved. The CLI drives it (cli/takeover-chemcli.go): the read-only preview,
// the shutdown of every instance, then the archive and the conversion as
// one transaction, then the report.

// ChemCLIInstance is one instance of a chemCLI 0.2 folder, as the preview
// sees it.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
type ChemCLIInstance struct {
	GivenName    string // the name chemCLI's commands took (-i)
	Name         string // the internal name: the folder below instances/ and the label's value
	Image        string // the eln image chem_cli.yml records
	ELNVersion   string // read from Image, or "unknown"
	BelowMinimum bool   // the ELN is older than MinimumELNVersion: it stays down until `instance upgrade`
	Running      bool   // a container with chemCLI's label for it is running
	// RunningUnknown: a dry run doesn't ask Docker, whose stand-in would
	// call every instance running.
	RunningUnknown bool
	// Where its compose files go (chemcli-classify.go):
	// UpstreamSource says whether the compose file of its ELN release
	// (UpstreamURL) was fetched or is chemOrc's embedded copy; ChemCLI is
	// what chemCLI wrote (to compose.orc.yml), Hand what was done by hand
	// (to compose.override.yml), Shadows what of that sets over chemOrc,
	// NotCarried what neither file takes.
	UpstreamSource string
	UpstreamURL    string
	// ComposeFileExtras are the files the COMPOSE_FILE of its .env named
	// after chemCLI's two: not carried (chemCLI's own commands never used
	// them), left in place and archived if they are in the work folder.
	ComposeFileExtras []string
	ChemCLI           []string
	Hand              []string
	Shadows           []string
	NotCarried        []string
	// RefusedAddresses are the addresses of services in its ELN files that
	// chemOrc would not take (serviceAddresses).
	RefusedAddresses []string
	// BackupFolder is the folder outside the instance's folder that its
	// files mounted at /backup by hand, or the target of its shared/backup
	// when that is a link: it becomes the folder of its snapshots (the
	// line goes). backupFrom is where its loose backup
	// files are ("": shared/backup).
	BackupFolder string
	backupFrom   string
	plan         *chemCLIPlan
}

// ChemCLIPreview is what the takeover of a chemCLI 0.2 folder will find and
// do; PreviewChemCLITakeover gathers it without changing anything.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
type ChemCLIPreview struct {
	Instances []ChemCLIInstance // sorted by GivenName
	// FreeBytes is the space left in the work folder; FreeErr says why it
	// is unknown.
	FreeBytes uint64
	FreeErr   error
	// OwnedByOthers are the folders below the instance folders that are
	// not the current user's (chemCLI let Docker create shared/backup and
	// shared/pullin as root); the takeover makes them the user's.
	OwnedByOthers []string
	// Leftovers are chemCLI's other files (core.ChemCLILeftovers,
	// ChemCLIInstanceLeftovers): archived, never removed.
	Leftovers []string
	// Problems block the takeover: a missing instance folder or compose
	// file, or a chemOrc file already in the way.
	Problems []string
}

// RunningInstances are the given names of the instances that run.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
func (p ChemCLIPreview) RunningInstances() (names []string) {
	for _, in := range p.Instances {
		if in.Running {
			names = append(names, in.GivenName)
		}
	}
	return
}

// BelowMinimumInstances are the given names of the instances below
// MinimumELNVersion.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
func (p ChemCLIPreview) BelowMinimumInstances() (names []string) {
	for _, in := range p.Instances {
		if in.BelowMinimum {
			names = append(names, in.GivenName)
		}
	}
	return
}

// readChemCLIConfig reads chem_cli.yml from the work folder.
func readChemCLIConfig() (*viper.Viper, error) {
	oldConf := viper.New()
	oldConf.SetConfigFile(core.WorkPath(core.ChemCLI02ConfigFilename))
	if err := oldConf.ReadInConfig(); err != nil {
		return nil, core.ToError("failed to read %s: %w", core.ChemCLI02ConfigFilename, err)
	}
	return oldConf, nil
}

// validChemCLIName reports whether name, an internal name from chem_cli.yml,
// is one folder name (no path, not "." or "..").
func validChemCLIName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`) && core.TextValidate(name) == nil
}

// chemCLIInstanceDir is an instance's folder, by its internal name.
func chemCLIInstanceDir(name string) string {
	return core.WorkPath(core.InstancesWord, name)
}

// PreviewChemCLITakeover looks at the chemCLI 0.2 folder in the work folder
// and changes nothing. It fails only when chem_cli.yml can't be read or
// Docker can't say which instances run.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
func PreviewChemCLITakeover() (ChemCLIPreview, error) {
	var p ChemCLIPreview
	oldConf, err := readChemCLIConfig()
	if err != nil {
		return p, err
	}
	givenNames := core.GetSubHeadings(oldConf, core.InstancesWord)
	slices.Sort(givenNames)
	for _, givenName := range givenNames {
		in := ChemCLIInstance{
			GivenName: givenName,
			Name:      oldConf.GetString(core.JoinKey(core.InstancesWord, givenName, "name")),
			Image:     oldConf.GetString(core.JoinKey(core.InstancesWord, givenName, "image")),
		}
		if !validChemCLIName(in.Name) {
			p.Problems = append(p.Problems, core.ToSprintf("%s names no valid instance folder (name: %q)", core.JoinKey(core.InstancesWord, givenName), in.Name))
			p.Instances = append(p.Instances, in)
			continue
		}
		dir := chemCLIInstanceDir(in.Name)
		if in.Image == "" { // chemCLI records it; read it from the compose file if not
			if compose, errRead := core.ReadYAML(filepath.Join(dir, core.ChemCLIComposeFilename)); errRead == nil {
				in.Image = compose.GetString(core.JoinKey("services", core.PrimaryService, "image"))
			}
		}
		if in.ELNVersion = core.ElnVersionFromImage(in.Image); in.ELNVersion == "" {
			in.ELNVersion = "unknown"
		}
		in.BelowMinimum = core.ELNBelowMinimum(in.ELNVersion)
		if core.DryRun() {
			in.RunningUnknown = true
		} else if in.Running, err = chemCLIInstanceRunning(in.Name); err != nil {
			return p, err
		}
		problems := chemCLIFolderProblems(in.Name)
		if len(problems) == 0 {
			address := oldConf.GetString(core.JoinKey(core.InstancesWord, givenName, "accessAddress"))
			if err := planChemCLIInstance(&in, address); err != nil {
				problems = append(problems, core.ToSprintf("cannot sort the compose files of %s by origin: %v", givenName, err))
			}
		}
		in.RefusedAddresses = serviceAddresses(in, false)
		p.Problems = append(p.Problems, problems...)
		p.OwnedByOthers = append(p.OwnedByOthers, foldersOwnedByOthers(dir)...)
		p.Instances = append(p.Instances, in)
	}
	p.Problems = append(p.Problems, chemCLIBackupFolderProblems(p.Instances)...)
	if version := oldConf.GetString("version"); !slices.Contains(strings.Fields(core.ChemCLIConfigVersions), version) {
		p.Problems = append(p.Problems, core.ToSprintf("%s has version %q: %s takes over chemCLI 0.2 folders (configuration version %s) only", core.ChemCLI02ConfigFilename, version, core.NameCLI, strings.Join(strings.Fields(core.ChemCLIConfigVersions), ", ")))
	}
	if core.ExistingFile(core.WorkPath(core.DefaultConfigFilepath)) {
		p.Problems = append(p.Problems, core.ToSprintf("%s already exists", core.DefaultConfigFilepath))
	}
	if _, _, err := core.ReadInstallationFile(core.InstallationFilePath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		p.Problems = append(p.Problems, core.ToSprintf("the copy of this installation's key can't be used (%v): make it readable, or move the file away to get a new key", err))
	}
	p.Leftovers = chemCLILeftovers(p.Instances)
	p.FreeBytes, p.FreeErr = core.FreeSpace(core.WorkDir)
	return p, nil
}

// composeHostPort is the host port of an instance's eln service in its
// docker-compose.yml, 0 if it can't be read.
func composeHostPort(name string) int {
	_, hostPort, set, err := core.PublishedExposure(filepath.Join(chemCLIInstanceDir(name), core.ChemCLIComposeFilename))
	if err != nil || !set {
		return 0
	}
	port, _ := strconv.Atoi(hostPort)
	return port
}

// chemCLIInstanceRunning asks Docker whether a container of the instance
// with internal name runs (also restarting or paused): chemCLI's label is
// on every container it made.
func chemCLIInstanceRunning(name string) (bool, error) {
	out, err := core.ExecCommand(nil, core.Virtualizer, "ps", "--filter", "label="+core.ChemCLILabelProject+"="+name, "--format", "{{.Names}}")
	if err != nil {
		return false, core.ToError("cannot tell whether the instance %s runs: %w", name, err)
	}
	return strings.TrimSpace(string(out)) != "", nil
}

// chemCLIFolderProblems are what keeps an instance folder from being taken
// over: chemCLI's compose files missing, or chemOrc's already there (a
// folder converted half-way by hand).
func chemCLIFolderProblems(name string) (problems []string) {
	dir := chemCLIInstanceDir(name)
	rel := filepath.ToSlash(filepath.Join(core.InstancesWord, name))
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return []string{core.ToSprintf("the instance folder %s is missing", rel)}
	}
	for _, file := range []string{core.ChemCLIComposeFilename, core.ChemCLIOverrideFilename} {
		if !core.ExistingFile(filepath.Join(dir, file)) {
			problems = append(problems, core.ToSprintf("%s/%s is missing", rel, file))
		}
	}
	for _, file := range core.InstanceComposeFiles {
		if _, err := os.Lstat(filepath.Join(dir, file)); err == nil {
			problems = append(problems, core.ToSprintf("%s/%s already exists", rel, file))
		}
	}
	if info, err := os.Lstat(filepath.Join(dir, core.InstanceEnvFilename)); err == nil && info.Mode()&os.ModeSymlink != 0 {
		problems = append(problems, core.ToSprintf("%s/%s is a symbolic link: the takeover archives regular files only; replace it with a copy of the file it points to", rel, core.InstanceEnvFilename))
	}
	return
}

// foldersOwnedByOthers lists, relative to the work folder, the topmost
// folders below dir that are not the current user's.
func foldersOwnedByOthers(dir string) (folders []string) {
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil // an unreadable folder below one of the user's is reported by its parent's owner, if at all
		}
		if owned, errOwner := core.OwnedByCurrentUser(path); errOwner == nil && !owned {
			if rel, errRel := filepath.Rel(core.WorkDir, path); errRel == nil {
				folders = append(folders, filepath.ToSlash(rel))
			}
			return filepath.SkipDir
		}
		return nil
	})
	return
}

// chemCLILeftovers lists, relative to the work folder and sorted, chemCLI's
// leftovers in the work folder and the instance folders.
func chemCLILeftovers(instances []ChemCLIInstance) (files []string) {
	add := func(dir string, patterns []string) {
		for _, pattern := range patterns {
			matches, _ := filepath.Glob(filepath.Join(dir, pattern))
			for _, match := range matches {
				if info, err := os.Lstat(match); err != nil || !info.Mode().IsRegular() {
					continue
				}
				if rel, err := filepath.Rel(core.WorkDir, match); err == nil {
					files = append(files, filepath.ToSlash(rel))
				}
			}
		}
	}
	add(core.WorkDir, core.ChemCLILeftovers)
	for _, in := range instances {
		if validChemCLIName(in.Name) {
			add(chemCLIInstanceDir(in.Name), core.ChemCLIInstanceLeftovers)
		}
	}
	slices.Sort(files)
	return dedupe(files)
}

// dedupe drops repeated entries from a sorted list.
func dedupe(sorted []string) []string {
	out := sorted[:0]
	for i, s := range sorted {
		if i == 0 || s != sorted[i-1] {
			out = append(out, s)
		}
	}
	return out
}

// StopChemCLIInstances stops the instances of p that run, with chemCLI's own
// compose files, in each instance folder. Every instance must be down
// before the takeover: running containers keep chemCLI's label, which
// chemOrc doesn't see, and the archive and its undo need a still folder.
// It takes them down (removes the containers, without -v: the volumes, and
// external networks, stay), so a restart policy can't bring them back with
// the Docker daemon; chemOrc's `on`, or chemCLI's after going back, makes
// them again.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
func StopChemCLIInstances(p ChemCLIPreview) error {
	for _, in := range p.Instances {
		if !in.Running {
			continue
		}
		core.LogInfo("Stopping the instance %s with chemCLI's compose files", in.GivenName)
		args := []string{"compose", "-f", core.ChemCLIComposeFilename, "-f", core.ChemCLIOverrideFilename, "down", "--timeout", core.StopTimeoutSeconds}
		if err := core.CallVirtualizerDir(chemCLIInstanceDir(in.Name), args); err != nil {
			return core.ToError("failed to stop the instance %s: %w", in.GivenName, err)
		}
	}
	return nil
}

// takeoverNow is the clock of the takeover's stamp; tests set it.
var takeoverNow = time.Now

// ChemCLIArchiveName is the name of the takeover's archive for stamp.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
func ChemCLIArchiveName(stamp string) string {
	return core.ChemCLITakeoverArchivePrefix + stamp + core.ChemCLITakeoverArchiveSuffix
}

// chemCLIArchiveMembers are the files the takeover's archive holds,
// relative to the work folder and sorted: chem_cli.yml, each instance's
// compose files, its shared/pullin .env and configuration files, and
// chemCLI's leftovers. Not the volumes, which the takeover does not touch,
// nor the backups, which it only moves (moveBackups; undone with the rest).
func chemCLIArchiveMembers(p ChemCLIPreview) []string {
	members := []string{core.ChemCLI02ConfigFilename}
	addRel := func(path string) {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return
		}
		// what lies outside the work folder is not changed, and could not be put back
		if rel, err := filepath.Rel(core.WorkDir, path); err == nil && filepath.IsLocal(rel) {
			members = append(members, filepath.ToSlash(rel))
		}
	}
	for _, in := range p.Instances {
		if !validChemCLIName(in.Name) {
			continue
		}
		dir := chemCLIInstanceDir(in.Name)
		addRel(filepath.Join(dir, core.ChemCLIComposeFilename))
		addRel(filepath.Join(dir, core.ChemCLIOverrideFilename))
		addRel(filepath.Join(dir, core.InstanceEnvFilename))
		pullin := filepath.Join(dir, filepath.FromSlash(core.ChemCLIPullinFolder))
		addRel(filepath.Join(pullin, ".env"))
		for _, extra := range in.ComposeFileExtras { // not carried: archived for the record
			if path := filepath.FromSlash(extra); filepath.IsAbs(path) {
				addRel(path)
			} else {
				addRel(filepath.Join(dir, path))
			}
		}
		if ymls, err := filepath.Glob(filepath.Join(pullin, "*.yml")); err == nil {
			for _, yml := range ymls {
				addRel(yml)
			}
		}
		_ = filepath.WalkDir(filepath.Join(pullin, "config"), func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				addRel(path)
			}
			return nil
		})
	}
	members = append(members, p.Leftovers...)
	slices.Sort(members)
	return dedupe(members)
}

// writeChemCLIArchive writes members (relative to the work folder) into a
// new gzipped tar at path, readable by its owner only (it holds the
// instances' secrets). A partial archive is removed.
func writeChemCLIArchive(path string, members []string) (err error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, core.PrivateFileMode)
	if err != nil {
		return core.ToError("cannot create the archive %s: %w", filepath.Base(path), err)
	}
	defer func() {
		if errClose := file.Close(); err == nil && errClose != nil {
			err = errClose
		}
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	if err = core.RestrictToOwner(path); err != nil {
		return err
	}
	zw := gzip.NewWriter(file)
	tw := tar.NewWriter(zw)
	for _, member := range members {
		if err = addToChemCLIArchive(tw, member); err != nil {
			return core.ToError("cannot archive %s: %w", member, err)
		}
	}
	if err = tw.Close(); err != nil {
		return err
	}
	if err = zw.Close(); err != nil {
		return err
	}
	return file.Sync()
}

// addToChemCLIArchive writes one regular file into tw, under its path
// relative to the work folder, with its mode, owner and time.
func addToChemCLIArchive(tw *tar.Writer, member string) error {
	path := core.WorkPath(member)
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return core.ToError("not a regular file")
	}
	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	header.Name = member
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := tw.WriteHeader(header); err != nil {
		return err
	}
	n, err := io.Copy(tw, file)
	if err == nil && n != header.Size {
		err = core.ToError("it changed while it was archived (%d of %d bytes)", n, header.Size)
	}
	return err
}

// archiveChemCLIFolder writes the takeover's archive for stamp into the
// work folder and returns its path.
func archiveChemCLIFolder(p ChemCLIPreview, stamp string) (string, error) {
	path := core.WorkPath(ChemCLIArchiveName(stamp))
	if err := writeChemCLIArchive(path, chemCLIArchiveMembers(p)); err != nil {
		return "", err
	}
	core.LogInfo("Archived chemCLI's files as %s", filepath.Base(path))
	return path, nil
}

// ChemCLITakeover is what a takeover did.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
type ChemCLITakeover struct {
	Archive      string   // the archive's name, in the work folder
	OldConfig    string   // chem_cli.yml's new name
	BelowMinimum []string // given names of the instances below MinimumELNVersion: down until `instance upgrade`
	Interrupted  bool     // SIGINT or SIGTERM came during the conversion, which finished first: stop now
	PlainHTTP    []string // given names of the instances on a plain http:// public address (PlainHTTPWarningFor)
	// ReservedNames are the given names that chemOrc reserves
	// (core.ReservedNameReason), with ReservedReasons: the instances
	// keep them and work; the CLI warns once.
	ReservedNames, ReservedReasons []string
	// WithComposeFileExtras are the instances whose .env named files in
	// COMPOSE_FILE that the takeover did not carry (ComposeFileExtras).
	WithComposeFileExtras []ChemCLIInstance
	// RetiredPrograms are chemCLI's program files that were set aside
	// (core.RetireProgram), by their new names in the work folder.
	RetiredPrograms []string
}

// The steps of the conversion, in order; takeoverFault names them.
const (
	takeoverStepClaim   = "claim"
	takeoverStepArchive = "archive"
	takeoverStepWrite   = "write"
	takeoverStepConfig  = "config"
	takeoverStepRetire  = "retire"
)

// takeoverFault is called after each step of the conversion; an error it
// returns fails the step. Tests inject failures with it.
var takeoverFault = func(step string) error { return nil }

// takeoverTx records how to undo what the conversion did, newest last.
type takeoverTx struct {
	undo []func() error
}

// rename renames from to to, and remembers to rename it back.
func (tx *takeoverTx) rename(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return core.ToError("%s already exists", to)
	}
	if err := core.MovePath(from, to); err != nil {
		return err
	}
	tx.undo = append(tx.undo, func() error { return core.MovePath(to, from) })
	return nil
}

// create makes a new file at path with content and mode, and remembers to
// remove it.
func (tx *takeoverTx) create(path string, content []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	tx.created(path)
	_, err = file.Write(content)
	if errClose := file.Close(); err == nil {
		err = errClose
	}
	if err == nil {
		err = os.Chmod(path, mode) // through the umask
	}
	return err
}

// writeInstance writes an instance's compose files as the preview planned
// them, and the files its COMPOSE_FILE names besides (EnsureComposeLayout).
// An instance's .env that was there is archived; a new one is removed on
// failure.
func (tx *takeoverTx) writeInstance(in ChemCLIInstance) error {
	if in.plan == nil {
		return core.ToError("its compose files were not sorted by origin")
	}
	dir := chemCLIInstanceDir(in.Name)
	for _, file := range []struct {
		name    string
		content []byte
		mode    os.FileMode
	}{
		{core.ComposeFilename, in.plan.compose, 0o644},
		{core.OrcComposeFilename, in.plan.orc, core.PrivateFileMode}, // its secrets
		{core.AdminComposeFilename, in.plan.admin, core.PrivateFileMode},
	} {
		if err := tx.create(filepath.Join(dir, file.name), file.content, file.mode); err != nil {
			return err
		}
	}
	envPath := filepath.Join(dir, core.InstanceEnvFilename)
	if _, err := os.Lstat(envPath); os.IsNotExist(err) {
		tx.created(envPath)
	}
	created, _, err := core.EnsureComposeLayout(dir)
	for _, path := range created {
		tx.created(path)
	}
	return err
}

// ChemCLIBackupRegexp matches the files the image's backup script wrote
// for chemCLI into shared/backup: backup.sql.gz and backup.data.tar.gz (older
// images), or backup-<its stamp>.sql.gz/.data.tar.gz; captures the stamp
// (may be empty) and the suffix.
var ChemCLIBackupRegexp = regexp.MustCompile(`^backup(?:-([0-9]{6}-[0-9]{6}))?(\.sql\.gz|\.data\.tar\.gz)$`)

// moveBackups moves the backups of a chemCLI instance (its shared/backup and
// the folder its compose files mounted at /backup in its place,
// ChemCLIBackupRegexp; regular files only, the script's links stay) into the
// folder of its snapshots as snapshot sets, so chemOrc lists them: a dump
// and a data archive of one name (backup, or backup-<stamp>) make one set,
// stamped by the name's stamp, else by the newer file's time. Every move is
// undone with the takeover. It returns how many files moved.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
func (tx *takeoverTx) moveBackups(in ChemCLIInstance) (int, error) {
	dir := chemCLIInstanceDir(in.Name)
	groups, keys, err := chemCLIBackupGroups(chemCLIBackupSources(in))
	if err != nil || len(keys) == 0 {
		return 0, err
	}
	to := filepath.Join(dir, core.InstanceBackupFolder)
	if in.BackupFolder != "" {
		to = in.BackupFolder // the sets are made where the files are
	}
	if _, err := os.Lstat(to); os.IsNotExist(err) {
		if err := os.Mkdir(to, 0o755); err != nil {
			return 0, err
		}
		tx.undo = append(tx.undo, func() error { return os.Remove(to) })
	}
	prefix := in.Name + "-"
	if in.ELNVersion != "" && in.ELNVersion != "unknown" {
		prefix += in.ELNVersion + "-"
	}
	used := map[string]bool{}
	moved := 0
	for _, key := range keys {
		g := groups[key]
		stamp := g.setStamp(used)
		names := make([]string, 0, len(g.files))
		for name := range g.files {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			src, dest := filepath.Join(g.from, name), filepath.Join(to, prefix+stamp+g.files[name])
			info, err := os.Lstat(src)
			if err != nil {
				return moved, err
			}
			if err := tx.rename(src, dest); err != nil {
				return moved, err
			}
			// it holds the whole database: the user's only, as chemOrc's
			// sets (undone first, before the move back)
			if err := os.Chmod(dest, core.SnapshotFileMode); err != nil {
				return moved, err
			}
			mode := info.Mode().Perm()
			tx.undo = append(tx.undo, func() error { return os.Chmod(dest, mode) })
			moved++
		}
	}
	return moved, nil
}

// chemCLIBackupFolderProblems are the reasons the folders the instances
// mounted at /backup can't become the folders of their snapshots, by the
// rules a chosen folder follows: a path a mount can hold, outside the work
// folder (an uninstall removes what is in it) and not holding it, and one
// of its own, not inside another's.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
func chemCLIBackupFolderProblems(instances []ChemCLIInstance) (problems []string) {
	work := core.ResolvedPath(core.WorkDir)
	type use struct{ given, folder string }
	var used []use
	for _, in := range instances {
		if in.BackupFolder == "" {
			continue
		}
		folder := core.ResolvedPath(in.BackupFolder)
		if err := backup.FolderPathCharsProblem(in.BackupFolder); err != nil {
			problems = append(problems, core.ToSprintf("%s mounts %s at %s: %v; change the mount in its compose files first", in.GivenName, in.BackupFolder, core.BackupMountTarget, err))
		}
		switch {
		case core.PathWithin(work, folder):
			problems = append(problems, core.ToSprintf("%s mounts %s at %s, which holds the work folder %s; give it a folder of its own for its snapshots in its compose files first", in.GivenName, in.BackupFolder, core.BackupMountTarget, work))
		case core.PathWithin(folder, work):
			problems = append(problems, core.ToSprintf("%s mounts %s at %s, inside the work folder %s, which an uninstall removes; give it a folder outside it in its compose files first", in.GivenName, in.BackupFolder, core.BackupMountTarget, work))
		}
		for _, u := range used {
			switch {
			case u.folder == folder:
				problems = append(problems, core.ToSprintf("%s and %s both mount %s at %s; give one of them another folder in its compose files first: each instance needs a folder of its own for its snapshots", u.given, in.GivenName, in.BackupFolder, core.BackupMountTarget))
			case core.PathWithin(folder, u.folder) || core.PathWithin(u.folder, folder):
				problems = append(problems, core.ToSprintf("%s and %s mount %s and %s at %s, one inside the other; give one of them another folder in its compose files first: each instance needs a folder of its own for its snapshots", u.given, in.GivenName, u.folder, in.BackupFolder, core.BackupMountTarget))
			}
		}
		used = append(used, use{in.GivenName, folder})
	}
	for _, problem := range problems {
		core.LogDecision("", "takeover backup mount").Str("choice", "refuse").Str("reason", problem).Msg("A folder mounted at /backup can't become the folder of the snapshots.")
	}
	return problems
}

// chemCLIBackupSources are the folders the backups of a chemCLI instance
// are in: its shared/backup and the folder its compose files mounted at
// /backup (once, when shared/backup is a link to it).
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
func chemCLIBackupSources(in ChemCLIInstance) []string {
	froms := []string{filepath.Join(chemCLIInstanceDir(in.Name), filepath.FromSlash(core.ChemCLIBackupFolder))}
	if in.backupFrom != "" && in.backupFrom != froms[0] {
		if core.ResolvedPath(froms[0]) == core.ResolvedPath(in.backupFrom) {
			froms = nil // shared/backup is a link to it: the same files
		}
		froms = append(froms, in.backupFrom)
	}
	return froms
}

// chemCLIBackupGroup is the files of one chemCLI backup name in one folder:
// they make one snapshot set.
type chemCLIBackupGroup struct {
	from  string
	stamp string
	mod   time.Time
	files map[string]string // file name -> suffix
}

// chemCLIBackupGroups groups the backup files in froms by name and folder;
// keys are the groups' keys, sorted.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
func chemCLIBackupGroups(froms []string) (groups map[string]*chemCLIBackupGroup, keys []string, err error) {
	groups = map[string]*chemCLIBackupGroup{}
	for _, from := range froms {
		entries, err := os.ReadDir(from)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		for _, e := range entries {
			m := ChemCLIBackupRegexp.FindStringSubmatch(e.Name())
			if m == nil || !e.Type().IsRegular() {
				continue
			}
			info, err := e.Info()
			if err != nil {
				return nil, nil, err
			}
			key := m[1] + "\x00" + from
			g := groups[key]
			if g == nil {
				g = &chemCLIBackupGroup{from: from, stamp: m[1], files: map[string]string{}}
				groups[key] = g
				keys = append(keys, key)
			}
			g.files[e.Name()] = m[2]
			if info.ModTime().After(g.mod) {
				g.mod = info.ModTime()
			}
		}
	}
	slices.Sort(keys)
	return groups, keys, nil
}

// setStamp is the stamp of the set the group makes: its name's stamp, else
// the newer file's time, a second later while used has it.
func (g *chemCLIBackupGroup) setStamp(used map[string]bool) string {
	stamp := ""
	if g.stamp != "" {
		if at, err := time.ParseInLocation(core.ChemCLIBackupStampLayout, g.stamp, time.Local); err == nil {
			stamp = at.Format(core.FileStampLayout)
		}
	}
	if stamp == "" {
		stamp = g.mod.Format(core.FileStampLayout)
	}
	for t := g.mod; used[stamp]; {
		t = t.Add(time.Second)
		stamp = t.Format(core.FileStampLayout)
	}
	used[stamp] = true
	return stamp
}

// created remembers to remove path, a file the conversion made.
func (tx *takeoverTx) created(path string) {
	tx.undo = append(tx.undo, func() error {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	})
}

// rollback undoes the renames and removes the new files, then restores
// every archived file whose content or mode differs from the archive.
// When all of that worked, the archive goes too: the folder is as it was.
func (tx *takeoverTx) rollback(archive string) error {
	var errs []error
	for _, v := range slices.Backward(tx.undo) {
		if err := v(); err != nil {
			errs = append(errs, err)
		}
	}
	if archive != "" {
		if err := restoreChemCLIArchive(archive); err != nil {
			errs = append(errs, err)
		} else if len(errs) == 0 {
			if err := os.Remove(archive); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// restoreChemCLIArchive writes back, from the takeover's archive, every
// file whose content or mode differs from the archived one, or that is
// missing. Files that are as archived are not touched.
func restoreChemCLIArchive(archive string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	zr, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	// Every write goes through the root, so that a symlinked folder inside
	// the work folder can't take a file out of it.
	root, err := os.OpenRoot(core.WorkDir)
	if err != nil {
		return err
	}
	defer root.Close()
	var errs []error
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		name := filepath.FromSlash(header.Name)
		if header.Typeflag != tar.TypeReg || !filepath.IsLocal(name) {
			errs = append(errs, core.ToError("unexpected entry %s in %s", header.Name, filepath.Base(archive)))
			continue
		}
		content, err := io.ReadAll(tr)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		if err := restoreChemCLIFile(root, name, content, header.FileInfo().Mode().Perm()); err != nil {
			errs = append(errs, core.ToError("cannot restore %s: %w", header.Name, err))
		}
	}
	return errors.Join(errs...)
}

// restoreChemCLIFile makes the file called name in root hold content with
// mode perm. What is there but isn't that regular file (a link, even one that
// stays inside the folder, a read-only file) is removed first and replaced by
// a new file: the content is never written through a link, nor refused for a
// file that can't be written.
func restoreChemCLIFile(root *os.Root, name string, content []byte, perm fs.FileMode) error {
	if info, err := root.Lstat(name); err == nil && info.Mode().IsRegular() {
		if current, err := root.ReadFile(name); err == nil && bytes.Equal(current, content) {
			if info.Mode().Perm() == perm {
				return nil
			}
			return root.Chmod(name, perm)
		}
	}
	if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := file.Write(content); err != nil {
		file.Close()
		return err
	}
	// OpenFile applies perm through the umask, and Chmod goes before Close
	// so that no later step can fail on a closed file
	if err := file.Chmod(perm); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// TakeOverChemCLI converts the chemCLI 0.2 folder of p, whose instances
// must all be down, as one transaction: it makes the folders of other
// users the current user's, writes the archive, writes each instance's
// compose files as the preview sorted them (compose.yml from upstream,
// compose.orc.yml from chemCLI's part, compose.override.yml from what was
// done by hand, and COMPOSE_FILE in .env), moves chemCLI's backups into the
// folders of the snapshots (moveBackups), writes chem_orc.yml, and retires chemCLI's compose files and
// chem_cli.yml (old.<stamp>.chem_cli.yml). Any failure undoes it all: the
// renames go back, the new files go, the archived files are restored byte
// for byte, the archive itself is removed. Instance folders never move.
// Changing the owner of a folder is not undone: chemCLI works with folders
// of the current user too.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
func TakeOverChemCLI(p ChemCLIPreview) (ChemCLITakeover, error) {
	var result ChemCLITakeover
	if len(p.Problems) > 0 {
		return result, core.ToError("this chemCLI folder can't be taken over: %s", strings.Join(p.Problems, "; "))
	}
	if running := p.RunningInstances(); len(running) > 0 {
		return result, core.ToError("these instances still run: %s", strings.Join(running, ", "))
	}
	oldConf, err := readChemCLIConfig()
	if err != nil {
		return result, err
	}
	// Ctrl-C or SIGTERM must not cut the conversion short: it finishes or
	// rolls back first, and the caller stops after it (Interrupted).
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)

	stamp := takeoverNow().Format(core.FileStampLayout)
	tx := &takeoverTx{}
	archive := ""
	var claimed []string // folders made the user's: not undone
	fail := func(step string, err error) (ChemCLITakeover, error) {
		err = core.ToError("the takeover failed (%s): %w", step, err)
		if errUndo := tx.rollback(archive); errUndo != nil {
			core.LogWarn(errUndo, "Could not undo the failed takeover")
			if archive != "" {
				return result, core.ToError("%w; undoing it failed too (%w): unpack %s in this folder to get chemCLI's files back", err, errUndo, filepath.Base(archive))
			}
			return result, core.ToError("%w; undoing it failed too: %w", err, errUndo)
		}
		if len(claimed) > 0 {
			core.LogInfo("The failed takeover was undone; the folder is as it was, but for the owner of %s", strings.Join(claimed, ", "))
			return result, core.ToError("%w; nothing was changed but the owner of %s, now yours", err, strings.Join(claimed, ", "))
		}
		core.LogInfo("The failed takeover was undone; the folder is as it was")
		return result, core.ToError("%w; nothing was changed", err)
	}

	for _, folder := range p.OwnedByOthers {
		if err := core.ClaimFolderErr(core.WorkPath(filepath.FromSlash(folder))); err != nil {
			return fail(takeoverStepClaim, core.ToError("%w; make it yours by hand (sudo chown -R %d:%d %s) and start %s again", err, os.Getuid(), os.Getgid(), folder, core.NameCLI))
		}
		claimed = append(claimed, folder)
	}
	// chemCLI's backups are root's, also in a folder that is the user's: they
	// are moved and made private below, which only their owner can do
	for _, in := range p.Instances {
		groups, keys, err := chemCLIBackupGroups(chemCLIBackupSources(in))
		if err != nil {
			return fail(takeoverStepClaim, core.ToError("%s: reading its backups: %w", in.GivenName, err))
		}
		files := map[string][]string{} // folder -> its backup files
		for _, key := range keys {
			for name := range groups[key].files {
				files[groups[key].from] = append(files[groups[key].from], name)
			}
		}
		for _, folder := range slices.Sorted(maps.Keys(files)) {
			slices.Sort(files[folder])
			// the folder may be a mount's path that is a link: the files are where it leads
			mine, err := core.ClaimFilesErr(core.ResolvedPath(folder), files[folder])
			if err != nil {
				return fail(takeoverStepClaim, core.ToError("%w; make them yours by hand (sudo chown -R %d:%d %s) and start %s again", err, os.Getuid(), os.Getgid(), folder, core.NameCLI))
			}
			if len(mine) > 0 {
				claimed = append(claimed, "the backups in "+folder)
			}
		}
	}
	if err := takeoverFault(takeoverStepClaim); err != nil {
		return fail(takeoverStepClaim, err)
	}

	if archive, err = archiveChemCLIFolder(p, stamp); err != nil {
		return fail(takeoverStepArchive, err)
	}
	result.Archive = filepath.Base(archive)
	if err := takeoverFault(takeoverStepArchive); err != nil {
		return fail(takeoverStepArchive, err)
	}

	for _, in := range p.Instances {
		if err := tx.writeInstance(in); err != nil {
			return fail(takeoverStepWrite, core.ToError("%s: %w", in.GivenName, err))
		}
		serviceAddresses(in, true)
		moved, err := tx.moveBackups(in)
		if err != nil {
			return fail(takeoverStepWrite, core.ToError("%s: moving its backups: %w", in.GivenName, err))
		}
		if moved > 0 {
			from, to := core.ChemCLIBackupFolder, core.InstanceBackupFolder
			if in.backupFrom != "" {
				from += " and " + in.backupFrom
			}
			if in.BackupFolder != "" {
				to = in.BackupFolder
			}
			core.LogDecision(in.GivenName, "chemCLI backups").Str("choice", "moved").Int("files", moved).
				Msgf("Moved %d backup files of %s from %s into %s, where chemOrc lists them.", moved, in.GivenName, from, to)
		}
	}
	if err := takeoverFault(takeoverStepWrite); err != nil {
		return fail(takeoverStepWrite, err)
	}

	configPath := core.WorkPath(core.DefaultConfigFilepath)
	if _, err := os.Lstat(configPath); err == nil {
		return fail(takeoverStepConfig, core.ToError("%s already exists", core.DefaultConfigFilepath))
	}
	// The installation's identity key, in chem_orc.yml and its copy in the
	// work folder (engine/installation-check.go), as a first run makes it. A
	// folder that was taken over before and went back to chemCLI still has
	// the copy: it is the same installation, and keeps its key.
	seed, _, err := core.ReadInstallationFile(core.InstallationFilePath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fail(takeoverStepConfig, err)
	}
	if err != nil {
		var keyCopy []byte
		if seed, _, err = core.NewInstallationKey(); err == nil {
			keyCopy, err = core.InstallationFileContent(seed)
		}
		if err != nil {
			return fail(takeoverStepConfig, err)
		}
		if err := tx.create(core.InstallationFilePath(), keyCopy, core.PrivateFileMode); err != nil {
			return fail(takeoverStepConfig, err)
		}
	}
	tx.created(configPath)
	if err := writeTakenOverConfig(oldConf, p.Instances, configPath, seed); err != nil {
		return fail(takeoverStepConfig, err)
	}
	if err := takeoverFault(takeoverStepConfig); err != nil {
		return fail(takeoverStepConfig, err)
	}

	var retired []string
	for _, in := range p.Instances {
		dir := chemCLIInstanceDir(in.Name)
		for _, file := range []string{core.ChemCLIComposeFilename, core.ChemCLIOverrideFilename} {
			from, to := filepath.Join(dir, file), filepath.Join(dir, "."+file+".retired")
			if err := tx.rename(from, to); err != nil {
				return fail(takeoverStepRetire, err)
			}
			retired = append(retired, to)
		}
	}
	result.OldConfig = core.ToSprintf("old.%s.%s", stamp, core.ChemCLI02ConfigFilename)
	if err := tx.rename(core.WorkPath(core.ChemCLI02ConfigFilename), core.WorkPath(result.OldConfig)); err != nil {
		return fail(takeoverStepRetire, err)
	}
	if err := takeoverFault(takeoverStepRetire); err != nil {
		return fail(takeoverStepRetire, err)
	}
	// Done: chemCLI's compose files are in the archive.
	for _, path := range retired {
		if err := os.Remove(path); err != nil {
			core.LogWarn(err, "Could not remove %s; it is in the archive, remove it by hand", path)
		}
	}

	result.RetiredPrograms = retireChemCLIPrograms()
	result.BelowMinimum = p.BelowMinimumInstances()
	for _, in := range p.Instances {
		if len(in.ComposeFileExtras) > 0 {
			result.WithComposeFileExtras = append(result.WithComposeFileExtras, in)
		}
		if core.PlainHTTPWarningFor(oldConf.GetString(core.JoinKey(core.InstancesWord, in.GivenName, "accessAddress"))) != "" {
			result.PlainHTTP = append(result.PlainHTTP, in.GivenName)
		}
		if reason := core.ReservedNameReason(in.GivenName); reason != "" {
			result.ReservedNames, result.ReservedReasons = append(result.ReservedNames, in.GivenName), append(result.ReservedReasons, reason)
			core.LogDecision(in.GivenName, "reserved name").Str("choice", "kept").Str("reason", reason).
				Msgf("%s keeps its name, which chemOrc reserves (%s): an existing instance is not renamed.", in.GivenName, reason)
		}
	}
	core.LogInfo("Took the chemCLI folder over; its files are archived in %s", result.Archive)
	select {
	case sig := <-signals:
		result.Interrupted = true
		core.LogInfo("Interrupted (%v) during the takeover, which finished first", sig)
	default:
	}
	return result, nil
}

// writeTakenOverConfig writes chem_orc.yml from chemCLI's configuration:
// the selected instance and, per instance, its name, port, image and web
// address, a backup folder mounted by hand, and every service of its compose
// file as on. The rest is dropped on purpose: cli_state.patches only ever
// recorded fix-173-ketcher (a compose fix for ELN 1.7.3, superseded by any
// later upgrade; `chemotion patch list` in the container is the record
// now), kind was always "production", and the update check starts afresh.
// The air-gap and accessible settings of this run (--airgap,
// --accessible) are kept, and the installation's new identity key
// (installationKey) goes in. The file is checked against the schema.
//
// Every chemCLI 0.2.x wrote chem_cli.yml in one layout; later releases only
// added keys this ignores: configuration version 2.0, 2.1 (adds
// cli_state.latest_eln, later cli_state.first_port) and 2.2 (adds
// cli_state.patches). Before 0.2.0's release an instance had no image (the
// preview reads it from its compose file); a missing port is read from the
// compose file too.
func writeTakenOverConfig(oldConf *viper.Viper, instances []ChemCLIInstance, path string, installationKey core.InstallationKey) error {
	newConfig := viper.New()
	newConfig.Set("version", core.VersionConfig)
	installation, err := core.InstallationSection(installationKey, nil)
	if err != nil {
		return err
	}
	newConfig.Set(core.InstallationWord, installation)
	newConfig.Set(core.JoinKey(core.StateWord, core.SelectorWord), oldConf.GetString(core.JoinKey(core.StateWord, core.SelectorWord)))
	newConfig.Set(core.JoinKey(core.StateWord, "debug"), oldConf.GetBool(core.JoinKey(core.StateWord, "debug")))
	newConfig.Set(core.JoinKey(core.StateWord, "quiet"), oldConf.GetBool(core.JoinKey(core.StateWord, "quiet")))
	newConfig.Set(core.JoinKey(core.StateWord, "version"), core.VersionCLI)
	for _, key := range []string{"airgap", "accessible"} {
		if stateKey := core.JoinKey(core.StateWord, key); core.Conf.IsSet(stateKey) {
			newConfig.Set(stateKey, core.Conf.GetBool(stateKey))
		}
	}
	for _, in := range instances {
		key := func(k string) string { return core.JoinKey(core.InstancesWord, in.GivenName, k) }
		newConfig.Set(key("name"), in.Name)
		newConfig.Set(key("image"), in.Image)
		newConfig.Set(key("accessAddress"), oldConf.GetString(key("accessAddress")))
		port := oldConf.GetInt(key("port"))
		if port == 0 {
			port = composeHostPort(in.Name)
		}
		newConfig.Set(key("port"), port)
		if in.BackupFolder != "" {
			newConfig.Set(core.BackupFolderKey(in.GivenName, core.BackupKindSnapshot), in.BackupFolder)
		}
		// The service model: chemCLI had no services on and off, so every
		// service of the instance's compose file is on.
		if doc, errRead := core.ReadYamlNode(filepath.Join(chemCLIInstanceDir(in.Name), core.ChemCLIComposeFilename)); errRead == nil && len(doc.Content) > 0 {
			if services := core.FindMapValue(doc.Content[0], "services"); services != nil && services.Kind == yaml.MappingNode {
				for i := 0; i < len(services.Content); i += 2 {
					newConfig.Set(core.JoinKey(core.InstancesWord, in.GivenName, "services", services.Content[i].Value), map[string]any{"enabled": true})
				}
			}
		} else {
			core.LogDebugErr(errRead, "No services of %s read for its service model; they follow compose.orc.yml", in.GivenName)
		}
	}
	// It will hold the dashboard's session token and backup passwords, so it
	// is private before anything is in it.
	if err := os.WriteFile(path, nil, core.PrivateFileMode); err != nil {
		return core.ToError("cannot write %s: %w", core.DefaultConfigFilepath, err)
	}
	if err := core.RestrictToOwner(path); err != nil {
		return err
	}
	if err := newConfig.WriteConfigAs(path); err != nil {
		return core.ToError("cannot write %s: %w", core.DefaultConfigFilepath, err)
	}
	return core.ValidateConfig(path)
}

// retireChemCLIPrograms sets chemCLI's program in the work folder aside
// (core.ChemCLIProgramNames, as <name>.old, not executable), so the folder's
// old program is not started by mistake. The running program is never one of
// them. A failure is logged: the takeover is done.
func retireChemCLIPrograms() (retired []string) {
	self, _ := os.Executable()
	for _, name := range core.ChemCLIProgramNames {
		path := core.WorkPath(name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || sameFile(path, self) {
			continue
		}
		moved, err := core.RetireProgram(path)
		if err != nil && moved == "" {
			core.LogWarn(err, "Could not set chemCLI's program %s aside; rename it by hand", path)
			continue
		}
		if err != nil { // set aside, but still executable
			core.LogWarn(err, "Set chemCLI's program %s aside as %s, but could not take its execute permission off; do it by hand", name, filepath.Base(moved))
			retired = append(retired, filepath.Base(moved))
			continue
		}
		core.LogInfo("Set chemCLI's program %s aside as %s; it can no longer be run.", name, filepath.Base(moved))
		retired = append(retired, filepath.Base(moved))
	}
	return retired
}

// sameFile reports whether a and b are one file.
func sameFile(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}
