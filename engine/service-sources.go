package engine

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// ServiceSource is an optional service of an instance and where its ELN gets
// it (core.ServiceHere, core.ServiceElsewhere or core.ServiceOff).
type ServiceSource struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

// ServiceSources are the services of the instance that have a switch of
// their own. It reads files only, no container.
func ServiceSources(givenName string) ([]ServiceSource, error) {
	found := []ServiceSource{}
	services, err := compose.ListInstanceServices(givenName)
	if err != nil {
		return found, err
	}
	for _, s := range services {
		if _, ok := core.ServiceElnLinkFor(s.Name); !ok {
			continue
		}
		if host, err := compose.GoesWith(givenName, s.Name); err != nil || host != "" {
			continue
		}
		found = append(found, ServiceSource{Name: s.Name, Source: s.Source})
	}
	return found, nil
}

// ServiceSourcesText says how many of them are on, and from where.
func ServiceSourcesText(services []ServiceSource) string {
	on, elsewhere := 0, 0
	for _, s := range services {
		if s.Source != core.ServiceOff {
			on++
		}
		if s.Source == core.ServiceElsewhere {
			elsewhere++
		}
	}
	text := core.ToSprintf("%d of %d on", on, len(services))
	if elsewhere > 0 {
		text += core.ToSprintf(", %d from another server", elsewhere)
	}
	return text
}
