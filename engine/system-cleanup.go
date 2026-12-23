package engine

import (
	"errors"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	// the companions' packages set their registry hooks (core.Companions)
	_ "github.com/Chemotion/chemOrc/engine/dozzle"
	_ "github.com/Chemotion/chemOrc/engine/glances"
	_ "github.com/Chemotion/chemOrc/engine/goaccess"
	_ "github.com/Chemotion/chemOrc/engine/proxy"
)

// StaleResource represents a Docker resource (container, volume, or network) that is no longer in use
type StaleResource struct {
	Type     string // "container", "volume", or "network"
	ID       string // Docker ID or Name used for deletion
	Name     string // Human readable name
	Instance string // The instance name it belonged to, or the companion's component (core.ComponentLabel's value, e.g. "dozzle")
	LabelKey string // "net.chemotion.orc.project", "net.chemotion.cli.project", or core.ComponentLabel
	// Installation is the id its InstallationLabel names, "" without one.
	Installation string
}

// core.ComponentLabel identifies the containers of chemOrc's own
// companions - distinct from net.chemotion.orc.project, whose value is an
// instance name. Its value is a fixed component name, so "does an instance
// with this name exist" doesn't apply; staleness is judged by the
// companion that claims the value (staleComponentContainer).

// AnyInstanceRunning reports whether at least one container of a chemOrc
// instance runs. Stale-resource suggestions made unasked are only worth
// making then: with nothing up, what looks unused may just be switched off.
// An unanswered question counts as "no".
func AnyInstanceRunning() bool {
	out, err := core.ExecCommand(nil, core.Virtualizer, "ps", "--filter", "label=net.chemotion.orc.project", "--format", "{{.Names}}")
	if err != nil {
		core.LogDebugErr(err, "Could not tell whether an instance runs")
		return false
	}
	return strings.TrimSpace(string(out)) != ""
}

// ListStaleResources returns the containers, volumes and networks that are
// stale and this installation's, which cleanup removes (see
// ListCleanupResources).
func ListStaleResources() ([]StaleResource, error) {
	stale, _, err := ListCleanupResources()
	return stale, err
}

// cleanupLabels are the labels whose value is the instance of a resource.
var cleanupLabels = []string{"net.chemotion.orc.project", "net.chemotion.cli.project"}

// The listings only look, so they run in a dry run too.
func init() {
	for _, label := range cleanupLabels {
		for _, list := range [][]string{{"ps", "-a"}, {"volume", "ls"}, {"network", "ls"}} {
			core.DryRunQueries = append(core.DryRunQueries, append(append([]string{}, list...), "--filter", "label="+label))
		}
	}
	core.DryRunQueries = append(core.DryRunQueries, []string{"ps", "-a", "--filter", "label=" + core.ComponentLabel})
}

// ListCleanupResources sorts the resources with chemOrc's or chemCLI's
// labels that look stale: of an instance chem_orc.yml no longer has, or a
// component that is no longer configured. Those whose InstallationLabel
// names this installation's id, or one of its previous ids, are stale and
// removable; the others (another installation's on the same host, or made
// before resources carried the label) are foreign: listed, never removed
// (GitHub #45). A listing Docker refuses is an error: the resources the
// other listings found are still returned.
func ListCleanupResources() (stale, foreign []StaleResource, err error) {
	activeInternalNames := make(map[string]bool)
	for _, inst := range core.AllInstances() {
		if name := core.GetInternalName(inst); name != "" {
			activeInternalNames[name] = true
		}
	}
	ours := map[string]bool{}
	for _, id := range core.InstallationIDs() {
		ours[id] = true
	}

	var candidates []StaleResource
	var failed []error
	labels := cleanupLabels
	for _, kind := range []struct {
		typ      string
		list     []string
		id, name string
	}{
		{"container", []string{"ps", "-a"}, ".ID", ".Names"},
		{"volume", []string{"volume", "ls"}, ".Name", ".Name"},
		{"network", []string{"network", "ls"}, ".ID", ".Name"},
	} {
		for _, label := range labels {
			args := append(append([]string{}, kind.list...), "--filter", "label="+label, "--format", cleanupFormat(kind.id, kind.name, label))
			output, err := core.ExecCommand(nil, core.Virtualizer, args...)
			if err != nil {
				failed = append(failed, core.ToError("cannot list the %ss: %w", kind.typ, err))
				continue
			}
			for _, r := range parseCleanupLines(output) {
				if !activeInternalNames[r.label] {
					candidates = append(candidates, StaleResource{Type: kind.typ, ID: r.id, Name: r.name, Instance: r.label, LabelKey: label, Installation: r.installation})
				}
			}
		}
	}
	components, err := listStaleComponentContainers()
	if err != nil {
		failed = append(failed, core.ToError("cannot list the containers: %w", err))
	}
	candidates = append(candidates, components...)

	for _, r := range candidates {
		if ours[r.Installation] {
			stale = append(stale, r)
		} else {
			foreign = append(foreign, r)
		}
	}
	if err := errors.Join(failed...); err != nil {
		core.LogDebugErr(err, "Could not list all stale resources")
		return stale, foreign, err
	}
	return stale, foreign, nil
}

// listStaleComponentContainers finds containers carrying
// core.ComponentLabel whose companion is no longer configured, or that
// its StaleContainer hook calls leftovers. Only containers are checked: the component-labeled
// non-container resources today are the instances' networks with the proxy
// (named from ProxyProjectName), created by ConfigureProxy (proxy.go), and they are deliberately left alone here -
// `docker network rm` already refuses to remove a network still attached to
// a container, so there's no safety benefit to duplicating that check, and a
// dangling empty network is harmless.
//
// This is intentionally conservative: whenever staleness can't be determined
// with confidence (proxy compose file present but unrecognized, a component
// value no companion claims, etc.) a container is left alone rather than risking
// removal of something that's actually still part of the active setup.
func listStaleComponentContainers() ([]StaleResource, error) {
	output, err := core.ExecCommand(nil, core.Virtualizer, "ps", "-a",
		"--filter", "label="+core.ComponentLabel,
		"--format", cleanupFormat(".ID", ".Names", core.ComponentLabel))
	if err != nil {
		return nil, err
	}
	var stale []StaleResource
	for _, r := range parseCleanupLines(output) {
		if !staleComponentContainer(r.name, r.label) {
			continue
		}
		stale = append(stale, StaleResource{
			Type:         "container",
			ID:           r.id,
			Name:         r.name,
			Instance:     r.label,
			LabelKey:     core.ComponentLabel,
			Installation: r.installation,
		})
	}
	return stale, nil
}

// staleComponentContainer judges a container by its companion (the
// registry, core.Companions): the companion's own StaleContainer hook
// (the proxy's knows its types, certbot), else whether the
// companion is still configured. A ComponentLabel value no companion
// claims is left alone.
func staleComponentContainer(name, component string) bool {
	c := core.CompanionOfComponent(component)
	switch {
	case c == nil:
		return false
	case c.StaleContainer != nil:
		return c.StaleContainer(name, component)
	default:
		return !c.IsConfigured()
	}
}

// cleanupLine is one resource as cleanupFormat prints it.
type cleanupLine struct{ id, name, label, installation string }

// cleanupFormat prints a resource's id and name (the template fields of its
// list command), the value of label and its installation id,
// tab-separated (an absent label prints as "").
func cleanupFormat(id, name, label string) string {
	return core.ToSprintf(`{{%s}}\t{{%s}}\t{{.Label %q}}\t{{.Label %q}}`, id, name, label, core.InstallationLabel)
}

// parseCleanupLines reads cleanupFormat's output.
func parseCleanupLines(output []byte) (lines []cleanupLine) {
	for line := range strings.SplitSeq(string(output), "\n") {
		parts := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(parts) != 4 || parts[0] == "" || parts[2] == "" {
			continue
		}
		lines = append(lines, cleanupLine{id: parts[0], name: parts[1], label: parts[2], installation: parts[3]})
	}
	return lines
}

// RemoveStaleResources removes a list of stale resources. removed counts
// those that are gone; err names the others.
func RemoveStaleResources(resources []StaleResource) (removed int, err error) {
	done := core.ActionStart("cleanup", "")
	defer func() { done(err, recover()) }()
	defer core.ProgressCount("Removing", len(resources)+1, len(resources), "")
	var failed []error
	for i, r := range resources {
		var args []string
		switch r.Type {
		case "container":
			args = []string{"rm", "-f", r.ID}
		case "volume":
			args = []string{"volume", "rm", "-f", r.ID}
		case "network":
			args = []string{"network", "rm", r.ID}
		}
		if len(args) > 0 {
			core.ProgressCount("Removing stale "+r.Type, i+1, len(resources), r.Name)
			if _, err := core.ExecCommand(nil, core.Virtualizer, args...); err != nil {
				core.LogWarn(err, "Failed to remove stale %s %s", r.Type, r.Name)
				failed = append(failed, core.ToError("the %s %s: %w", r.Type, r.Name, err))
				continue
			}
			removed++
		}
	}
	return removed, errors.Join(failed...)
}
