package takeover

// This file is part of the chemCLI 0.2 takeover, which is deprecated: remove
// it once chemOrc is the standard (docs/development/removing-the-takeover.md, "Removing the
// chemCLI takeover").

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/config"
	"go.yaml.in/yaml/v3"
)

// The takeover sorts each chemCLI instance's docker-compose.yml and
// docker-compose.cli.yml by origin:
//   - upstream: the compose file of the instance's ELN release, as chemCLI
//     0.2.33 knew it (ChemCLIComposeCommits): compose.yml, with the host port
//     chemCLI set (as chemOrc keeps it for its own instances);
//   - chemCLI: what chemCLI 0.2.33 writes into docker-compose.cli.yml
//     (createExtendedCompose and the fix-ups of its `instance upgrade`): the
//     project name, its project label, the secrets, PUBLIC_URL, the volume
//     names and the executor service. It goes to compose.orc.yml, relabelled
//     for chemOrc;
//   - by hand: everything else, from either file, as a minimal override in
//     the admin's compose.override.yml.
//
// This exists for the takeover only: on a chemOrc site the three files keep
// the origins apart. Every YAML step goes through yaml.v3 nodes, never
// through viper, maps or structs, so custom tags such as !override and
// !reset survive.

// Where an instance's upstream compose file came from.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
const (
	UpstreamFetched  = "fetched"
	UpstreamEmbedded = "embedded"
)

// chemCLIPlan is what the takeover writes for one instance.
type chemCLIPlan struct {
	compose []byte // compose.yml
	orc     []byte // compose.orc.yml
	admin   []byte // compose.override.yml
}

// chemCLIComposeURL is where the compose file of an ELN version is
// published: where chemCLI 0.2.33 read it, else the asset of the older
// chemCLI release that installed it; "" for a version no chemCLI 0.2
// installed.
func chemCLIComposeURL(version string) string {
	if commit, ok := core.ChemCLIComposeCommits[version]; ok {
		return core.ChemCLIComposeURLPrefix + commit + core.ChemCLIComposeURLSuffix
	}
	if tag, ok := core.ChemCLIReleaseComposeTags[version]; ok {
		return core.ChemCLIReleaseComposeURLPrefix + tag + core.ChemCLIReleaseComposeURLSuffix
	}
	return ""
}

// fetchChemCLIUpstream gets the upstream compose file of an ELN version: as
// published (through the download seam), if it is a compose file (YAML with
// a services mapping) and, where chemOrc knows the SHA-256 of the
// commit-pinned file (ChemCLIEmbeddedCompose), has it; else, for ELN 4.0.2
// and 3.1.5, chemOrc's embedded copy, checked against that SHA-256.
func fetchChemCLIUpstream(version string) (content []byte, source string, err error) {
	url := chemCLIComposeURL(version)
	if url == "" {
		return nil, "", core.ToError("no chemCLI 0.2 release installed ELN %s, so its compose file is unknown: upgrade the instance to ELN %s with chemCLI %s first, then run %s again", version, core.ChemCLIRecommendedELN, core.ChemCLIRecommendedVersion, core.NameCLI)
	}
	embedded, hasEmbedded := core.ChemCLIEmbeddedCompose[version]
	content, errFetch := downloadToMemory(url)
	if errFetch == nil {
		errFetch = checkChemCLIUpstream(content)
		if errFetch == nil && hasEmbedded && sha256Hex(content) != embedded.SHA256 {
			errFetch = core.ToError("its SHA-256 is not the published file's")
		}
		if errFetch == nil {
			return content, UpstreamFetched, nil
		}
		errFetch = core.ToError("the file fetched is not a compose file of ELN %s: %w", version, errFetch)
	}
	if !hasEmbedded {
		return nil, "", core.ToError("cannot fetch the compose file of ELN %s (%s): %w", version, url, errFetch)
	}
	content, err = config.GetEmbeddedFile(embedded.Path)
	if err != nil {
		return nil, "", core.ToError("cannot fetch the compose file of ELN %s (%w), nor read the embedded copy: %w", version, errFetch, err)
	}
	if sha256Hex(content) != embedded.SHA256 {
		return nil, "", core.ToError("cannot fetch the compose file of ELN %s (%w), and the embedded copy %s is not the published file", version, errFetch, embedded.Path)
	}
	core.LogInfo("Could not fetch the compose file of ELN %s (%v); using the embedded copy", version, errFetch)
	return content, UpstreamEmbedded, nil
}

// checkChemCLIUpstream says why content is not a compose file: not YAML, or
// no services mapping.
func checkChemCLIUpstream(content []byte) error {
	doc, err := parseYamlDoc(content)
	if err != nil {
		return err
	}
	if services := core.FindMapValue(rootOf(doc), "services"); services == nil || services.Kind != yaml.MappingNode || len(services.Content) == 0 {
		return core.ToError("it has no services")
	}
	return nil
}

// sha256Hex is the SHA-256 of content, in hex.
func sha256Hex(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// downloadToMemory downloads url into a temporary folder outside the work
// folder and returns its content.
func downloadToMemory(url string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "chemorc-takeover-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path, err := core.DownloadFile(url, filepath.Join(dir, core.ComposeFilename))
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// planChemCLIInstance sorts one instance's compose files by origin (see
// above) and fills in what the preview shows of it.
func planChemCLIInstance(in *ChemCLIInstance, accessAddress string) error {
	dir := chemCLIInstanceDir(in.Name)
	upstream, source, err := fetchChemCLIUpstream(in.ELNVersion)
	if err != nil {
		return err
	}
	in.UpstreamSource = source
	in.UpstreamURL = chemCLIComposeURL(in.ELNVersion)

	// compose.yml: upstream with chemCLI's host port.
	diskCompose := filepath.Join(dir, core.ChemCLIComposeFilename)
	compose, err := upstreamWithPort(upstream, diskCompose)
	if err != nil {
		return err
	}
	expected, err := parseYamlDoc(compose)
	if err != nil {
		return core.ToError("the compose file of ELN %s: %w", in.ELNVersion, err)
	}
	onDisk, err := core.ReadYamlNode(diskCompose)
	if err != nil {
		return core.ToError("%s: %w", core.ChemCLIComposeFilename, err)
	}
	override, err := core.ReadYamlNode(filepath.Join(dir, core.ChemCLIOverrideFilename))
	if err != nil {
		return core.ToError("%s: %w", core.ChemCLIOverrideFilename, err)
	}

	if in.ComposeFileExtras, err = chemCLIComposeFileExtras(dir); err != nil {
		return err
	}
	executorBackup, executorVolume := executorBackupMount(dir, rootOf(onDisk), rootOf(override))
	part, admin := sortChemCLIFiles(rootOf(expected), rootOf(onDisk), rootOf(override), accessAddress)
	in.ChemCLI, in.NotCarried = part.summary, part.notCarried
	backupSource, volume := takeBackupMount(admin, dir)
	if backupSource == "" {
		backupSource, volume = executorBackup, executorVolume
	}
	if volume {
		// a volume of Docker's, no folder here: its files are not read
		in.NotCarried = append(in.NotCarried, core.ToSprintf("the volume %s mounted at %s: a volume of Docker's, not a folder, so the backups in it are not carried; copy them out of it by hand if they are wanted", backupSource, core.BackupMountTarget))
		core.LogDecision(in.GivenName, "takeover backup mount").Str("volume", backupSource).Str("choice", "not carried").
			Msgf("%s mounts the volume %s at %s; its backups are not carried.", in.GivenName, backupSource, core.BackupMountTarget)
		backupSource = ""
	}
	linked := false
	if backupSource == "" {
		// shared/backup itself a link (to a NAS, say): its target is where
		// the backups are, and stays the place of the snapshots
		own := filepath.Join(absDir(dir), filepath.FromSlash(core.ChemCLIBackupFolder))
		if target, err := filepath.EvalSymlinks(own); err == nil && target != own {
			if info, errStat := os.Stat(target); errStat == nil && info.IsDir() {
				backupSource, linked = target, true
			}
		}
	}
	if source := backupSource; source != "" {
		if core.PathWithin(source, absDir(dir)) {
			// inside the instance's folder: its files move into chemOrc's
			// backup folder, which is mounted there from now on
			in.backupFrom = source
		} else {
			in.BackupFolder, in.backupFrom = source, source
		}
		what := core.ToSprintf("mounted %s at %s by hand; the line goes", source, core.BackupMountTarget)
		if linked {
			what = core.ToSprintf("has %s linked to %s", core.ChemCLIBackupFolder, source)
		}
		core.LogDecision(in.GivenName, "takeover backup mount").Str("folder", source).Bool("chosen", in.BackupFolder != "").Bool("linked", linked).
			Msgf("%s %s, %s.", in.GivenName, what,
				map[bool]string{true: "and the folder becomes the folder of its snapshots", false: "and the files there move into its backup folder"}[in.BackupFolder != ""])
	}
	for _, extra := range in.ComposeFileExtras {
		in.NotCarried = append(in.NotCarried, core.ToSprintf("%s (named in %s of %s: chemCLI's own commands never used it, only a hand-typed `docker compose`)", extra, core.ComposeFileEnv, core.InstanceEnvFilename))
	}
	in.Hand = describeAdmin(admin)
	in.Shadows = adminShadows(admin)
	// counts only: the entries can name environment values
	core.LogDecision(in.GivenName, "takeover classification").Str("folder", in.Name).Str("eln", in.ELNVersion).
		Str("upstream", in.UpstreamSource).Int("chemcli_entries", len(in.ChemCLI)).Int("hand_entries", len(in.Hand)).
		Int("shadows", len(in.Shadows)).Int("not_carried", len(in.NotCarried)).Int("compose_file_extras", len(in.ComposeFileExtras)).
		Str("reason", "chemCLI's entries go to "+core.OrcComposeFilename+", hand edits to "+core.AdminComposeFilename).
		Msgf("Sorted the compose files of %s for the takeover", in.GivenName)

	orc, err := encodeYaml(part.orc)
	if err != nil {
		return err
	}
	in.plan = &chemCLIPlan{compose: compose, orc: orc, admin: adminFile(admin)}
	return nil
}

// takeBackupMount takes the entries that mount something at /backup of the
// eln service out of the admin's part: chemOrc mounts the folder of the
// snapshots there, which its setting chooses (and refuses to run while the
// admin's file mounts /backup). It returns the source of the last one
// (absoluteMountSource; volume: a named volume, source its name); "" for
// none. An emptied volumes list, service and services go too.
func takeBackupMount(admin *yaml.Node, dir string) (source string, volume bool) {
	services := core.FindMapValue(admin, "services")
	eln := core.FindMapValue(services, core.PrimaryService)
	volumes := core.FindMapValue(eln, "volumes")
	if volumes == nil || volumes.Kind != yaml.SequenceNode {
		return "", false
	}
	kept := volumes.Content[:0:0]
	for _, item := range volumes.Content {
		if src, dst := backup.VolumeEntry(item); dst != "" && strings.TrimSuffix(dst, "/") == core.BackupMountTarget && src != "" {
			source = src
			continue
		}
		kept = append(kept, item)
	}
	if source == "" {
		return "", false
	}
	volumes.Content = kept
	if len(kept) == 0 {
		core.DeleteMapKey(eln, "volumes")
	}
	if len(eln.Content) == 0 {
		core.DeleteMapKey(services, core.PrimaryService)
	}
	if len(services.Content) == 0 {
		core.DeleteMapKey(admin, "services")
	}
	return absoluteMountSource(source, dir)
}

// executorBackupMount is the folder the executor service of a chemCLI
// instance mounts at /backup in place of chemCLI's own shared/backup: where
// chemCLI's backups went, absolute; "" for chemCLI's own. The last file
// (docker-compose.cli.yml) wins. volume: it is a named volume, source its
// name.
func executorBackupMount(dir string, docs ...*yaml.Node) (source string, volume bool) {
	own := filepath.Join(absDir(dir), filepath.FromSlash(core.ChemCLIBackupFolder))
	for _, doc := range docs {
		volumes := core.FindMapValue(core.FindMapValue(core.FindMapValue(doc, "services"), "executor"), "volumes")
		if volumes == nil || volumes.Kind != yaml.SequenceNode {
			continue
		}
		for _, item := range volumes.Content {
			if src, dst := backup.VolumeEntry(item); src != "" && strings.TrimSuffix(dst, "/") == core.BackupMountTarget {
				if folder, isVolume := absoluteMountSource(src, dir); isVolume || folder != own {
					source, volume = folder, isVolume
				} else {
					source, volume = "", false
				}
			}
		}
	}
	return source, volume
}

// absoluteMountSource is a volume's host folder, absolute: ~ is the home
// folder, a relative one is the instance folder dir's. A named volume of
// Docker's (a source that is no path, as compose tells them apart) is
// given as it is, volume true.
func absoluteMountSource(source, dir string) (folder string, volume bool) {
	if !filepath.IsAbs(source) && source != "~" && !strings.HasPrefix(source, "~/") && !strings.HasPrefix(source, ".") && !strings.ContainsAny(source, `/\`) {
		return source, true
	}
	if source == "~" || strings.HasPrefix(source, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			source = filepath.Join(home, source[1:])
		}
	}
	if !filepath.IsAbs(source) {
		source = filepath.Join(absDir(dir), source)
	}
	return filepath.Clean(source), false
}

// absDir is dir, absolute.
func absDir(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// sortChemCLIFiles sorts an instance's docker-compose.yml (onDisk) and
// docker-compose.cli.yml (override) against upstream (with chemCLI's port):
// chemCLI's part (part.orc, its notCarried with docker-compose.yml's) and
// the admin's file.
func sortChemCLIFiles(upstream, onDisk, override *yaml.Node, accessAddress string) (part chemCLIPartition, admin *yaml.Node) {
	// docker-compose.cli.yml: chemCLI's part and the hand-added rest.
	part = partitionChemCLIOverride(override, core.FindMapValue(upstream, "services"), accessAddress)

	// docker-compose.yml: what differs from upstream was done by hand, but
	// what chemCLI's file set over it never counted.
	handCompose, notCarried := diffComposeNode(nil, upstream, onDisk)
	part.notCarried = append(part.notCarried, notCarried...)
	dropShadowed(handCompose, part.orc)
	admin = mergeAdminNodes(handCompose, part.hand)
	untagTopLevel(admin, upstream, part.orc)
	return part, admin
}

// chemCLIComposeFileExtras names the files that the COMPOSE_FILE of the
// instance folder dir's .env names after chemCLI's docker-compose.yml and
// docker-compose.cli.yml. They are not carried: chemCLI 0.2 always ran
// `compose -f docker-compose.yml -f docker-compose.cli.yml`, so they only
// applied to a hand-typed `docker compose`, never to the containers
// chemCLI ran. A COMPOSE_FILE that doesn't start with chemCLI's two, in
// that order, is an error: the takeover can't tell what it meant.
func chemCLIComposeFileExtras(dir string) ([]string, error) {
	content, err := os.ReadFile(filepath.Join(dir, core.InstanceEnvFilename))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	files, separator, named := "", string(os.PathListSeparator), false
	for line := range strings.SplitSeq(string(content), "\n") {
		switch key, value, _ := core.EnvLine(line); key {
		case core.ComposeFileEnv:
			files, named = value, true
		case core.ComposePathSeparatorEnv:
			separator = value
		}
	}
	if !named {
		return nil, nil
	}
	list := strings.Split(files, separator)
	if len(list) < 2 || filepath.Clean(list[0]) != core.ChemCLIComposeFilename || filepath.Clean(list[1]) != core.ChemCLIOverrideFilename {
		return nil, core.ToError("%s has %s=%s: it doesn't start with %s and %s, so the takeover can't tell what its files merge to; make it start with them, or remove the line", core.InstanceEnvFilename, core.ComposeFileEnv, files, core.ChemCLIComposeFilename, core.ChemCLIOverrideFilename)
	}
	return list[2:], nil
}

// untagTopLevel drops !override from a top-level section of the admin's
// file (services, volumes, networks) when merging it as plain keys gives
// the same: every entry upstream and chemCLI's part bring is there, and
// theirs is empty or the same. The admin's file is merged after
// compose.orc.yml, whose Traefik proxy network a tagged networks would
// wipe. A
// section that keeps its tag is named by adminShadows.
func untagTopLevel(admin, upstream, orc *yaml.Node) {
	for i := 0; i+1 < len(admin.Content); i += 2 {
		key, value := admin.Content[i].Value, admin.Content[i+1]
		if !topLevelSections[key] || customTag(value) != "!override" || value.Kind != yaml.MappingNode {
			continue
		}
		if coversSection(value, core.FindMapValue(upstream, key)) && coversSection(value, core.FindMapValue(orc, key)) {
			plain := *value
			plain.Tag, plain.Style = "!!map", plain.Style&^yaml.TaggedStyle
			admin.Content[i+1] = &plain
		}
	}
}

// topLevelSections are the top-level keys whose entries Compose merges by
// name.
var topLevelSections = map[string]bool{"services": true, "volumes": true, "networks": true}

// coversSection reports whether the section over, merged as plain keys over
// base, gives over: it has every entry of base, and base's is empty or the
// same.
func coversSection(over, base *yaml.Node) bool {
	if isNull(base) {
		return true
	}
	if base.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(base.Content); i += 2 {
		key, value := base.Content[i].Value, base.Content[i+1]
		if !hasKey(over, key) || !isNull(value) && !nodesEqual(value, core.FindMapValue(over, key)) {
			return false
		}
	}
	return true
}

// upstreamWithPort is the upstream compose file with the bind address and
// host port of the eln service's first port mapping of the instance's
// compose file (what chemCLI set: changeExposedPort, carryOverExposure).
func upstreamWithPort(upstream []byte, diskCompose string) ([]byte, error) {
	bindPrefix, hostPort, set, err := core.PublishedExposure(diskCompose)
	if err != nil || !set {
		return upstream, nil // no short-form port to carry: the diff keeps what is there
	}
	tmp, err := os.CreateTemp("", "chemorc-takeover-*.yml")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(upstream); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := core.CarryOverExposure(tmp.Name(), bindPrefix, hostPort); err != nil {
		return upstream, nil // upstream has no ports entry to carry it to: the diff keeps it
	}
	return os.ReadFile(tmp.Name())
}

// parseYamlDoc parses a YAML document into nodes.
func parseYamlDoc(content []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, err
	}
	return &doc, nil
}

// rootOf is a document's top node, an empty mapping for an empty document.
func rootOf(doc *yaml.Node) *yaml.Node {
	if doc == nil || len(doc.Content) == 0 {
		return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	}
	return doc.Content[0]
}

// encodeYaml writes a node as a document, indented by 2.
func encodeYaml(node *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{node}}); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// adminFile is the admin's new compose.override.yml: the explanation of
// AdminComposeContent and what was done by hand, or nothing but the
// explanation.
func adminFile(admin *yaml.Node) []byte {
	if len(admin.Content) == 0 {
		return []byte(core.AdminComposeContent)
	}
	header := strings.TrimSuffix(core.AdminComposeContent, "services: {}\n")
	header += "# The takeover from chemCLI 0.2 put here what was added to its compose files by hand.\n"
	content, err := encodeYaml(withoutComments(admin))
	if err != nil {
		return []byte(core.AdminComposeContent)
	}
	return append([]byte(header), content...)
}

// customTag is a node's tag when it is one of Compose's (!override,
// !reset), "" for YAML's own (!!str …).
func customTag(n *yaml.Node) string {
	if n == nil || strings.HasPrefix(n.Tag, "!!") {
		return ""
	}
	return n.Tag
}

// isNull reports whether a node is YAML null.
func isNull(n *yaml.Node) bool {
	return n == nil || n.Kind == yaml.ScalarNode && customTag(n) == "" && n.ShortTag() == "!!null"
}

// nodesEqual compares two nodes by content, Compose's tags included;
// comments, styles and YAML's own tags of strings are not content.
func nodesEqual(a, b *yaml.Node) bool {
	if isNull(a) || isNull(b) {
		return isNull(a) && isNull(b)
	}
	if a.Kind == yaml.AliasNode {
		return nodesEqual(a.Alias, b)
	}
	if b.Kind == yaml.AliasNode {
		return nodesEqual(a, b.Alias)
	}
	if a.Kind != b.Kind || customTag(a) != customTag(b) {
		return false
	}
	switch a.Kind {
	case yaml.ScalarNode:
		return a.Value == b.Value
	case yaml.MappingNode:
		if len(a.Content) != len(b.Content) {
			return false
		}
		for i := 0; i+1 < len(a.Content); i += 2 {
			key := a.Content[i].Value
			if !hasKey(b, key) || !nodesEqual(a.Content[i+1], core.FindMapValue(b, key)) {
				return false
			}
		}
		return true
	default:
		if len(a.Content) != len(b.Content) {
			return false
		}
		for i := range a.Content {
			if !nodesEqual(a.Content[i], b.Content[i]) {
				return false
			}
		}
		return true
	}
}

// keyedLists are the lists Compose merges by key ("KEY=value" items or a
// mapping): what an override sets wins per key, the rest stays.
var keyedLists = map[string]bool{"environment": true, "labels": true}

// replacedLists are the lists Compose replaces as a whole in an override.
var replacedLists = map[string]bool{"command": true, "entrypoint": true, "test": true}

// keyedItems reads a keyed list (or mapping) as key → item node, in order.
func keyedItems(n *yaml.Node) (keys []string, items map[string]*yaml.Node) {
	items = map[string]*yaml.Node{}
	if n == nil {
		return nil, items
	}
	switch n.Kind {
	case yaml.SequenceNode:
		for _, item := range n.Content {
			key, _, _ := strings.Cut(item.Value, "=")
			if _, seen := items[key]; !seen {
				keys = append(keys, key)
			}
			items[key] = item
		}
	case yaml.MappingNode:
		flattenKeyed(n, "", func(key string, value *yaml.Node) {
			if _, seen := items[key]; !seen {
				keys = append(keys, key)
			}
			text := key + "=" + value.Value
			if isNull(value) {
				// A variable without a value comes from the shell, a label
				// without one is empty: as a list item, both are the bare key
				// (`KEY=` would set the variable empty).
				text = key
			}
			items[key] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: text}
		})
	}
	return keys, items
}

// flattenKeyed walks a keyed mapping, joining nested keys with dots: viper
// (chemCLI before 0.2.10 wrote labels as a map with the dotted key
// net.chemotion.cli.project, and every later read-and-write through viper
// nested it as net: {chemotion: {cli: {project: …}}}, an admin's dotted
// labels in the same map too).
func flattenKeyed(n *yaml.Node, prefix string, item func(key string, value *yaml.Node)) {
	for i := 0; i+1 < len(n.Content); i += 2 {
		key := prefix + n.Content[i].Value
		if value := n.Content[i+1]; value.Kind == yaml.MappingNode {
			flattenKeyed(value, key+".", item)
		} else {
			item(key, value)
		}
	}
}

// nestedKeyed reports whether a keyed mapping has viper's nesting.
func nestedKeyed(n *yaml.Node) bool {
	if n == nil || n.Kind != yaml.MappingNode {
		return false
	}
	for i := 1; i < len(n.Content); i += 2 {
		if n.Content[i].Kind == yaml.MappingNode {
			return true
		}
	}
	return false
}

// keyedForm reports whether a keyed list is written in one of its forms: a
// list or a mapping.
func keyedForm(n *yaml.Node) bool {
	return n != nil && (n.Kind == yaml.SequenceNode || n.Kind == yaml.MappingNode)
}

// keyedSeq is an empty list for the items of the keyed list n, in either
// form, with n's Compose tag (!override) if it has one.
func keyedSeq(n *yaml.Node) *yaml.Node {
	seq := newSeq()
	if tag := customTag(n); tag != "" {
		seq.Tag = tag
	}
	return seq
}

// itemText is a keyed item as "KEY=value".
func itemText(n *yaml.Node) string { return n.Value }

// newMap and newSeq make empty nodes.
func newMap() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"} }
func newSeq() *yaml.Node { return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"} }

// resetNode is `!reset null`: Compose removes what the files before set.
func resetNode() *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!reset", Value: "null"}
}

// withOverride is a copy of n tagged !override: it replaces what the files
// before set instead of merging with it.
func withOverride(n *yaml.Node) *yaml.Node {
	c := *n
	c.Tag = "!override"
	return &c
}

// diffComposeNode is the minimal override that turns e (what upstream and
// chemCLI give) into d (what is on disk), under Compose's merge rules; nil
// when they're equal. Removing an item from a keyed list (an environment
// variable, a label) can't be written as an override that leaves the rest
// to the other files: it is reported as not carried instead.
func diffComposeNode(path []string, e, d *yaml.Node) (*yaml.Node, []string) {
	if nodesEqual(e, d) {
		return nil, nil
	}
	if e == nil || isNull(e) || customTag(d) != "" || customTag(e) != "" {
		return d, nil
	}
	key := ""
	if len(path) > 0 {
		key = path[len(path)-1]
	}
	if keyedLists[key] && (e.Kind == yaml.SequenceNode || e.Kind == yaml.MappingNode) && (d.Kind == yaml.SequenceNode || d.Kind == yaml.MappingNode) {
		eKeys, eItems := keyedItems(e)
		dKeys, dItems := keyedItems(d)
		out := newSeq()
		for _, k := range dKeys {
			if old, ok := eItems[k]; !ok || itemText(old) != itemText(dItems[k]) {
				out.Content = append(out.Content, dItems[k])
			}
		}
		var notCarried []string
		for _, k := range eKeys {
			if _, ok := dItems[k]; !ok {
				notCarried = append(notCarried, core.ToSprintf("the removal of %s from %s", k, strings.Join(path, ".")))
			}
		}
		if len(out.Content) == 0 {
			return nil, notCarried
		}
		return out, notCarried
	}
	if e.Kind != d.Kind {
		return withOverride(d), nil
	}
	switch d.Kind {
	case yaml.MappingNode:
		out := newMap()
		var notCarried []string
		for i := 0; i+1 < len(d.Content); i += 2 {
			k := d.Content[i].Value
			sub, nc := diffComposeNode(append(append([]string{}, path...), k), core.FindMapValue(e, k), d.Content[i+1])
			notCarried = append(notCarried, nc...)
			if sub != nil {
				out.Content = append(out.Content, d.Content[i], sub)
			}
		}
		for i := 0; i+1 < len(e.Content); i += 2 {
			if k := e.Content[i].Value; !hasKey(d, k) {
				out.Content = append(out.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, resetNode())
			}
		}
		if len(out.Content) == 0 {
			return nil, notCarried
		}
		return out, notCarried
	case yaml.SequenceNode:
		if replacedLists[key] {
			return d, nil
		}
		var extra []*yaml.Node
		missing := false
		for _, item := range e.Content {
			if !containsNode(d.Content, item) {
				missing = true
			}
		}
		for _, item := range d.Content {
			if !containsNode(e.Content, item) {
				extra = append(extra, item)
			}
		}
		if missing {
			return withOverride(d), nil
		}
		out := newSeq()
		out.Content = extra
		return out, nil
	default:
		return d, nil
	}
}

// hasKey reports whether a mapping has key (also with a null value).
func hasKey(m *yaml.Node, key string) bool {
	if m == nil || m.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return true
		}
	}
	return false
}

// containsNode reports whether list holds a node equal to n.
func containsNode(list []*yaml.Node, n *yaml.Node) bool {
	for _, item := range list {
		if nodesEqual(item, n) {
			return true
		}
	}
	return false
}

// chemCLIPartition is docker-compose.cli.yml sorted by origin.
type chemCLIPartition struct {
	orc        *yaml.Node // chemCLI's part, relabelled for chemOrc
	hand       *yaml.Node // the rest
	summary    []string   // what chemCLI's part holds
	notCarried []string   // what neither file takes
	flattened  int        // label maps viper had nested
}

// chemCLIExecutorKeys are the keys chemCLI 0.2.33 gives its executor
// service.
var chemCLIExecutorKeys = map[string]bool{"image": true, "volumes": true, "environment": true, "depends_on": true, "networks": true, "profiles": true}

// chemCLISecretEnv are the variables chemCLI writes per service: eln,
// worker and executor get its secrets and PUBLIC_URL, converter its own key.
func chemCLISecretEnv(service string) map[string]bool {
	switch service {
	case core.PrimaryService, core.ServiceWorker, "executor":
		return map[string]bool{"PUBLIC_URL": true, "SECRET_KEY_BASE": true, "OTP_SECRET_KEY": true}
	case "converter":
		return map[string]bool{"SECRET_KEY": true}
	}
	return nil
}

// partitionChemCLIOverride sorts docker-compose.cli.yml (root) into what
// chemCLI 0.2.33 writes there and what was added by hand. A node with a
// Compose tag (!override, !reset) was never chemCLI's.
func partitionChemCLIOverride(root, composeServices *yaml.Node, accessAddress string) chemCLIPartition {
	p := chemCLIPartition{orc: newMap(), hand: newMap()}
	labelled := map[string]int{}
	var secrets []string // services whose secrets are chemCLI's
	for i := 0; i+1 < len(root.Content); i += 2 {
		keyNode, value := root.Content[i], root.Content[i+1]
		switch key := keyNode.Value; {
		case key == "name" && customTag(value) == "":
			setMap(p.orc, keyNode, value)
			p.summary = append(p.summary, "project name "+value.Value)
		case (key == "services" || key == "volumes" || key == "networks") && value.Kind == yaml.MappingNode && customTag(value) == "":
			orcSection, handSection := newMap(), newMap()
			for j := 0; j+1 < len(value.Content); j += 2 {
				name, entry := value.Content[j], value.Content[j+1]
				orcEntry, handEntry, hasLabel, hasSecrets := partitionChemCLIEntry(key, name.Value, entry, composeServices, accessAddress, &p)
				if orcEntry != nil {
					setMap(orcSection, name, orcEntry)
				}
				if handEntry != nil {
					setMap(handSection, name, handEntry)
				}
				if hasLabel {
					labelled[key]++
				}
				if hasSecrets {
					secrets = append(secrets, name.Value)
				}
			}
			if len(orcSection.Content) > 0 {
				setMap(p.orc, keyNode, orcSection)
			}
			if len(handSection.Content) > 0 {
				setMap(p.hand, keyNode, handSection)
			}
		default:
			setMap(p.hand, keyNode, value)
		}
	}
	for _, section := range []string{"services", "volumes", "networks"} {
		if n := labelled[section]; n > 0 && section == "volumes" {
			p.summary = append(p.summary, core.ToSprintf("its project label on %d volumes (kept: a volume's labels can't change)", n))
		} else if n > 0 {
			p.summary = append(p.summary, core.ToSprintf("its project label on %d %s (now chemOrc's)", n, section))
		}
	}
	if len(secrets) > 0 {
		slices.Sort(secrets)
		p.summary = append(p.summary, "the secrets and PUBLIC_URL of "+strings.Join(secrets, ", "))
	}
	if core.FindMapValue(core.FindMapValue(p.orc, "services"), "executor") != nil {
		p.summary = append(p.summary, "its executor service (chemOrc drops it at the first start)")
	}
	if core.FindMapValue(p.orc, "volumes") != nil {
		p.summary = append(p.summary, "the volume names")
	}
	if p.flattened > 0 {
		p.summary = append(p.summary, core.ToSprintf("%d label maps viper had nested (net: {chemotion: …}), written as plain labels again", p.flattened))
	}
	return p
}

// partitionChemCLIEntry sorts one service, volume or network of
// docker-compose.cli.yml, saying whether chemCLI's part has its project
// label and its secrets.
func partitionChemCLIEntry(section, name string, entry, composeServices *yaml.Node, accessAddress string, p *chemCLIPartition) (orc, hand *yaml.Node, hasLabel, hasSecrets bool) {
	path := section + "." + name
	if entry.Kind != yaml.MappingNode || customTag(entry) != "" {
		return nil, entry, false, false
	}
	if section == "services" && name == "executor" {
		orc = newMap()
		for i := 0; i+1 < len(entry.Content); i += 2 {
			if chemCLIExecutorKeys[entry.Content[i].Value] && customTag(entry.Content[i+1]) == "" {
				setMap(orc, entry.Content[i], entry.Content[i+1])
			} else {
				p.notCarried = append(p.notCarried, path+"."+entry.Content[i].Value+" (chemOrc has no executor service)")
			}
		}
		return orc, nil, false, false
	}
	if section == "services" && core.FindMapValue(composeServices, name) == nil {
		return nil, entry, false, false // a service of its own
	}
	orc, hand = newMap(), newMap()
	for i := 0; i+1 < len(entry.Content); i += 2 {
		keyNode, value := entry.Content[i], entry.Content[i+1]
		switch keyNode.Value {
		case "labels":
			if nestedKeyed(value) {
				p.flattened++
			}
			ours, rest := splitKeyed(value, func(key, _ string) bool { return key == core.ChemCLILabelProject })
			if ours != nil {
				// A volume keeps chemCLI's label: an existing volume's labels
				// can't change (WriteOverrideCompose keeps it too).
				for _, item := range ours.Content {
					if section != "volumes" {
						_, value, _ := strings.Cut(item.Value, "=")
						item.Value = core.LabelProject + "=" + value
					}
				}
				setMap(orc, keyNode, ours)
				hasLabel = true
			}
			if rest != nil {
				setMap(hand, keyNode, rest)
			}
		case "environment":
			secret := chemCLISecretEnv(name)
			ours, rest := splitKeyed(value, func(key, val string) bool {
				return section == "services" && secret[key] && (key != "PUBLIC_URL" || val == accessAddress)
			})
			if ours != nil {
				setMap(orc, keyNode, ours)
				hasSecrets = true
			}
			if rest != nil {
				setMap(hand, keyNode, rest)
			}
		case "name":
			if section == "volumes" && customTag(value) == "" {
				setMap(orc, keyNode, value)
				continue
			}
			setMap(hand, keyNode, value)
		default:
			setMap(hand, keyNode, value)
		}
	}
	if len(orc.Content) == 0 {
		orc = nil
	}
	if len(hand.Content) == 0 {
		hand = nil
	}
	return orc, hand, hasLabel, hasSecrets
}

// splitKeyed splits a keyed list (or mapping, then as a list) into the items
// ours claims and the rest; nil for an empty part. A tagged list is all
// rest.
func splitKeyed(n *yaml.Node, ours func(key, value string) bool) (mine, rest *yaml.Node) {
	if customTag(n) != "" || n.Kind != yaml.SequenceNode && n.Kind != yaml.MappingNode {
		return nil, n
	}
	keys, items := keyedItems(n)
	mine, rest = newSeq(), newSeq()
	for _, key := range keys {
		item := items[key]
		_, value, _ := strings.Cut(item.Value, "=")
		if ours(key, value) {
			c := *item
			mine.Content = append(mine.Content, &c)
		} else {
			rest.Content = append(rest.Content, item)
		}
	}
	if len(mine.Content) == 0 {
		mine = nil
	}
	if len(rest.Content) == 0 {
		rest = nil
	}
	return mine, rest
}

// setMap sets key to value in a mapping node, keeping the key node.
func setMap(m, key, value *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key.Value {
			m.Content[i+1] = value
			return
		}
	}
	m.Content = append(m.Content, key, value)
}

// dropShadowed removes from hand (what was changed by hand in
// docker-compose.yml) what chemCLI's docker-compose.cli.yml set over it
// anyway: it never counted.
func dropShadowed(hand, orc *yaml.Node) {
	if hand == nil || orc == nil || hand.Kind != yaml.MappingNode || orc.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(hand.Content); {
		key, value := hand.Content[i].Value, hand.Content[i+1]
		over := core.FindMapValue(orc, key)
		switch {
		case over == nil:
		case keyedLists[key] && keyedForm(value):
			_, overItems := keyedItems(over)
			if _, relabelled := overItems[core.LabelProject]; relabelled && key == "labels" {
				overItems[core.ChemCLILabelProject] = overItems[core.LabelProject] // chemCLI's label, now chemOrc's
			}
			keys, items := keyedItems(value)
			kept := keyedSeq(value)
			for _, k := range keys {
				if _, shadowed := overItems[k]; !shadowed {
					kept.Content = append(kept.Content, items[k])
				}
			}
			if len(kept.Content) == 0 {
				hand.Content = append(hand.Content[:i], hand.Content[i+2:]...)
				continue
			}
			hand.Content[i+1] = kept
		case value.Kind == yaml.MappingNode && over.Kind == yaml.MappingNode:
			dropShadowed(value, over)
			if len(value.Content) == 0 {
				hand.Content = append(hand.Content[:i], hand.Content[i+2:]...)
				continue
			}
		case value.Kind == yaml.ScalarNode && over.Kind == yaml.ScalarNode:
			hand.Content = append(hand.Content[:i], hand.Content[i+2:]...)
			continue
		}
		i += 2
	}
}

// mergeAdminNodes merges what was done by hand in docker-compose.yml (a)
// and in docker-compose.cli.yml (b) into one override; b wins, as it did
// over a. Keyed lists merge by key, other lists add up (an !override list
// stays one), mappings merge.
func mergeAdminNodes(a, b *yaml.Node) *yaml.Node {
	if a == nil {
		a = newMap()
	}
	if b == nil {
		return a
	}
	if a.Kind != yaml.MappingNode || b.Kind != yaml.MappingNode || customTag(b) != "" {
		return b
	}
	out := newMap()
	out.Content = append(out.Content, a.Content...)
	for i := 0; i+1 < len(b.Content); i += 2 {
		key, value := b.Content[i], b.Content[i+1]
		old := core.FindMapValue(out, key.Value)
		switch {
		case old == nil:
			setMap(out, key, value)
		case keyedLists[key.Value] && keyedForm(value) && keyedForm(old) && customTag(value) == "":
			keys, items := keyedItems(old)
			bKeys, bItems := keyedItems(value)
			merged := keyedSeq(old)
			for _, k := range keys {
				if item, ok := bItems[k]; ok {
					merged.Content = append(merged.Content, item)
				} else {
					merged.Content = append(merged.Content, items[k])
				}
			}
			for _, k := range bKeys {
				if _, ok := items[k]; !ok {
					merged.Content = append(merged.Content, bItems[k])
				}
			}
			setMap(out, key, merged)
		case old.Kind == yaml.SequenceNode && value.Kind == yaml.SequenceNode && customTag(value) == "":
			merged := &yaml.Node{Kind: yaml.SequenceNode, Tag: old.Tag}
			merged.Content = append(merged.Content, old.Content...)
			for _, item := range value.Content {
				if !containsNode(merged.Content, item) {
					merged.Content = append(merged.Content, item)
				}
			}
			setMap(out, key, merged)
		case old.Kind == yaml.MappingNode && value.Kind == yaml.MappingNode:
			setMap(out, key, mergeAdminNodes(old, value))
		default:
			setMap(out, key, value)
		}
	}
	return out
}

// describeAdmin lists what the admin's file gets, one entry per service
// key, volume, network or top-level key.
func describeAdmin(admin *yaml.Node) (entries []string) {
	for i := 0; i+1 < len(admin.Content); i += 2 {
		key, value := admin.Content[i].Value, admin.Content[i+1]
		if (key == "services" || key == "volumes") && value.Kind == yaml.MappingNode && customTag(value) == "" {
			for j := 0; j+1 < len(value.Content); j += 2 {
				name, entry := value.Content[j].Value, value.Content[j+1]
				if entry.Kind != yaml.MappingNode || customTag(entry) != "" {
					entries = append(entries, key+"."+name+describeTag(entry))
					continue
				}
				for k := 0; k+1 < len(entry.Content); k += 2 {
					entries = append(entries, key+"."+name+"."+entry.Content[k].Value+describeValue(entry.Content[k+1]))
				}
			}
			continue
		}
		entries = append(entries, key+describeValue(value))
	}
	return entries
}

// describeTag is " (!override)" for a tagged node.
func describeTag(n *yaml.Node) string {
	if tag := customTag(n); tag != "" {
		return " (" + tag + ")"
	}
	return ""
}

// describeValue is ": <items>" for a short description of a value.
func describeValue(n *yaml.Node) string {
	var items []string
	switch n.Kind {
	case yaml.SequenceNode:
		for _, item := range n.Content {
			items = append(items, item.Value)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			items = append(items, n.Content[i].Value)
		}
	default:
		items = append(items, n.Value)
	}
	return describeTag(n) + ": " + strings.Join(items, ", ")
}

// chemOrcSetsEnv are the variables chemOrc's compose.orc.yml sets per
// service (compose.WriteOverrideCompose).
func chemOrcSetsEnv(service string) map[string]bool {
	switch service {
	case core.PrimaryService, core.ServiceWorker:
		return map[string]bool{"PUBLIC_URL": true, "SECRET_KEY_BASE": true, "OTP_SECRET_KEY": true}
	case "converter":
		return map[string]bool{"SECRET_KEY": true}
	}
	return nil
}

// adminShadows lists what the admin's file sets over chemOrc: a tagged
// top-level section (!override, !reset), a variable or label chemOrc sets,
// or an image, which chemOrc's upgrades change.
func adminShadows(admin *yaml.Node) (shadows []string) {
	for i := 0; i+1 < len(admin.Content); i += 2 {
		if key, tag := admin.Content[i].Value, customTag(admin.Content[i+1]); topLevelSections[key] && tag != "" {
			shadows = append(shadows, core.ToSprintf("%s (%s: it replaces the %s of %s and %s; take the tag away before you route this instance through %s's Traefik proxy)", key, tag, key, core.ComposeFilename, core.OrcComposeFilename, core.NameCLI))
		}
	}
	services := core.FindMapValue(admin, "services")
	if services == nil || services.Kind != yaml.MappingNode || customTag(services) != "" {
		return shadows
	}
	for i := 0; i+1 < len(services.Content); i += 2 {
		name, service := services.Content[i].Value, services.Content[i+1]
		if service.Kind != yaml.MappingNode {
			continue
		}
		keys, _ := keyedItems(core.FindMapValue(service, "environment"))
		for _, key := range keys {
			if chemOrcSetsEnv(name)[key] {
				shadows = append(shadows, core.ToSprintf("services.%s.environment %s (your value wins over chemOrc's)", name, key))
			}
		}
		keys, _ = keyedItems(core.FindMapValue(service, "labels"))
		for _, key := range keys {
			if strings.HasPrefix(key, "net.chemotion.") {
				shadows = append(shadows, core.ToSprintf("services.%s.labels %s (your value wins over chemOrc's)", name, key))
			}
		}
		if image := core.FindMapValue(service, "image"); image != nil {
			shadows = append(shadows, core.ToSprintf("services.%s.image %s (pinned: chemOrc's upgrades won't change it)", name, image.Value))
		}
	}
	return shadows
}

// withoutComments is a deep copy of n without comments: the admin's file
// takes values from the old files, not the comments around them. Tags and
// styles stay.
func withoutComments(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	c := *n
	c.HeadComment, c.LineComment, c.FootComment = "", "", ""
	c.Content = nil
	for _, child := range n.Content {
		c.Content = append(c.Content, withoutComments(child))
	}
	return &c
}
