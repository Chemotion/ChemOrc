package compose

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// clashInstance registers givenName (internal givenName-1) with the given
// compose files.
func clashInstance(t *testing.T, givenName string, files map[string]string) {
	t.Helper()
	internal := givenName + "-1"
	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "name"), internal)
	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "accessAddress"), "http://localhost")
	dir := core.WorkDir.Join(core.InstancesWord, internal).String()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

const clashUpstream = "services:\n  eln:\n    image: eln:4.0.2\n    ports:\n      - \"4000:4000\"\n  db:\n    image: db\nvolumes:\n  chemotion_db:\n    name: chemotion_db\n"

func clashOrc(internal, port string) string {
	return "name: " + internal + "\nservices:\n  eln:\n    ports: !override\n      - \"127.0.0.1:" + port + ":4000\"\nvolumes:\n  chemotion_db:\n    name: " + internal + "_chemotion_db\n"
}

// The merged files of two instances are compared: each clash is named with
// its file and line and a fix; what the merge drops (an !override port list,
// a later name, an external network, another address) doesn't clash.
func TestInstanceClashes(t *testing.T) {
	coretest.CoreTestFixture(t)
	clashInstance(t, "main", map[string]string{
		core.ComposeFilename:    strings.Replace(clashUpstream, "4000:4000", "4001:4000", 1),
		core.OrcComposeFilename: clashOrc("main-1", "4001"),
		core.AdminComposeFilename: "services:\n  eln:\n    container_name: chemotion\n    ports:\n      - \"8080:4000\"\n      - \"127.0.0.2:9000:9000\"\n" +
			"    labels:\n      - traefik.http.routers.main.rule=Host(`ELN.example.org`)\n" +
			"networks:\n  lab:\n    name: lab-net\n    external: true\n  own:\n    name: main-net\n",
	})
	// the copy: same container_name, host port, Host rule and network name;
	// its other port is on another address; its upstream port was replaced
	clashInstance(t, "copy", map[string]string{
		core.ComposeFilename:    strings.Replace(clashUpstream, "4000:4000", "4002:4000", 1),
		core.OrcComposeFilename: clashOrc("copy-1", "4002"),
		core.AdminComposeFilename: "services:\n  eln:\n    container_name: chemotion\n    ports:\n      - \"0.0.0.0:8080:4000\"\n      - \"127.0.0.3:9000:9000\"\n" +
			"    labels:\n      traefik.http.routers.copy.rule: Host(`eln.example.org`)\n" +
			"networks:\n  lab:\n    name: lab-net\n    external: true\n  own:\n    name: main-net\n",
	})

	clashes, err := InstanceClashes("copy")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Clash{}
	for _, c := range clashes {
		got[c.Kind] = c
		if c.Other != "main" || c.File != core.AdminComposeFilename || c.Line == 0 || c.OtherLine == 0 || c.Fix == "" {
			t.Errorf("clash without its facts: %+v", c)
		}
		if c.Refuses() {
			t.Errorf("only a shared volume refuses: %+v", c)
		}
	}
	for kind, value := range map[string]string{TiedContainerName: "chemotion", TiedHostPort: "0.0.0.0:8080/tcp", ClashTraefikHost: "eln.example.org", TiedNetworkName: "main-net"} {
		if got[kind].Value != value {
			t.Errorf("%s clash = %+v, want %s", kind, got[kind], value)
		}
	}
	if c := got[TiedContainerName]; c.Line != 3 || c.OtherLine != 3 {
		t.Errorf("container_name clash at lines %d/%d, want 3/3", c.Line, c.OtherLine)
	}
	if len(clashes) != 4 {
		t.Errorf("%d clashes, want 4: %+v", len(clashes), clashes)
	}
}

// A named volume two instances share refuses the start; the other clashes
// are warnings, one line each with the facts.
func TestCheckClashesRefusesASharedVolume(t *testing.T) {
	coretest.CoreTestFixture(t)
	buf, notified := coretest.CaptureLog(t)
	clashInstance(t, "main", map[string]string{
		core.ComposeFilename:      clashUpstream,
		core.OrcComposeFilename:   clashOrc("main-1", "4000"),
		core.AdminComposeFilename: "volumes:\n  chemotion_db:\n    name: lab-db\n",
	})
	clashInstance(t, "copy", map[string]string{
		core.ComposeFilename:    strings.Replace(clashUpstream, "4000:4000", "4002:4000", 1),
		core.OrcComposeFilename: clashOrc("copy-1", "4002"),
	})
	if err := CheckClashes("copy"); err != nil {
		t.Fatalf("no clash: %v", err)
	}
	if len(*notified) != 0 {
		t.Errorf("a clean check said %v", *notified)
	}

	// the copy names the same volume, last file wins
	_ = os.WriteFile(core.WorkDir.Join(core.InstancesWord, "copy-1", core.AdminComposeFilename).String(), []byte("services:\n  eln:\n    container_name: x\nvolumes:\n  chemotion_db:\n    name: lab-db\n"), 0600)
	err := CheckClashes("copy")
	if !errors.Is(err, ErrSharedVolume) || !strings.Contains(err.Error(), "lab-db") || !strings.Contains(err.Error(), "main") {
		t.Fatalf("CheckClashes = %v, want the refusal naming the volume and the other instance", err)
	}
	lines := 0
	for _, line := range coretest.LogLines(t, buf) {
		if line["decision"] == "clash" {
			lines++
			if line["level"] != "warn" || line["file"] != core.AdminComposeFilename || line["line"] == nil || line["other_instance"] != "main" || line["refused"] != true || line["fix"] == nil {
				t.Errorf("clash line: %v", line)
			}
		}
	}
	if lines != 1 || len(*notified) == 0 {
		t.Errorf("%d clash lines, notified %v; want one, shown", lines, *notified)
	}
}

// A restore's new instance takes the port and address of the one it
// replaces, which is retired and stays off: no warning about those. A
// shared volume is still refused.
func TestCheckClashesLeavesOutTheInstanceReplaced(t *testing.T) {
	coretest.CoreTestFixture(t)
	buf, notified := coretest.CaptureLog(t)
	clashInstance(t, "retired-main-2026-12-07", map[string]string{
		core.ComposeFilename:    clashUpstream,
		core.OrcComposeFilename: clashOrc("main-1", "4000"),
	})
	clashInstance(t, "main", map[string]string{
		core.ComposeFilename:    clashUpstream,
		core.OrcComposeFilename: clashOrc("main-2", "4000"),
	})
	core.SetRetired("retired-main-2026-12-07", &core.Retired{Since: "2026-12-07", ReplacedBy: "main"})
	if err := CheckClashes("main"); err != nil {
		t.Fatal(err)
	}
	for _, line := range coretest.LogLines(t, buf) {
		if line["decision"] == "clash" && line["level"] != "debug" {
			t.Errorf("clash with the instance replaced: %v", line)
		}
	}
	for _, shown := range *notified {
		if !strings.HasPrefix(shown, "debug|") {
			t.Errorf("shown: %v", shown)
		}
	}

	// another instance's port is still a clash
	core.SetRetired("retired-main-2026-12-07", &core.Retired{Since: "2026-12-07", ReplacedBy: "other"})
	_ = CheckClashes("main")
	clashes := 0
	for _, line := range coretest.LogLines(t, buf) {
		if line["decision"] == "clash" && line["level"] == "warn" {
			clashes++
		}
	}
	if clashes == 0 {
		t.Error("a retired instance replaced by another one: no clash reported")
	}

	// and a shared volume is refused even with the one replaced
	core.SetRetired("retired-main-2026-12-07", &core.Retired{Since: "2026-12-07", ReplacedBy: "main"})
	for _, internal := range []string{"retired-main-2026-12-07-1", "main-1"} {
		_ = os.WriteFile(core.WorkDir.Join(core.InstancesWord, internal, core.AdminComposeFilename).String(), []byte("volumes:\n  chemotion_db:\n    name: lab-db\n"), 0600)
	}
	if err := CheckClashes("main"); !errors.Is(err, ErrSharedVolume) {
		t.Errorf("CheckClashes = %v, want the shared volume refused", err)
	}
}

// A service an admin file resets claims nothing.
func TestInstanceClashesFollowTheMerge(t *testing.T) {
	coretest.CoreTestFixture(t)
	clashInstance(t, "a", map[string]string{
		core.ComposeFilename: "services:\n  extra:\n    container_name: shared\n    ports:\n      - \"7000:7000\"\n",
	})
	clashInstance(t, "b", map[string]string{
		core.ComposeFilename:      "services:\n  extra:\n    container_name: shared\n    ports:\n      - \"7000:7000\"\n",
		core.AdminComposeFilename: "services:\n  extra: !reset null\n",
	})
	if clashes, err := InstanceClashes("b"); err != nil || len(clashes) != 0 {
		t.Errorf("a reset service clashed: %+v, %v", clashes, err)
	}
	_ = os.WriteFile(core.WorkDir.Join(core.InstancesWord, "b-1", core.AdminComposeFilename).String(), []byte("services:\n  extra:\n    ports: !override\n      - \"7001:7000\"\n    container_name: own\n"), 0600)
	if clashes, err := InstanceClashes("b"); err != nil || len(clashes) != 0 {
		t.Errorf("an !override port list and a later container_name clashed: %+v, %v", clashes, err)
	}
}
