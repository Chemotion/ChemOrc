package core

import (
	"slices"

	"github.com/rs/zerolog"
)

// LinkMembers are the services on the network of a link: its callers and
// its callee.
func LinkMembers(link ServiceLink) []string {
	members := slices.Clone(link.Callers)
	if link.Callee != "" {
		members = append(members, link.Callee)
	}
	return members
}

// ValidNetworksMode says whether mode is a value of instances.<name>.networks.
func ValidNetworksMode(mode string) bool {
	return mode == NetworksShared || mode == NetworksPerLink
}

// NetworksKey is the configuration key of the networks of an instance.
func NetworksKey(givenName string) string {
	return JoinKey(InstancesWord, givenName, "networks")
}

// InstanceNetworks is how the services of an instance are networked:
// NetworksPerLink when chem_orc.yml says so, else NetworksShared (the
// default, and what an unset or unknown value means).
func InstanceNetworks(givenName string) string {
	if mode := Conf.GetString(NetworksKey(givenName)); mode == NetworksPerLink {
		return mode
	}
	return NetworksShared
}

// SetInstanceNetworks puts the networks of an instance into Conf (the
// caller writes the configuration).
func SetInstanceNetworks(givenName, mode string) {
	Conf.Set(NetworksKey(givenName), mode)
}

// PrivilegesKey is the configuration key of the privileges of an instance
// (PrivilegesMinimal or PrivilegesStandard).
func PrivilegesKey(givenName string) string {
	return JoinKey(InstancesWord, givenName, "privileges")
}

// InstancePrivileges is the privileges level chem_orc.yml records for an
// instance; "" when it records none (engine/compose reads that as standard).
func InstancePrivileges(givenName string) string {
	switch level := Conf.GetString(PrivilegesKey(givenName)); level {
	case PrivilegesMinimal, PrivilegesStandard:
		return level
	}
	return ""
}

// SetInstancePrivileges puts the privileges of an instance into Conf (the
// caller writes the configuration); "" takes the key out (none recorded).
func SetInstancePrivileges(givenName, level string) {
	if level != "" {
		Conf.Set(PrivilegesKey(givenName), level)
		return
	}
	if !Conf.IsSet(PrivilegesKey(givenName)) {
		return
	}
	if err := Conf.Replace(PrivilegesKey(givenName), nil); err != nil {
		LogInstance(givenName, zerolog.WarnLevel).Err(err).Msg("Couldn't take the privileges level out of the configuration")
	}
}

// ServiceElnLinkFor is the row of ServiceElnLinks for a service (ok false
// for a service without one: the core services, or one a module adds before
// it has a row).
func ServiceElnLinkFor(service string) (link ServiceElnLink, ok bool) {
	for _, l := range ServiceElnLinks {
		if l.Service == service {
			return l, true
		}
	}
	return ServiceElnLink{}, false
}

// ServicePurpose is one line on what a service is for ("" for one that
// neither table names).
func ServicePurpose(service string) string {
	if l, ok := ServiceElnLinkFor(service); ok {
		return l.Purpose
	}
	return ServicePurposes[service]
}

// ServiceStops is what stops working without a service ("" for a service
// without a row).
func ServiceStops(service string) string {
	l, _ := ServiceElnLinkFor(service)
	return l.Stops
}

// ServiceOffMessage is the line shown when a service goes off ("" for a
// service without a row).
func ServiceOffMessage(service string) string {
	if stops := ServiceStops(service); stops != "" {
		return service + " is off: " + stops
	}
	return ""
}
