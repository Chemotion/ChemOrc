package core

import (
	"os"
	"slices"
)

// Companions are chemOrc's own services next to the
// instances: the reverse proxy and the web tools today, the ELN's v5
// services later. Each lives in its own folder of the work folder,
// with one compose file, and labels its containers with ComponentLabel.
// Everything that has to know them (the log names of their operations, the
// dashboard's stream target, uninstall, cleanup, the image record, the
// support bundle, the history, the plug-in menu, the reserved instance
// names) reads this registry: adding a companion is an entry here and a
// package that sets its hooks, nothing else.
//
// The registry knows no more than that. Proxy routes for a companion, a
// companion joining an instance's network and backing up a companion's
// database come with the first companion that needs them.

// ComponentLabel marks the containers (and networks) of chemOrc's own
// companions; its value is the companion's Component, or one of its
// SubComponents. Unlike LabelProject, whose value is an instance's internal
// name, its values are fixed names.
const ComponentLabel = "net.chemotion.orc.component"

// HelperComponent is the ComponentLabel value of a helper container
// (HelperRun).
const HelperComponent = "helper"

// Companion is one entry of the registry.
type Companion struct {
	// Name is how chemOrc calls it: its menu entry, the log name of its
	// operations, the key of its lock and output stream, and what the image
	// record says referenced its images. A reserved instance name.
	Name string
	// Folder is its folder in the work folder.
	Folder string
	// ComposeFile is its compose file in Folder.
	ComposeFile string
	// Component is the ComponentLabel value of its containers;
	// SubComponents are those of the helper containers its compose file
	// may hold (the proxy's certbot).
	Component     string
	SubComponents []string
	// Summary says what it is, in the plug-in menu.
	Summary string
	// Images are the images this chemOrc writes into its compose file
	// (constants of this file): cleanup always keeps them. Which of them an
	// installation uses comes from the compose file itself (the image
	// source of the image record).
	Images []string
	// ExtraFiles are its configuration files besides the compose file
	// (filepath.Match patterns rooted at Folder): the history tracks them
	// and the support bundle holds them; a key or a certificate never
	// (HistoryNeverTrack).
	ExtraFiles []string
	// Configured reports whether it is set up; nil means "its compose file
	// exists". Its package may set it (in an init).
	Configured func() bool
	// StaleContainer reports whether a container of it (by container name
	// and ComponentLabel value) is a leftover; nil means "it is not
	// configured". Its package may set it (the proxy: the containers of
	// another proxy type, a certbot its compose file no longer
	// declares).
	StaleContainer func(name, component string) bool
}

// ProxyCompanion is the reverse proxy (engine/proxy sets its hooks).
var ProxyCompanion = &Companion{
	Name:          "proxy",
	Folder:        "proxy",
	ComposeFile:   ComposeFilename,
	Component:     "proxy",
	SubComponents: []string{"certbot", ProxyPagesComponent},
	Summary:       "managed reverse proxy",
	Images:        []string{ImageHttpd, ImageNginx, ImageTraefik, ImageCertbot, ImageShibbolethBase},
	ExtraFiles:    []string{"*.conf", "traefik_dynamic/*.yml"},
}

// DozzleCompanion is the Dozzle log viewer (engine/dozzle sets its hooks).
var DozzleCompanion = &Companion{
	Name:          "dozzle",
	Folder:        "dozzle",
	ComposeFile:   ComposeFilename,
	Component:     "dozzle",
	SubComponents: []string{DozzleLogComponent},
	Summary:       "view container logs",
	Images:        []string{ImageDozzle, ImageBusybox},
}

// GoAccessCompanion is the Network Dashboard, GoAccess (engine/goaccess sets
// its hooks).
var GoAccessCompanion = &Companion{
	Name:        "goaccess",
	Folder:      "goaccess",
	ComposeFile: ComposeFilename,
	Component:   "goaccess",
	Summary:     "network dashboard: who visits, from the proxy's log",
	Images:      []string{ImageGoAccess},
}

// GlancesCompanion is the System Dashboard, Glances (engine/glances sets its
// hooks).
var GlancesCompanion = &Companion{
	Name:        "glances",
	Folder:      "glances",
	ComposeFile: ComposeFilename,
	Component:   "glances",
	Summary:     "system dashboard: how busy this machine is",
	Images:      []string{ImageGlances},
	ExtraFiles:  []string{"conf/*.conf"},
}

// Companions is the registry, in menu order. Tests may add an entry (and
// put the list back).
var Companions = []*Companion{ProxyCompanion, DozzleCompanion, GoAccessCompanion, GlancesCompanion}

// Dir is the companion's folder in the work folder.
func (c *Companion) Dir() string { return WorkPath(c.Folder) }

// ComposePath is the path of its compose file.
func (c *Companion) ComposePath() string { return WorkPath(c.Folder, c.ComposeFile) }

// IsConfigured reports whether it is set up (Configured, else whether its
// compose file exists).
func (c *Companion) IsConfigured() bool {
	if c.Configured != nil {
		return c.Configured()
	}
	_, err := os.Stat(c.ComposePath())
	return err == nil
}

// Components are the ComponentLabel values of its containers.
func (c *Companion) Components() []string {
	return append([]string{c.Component}, c.SubComponents...)
}

// FilePatterns are its compose file and ExtraFiles, rooted at the work
// folder (slash-separated).
func (c *Companion) FilePatterns() []string {
	patterns := []string{c.Folder + "/" + c.ComposeFile}
	for _, extra := range c.ExtraFiles {
		patterns = append(patterns, c.Folder+"/"+extra)
	}
	return patterns
}

// CompanionNamed is the companion called name, nil when there is none.
func CompanionNamed(name string) *Companion {
	for _, c := range Companions {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// CompanionInFolder is the companion whose folder is folder (a folder name
// of the work folder), nil when there is none.
func CompanionInFolder(folder string) *Companion {
	for _, c := range Companions {
		if c.Folder == folder {
			return c
		}
	}
	return nil
}

// CompanionOfComponent is the companion whose containers carry the
// ComponentLabel value component, nil when there is none.
func CompanionOfComponent(component string) *Companion {
	for _, c := range Companions {
		if slices.Contains(c.Components(), component) {
			return c
		}
	}
	return nil
}

// CompanionImages are the images of every companion (Images).
func CompanionImages() []string {
	var images []string
	for _, c := range Companions {
		images = append(images, c.Images...)
	}
	return images
}

// HistoryPatterns are the files the history tracks: HistoryAllowlist and
// every companion's files.
func HistoryPatterns() []string {
	patterns := slices.Clone(HistoryAllowlist)
	for _, c := range Companions {
		patterns = append(patterns, c.FilePatterns()...)
	}
	return patterns
}
