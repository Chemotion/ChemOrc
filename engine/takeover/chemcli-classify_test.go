package takeover

// This file is part of the chemCLI 0.2 takeover, which is deprecated: remove
// it once chemOrc is the standard (docs/developer-guide.md, "Removing the
// chemCLI takeover").

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/compose"
	"gopkg.in/yaml.v3"
)

// composeModel is a test-only model of `docker compose config` for the
// keys the takeover touches: it merges compose files with Compose's rules
// (mappings merge; environment and labels merge by key; command and
// entrypoint are replaced; other lists add up without repeats; !reset
// removes, !override replaces) and normalises keyed lists to maps (a bare
// variable, from the shell, to nil).
func composeModel(t *testing.T, files ...string) any {
	t.Helper()
	var model any = map[string]any{}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var doc yaml.Node
		if err := yaml.Unmarshal(content, &doc); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if len(doc.Content) == 0 {
			continue
		}
		model = mergeModel(model, doc.Content[0], nil)
	}
	return model
}

// modelDeleted marks a key a !reset removed.
type modelDeleted struct{}

// plainModel turns a node into maps, lists and strings, keyed lists as maps.
func plainModel(n *yaml.Node, path []string) any {
	if n == nil || isNull(n) && customTag(n) == "" {
		return nil
	}
	key := ""
	if len(path) > 0 {
		key = path[len(path)-1]
	}
	if keyedLists[key] && (n.Kind == yaml.SequenceNode || n.Kind == yaml.MappingNode) {
		out := map[string]any{}
		keys, items := keyedItems(n)
		for _, k := range keys {
			_, v, set := strings.Cut(items[k].Value, "=")
			if !set && key == "environment" {
				out[k] = nil // from the shell
				continue
			}
			out[k] = v
		}
		return out
	}
	switch n.Kind {
	case yaml.MappingNode:
		out := map[string]any{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			out[n.Content[i].Value] = plainModel(n.Content[i+1], append(append([]string{}, path...), n.Content[i].Value))
		}
		return out
	case yaml.SequenceNode:
		var out []any
		for _, item := range n.Content {
			out = append(out, plainModel(item, path))
		}
		return out
	default:
		return n.Value
	}
}

// mergeModel merges the node over onto the model base at path.
func mergeModel(base any, over *yaml.Node, path []string) any {
	switch customTag(over) {
	case "!reset":
		return modelDeleted{}
	case "!override":
		return plainModel(over, path)
	}
	key := ""
	if len(path) > 0 {
		key = path[len(path)-1]
	}
	switch over.Kind {
	case yaml.MappingNode:
		if keyedLists[key] {
			break
		}
		m, ok := base.(map[string]any)
		if !ok {
			return plainModel(over, path)
		}
		out := map[string]any{}
		for k, v := range m {
			out[k] = v
		}
		for i := 0; i+1 < len(over.Content); i += 2 {
			k := over.Content[i].Value
			merged := mergeModel(out[k], over.Content[i+1], append(append([]string{}, path...), k))
			if _, deleted := merged.(modelDeleted); deleted {
				delete(out, k)
			} else {
				out[k] = merged
			}
		}
		return out
	case yaml.SequenceNode:
		if replacedLists[key] || keyedLists[key] {
			break
		}
		list, _ := base.([]any)
		out := append([]any{}, list...)
		for _, item := range plainModel(over, path).([]any) {
			found := false
			for _, have := range out {
				if reflect.DeepEqual(have, item) {
					found = true
				}
			}
			if !found {
				out = append(out, item)
			}
		}
		return out
	}
	if keyedLists[key] {
		m, _ := base.(map[string]any)
		out := map[string]any{}
		for k, v := range m {
			out[k] = v
		}
		for k, v := range plainModel(over, path).(map[string]any) {
			out[k] = v
		}
		return out
	}
	return plainModel(over, path)
}

// withChemOrcLabel is the intended change of the takeover to chemCLI's
// merged model: its project label on services and networks becomes
// chemOrc's (volumes keep theirs).
func withChemOrcLabel(model any) any {
	root := model.(map[string]any)
	for _, section := range []string{"services", "networks"} {
		entries, _ := root[section].(map[string]any)
		for _, entry := range entries {
			e, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			if labels, ok := e["labels"].(map[string]any); ok {
				if v, ok := labels[core.ChemCLILabelProject]; ok {
					delete(labels, core.ChemCLILabelProject)
					labels[core.LabelProject] = v
				}
			}
		}
	}
	return model
}

// diffModels lists the paths where two models differ.
func diffModels(a, b any, path string) (diffs []string) {
	am, aok := a.(map[string]any)
	bm, bok := b.(map[string]any)
	if aok && bok {
		keys := map[string]bool{}
		for k := range am {
			keys[k] = true
		}
		for k := range bm {
			keys[k] = true
		}
		var sorted []string
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			diffs = append(diffs, diffModels(am[k], bm[k], path+"."+k)...)
		}
		return diffs
	}
	if !reflect.DeepEqual(a, b) {
		return []string{core.ToSprintf("%s: %v ≠ %v", path, a, b)}
	}
	return nil
}

// After the takeover, the merged model of compose.yml, compose.orc.yml
// and compose.override.yml is chemCLI's merged model of
// docker-compose.yml and docker-compose.cli.yml, but for the one intended
// change: the project label on services is chemOrc's. For every instance
// of the fixture, Traefik labels, the !override networks, a hand-set
// PUBLIC_URL and hand-changed values included.
func TestTakeOverChemCLIKeepsTheMergedConfig(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	before := map[string]any{}
	for _, name := range []string{fixtureMain, fixtureLegacy, fixtureProxied} {
		instance := filepath.Join(dir, core.InstancesWord, name)
		before[name] = withChemOrcLabel(composeModel(t, filepath.Join(instance, core.ChemCLIComposeFilename), filepath.Join(instance, core.ChemCLIOverrideFilename)))
	}
	// not vacuous: the routing labels are in chemCLI's merged config
	proxiedEln := before[fixtureProxied].(map[string]any)["services"].(map[string]any)["eln"].(map[string]any)
	if proxiedEln["labels"].(map[string]any)["traefik.enable"] != "true" || proxiedEln["environment"].(map[string]any)["TZ"] != "Europe/Berlin" {
		t.Fatalf("the model misses proxied's hand-added content: %v", proxiedEln)
	}
	if _, err := takeOverFixture(t); err != nil {
		t.Fatal(err)
	}
	for name, want := range before {
		instance := filepath.Join(dir, core.InstancesWord, name)
		var files []string
		for _, file := range core.InstanceComposeFiles {
			files = append(files, filepath.Join(instance, file))
		}
		if diffs := diffModels(want, composeModel(t, files...), ""); len(diffs) > 0 {
			t.Errorf("%s's merged config changed:\n%s", name, strings.Join(diffs, "\n"))
		}
	}
}

// What the admin added by hand survives chemOrc: the start's and the
// upgrade's rewrite of compose.orc.yml (WriteOverrideCompose) leave
// compose.override.yml byte for byte, and the
// merged config still has the routing labels and the network proxy6.
func TestTakeOverChemCLIHandContentSurvivesStartAndUpgrade(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	if _, err := takeOverFixture(t); err != nil {
		t.Fatal(err)
	}
	instance := filepath.Join(dir, core.InstancesWord, fixtureProxied)
	admin := filepath.Join(instance, core.AdminComposeFilename)
	before, _ := os.ReadFile(admin)
	core.Conf = core.NewSafeViper()
	core.Conf.SetConfigFile(filepath.Join(dir, core.DefaultConfigFilepath))
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	// `on` and `instance upgrade` rewrite chemOrc's file through this.
	for _, run := range []string{"on", "upgrade"} {
		if err := compose.WriteOverrideCompose("proxied", map[string]string{"name": fixtureProxied, "accessAddress": "https://proxied.eln.example.org"}); err != nil {
			t.Fatalf("%s: %v", run, err)
		}
		if after, _ := os.ReadFile(admin); string(after) != string(before) {
			t.Fatalf("%s rewrote the admin's file:\n%s", run, after)
		}
	}
	var files []string
	for _, file := range core.InstanceComposeFiles {
		files = append(files, filepath.Join(instance, file))
	}
	model := composeModel(t, files...).(map[string]any)
	eln := model["services"].(map[string]any)["eln"].(map[string]any)
	for _, label := range proxiedRouting {
		key, value, _ := strings.Cut(label, "=")
		if eln["labels"].(map[string]any)[key] != value {
			t.Errorf("eln lost the label %s: %v", label, eln["labels"])
		}
	}
	if networks := eln["networks"].([]any); !reflect.DeepEqual(networks, []any{"chemotion", "proxy6"}) {
		t.Errorf("eln's networks = %v", networks)
	}
	if proxy6 := model["networks"].(map[string]any)["proxy6"]; !reflect.DeepEqual(proxy6, map[string]any{"external": "true"}) {
		t.Errorf("network proxy6 = %v", proxy6)
	}
}

// Compose's tags survive the takeover's read → sort → write, on a
// mapping, a list and a scalar, in the admin's file, with the exact text.
func TestTakeoverKeepsComposeTags(t *testing.T) {
	in := `name: x-1
services:
  eln:
    labels:
      - net.chemotion.cli.project=x-1
    ports: !override
      - 127.0.0.1:4100:4000
    restart: !reset null
networks: !override
  chemotion:
  proxy6:
    external: true
`
	doc, err := parseYamlDoc([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	composeServices := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: "eln"}, {Kind: yaml.MappingNode}}}
	part := partitionChemCLIOverride(rootOf(doc), composeServices, "")
	got := string(adminFile(mergeAdminNodes(nil, part.hand)))
	want := strings.TrimSuffix(core.AdminComposeContent, "services: {}\n") +
		"# The takeover from chemCLI 0.2 put here what was added to its compose files by hand.\n" + `services:
  eln:
    ports: !override
      - 127.0.0.1:4100:4000
    restart: !reset null
networks: !override
  chemotion:
  proxy6:
    external: true
`
	if got != want {
		t.Errorf("admin's file:\n%s\nwant:\n%s", got, want)
	}
	orc, _ := encodeYaml(part.orc)
	if string(orc) != "name: x-1\nservices:\n  eln:\n    labels:\n      - net.chemotion.orc.project=x-1\n" {
		t.Errorf("chemOrc's file:\n%s", orc)
	}
}

// A hand change that removes from a list or a key writes !override or
// !reset; additions to a list and to a keyed list are written plain.
func TestDiffComposeNodeWritesTags(t *testing.T) {
	upstream := `services:
  eln:
    restart: unless-stopped
    ports:
      - 4000:4000
      - 8080:80
    volumes:
      - data:/data
    environment:
      - A=1
`
	onDisk := `services:
  eln:
    ports:
      - 4100:4000
    volumes:
      - data:/data
      - ./extra:/extra
    environment:
      - A=1
      - B=2
`
	e, _ := parseYamlDoc([]byte(upstream))
	d, _ := parseYamlDoc([]byte(onDisk))
	diff, notCarried := diffComposeNode(nil, rootOf(e), rootOf(d))
	got, _ := encodeYaml(withoutComments(diff))
	want := `services:
  eln:
    ports: !override
      - 4100:4000
    volumes:
      - ./extra:/extra
    environment:
      - B=2
    restart: !reset null
`
	if string(got) != want || len(notCarried) != 0 {
		t.Errorf("diff:\n%s\nwant:\n%s\nnot carried: %v", got, want, notCarried)
	}
	// and the model applies it as Compose would
	dir := t.TempDir()
	for name, content := range map[string]string{"a.yml": upstream, "b.yml": string(got), "disk.yml": onDisk} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if diffs := diffModels(composeModel(t, filepath.Join(dir, "disk.yml")), composeModel(t, filepath.Join(dir, "a.yml"), filepath.Join(dir, "b.yml")), ""); len(diffs) > 0 {
		t.Errorf("upstream + diff ≠ on disk:\n%s", strings.Join(diffs, "\n"))
	}
}

// A tagged node in the input is taken as Compose takes it: !override
// replaces (the base's networks go), !reset removes.
func TestComposeModelHonoursTags(t *testing.T) {
	dir := t.TempDir()
	base := "services:\n  eln:\n    restart: always\n    ports:\n      - 4000:4000\nnetworks:\n  chemotion:\n  other:\n"
	over := "services:\n  eln:\n    restart: !reset null\n    ports: !override\n      - 5000:4000\nnetworks: !override\n  proxy6:\n    external: true\n"
	if err := os.WriteFile(filepath.Join(dir, "a.yml"), []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.yml"), []byte(over), 0o644); err != nil {
		t.Fatal(err)
	}
	got := composeModel(t, filepath.Join(dir, "a.yml"), filepath.Join(dir, "b.yml"))
	want := map[string]any{
		"services": map[string]any{"eln": map[string]any{"ports": []any{"5000:4000"}}},
		"networks": map[string]any{"proxy6": map[string]any{"external": "true"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("merged = %#v\nwant %#v", got, want)
	}
}

// The embedded upstream files are the published ones, byte for byte: their
// SHA-256 is pinned (ChemCLIEmbeddedCompose). This fails if one is edited;
// if chemOrc's own payload/compose.yml moves past ELN 4.0.2, keep a copy of
// the 4.0.2 file for the takeover and point ChemCLIEmbeddedCompose at it.
func TestChemCLIEmbeddedComposePinned(t *testing.T) {
	want := map[string]string{
		"4.0.2": "9f676bb9f1e5993db51194dfdc3a7f6d3361dde52581dee764a6c77fd71ff620",
		"3.1.5": "25958655f19dda5492a65ac6674f0b66d2e8ca66fb6c87d02ed6484c9dd9b20f",
	}
	if len(core.ChemCLIEmbeddedCompose) != len(want) {
		t.Errorf("embedded upstream files: %v", core.ChemCLIEmbeddedCompose)
	}
	for version, sha := range want {
		embedded := core.ChemCLIEmbeddedCompose[version]
		content, err := os.ReadFile(filepath.Join("..", "..", embedded.Path))
		if err != nil {
			t.Fatal(err)
		}
		if sum := sha256.Sum256(content); hex.EncodeToString(sum[:]) != sha || embedded.SHA256 != sha {
			t.Errorf("the embedded compose file of ELN %s (%s) is not the published one", version, embedded.Path)
		}
		if !strings.Contains(string(content), "complat/chemotion:eln-"+version) {
			t.Errorf("%s is not the compose file of ELN %s", embedded.Path, version)
		}
	}
	main, err := os.ReadFile("../../main.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(main), "payload/chemcli/*.yml") {
		t.Error("main.go doesn't embed payload/chemcli")
	}
}

// Without network, ELN 4.0.2's and 3.1.5's compose files come from the
// embedded copies and the takeover goes on; any other version stops it
// before anything changes, saying why.
func TestTakeOverChemCLIUpstreamFallback(t *testing.T) {
	t.Run("embedded", func(t *testing.T) {
		dir := takeoverFolder(t)
		stubChemCLIDocker(t)
		fixedTakeoverClock(t)
		// legacy on ELN 3.1.5: the 3.1.4 compose file with the eln-3.1.5 image, as published
		legacy := filepath.Join(dir, core.InstancesWord, fixtureLegacy)
		for _, file := range []string{filepath.Join(legacy, core.ChemCLIComposeFilename), filepath.Join(dir, core.ChemCLI02ConfigFilename)} {
			content, _ := os.ReadFile(file)
			if err := os.WriteFile(file, []byte(strings.ReplaceAll(string(content), "complat/chemotion:eln-3.1.4", "complat/chemotion:eln-3.1.5")), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		upstreamDown["4.0.2"], upstreamDown["3.1.5"] = true, true
		p, err := PreviewChemCLITakeover()
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range p.Instances {
			if in.UpstreamSource != UpstreamEmbedded {
				t.Errorf("%s: upstream %s", in.GivenName, in.UpstreamSource)
			}
			if in.GivenName == "legacy" && (in.ELNVersion != "3.1.5" || len(in.Hand) != 1) {
				t.Errorf("legacy: ELN %s, by hand %q", in.ELNVersion, in.Hand)
			}
		}
		if _, err := TakeOverChemCLI(p); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("stops", func(t *testing.T) {
		dir := takeoverFolder(t)
		stubChemCLIDocker(t)
		upstreamDown["3.1.4"] = true
		before := coretest.SnapshotTree(t, dir)
		p, err := PreviewChemCLITakeover()
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Problems) != 1 || !strings.Contains(p.Problems[0], "cannot fetch the compose file of ELN 3.1.4") || !strings.Contains(p.Problems[0], "no network") {
			t.Errorf("problems = %q", p.Problems)
		}
		if _, err := TakeOverChemCLI(p); err == nil {
			t.Error("taken over without legacy's upstream compose file")
		}
		sameTree(t, before, coretest.SnapshotTree(t, dir))
	})
}

// Every chemCLI 0.2.x layout of chem_cli.yml converts: configuration 2.0
// (no latest_eln, first_port, patches; before 0.2.0's release no image, and
// a port only in the compose file), 2.1 and 2.2. A configuration that isn't
// 2.x is refused.
func TestTakeOverChemCLIConfigVariants(t *testing.T) {
	variants := map[string]string{
		"2.0 without image and port": "cli_state:\n    debug: false\n    quiet: false\n    selected: main\n    version: 0.2.0\n    version_checked_on: 2023-04-01T10:00:00Z\ninstances:\n    main:\n        accessaddress: https://eln.example.org\n        kind: production\n        name: main-6ea3802f\nversion: \"2.0\"\n",
		"2.1":                        "cli_state:\n    debug: false\n    first_port: 4000\n    latest_eln: 1.6.2\n    quiet: false\n    selected: main\n    version: 0.2.9\ninstances:\n    main:\n        accessaddress: https://eln.example.org\n        image: complat/chemotion:eln-4.0.2\n        kind: production\n        name: main-6ea3802f\n        port: 4100\nversion: \"2.1\"\n",
		"2.2":                        "cli_state:\n    debug: true\n    first_port: 4000\n    patches:\n        - fix-173-ketcher\n    quiet: false\n    selected: main\n    version: 0.2.20\ninstances:\n    main:\n        accessaddress: https://eln.example.org\n        image: complat/chemotion:eln-4.0.2\n        kind: production\n        name: main-6ea3802f\n        port: 4100\nversion: \"2.2\"\n",
	}
	for name, chemCLIConfig := range variants {
		t.Run(name, func(t *testing.T) {
			dir := takeoverFolder(t)
			stubChemCLIDocker(t)
			fixedTakeoverClock(t)
			for _, other := range []string{fixtureLegacy, fixtureProxied} {
				if err := os.RemoveAll(filepath.Join(dir, core.InstancesWord, other)); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(dir, core.ChemCLI02ConfigFilename), []byte(chemCLIConfig), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := takeOverFixture(t); err != nil {
				t.Fatal(err)
			}
			conf := core.NewSafeViper()
			conf.SetConfigFile(filepath.Join(dir, core.DefaultConfigFilepath))
			if err := conf.ReadInConfig(); err != nil {
				t.Fatal(err)
			}
			for key, want := range map[string]any{
				"instances.main.name":          fixtureMain,
				"instances.main.image":         "complat/chemotion:eln-4.0.2",
				"instances.main.port":          4100,
				"instances.main.accessaddress": "https://eln.example.org",
				"cli_state.selected":           "main",
			} {
				if got := conf.Get(key); !reflect.DeepEqual(got, want) {
					t.Errorf("%s = %#v; want %#v", key, got, want)
				}
			}
		})
	}
	t.Run("1.0 refused", func(t *testing.T) {
		dir := takeoverFolder(t)
		stubChemCLIDocker(t)
		if err := os.WriteFile(filepath.Join(dir, core.ChemCLI02ConfigFilename), []byte("version: \"1.0\"\ninstances: {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		p, err := PreviewChemCLITakeover()
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Problems) != 1 || !strings.Contains(p.Problems[0], `has version "1.0"`) {
			t.Errorf("problems = %q", p.Problems)
		}
	})
}

// An ELN version is looked up where chemCLI 0.2.33 read it, else at the
// release asset of the older chemCLI that installed it; others are unknown.
func TestChemCLIComposeURL(t *testing.T) {
	for version, want := range map[string]string{
		"4.0.2": "https://raw.githubusercontent.com/Chemotion/ChemOrc/5b60739c50ef2742b518615ac57ccec4bc7dc1cc/payload/docker-compose.yml",
		"1.7.0": "https://github.com/Chemotion/ChemCLI/releases/download/0.2.10/docker-compose.yml",
		"9.9.9": "",
	} {
		if got := chemCLIComposeURL(version); got != want {
			t.Errorf("%s: %q; want %q", version, got, want)
		}
	}
}

// classifyTexts sorts the texts of an upstream compose file, chemCLI's
// docker-compose.yml and docker-compose.cli.yml as planChemCLIInstance
// does, and returns compose.orc.yml and compose.override.yml.
func classifyTexts(t *testing.T, upstream, disk, cli string) (orc, admin string) {
	t.Helper()
	parse := func(s string) *yaml.Node {
		doc, err := parseYamlDoc([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return rootOf(doc)
	}
	part, adminNode := sortChemCLIFiles(parse(upstream), parse(disk), parse(cli), "")
	orcText, err := encodeYaml(part.orc)
	if err != nil {
		t.Fatal(err)
	}
	return string(orcText), string(adminFile(adminNode))
}

// sameMergedConfig checks that upstream, chemOrc's file and the admin's
// file merge to what chemCLI's two files merged to (with chemOrc's label).
func sameMergedConfig(t *testing.T, upstream, disk, cli, orc, admin string) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{"up.yml": upstream, "disk.yml": disk, "cli.yml": cli, "orc.yml": orc, "admin.yml": admin}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := func(name string) string { return filepath.Join(dir, name) }
	want := withChemOrcLabel(composeModel(t, at("disk.yml"), at("cli.yml")))
	if diffs := diffModels(want, composeModel(t, at("up.yml"), at("orc.yml"), at("admin.yml")), ""); len(diffs) > 0 {
		t.Errorf("the merged config changed:\n%s\nadmin's file:\n%s", strings.Join(diffs, "\n"), admin)
	}
}

// A keyed list written as a mapping in docker-compose.yml meets the hand
// part of docker-compose.cli.yml, a list: the two merge by key, whatever
// form each has, and nothing is lost; what chemCLI's part sets over the
// mapping is dropped from it.
func TestTakeoverMergesKeyedListsOfEitherForm(t *testing.T) {
	upstream := "services:\n  eln:\n    image: x\n"
	disk := "services:\n  eln:\n    image: x\n    labels:\n      traefik.enable: \"true\"\n      net.chemotion.cli.project: old\n      traefik.http.routers.a.rule: Host(`a`)\n    environment:\n      TZ: Europe/Berlin\n      A: \"1\"\n"
	cli := "services:\n  eln:\n    labels:\n      - net.chemotion.cli.project=n\n      - extra=1\n    environment:\n      - FOO=bar\n      - A=2\n"
	orc, admin := classifyTexts(t, upstream, disk, cli)
	want := strings.TrimSuffix(core.AdminComposeContent, "services: {}\n") +
		"# The takeover from chemCLI 0.2 put here what was added to its compose files by hand.\n" + `services:
  eln:
    labels:
      - traefik.enable=true
      - traefik.http.routers.a.rule=Host(` + "`a`" + `)
      - extra=1
    environment:
      - TZ=Europe/Berlin
      - A=2
      - FOO=bar
`
	if admin != want {
		t.Errorf("admin's file:\n%s\nwant:\n%s", admin, want)
	}
	sameMergedConfig(t, upstream, disk, cli, orc, admin)
}

// A variable with no value in an environment mapping (`PROXY:`) takes its
// value from the shell; written as a list it stays a bare `PROXY`, not
// `PROXY=` (an empty value). A label with no value is empty either way
// (Compose), and is written bare too.
func TestTakeoverKeepsNullValuesInKeyedLists(t *testing.T) {
	upstream := "services:\n  eln:\n    environment:\n      - A=1\n"
	disk := "services:\n  eln:\n    environment:\n      A: \"1\"\n      PROXY:\n      EMPTY: \"\"\n    labels:\n      marker:\n"
	cli := "services:\n  eln:\n    labels:\n      - net.chemotion.cli.project=n\n"
	orc, admin := classifyTexts(t, upstream, disk, cli)
	want := strings.TrimSuffix(core.AdminComposeContent, "services: {}\n") +
		"# The takeover from chemCLI 0.2 put here what was added to its compose files by hand.\n" + `services:
  eln:
    environment:
      - PROXY
      - EMPTY=
    labels:
      - marker
`
	if admin != want {
		t.Errorf("admin's file:\n%s\nwant:\n%s", admin, want)
	}
	sameMergedConfig(t, upstream, disk, cli, orc, admin)
	// the model tells the two apart, as Compose does
	env := plainModel(rootOf(mustParse(t, "environment:\n  PROXY:\n  EMPTY: \"\"\n")).Content[1], []string{"environment"})
	if !reflect.DeepEqual(env, map[string]any{"PROXY": nil, "EMPTY": ""}) {
		t.Errorf("environment model = %#v", env)
	}
}

func mustParse(t *testing.T, s string) *yaml.Node {
	t.Helper()
	doc, err := parseYamlDoc([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// A top-level !override in the admin's file would wipe the network the
// Traefik proxy adds in compose.orc.yml: when the plain keys give the
// same (every network upstream brings is there), the tag goes; otherwise it
// stays and the preview says so.
func TestTakeoverUntagsTopLevelOverride(t *testing.T) {
	upstream := "services:\n  eln:\n    image: x\nnetworks:\n  chemotion:\n"
	header := strings.TrimSuffix(core.AdminComposeContent, "services: {}\n") +
		"# The takeover from chemCLI 0.2 put here what was added to its compose files by hand.\n"
	t.Run("covered", func(t *testing.T) {
		cli := "networks: !override\n  chemotion:\n  proxy6:\n    external: true\n"
		orc, admin := classifyTexts(t, upstream, upstream, cli)
		if want := header + "networks:\n  chemotion:\n  proxy6:\n    external: true\n"; admin != want {
			t.Errorf("admin's file:\n%s\nwant:\n%s", admin, want)
		}
		sameMergedConfig(t, upstream, upstream, cli, orc, admin)
		if shadows := adminShadows(rootOf(mustParse(t, admin))); len(shadows) != 0 {
			t.Errorf("shadows = %q", shadows)
		}
		// an entry upstream sets that the tagged one empties is not covered
		base, over := mustParse(t, "chemotion:\n  driver: x\n"), mustParse(t, "chemotion:\nproxy6:\n")
		if coversSection(rootOf(over), rootOf(base)) {
			t.Error("coversSection")
		}
	})
	for name, cli := range map[string]string{
		"drops one": "networks: !override\n  proxy6:\n    external: true\n",
		"reset":     "volumes: !reset null\nnetworks: !reset null\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, admin := classifyTexts(t, upstream+"volumes:\n  data:\n", upstream+"volumes:\n  data:\n", cli)
			if admin != header+cli {
				t.Errorf("admin's file:\n%s\nwant:\n%s", admin, header+cli)
			}
			shadows := adminShadows(rootOf(mustParse(t, admin)))
			for _, section := range []string{"volumes", "networks"} {
				if strings.Contains(cli, section+": !") && !slicesContainsPrefix(shadows, section+" (!") {
					t.Errorf("%s not in the shadows: %q", section, shadows)
				}
			}
		})
	}
}

func slicesContainsPrefix(list []string, prefix string) bool {
	for _, s := range list {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

// servedUpstream serves the upstream compose files of the fixture, but
// with content for the files named in changed (by their file name there).
func servedUpstream(t *testing.T, changed map[string]string) {
	t.Helper()
	dir := t.TempDir()
	entries, err := os.ReadDir(takeoverUpstream)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(takeoverUpstream, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if c, ok := changed[entry.Name()]; ok {
			content = []byte(c)
		}
		if err := os.WriteFile(filepath.Join(dir, entry.Name()), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	coretest.StubChemCLIUpstream(t, dir)
}

// A downloaded upstream file is checked: it must be YAML with a services
// mapping, and a commit-pinned one whose SHA-256 chemOrc knows must have
// it. Else the embedded copy is used where there is one, and otherwise the
// takeover can't go on. An ELN version no chemCLI 0.2 installed points to
// the upgrade with chemCLI 0.2.33.
func TestChemCLIUpstreamChecked(t *testing.T) {
	commit := func(version string) string { return core.ChemCLIComposeCommits[version] + ".yml" }
	for name, content := range map[string]string{
		"not yaml":    "<html>rate limited</html>\n",
		"no services": "volumes:\n  data:\n",
		"other sha":   "services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n",
	} {
		t.Run(name, func(t *testing.T) {
			takeoverFolder(t)
			servedUpstream(t, map[string]string{commit("4.0.2"): content})
			got, source, err := fetchChemCLIUpstream("4.0.2")
			if err != nil || source != UpstreamEmbedded {
				t.Fatalf("source %q, err %v", source, err)
			}
			if sum := sha256.Sum256(got); hex.EncodeToString(sum[:]) != core.ChemCLIEmbeddedCompose["4.0.2"].SHA256 {
				t.Error("not the embedded copy")
			}
		})
	}
	t.Run("no embedded copy", func(t *testing.T) {
		takeoverFolder(t)
		servedUpstream(t, map[string]string{commit("3.1.4"): "<html>rate limited</html>\n"})
		if _, _, err := fetchChemCLIUpstream("3.1.4"); err == nil || !strings.Contains(err.Error(), "not a compose file") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("unknown version", func(t *testing.T) {
		_, _, err := fetchChemCLIUpstream("unknown")
		if err == nil || !strings.Contains(err.Error(), "ELN "+core.ChemCLIRecommendedELN+" with chemCLI "+core.ChemCLIRecommendedVersion) {
			t.Errorf("err = %v", err)
		}
	})
}
