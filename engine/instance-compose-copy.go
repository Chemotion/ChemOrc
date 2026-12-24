package engine

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	vercompare "github.com/hashicorp/go-version"
	"github.com/rs/zerolog"
	"go.yaml.in/yaml/v3"
)

// Keys of the details of InstanceRestore (and InstanceCreate) that say where
// a new instance's compose files come from.
const (
	// DetailUseExplicit: "true" when the user named the compose file
	// ("use"): it is used as it is, not the snapshot's.
	DetailUseExplicit = "useExplicit"
	// DetailComposeArchive: the set's compose archive
	// (SnapshotComposeSuffix); default: the one next to the dump.
	DetailComposeArchive = "composeArchive"
	// DetailCopiedFrom: the given name of the instance the files come from,
	// for the labels of tied entries; default: the archive's project name.
	DetailCopiedFrom = "copiedFrom"
	// DetailKeepsName: "true" when the new instance takes the name of the
	// instance it replaces (InstanceReplace): a reserved name it had is
	// kept, not refused as a new one.
	DetailKeepsName = "keepsName"
	// DetailKeepsPort: "true" when the new instance takes over the port of
	// the instance it replaces (InstanceReplace): that one is off or retired
	// by then, so the port is no collision.
	DetailKeepsPort = "keepsPort"
	// DetailKeptPort and DetailKeptBind: the host port and the bind address
	// prefix ("127.0.0.1:" or "") the replaced instance publishes, for a new
	// instance whose address names no port (InstanceReplace): it publishes
	// the same, so what reaches the old port reaches the new instance.
	DetailKeptPort = "keptPort"
	DetailKeptBind = "keptBind"
	// DetailComposeOrigin: what the files are called in messages: "the
	// snapshot's" (default) or, for a duplicate, "the source's".
	DetailComposeOrigin = "composeOrigin"
	// DetailELNVersion: the ELN version of the set; when its compose file
	// can't be used, the supported release of that line is
	// (SupportedComposeURL: the built-in file when it is that release, else
	// its pinned URL) instead of "use".
	DetailELNVersion = "elnVersion"
	// DetailAdminCompose: a prepared compose.override.yml InstanceCreate
	// puts into the new instance instead of an empty one.
	DetailAdminCompose = "adminCompose"
	// DetailServiceModel: the service model (JSON) the new instance starts
	// from, read from the set's compose.orc.yml (compose.ServiceModelFromOrc):
	// services that were off stay off, pinned images stay pinned.
	DetailServiceModel = "serviceModel"
	// DetailNetworks: the networks setting the new instance starts with,
	// read from the set's compose.orc.yml (compose.NetworksFromOrc).
	DetailNetworks = "networks"
	// DetailPrivileges: the privileges the new instance starts with, read
	// from the set's compose.orc.yml (compose.PrivilegesFromOrc).
	DetailPrivileges = "privileges"
	// DetailNoProxy "true": the new instance is kept out of chemOrc's
	// reverse proxy (core.NoProxyKey). "false": it is routed, whatever the
	// settings of a backup say; absent: they decide (carryRoutingDetail).
	DetailNoProxy = "noProxy"
)

// originSource is DetailComposeOrigin of a duplicate.
const originSource = "source"

// composeOriginOf is how messages name the files' origin.
func composeOriginOf(details map[string]string) (owner, decision string) {
	if details[DetailComposeOrigin] == originSource {
		return "the source's", "source"
	}
	return "the snapshot's", "snapshot"
}

// prepareCopiedCompose decides, for a new instance made from a snapshot set
// (rollback, restore into a new instance, duplicate), where its compose
// files come from, and prepares them in scratch (a private folder the
// caller removes):
//
//   - compose.yml: the one the user named (DetailUseExplicit); else the
//     set's own when its ELN version can be read (one below the minimum is
//     refused: no way back to ELN 3; so is one newer than this chemOrc
//     ships, unless the instance copied from already runs such an ELN); else the supported release of the set's
//     line (DetailELNVersion), else "use" as given. details["use"] is set to it.
//   - compose.override.yml: the set's copied whole, with its entries tied
//     to the old instance labelled (compose.LabelTiedEntries); InstanceCreate
//     takes it from DetailAdminCompose. A set from before chemOrc stored the
//     compose files gets an empty one, with one warning.
//
// Every decision is one info line with its reason.
func prepareCopiedCompose(details map[string]string, db, scratch string) error {
	givenName := details["givenName"]
	owner, origin := composeOriginOf(details)
	archive := details[DetailComposeArchive]
	if archive == "" {
		if p := backup.ComposeArchiveForFile(db); p != "" && core.ExistingFile(p) {
			archive = p
		}
	}
	var members map[string][]byte
	if archive != "" {
		var err error
		if members, err = backup.ReadComposeArchive(archive); err != nil {
			return core.ToError("cannot read the compose files of the backup: %w", err)
		}
	} else {
		core.LogWarn(nil, "The backup predates chemOrc storing the compose files with it: %s gets an empty %s, and its %s is chosen as before.", givenName, core.AdminComposeFilename, core.ComposeFilename)
	}

	// compose.yml
	if err := chooseComposeFile(details, members[core.ComposeFilename], owner, origin, scratch); err != nil {
		return err
	}

	// the service model
	if orc, ok := members[core.OrcComposeFilename]; ok {
		models, err := compose.ServiceModelFromOrc(orc)
		if err != nil {
			core.LogWarn(err, "%s %s can't be read as YAML; %s starts with every service on", owner, core.OrcComposeFilename, givenName)
		} else if len(models) > 0 {
			encoded, _ := json.Marshal(models)
			details[DetailServiceModel] = string(encoded)
		}
		details[DetailNetworks] = compose.NetworksFromOrc(orc)
		details[DetailPrivileges] = compose.PrivilegesFromOrc(orc)
	}

	// compose.override.yml
	if members == nil {
		return nil
	}
	admin, ok := members[core.AdminComposeFilename]
	if !ok {
		core.LogInstance(givenName, zerolog.InfoLevel).Str("decision", "admin compose file").Str("choice", "new").
			Str("reason", "none stored").Msgf("%s holds no %s; %s gets an empty one.", filepath.Base(archive), core.AdminComposeFilename, givenName)
		return nil
	}
	oldName := details[DetailCopiedFrom]
	if oldName == "" {
		oldName = projectNameOf(members[core.OrcComposeFilename])
	}
	labelled, tied, err := compose.LabelTiedEntries(admin, oldName)
	if err != nil {
		core.LogWarn(err, "%s %s can't be read as YAML; it is copied as it is, without labels.", owner, core.AdminComposeFilename)
		labelled, tied = admin, nil
	}
	// A volume name another instance of this folder uses would put two
	// databases on one volume, and its container_name would stop the new
	// instance from being created at all: in this copy only, they are taken
	// out, with a comment saying when to put them back.
	detachedOut, detached, errDetach := compose.DetachSharedNames(labelled, compose.FolderNames(compose.TiedVolumeName), compose.FolderNames(compose.TiedContainerName))
	if errDetach == nil {
		labelled = detachedOut
	}
	for _, d := range detached {
		core.LogInstance(givenName, zerolog.WarnLevel).Str("decision", "shared name taken out").Str("file", core.AdminComposeFilename).
			Str("kind", d.Kind).Str("where", d.Where).Str("name", d.Name).Str("used_by", d.UsedBy).
			Msgf("%s gave %s the %s %s, which %s uses: taken out of %s's copy; put it back only once %s is gone.", core.AdminComposeFilename, d.Where, d.Kind, d.Name, d.UsedBy, givenName, d.UsedBy)
	}
	path := filepath.Join(scratch, core.AdminComposeFilename)
	if err := os.WriteFile(path, labelled, core.PrivateFileMode); err != nil {
		return core.ToError("cannot prepare the admin compose file: %w", err)
	}
	details[DetailAdminCompose] = path
	core.LogInstance(givenName, zerolog.InfoLevel).Str("decision", "admin compose file").Str("choice", "copied").Str("from", origin).Int("tied_entries", len(tied)).
		Msgf("%s gets %s %s, copied whole.", givenName, owner, core.AdminComposeFilename)
	for _, t := range tied {
		core.LogInstance(givenName, zerolog.InfoLevel).Str("decision", "tied entry").Str("file", core.AdminComposeFilename).Int("line", t.Line).
			Str("entry", t.Path).Str("tied_to", oldName).Str("kind", t.What).
			Msgf("%s line %d (%s) is tied to %s: same %s. Labelled; change it if both instances run.", core.AdminComposeFilename, t.Line, t.Path, oldName, t.What)
	}
	return nil
}

// chooseComposeFile sets details["use"] for prepareCopiedCompose: the
// user's, the set's own (setCompose, written to scratch), or the supported
// release of the set's line.
func chooseComposeFile(details map[string]string, setCompose []byte, owner, origin, scratch string) error {
	givenName := details["givenName"]
	decide := func(choice, reason string) *zerolog.Event {
		return core.LogInstance(givenName, zerolog.InfoLevel).Str("decision", core.ComposeFilename).Str("choice", choice).Str("reason", reason)
	}
	if details[DetailUseExplicit] == "true" {
		decide("named", "named by the user").Msgf("%s uses the %s it was given: %s", givenName, core.ComposeFilename, details["use"])
		return nil
	}
	reason := "none stored"
	if setCompose != nil {
		image, err := elnImageOf(setCompose)
		version := core.ElnVersionFromImage(image)
		_, errVersion := vercompare.NewVersion(version)
		switch {
		case err != nil:
			reason = "unreadable"
			core.LogWarn(err, "%s %s can't be read", owner, core.ComposeFilename)
		case core.ELNBelowMinimum(version):
			return core.RefuseImageBelowMinimum(image, "make an instance with")
		case core.ELNNewerThanShipped(version) && !runsNewerELN(details[DetailCopiedFrom]):
			return core.RefuseNewerELN(version)
		case version == "" || errVersion != nil:
			reason = "ELN version unreadable"
		default:
			path := filepath.Join(scratch, core.ComposeFilename)
			if err := os.WriteFile(path, setCompose, core.PrivateFileMode); err != nil {
				return core.ToError("cannot prepare the compose file: %w", err)
			}
			details["use"] = path
			decide(origin, "supported ELN version").Str("eln_version", version).
				Msgf("%s uses %s %s (ELN %s).", givenName, owner, core.ComposeFilename, version)
			return nil
		}
	}
	if version := details[DetailELNVersion]; version != "" {
		supported, url, err := core.SupportedComposeURL(version, config.DefaultConfigsFS != nil)
		if err != nil {
			return err
		}
		details["use"] = url
		decide("supported release", reason).Str("eln_version", supported).Str("source", ComposeSourceKindOf(url)).Str("source_reason", composeSourceReason(url)).
			Msgf("%s uses the %s of the supported ELN %s: %s (%s %s: %s).", givenName, core.ComposeFilename, supported, composeSourceReason(url), owner, core.ComposeFilename, reason)
		return nil
	}
	decide("given", reason).Msgf("%s uses the %s %s (%s %s: %s).", givenName, core.ComposeFilename, details["use"], owner, core.ComposeFilename, reason)
	return nil
}

// runsNewerELN says whether the instance givenName of this work folder, the
// one a rollback or a duplicate copies, has an ELN newer than this chemOrc
// ships: whoever chose that must still be able to go back to its snapshots.
func runsNewerELN(givenName string) bool {
	return givenName != "" && core.ELNNewerThanShipped(core.GetELNVersion(givenName))
}

// elnImageOf is the eln image of a compose file's content.
func elnImageOf(content []byte) (string, error) {
	var doc struct {
		Services map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return "", err
	}
	return doc.Services[core.PrimaryService].Image, nil
}

// projectNameOf is the project name (`name:`) of a compose.orc.yml, the
// internal name of its instance; "the old instance" when it has none.
func projectNameOf(orc []byte) string {
	var doc struct {
		Name string `yaml:"name"`
	}
	if yaml.Unmarshal(orc, &doc) == nil && doc.Name != "" {
		return doc.Name
	}
	return "the old instance"
}
