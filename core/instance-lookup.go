package core

import (
	"slices"
	"strings"
)

// AllInstances gets all existing instances as determined by the configuration file
func AllInstances() (instances []string) {
	insts, _ := GetInstances()
	for name := range insts {
		instances = append(instances, name)
	}
	return
}

// AllPorts gets all existing used ports
func AllPorts() (ports []uint64) {
	insts, _ := GetInstances()
	for _, inst := range insts {
		ports = append(ports, inst.Port)
	}
	return
}

// InternalName is the internal name of an instance, or an error when there
// is no such instance. Use it wherever the name can come from a user (the
// dashboard's requests): GetInternalName ends the command instead.
func InternalName(givenName string) (string, error) {
	inst, err := GetInstance(givenName)
	if err == nil && inst.Name != "" {
		return inst.Name, nil
	}
	if len(AllInstances()) == 0 {
		return "", ToError("no instance of %s is installed (asked for %s)", NameProject, givenName)
	}
	return "", &InstanceNotFoundError{InstanceName: givenName}
}

// InternalNameOrEmpty is InternalName for code that checks for "" itself.
func InternalNameOrEmpty(givenName string) string {
	name, err := InternalName(givenName)
	if err != nil {
		ZLog.Debug().Str("instance", givenName).Err(err).Msg("No internal name: not an instance")
		return ""
	}
	return name
}

// GetInternalName gets internal name for an instance; for one that doesn't
// exist it is a LogFatal, which is right inside a command for the selected
// instance but not for a name a user gave (see InternalName).
func GetInternalName(givenName string) (name string) {
	name, err := InternalName(givenName)
	if err != nil {
		LogFatal(err, "Cannot find the instance %s", givenName)
	}
	return name
}

// GetColumn gets column associated with `ps` output for a given instance of
// chemotion. Arguments are passed as argv (never through a shell), so names
// and service strings are always treated as literal data. Containers are
// matched by label, exactly: the instance by LabelProject and a service by
// LabelComposeService (a name filter is a substring match: db matched
// dbupgrade). The Status column ("<status> <name>" lines) leaves out the
// ServiceDBUpgrade one-off.
func GetColumn(givenName, column, service string) (values []string) {
	name := GetInternalName(givenName)
	args := []string{"ps", "-a", "--filter", "label=" + LabelProject + "=" + name}
	if service != "" {
		args = append(args, "--filter", "label="+LabelComposeService+"="+service)
	}
	if column == "Status" {
		args = append(args, "--format", `{{.Label "`+LabelComposeService+`"}}`+"\t{{.Status}} {{.Names}}")
		if res, err := ExecCommand(nil, Virtualizer, args...); err == nil {
			for _, line := range strings.Split(string(res), "\n") {
				if svc, rest, found := strings.Cut(line, "\t"); found {
					if svc == ServiceDBUpgrade {
						continue
					}
					line = rest
				}
				values = append(values, line)
			}
		}
	} else {
		args = append(args, "--format", "{{."+column+"}}")
		if res, err := ExecCommand(nil, Virtualizer, args...); err == nil {
			values = strings.Split(string(res), "\n")
		}
	}
	return
}

// ServiceContainer is one container of an instance: its compose service and
// its (short) ID.
type ServiceContainer struct{ Service, ID string }

// ServiceContainers lists the containers of an instance, matched by the
// LabelProject label like every other container query (never by name);
// runningOnly leaves out the stopped ones.
func ServiceContainers(givenName string, runningOnly bool) ([]ServiceContainer, error) {
	args := []string{"ps"}
	if !runningOnly {
		args = append(args, "-a")
	}
	args = append(args, "--filter", "label="+LabelProject+"="+GetInternalName(givenName),
		"--format", `{{.Label "`+LabelComposeService+`"}}`+"\t{{.ID}}")
	res, err := ExecCommand(nil, Virtualizer, args...)
	if err != nil {
		return nil, err
	}
	var out []ServiceContainer
	for _, line := range strings.Split(string(res), "\n") {
		if svc, id, found := strings.Cut(strings.TrimSpace(line), "\t"); found && svc != "" && id != "" {
			out = append(out, ServiceContainer{svc, id})
		}
	}
	return out, nil
}

// GetServices gets services associated with a given `instance` of Chemotion,
// by their compose service label.
func GetServices(givenName string) (services []string) {
	containers, _ := ServiceContainers(givenName, false)
	for _, c := range containers {
		if !slices.Contains(services, c.Service) {
			services = append(services, c.Service)
		}
	}
	return
}
