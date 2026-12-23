package compose

import (
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"go.yaml.in/yaml/v3"
)

var updateGolden = flag.Bool("update-golden", false, "write the golden compose.orc.yml files of testdata/ anew")

// networksInstance sets up the instance "net" (folder net-1) with
// payload/compose.yml, its secrets fixed, Docker's volume look-up stubbed
// and, when route is set, routed by chemOrc's proxy. It returns the folder.
func networksInstance(t *testing.T, mode string, route *core.ProxyRoute) string {
	t.Helper()
	coretest.CoreTestFixture(t)
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		if len(args) > 1 && args[0] == "volume" && args[1] == "inspect" {
			return []byte("Error: No such volume"), errors.New("exit status 1")
		}
		t.Fatalf("unexpected docker call: %v", args)
		return nil, nil
	}
	origRoute := core.ProxyRouteFor
	t.Cleanup(func() { core.ProxyRouteFor = origRoute })
	core.ProxyRouteFor = func(string) (*core.ProxyRoute, error) { return route, nil }

	core.Conf.Set(core.JoinKey(core.InstancesWord, "net", "name"), "net-1")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "net", "accessAddress"), "http://localhost:4000")
	if mode != "" {
		core.SetInstanceNetworks("net", mode)
	}
	dir := core.WorkPath(core.InstancesWord, "net-1")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	payload, err := os.ReadFile("../../payload/compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), payload); err != nil {
		t.Fatal(err)
	}
	return dir
}

// writeNetworksOrc generates compose.orc.yml of "net" and returns it.
func writeNetworksOrc(t *testing.T, dir string) []byte {
	t.Helper()
	details := map[string]string{"name": "net-1", "accessAddress": "http://localhost:4000",
		"secret_key_base": "skb", "otp_secret_key": "otp", "converter_secret": "conv"}
	if err := WriteOverrideCompose("net", details); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(core.JoinPath(dir, core.OrcComposeFilename))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func checkGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run `go test ./engine/compose -update-golden` once to write it, then review it)", err)
	}
	if string(got) != string(want) {
		t.Errorf("compose.orc.yml differs from %s (review, then -update-golden):\n--- got\n%s\n--- want\n%s", path, got, want)
	}
}

var testRoute = &core.ProxyRoute{Labels: []string{"traefik.enable=true"}, NetworkName: "chemorc-proxy-net-1", Alias: "net-1-eln"}

// compose.orc.yml of payload/compose.yml, both modes, with and without the
// proxy: the golden files in testdata/.
func TestOrcNetworksGolden(t *testing.T) {
	for _, tc := range []struct {
		golden string
		mode   string
		route  *core.ProxyRoute
	}{
		{"orc-shared.yml", "", nil},
		{"orc-per-link.yml", core.NetworksPerLink, nil},
		{"orc-per-link-proxied.yml", core.NetworksPerLink, testRoute},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			dir := networksInstance(t, tc.mode, tc.route)
			checkGolden(t, tc.golden, writeNetworksOrc(t, dir))
		})
	}
}

// serviceNetworks reads, per service of compose.orc.yml, the networks it
// joins, and the declared networks with whether they are internal.
func serviceNetworks(t *testing.T, orc []byte) (joins map[string][]string, declared map[string]bool, root *yaml.Node) {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal(orc, &doc); err != nil {
		t.Fatal(err)
	}
	root = doc.Content[0]
	joins = map[string][]string{}
	services := core.FindMapValue(root, "services")
	for i := 0; i+1 < len(services.Content); i += 2 {
		name, svc := services.Content[i].Value, services.Content[i+1]
		nets := core.FindMapValue(svc, "networks")
		if nets == nil || nets.Kind != yaml.MappingNode {
			continue
		}
		if nets.Tag != "!override" {
			t.Errorf("%s: networks not tagged !override (Compose would add compose.yml's network)", name)
		}
		for j := 0; j < len(nets.Content); j += 2 {
			joins[name] = append(joins[name], nets.Content[j].Value)
		}
	}
	declared = map[string]bool{}
	networks := core.FindMapValue(root, "networks")
	for i := 0; i+1 < len(networks.Content); i += 2 {
		internal := core.FindMapValue(networks.Content[i+1], "internal")
		declared[networks.Content[i].Value] = internal != nil && internal.Value == "true"
	}
	return joins, declared, root
}

// Per-link: every link of the table is declared (internal as the table
// says) and each service joins exactly the networks of its links, never
// compose.yml's shared one; dbupgrade has none; eln keeps the proxy's.
func TestPerLinkEveryLinkAndNoMore(t *testing.T) {
	dir := networksInstance(t, core.NetworksPerLink, testRoute)
	joins, declared, root := serviceNetworks(t, writeNetworksOrc(t, dir))
	want := map[string][]string{}
	for _, link := range core.ServiceLinks {
		internal, ok := declared[link.Key]
		if !ok {
			t.Errorf("the link %s is not declared", link.Key)
		} else if internal != link.Internal {
			t.Errorf("%s internal = %v, want %v", link.Key, internal, link.Internal)
		}
		for _, m := range core.LinkMembers(link) {
			want[m] = append(want[m], link.Key)
		}
	}
	want[core.PrimaryService] = append([]string{core.ProxyNetworkKey}, want[core.PrimaryService]...)
	for service, nets := range want {
		if !slices.Equal(joins[service], nets) {
			t.Errorf("%s joins %v, want %v", service, joins[service], nets)
		}
	}
	for service, nets := range joins {
		if _, ok := want[service]; !ok {
			t.Errorf("%s joins %v, but is in no link", service, nets)
		}
		if slices.Contains(nets, "chemotion") {
			t.Errorf("%s still joins the shared network", service)
		}
	}
	upgrade := core.FindMapValue(core.FindMapValue(root, "services"), core.ServiceDBUpgrade)
	if mode := core.FindMapValue(upgrade, "network_mode"); mode == nil || mode.Value != "none" {
		t.Errorf("dbupgrade network_mode = %v, want none", mode)
	}
	if nets := core.FindMapValue(upgrade, "networks"); nets == nil || nets.Tag != "!reset" {
		t.Errorf("dbupgrade networks not reset: %v", nets)
	}
	aliases := core.FindMapValue(core.FindMapValue(core.FindMapValue(core.FindMapValue(core.FindMapValue(root, "services"), "eln"), "networks"), core.ProxyNetworkKey), "aliases")
	if aliases == nil || len(aliases.Content) != 1 || aliases.Content[0].Value != testRoute.Alias {
		t.Errorf("eln lost its alias on the proxy's network: %v", aliases)
	}
}

// A disabled service drops out of its links: spectra off (msconvert with
// it) removes their two links; no one joins them.
func TestPerLinkDisabledServiceDropsOut(t *testing.T) {
	dir := networksInstance(t, core.NetworksPerLink, nil)
	core.SetServiceModel("net", "spectra", core.ServiceModel{Enabled: false})
	core.SetServiceModel("net", "msconvert", core.ServiceModel{Enabled: false})
	core.SetServiceModel("net", "pdftext", core.ServiceModel{Enabled: false})
	joins, declared, _ := serviceNetworks(t, writeNetworksOrc(t, dir))
	for _, gone := range []string{"link-eln-worker-spectra", "link-spectra-msconvert", "link-eln-worker-pdftext"} {
		if _, ok := declared[gone]; ok {
			t.Errorf("%s is declared though its service is off", gone)
		}
		for service, nets := range joins {
			if slices.Contains(nets, gone) {
				t.Errorf("%s joins %s", service, gone)
			}
		}
	}
	for _, off := range []string{"spectra", "msconvert", "pdftext"} {
		if _, ok := joins[off]; ok {
			t.Errorf("%s is off but joins %v", off, joins[off])
		}
	}
	if !slices.Contains(joins["eln"], "link-eln-worker-db") {
		t.Errorf("eln lost its other links: %v", joins["eln"])
	}
}

// The switch round-trips: shared → per-link → shared gives back the very
// file shared mode wrote, and per-link again the same per-link file.
func TestNetworksSwitchRoundTrips(t *testing.T) {
	dir := networksInstance(t, "", testRoute)
	// the second write is the steady state: the first one orders eln's keys
	// differently (ports go last from then on)
	writeNetworksOrc(t, dir)
	shared := writeNetworksOrc(t, dir)
	core.SetInstanceNetworks("net", core.NetworksPerLink)
	perLink := writeNetworksOrc(t, dir)
	if string(perLink) == string(shared) {
		t.Fatal("per-link wrote the shared file")
	}
	core.SetInstanceNetworks("net", core.NetworksShared)
	if again := writeNetworksOrc(t, dir); string(again) != string(shared) {
		t.Errorf("back to shared differs:\n%s\n--- first\n%s", again, shared)
	}
	core.SetInstanceNetworks("net", core.NetworksPerLink)
	if again := writeNetworksOrc(t, dir); string(again) != string(perLink) {
		t.Errorf("per-link again differs:\n%s\n--- first\n%s", again, perLink)
	}
}

// Each service's networks are a decision line.
func TestPerLinkDecisionLines(t *testing.T) {
	dir := networksInstance(t, core.NetworksPerLink, nil)
	buf, _ := coretest.CaptureLog(t)
	writeNetworksOrc(t, dir)
	var seen []string
	for _, line := range coretest.LogLines(t, buf) {
		if line["decision"] == "networks" {
			seen = append(seen, line["service"].(string))
			if line["choice"] != core.NetworksPerLink || line["networks"] == nil || line["reason"] == nil {
				t.Errorf("incomplete decision line: %v", line)
			}
		}
	}
	for _, s := range []string{"eln", "worker", "db", "spectra", "msconvert", "dbupgrade", "pdftext"} {
		if !slices.Contains(seen, s) {
			t.Errorf("no decision line for %s (%v)", s, seen)
		}
	}
}

// What the admin's compose.override.yml does to per-link networks: a tag
// on networks (top level or a service's) or a network_mode wipes or
// clashes with them (refused when switching on, warned at every write); a
// plain extra network of a service only adds to them (warned).
func TestAdminNetworkEntries(t *testing.T) {
	dir := t.TempDir()
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, core.AdminComposeFilename), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("services: {}\n")
	if clash, extra := adminNetworkEntries(dir); len(clash) != 0 || len(extra) != 0 {
		t.Errorf("empty file: %v %v", clash, extra)
	}
	write("networks: !override\n  mine: {}\nservices:\n  spectra:\n    networks: !reset null\n  converter:\n    network_mode: host\n  db:\n    networks:\n      - chemotion\n")
	clash, extra := adminNetworkEntries(dir)
	if len(clash) != 3 || !strings.Contains(strings.Join(clash, "|"), "spectra") || !strings.Contains(strings.Join(clash, "|"), "converter") {
		t.Errorf("clash = %v", clash)
	}
	if len(extra) != 1 || !strings.Contains(extra[0], "db") {
		t.Errorf("extra = %v", extra)
	}
}

// The admin's tagged networks are warned about at every per-link write.
func TestPerLinkWarnsAboutAdminNetworks(t *testing.T) {
	dir := networksInstance(t, core.NetworksPerLink, nil)
	writeNetworksOrc(t, dir)
	if err := os.WriteFile(core.JoinPath(dir, core.AdminComposeFilename), []byte("services:\n  db:\n    networks: !override [chemotion]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	buf, _ := coretest.CaptureLog(t)
	writeNetworksOrc(t, dir)
	if !strings.Contains(buf.String(), "services.db.networks") {
		t.Errorf("no warning: %s", buf.String())
	}
}

// networksConfigFile gives the test's Conf a file, so the switch can write it.
func networksConfigFile(t *testing.T) {
	t.Helper()
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatal(err)
	}
}

// The switch: writes the setting and compose.orc.yml, says whether it
// changed anything, refuses an unknown value and, for per-link, an admin
// file that tags networks.
func TestSetNetworks(t *testing.T) {
	dir := networksInstance(t, "", nil)
	networksConfigFile(t)
	if _, err := SetNetworks("net", "private"); err == nil {
		t.Error("an unknown value was taken")
	}
	changed, err := SetNetworks("net", core.NetworksPerLink)
	if err != nil || !changed {
		t.Fatalf("per-link: %v %v", changed, err)
	}
	if got := core.InstanceNetworks("net"); got != core.NetworksPerLink {
		t.Errorf("setting = %q", got)
	}
	_, declared, _ := serviceNetworks(t, mustRead(t, core.JoinPath(dir, core.OrcComposeFilename)))
	if _, ok := declared["link-eln-worker-db"]; !ok {
		t.Error("compose.orc.yml was not written for per-link")
	}
	if changed, err := SetNetworks("net", core.NetworksPerLink); err != nil || changed {
		t.Errorf("again: %v %v", changed, err)
	}
	if changed, err := SetNetworks("net", core.NetworksShared); err != nil || !changed {
		t.Errorf("shared: %v %v", changed, err)
	}
	if strings.Contains(string(mustRead(t, core.JoinPath(dir, core.OrcComposeFilename))), core.LinkNetworkPrefix) {
		t.Error("shared kept link networks")
	}

	if err := os.WriteFile(core.JoinPath(dir, core.AdminComposeFilename), []byte("services:\n  spectra:\n    networks: !override [chemotion]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := SetNetworks("net", core.NetworksPerLink); err == nil || !strings.Contains(err.Error(), "services.spectra.networks") {
		t.Errorf("tagged admin networks not refused: %v", err)
	}
	if got := core.InstanceNetworks("net"); got != core.NetworksShared {
		t.Errorf("a refused switch changed the setting: %q", got)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A snapshot's compose.orc.yml says which networks the instance had.
func TestNetworksFromOrc(t *testing.T) {
	for orc, want := range map[string]string{
		"services: {}\n":               core.NetworksShared,
		"networks:\n  chemotion: {}\n": core.NetworksShared,
		"networks:\n  chemotion: {}\n  link-eln-worker-db:\n    internal: true\n": core.NetworksPerLink,
		"networks:\n  egress-eln-worker: {}\n":                                    core.NetworksPerLink,
		"not: [yaml":                                                              core.NetworksShared,
	} {
		if got := NetworksFromOrc([]byte(orc)); got != want {
			t.Errorf("%q: %q, want %q", orc, got, want)
		}
	}
}

// fakeNetworkLs answers `docker network ls` as Docker does for the
// project's networks (name, compose key): in `network ls --format`, .Labels
// is one comma-joined string, so `index .Labels "…"` fails the template
// (that failure, logged at debug only, kept the first prune from removing
// anything live); `.Label "…"` gives one label's value.
func fakeNetworkLs(t *testing.T, args []string, project string, networks [][2]string) ([]byte, error) {
	t.Helper()
	if !slices.Contains(args, "label=com.docker.compose.project="+project) {
		t.Errorf("not filtered by project: %v", args)
	}
	format := args[slices.Index(args, "--format")+1]
	if strings.Contains(format, "index .Labels") {
		return []byte(`template: :1:12: executing "" at <index .Labels "com.docker.compose.network">: error calling index: cannot index slice/array with type string`), errors.New("exit status 1")
	}
	if format != networkLsFormat {
		t.Fatalf("unexpected format %q", format)
	}
	var out strings.Builder
	for _, n := range networks {
		out.WriteString(n[0] + "|" + n[1] + "\n")
	}
	return []byte(out.String()), nil
}

// After a start, the networks of the project the files no longer use are
// removed: old links, and in per-link mode compose.yml's shared one and
// Compose's default network; one still in use stays (Docker refuses; a
// decision line). In shared mode the default network stays: the release's
// dbupgrade is on it, and once it has exited Docker would let it go — the
// next `up -d db` would then fail with "network … not found".
func TestPruneStaleNetworks(t *testing.T) {
	networksInstance(t, core.NetworksPerLink, nil)
	core.SetServiceModel("net", "pdftext", core.ServiceModel{Enabled: false})
	existing := [][2]string{{"net-1_chemotion", "chemotion"}, {"net-1_default", "default"}, {"net-1_link-eln-worker-db", "link-eln-worker-db"},
		{"net-1_link-eln-worker-pdftext", "link-eln-worker-pdftext"}, {"net-1_link-old", "link-old"}, {"net-1_mine", "mine"}}
	var removed []string
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		switch {
		case len(args) > 1 && args[0] == "network" && args[1] == "ls":
			return fakeNetworkLs(t, args, "net-1", existing)
		case len(args) > 1 && args[0] == "network" && args[1] == "rm":
			removed = append(removed, args[2])
			if args[2] == "net-1_link-old" {
				return []byte("error: network has active endpoints"), errors.New("exit status 1")
			}
			return nil, nil
		}
		return []byte("Error: No such volume"), errors.New("exit status 1")
	}
	PruneStaleNetworks("net")
	want := []string{"net-1_chemotion", "net-1_default", "net-1_link-eln-worker-pdftext", "net-1_link-old"}
	if !slices.Equal(removed, want) {
		t.Errorf("removed %v, want %v", removed, want)
	}

	core.SetInstanceNetworks("net", core.NetworksShared)
	removed = nil
	PruneStaleNetworks("net")
	want = []string{"net-1_link-eln-worker-db", "net-1_link-eln-worker-pdftext", "net-1_link-old"}
	if !slices.Equal(removed, want) {
		t.Errorf("shared: removed %v, want %v", removed, want)
	}
}

// Removing an instance removes every network of its project, those of the
// other mode too (compose down only knows the current files'); a network
// Docker refuses is named in a warning, the removal goes on.
func TestRemoveProjectNetworks(t *testing.T) {
	networksInstance(t, core.NetworksShared, nil)
	existing := [][2]string{{"net-1_chemotion", "chemotion"}, {"net-1_egress-eln-worker", "egress-eln-worker"}, {"net-1_link-eln-worker-db", "link-eln-worker-db"}}
	var removed []string
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		switch {
		case len(args) > 1 && args[0] == "network" && args[1] == "ls":
			return fakeNetworkLs(t, args, "net-1", existing)
		case len(args) > 1 && args[0] == "network" && args[1] == "rm":
			removed = append(removed, args[2])
			if args[2] == "net-1_chemotion" {
				return []byte("error: network has active endpoints"), errors.New("exit status 1")
			}
			return nil, nil
		}
		t.Fatalf("unexpected docker call: %v", args)
		return nil, nil
	}
	buf, _ := coretest.CaptureLog(t)
	RemoveProjectNetworks("net-1")
	want := []string{"net-1_chemotion", "net-1_egress-eln-worker", "net-1_link-eln-worker-db"}
	if !slices.Equal(removed, want) {
		t.Errorf("removed %v, want %v", removed, want)
	}
	if !strings.Contains(buf.String(), "net-1_chemotion") {
		t.Errorf("the refused network is not named: %s", buf.String())
	}
}

// A service built from eln's image (here a second job runner) joins every
// link network eln joins, but no external one (the proxy's); a service on another image
// that no link names stays out (same image, same networks).
func TestPerLinkELNImageServicesJoinElnsNetworks(t *testing.T) {
	dir := networksInstance(t, core.NetworksPerLink, testRoute)
	compose, err := os.ReadFile(core.JoinPath(dir, core.ComposeFilename))
	if err != nil {
		t.Fatal(err)
	}
	image := regexp.MustCompile(`(?m)^  eln:\n(?:    .*\n)*?    image: (\S+)`).FindSubmatch(compose)
	if image == nil {
		t.Fatal("no image of eln in payload/compose.yml")
	}
	extra := "\n  jobs2:\n    image: " + string(image[1]) + "\n  helper:\n    image: busybox:1.37\n  eln:\n"
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte(strings.Replace(string(compose), "\n  eln:\n", extra, 1))); err != nil {
		t.Fatal(err)
	}
	joins, _, _ := serviceNetworks(t, writeNetworksOrc(t, dir))
	want := slices.DeleteFunc(slices.Clone(joins[core.PrimaryService]), func(n string) bool { return n == core.ProxyNetworkKey })
	if len(want) == 0 || !slices.Equal(joins["jobs2"], want) {
		t.Errorf("jobs2 joins %v, want eln's links %v", joins["jobs2"], want)
	}
	if !slices.Equal(joins[core.ServiceWorker], want) {
		t.Errorf("worker joins %v, want eln's links %v", joins[core.ServiceWorker], want)
	}
	if nets, ok := joins["helper"]; ok {
		t.Errorf("helper joins %v", nets)
	}
}

// When the setting can't be recorded, the instance stays as it was.
func TestSetNetworksRollsBackWhenTheConfigCannotBeWritten(t *testing.T) {
	dir := networksInstance(t, "", nil)
	networksConfigFile(t)
	orc := core.JoinPath(dir, core.OrcComposeFilename)
	beforeRaw, errBefore := os.ReadFile(orc)
	core.Conf.SetConfigFile(filepath.Join(core.WorkDir, "missing-folder", core.DefaultConfigFilepath))

	if _, err := SetNetworks("net", core.NetworksPerLink); err == nil {
		t.Fatal("expected the failed write to be an error")
	}
	if got := core.InstanceNetworks("net"); got == core.NetworksPerLink {
		t.Errorf("the setting stayed %q in memory", got)
	}
	afterRaw, errAfter := os.ReadFile(orc)
	if (errBefore == nil) != (errAfter == nil) || string(afterRaw) != string(beforeRaw) {
		t.Errorf("compose.orc.yml was left changed:\n%s", afterRaw)
	}
}

// A dry run changes no file and leaves the recorded setting as it was.
func TestSetNetworksDryRunRecordsNothing(t *testing.T) {
	dir := networksInstance(t, "", nil)
	networksConfigFile(t)
	was := core.InstanceNetworks("net")
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	defer core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false)
	if _, err := SetNetworks("net", core.NetworksPerLink); err != nil {
		t.Fatal(err)
	}
	if got := core.InstanceNetworks("net"); got != was {
		t.Errorf("a dry run recorded %q (was %q)", got, was)
	}
	if _, err := os.Stat(core.JoinPath(dir, core.OrcComposeFilename)); err == nil {
		t.Error("a dry run wrote compose.orc.yml")
	}
}
