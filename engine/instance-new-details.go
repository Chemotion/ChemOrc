package engine

import "github.com/Chemotion/chemOrc/engine/compose"

// NewInstance describes an instance to be made (InstanceCreate,
// InstanceRestore, ImportParcel). They complete it on the way: afterwards
// the caller reads the address and the port the instance has from it.
type NewInstance struct {
	// GivenName is the name users see, Name the internal one, which names
	// its folder and its project.
	GivenName, Name string
	// AccessAddress is its address. InstanceCreate adds the port it chose to
	// one at localhost that names none.
	AccessAddress string
	// Port is the host port. InstanceCreate sets it (assignPort).
	Port uint64
	// Use is the compose file: a path, a URL or core.ComposeEmbedded.
	// UseExplicit: the user named it, so it is used as it is, not the
	// snapshot's.
	Use         string
	UseExplicit bool

	// SecretsFile is the file with the keys of the dump
	// (SnapshotSecretsSuffix); default: the one next to the dump. Keys are
	// the keys themselves: those given here win over the file's.
	SecretsFile string
	Keys        compose.InstanceKeys
	// SettingsFile is the settings file (SnapshotSettingsSuffix) it takes its
	// settings from; default: the one of the dump's set. NoSettings: it takes
	// none (a duplicate without the source's configuration).
	SettingsFile string
	NoSettings   bool

	// ComposeArchive is the set's compose archive (SnapshotComposeSuffix);
	// default: the one next to the dump.
	ComposeArchive string
	// CopiedFrom is the given name of the instance the files come from, for
	// the labels of tied entries; default: the archive's project name.
	CopiedFrom string
	// Duplicate: messages call the files the source's, not the snapshot's.
	Duplicate bool
	// ELNVersion is the ELN version of the set; when its compose file can't
	// be used, the supported release of that line is (SupportedComposeURL: the
	// built-in file when it is that release, else its pinned URL) instead of
	// Use.
	ELNVersion string
	// AdminCompose is a prepared compose.override.yml InstanceCreate puts into
	// the new instance instead of an empty one.
	AdminCompose string

	// KeepsName: it takes the name of the instance it replaces
	// (InstanceReplace): a reserved name that one had is kept, not refused as
	// a new one.
	KeepsName bool
	// KeepsPort: it takes over the port of the instance it replaces
	// (InstanceReplace): that one is off or retired by then, so the port is no
	// collision.
	KeepsPort bool
	// KeptPort and KeptBind are the host port (0: none) and the bind address
	// prefix ("127.0.0.1:" or "") the replaced instance publishes, for a new
	// instance whose address names no port (InstanceReplace): it publishes
	// the same, so what reaches the old port reaches the new instance.
	KeptPort uint64
	KeptBind string

	// ServiceModel is the service model (JSON) it starts from, read from the
	// set's compose.orc.yml (compose.ServiceModelFromOrc): services that were
	// off stay off, pinned images stay pinned.
	ServiceModel string
	// Networks and Privileges are the settings it starts with, read from the
	// set's compose.orc.yml (compose.NetworksFromOrc, PrivilegesFromOrc).
	Networks, Privileges string
	// NoProxy true: it is kept out of chemOrc's reverse proxy
	// (core.NoProxyKey). false: it is routed, whatever the settings of a
	// backup say; nil: they decide (carryRoutingDetail).
	NoProxy *bool
	// DeferSetup: InstanceCreate leaves the download of the images and the
	// making of the containers to InstanceSetup, so the new instance exists at
	// once.
	DeferSetup bool
}

// orcInput is what compose.orc.yml of the instance is made from.
func (n *NewInstance) orcInput() compose.OrcInput {
	return compose.OrcInput{Name: n.Name, AccessAddress: n.AccessAddress, Keys: n.Keys}
}
