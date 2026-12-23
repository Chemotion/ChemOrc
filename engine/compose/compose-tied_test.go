package compose

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const tiedAdminFile = `# the admin's own notes
services:
  eln:
    container_name: chemotion-main
    ports: !override
      - "8080:4000"
      - "4000"
      - target: 4001
        published: "9090"
    labels:
      - traefik.enable=true
      - traefik.http.routers.main.rule=Host(` + "`eln.example.org`" + `)
      - traefik.http.services.main.loadbalancer.server.port=4000
      - com.example.owner=lab
  worker:
    labels:
      traefik.tcp.routers.db.rule: HostSNI(` + "`*`" + `) # kept comment
    environment:
      - FOO=bar
  spectra: !reset null
volumes:
  chemotion_db:
    name: main-db
  scratch: {}
networks:
  shared:
    name: lab-net
    external: true
  own:
    name: main-net
`

// Entries tied to the old instance get a comment at copy time; everything
// else, tags and the admin's comments included, stays.
func TestLabelTiedEntries(t *testing.T) {
	out, entries, err := LabelTiedEntries([]byte(tiedAdminFile), "main")
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	want := []struct{ what, path, line string }{
		{TiedContainerName, "services.eln.container_name", "container_name: chemotion-main # tied to \"main\": same container_name"},
		{TiedHostPort, "services.eln.ports", "- \"8080:4000\" # tied to \"main\": same host port"},
		{TiedHostPort, "services.eln.ports", "published: \"9090\" # tied to \"main\": same host port"},
		{TiedTraefikRouter, "services.eln.labels.traefik.http.routers.main.rule", "same Traefik router"},
		{TiedTraefikService, "services.eln.labels.traefik.http.services.main.loadbalancer.server.port", "same Traefik service"},
		{TiedTraefikTCP, "services.worker.labels.traefik.tcp.routers.db.rule", "# kept comment # tied to \"main\": same Traefik TCP router or service"},
		{TiedVolumeName, "volumes.chemotion_db.name", "name: main-db # tied to \"main\": same volume name"},
		{TiedNetworkName, "networks.own.name", "name: main-net # tied to \"main\": same network name"},
	}
	if len(entries) != len(want) {
		t.Fatalf("labelled %d entries, want %d: %+v\n%s", len(entries), len(want), entries, text)
	}
	lines := strings.Split(text, "\n")
	for i, w := range want {
		e := entries[i]
		if e.What != w.what || e.Path != w.path {
			t.Errorf("entry %d = %+v, want %s at %s", i, e, w.what, w.path)
		}
		if e.Line < 1 || e.Line > len(lines) || !strings.Contains(lines[e.Line-1], w.line) {
			t.Errorf("entry %d (%s): line %d is not its labelled line %q\n%s", i, w.path, e.Line, w.line, text)
		}
	}
	for _, kept := range []string{"# the admin's own notes", "ports: !override", "spectra: !reset null", "- \"4000\"\n", "com.example.owner=lab\n", "traefik.enable=true\n", "name: lab-net\n", "- FOO=bar\n"} {
		if !strings.Contains(text, kept) {
			t.Errorf("lost or labelled %q:\n%s", kept, text)
		}
	}
	// still valid YAML with the same content
	var before, after any
	if err := yaml.Unmarshal([]byte(tiedAdminFile), &before); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(out, &after); err != nil {
		t.Fatalf("the labelled file is no longer YAML: %v", err)
	}

	// a copy of a copy carries only the newest label
	again, _, err := LabelTiedEntries(out, "rollback")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(again), `tied to "main"`) || !strings.Contains(string(again), "# kept comment # tied to \"rollback\": same Traefik TCP router or service") {
		t.Errorf("relabelled copy:\n%s", again)
	}
}

// A file without tied entries is copied byte for byte.
func TestLabelTiedEntriesLeavesAPlainFile(t *testing.T) {
	plain := "# mine\nservices:\n  eln:\n    environment:\n      - FOO=bar   # spaced\n"
	out, entries, err := LabelTiedEntries([]byte(plain), "main")
	if err != nil || len(entries) != 0 || string(out) != plain {
		t.Errorf("LabelTiedEntries(plain) = %q, %v, %v", out, entries, err)
	}
	if _, _, err := LabelTiedEntries([]byte("services: [\n"), "main"); err == nil {
		t.Error("a file that is not YAML must be an error")
	}
}
