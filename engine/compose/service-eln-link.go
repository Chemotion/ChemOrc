package compose

import (
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/rs/zerolog"
)

// ServiceToggleResult is what turning a service on or off, or giving it
// another address, did beside the container side: the ELN file it wrote
// (ElnFile, "" when none), whether that changed the file (the ELN reads it at
// boot, so a restart is due), and Warnings, what stops working without the
// service, for the interfaces that don't show the log line. Source and
// Address are where the ELN gets the service now.
type ServiceToggleResult struct {
	ElnFile        string   `json:"elnFile,omitempty"`
	ElnFileChanged bool     `json:"elnFileChanged"`
	Warnings       []string `json:"warnings,omitempty"`
	Source         string   `json:"source"`
	Address        string   `json:"address,omitempty"`
}

// ServiceUse is where the ELN gets a service (core.ServiceHere,
// core.ServiceElsewhere at Address, core.ServiceOff).
type ServiceUse struct {
	Source  string
	Address string
}

// serviceUse is where the ELN of an instance gets a service: its own copy of
// the file with the address decides, and without one the container, which is
// what the image's file names. container says whether the service has its
// container.
func serviceUse(givenName, service string, container bool) ServiceUse {
	byContainer := ServiceUse{Source: core.ServiceOff}
	if container {
		byContainer.Source = core.ServiceHere
	}
	address, own, err := elnAddress(givenName, service)
	switch {
	case err != nil:
		core.LogDebugErr(err, "Could not read the address of %s in the ELN's file of %s", service, givenName)
		return byContainer
	case !own:
		return byContainer
	case address == "":
		return ServiceUse{Source: core.ServiceOff}
	case isOwnAddress(givenName, service, address):
		return byContainer
	}
	return ServiceUse{Source: core.ServiceElsewhere, Address: address}
}

// AddressInUse is the address of a service as the ELN's own file has it, ""
// for none.
func AddressInUse(givenName, service string) string {
	address, _, err := elnAddress(givenName, service)
	if err != nil {
		core.LogDebugErr(err, "Could not read the address of %s in the ELN's file of %s", service, givenName)
	}
	return address
}

// elnAddress is the address of a service in the instance's own copy of the
// ELN's file; own is false without such a copy, or without a row that says
// where it is.
func elnAddress(givenName, service string) (address string, own bool, err error) {
	link, _ := core.ServiceElnLinkFor(service)
	if link.Key == "" {
		return "", false, nil
	}
	kind, ok := config.ConfigKindForFilename(link.File)
	if !ok {
		return "", false, core.ToError("%s is not a file chemOrc edits key by key", link.File)
	}
	values, own, err := config.PulledInValues(givenName, kind, append([]string{link.Key}, link.OldKeys...)...)
	if err != nil || !own {
		return "", own, err
	}
	if values[0] == "" && len(values) == 3 && values[1] != "" && values[2] != "" { // the former host and port
		return "http://" + values[1] + ":" + values[2], true, nil
	}
	return strings.TrimSpace(values[0]), true, nil
}

// isOwnAddress says whether an address is the container of the service in
// this instance.
func isOwnAddress(givenName, service, address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	return host == service || host == strings.ToLower(core.InternalNameOrEmpty(givenName)+"-"+service+"-1")
}

// validPort says whether the port of an address, if it names one, is one.
func validPort(u *url.URL) bool {
	if u.Port() == "" {
		return true
	}
	port, err := strconv.Atoi(u.Port())
	return err == nil && port > 0 && port <= core.MaxPort
}

// isLoopback: a host that is the computer (here: the container) itself.
func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") || ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

// CheckedServiceAddress is the address of another server as the ELN of an
// instance is given it (ServiceAddressForm), or why it can't be one.
func CheckedServiceAddress(givenName, service, address string) (string, error) {
	address, err := ServiceAddressForm(service, address)
	if err != nil {
		return "", err
	}
	if isOwnAddress(givenName, service, address) {
		return "", core.ToError("%s is the container of this instance, not another server", address)
	}
	return address, nil
}

// ServiceAddressForm is an address in the form the ELN needs, or why it can't
// be one. It starts with http:// or https:// and ends in "/": the ELN puts
// the page it asks right behind it. Where the ELN puts none (the row's
// AddressEnd) the address ends in that page. A missing end is added, a missing
// start is refused.
func ServiceAddressForm(service, address string) (string, error) {
	link, ok := core.ServiceElnLinkFor(service)
	if !ok || link.Key == "" {
		return "", core.ToError("the ELN takes no address for %s", service)
	}
	u, err := url.Parse(strings.TrimSpace(address))
	switch {
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "":
		return "", core.ToError("the address of %s must be a full web address that starts with http:// or https://, like https://%s.example.org", service, strings.ReplaceAll(service, "_", "-"))
	case u.User != nil:
		return "", core.ToError("the address of %s must not hold a user name or password", service)
	case u.RawQuery != "" || u.ForceQuery || u.Fragment != "":
		return "", core.ToError("the address of %s must not have a ? or # part", service)
	case !validPort(u):
		return "", core.ToError("the address of %s has a port that is no number between 1 and %d", service, core.MaxPort)
	case isLoopback(u.Hostname()):
		return "", core.ToError("%s would be the container of the ELN itself: give the name or address other computers reach that server at", u.Hostname())
	}
	form := u.String()
	if !strings.HasSuffix(form, "/") {
		form += "/"
	}
	if link.AddressEnd != "" && !strings.HasSuffix(form, "/"+link.AddressEnd+"/") {
		form += link.AddressEnd + "/"
	}
	return form, nil
}

// syncElnFile tells the ELN where it gets a service, in the file and key of
// the service's row of core.ServiceElnLinks: the other server's address, the
// row's off value, or, for the container, the image's value (the key is
// deleted from the instance's copy). A service without such a key, and one
// the ELN has right already, does nothing. changed says whether the file
// changed; undo puts the file and what is recorded of it back.
func syncElnFile(givenName, service string, use ServiceUse) (file string, changed bool, undo func(), err error) {
	undo = func() {}
	link, ok := core.ServiceElnLinkFor(service)
	if !ok || link.Key == "" {
		return "", false, undo, nil
	}
	kind, ok := config.ConfigKindForFilename(link.File)
	if !ok {
		return "", false, undo, core.ToError("%s is not a file chemOrc edits key by key, so the ELN's side of %s can't be kept in line", link.File, service)
	}
	address, own, err := elnAddress(givenName, service)
	if err != nil {
		return link.File, false, undo, err
	}
	if use.Source == core.ServiceHere && (!own || address != "" && isOwnAddress(givenName, service, address)) {
		return "", false, undo, nil
	}
	undo = config.SnapshotEdit(givenName, kind, link.File)
	// each edit saves its record in the configuration file: with one done, a
	// failure of the next takes it out of there too
	saved := false
	takeBack := func() {
		undo()
		if saved {
			if errSave := core.WriteConfig(false); errSave != nil {
				core.LogWarn(errSave, "Could not take the change of %s out of the configuration file", service)
			}
		}
	}
	if own {
		for _, key := range link.OldKeys {
			dropped, errOld := config.DeleteStructuredConfigKey(givenName, kind, key, "")
			if errOld != nil {
				takeBack()
				return link.File, false, func() {}, errOld
			}
			saved, changed = true, changed || dropped
		}
	}
	var now bool
	choice := "off value"
	switch use.Source {
	case core.ServiceHere:
		now, err = config.DeleteStructuredConfigKey(givenName, kind, link.Key, "")
		choice = "image's value"
	case core.ServiceElsewhere:
		now, err = config.SetStructuredConfigValue(givenName, kind, link.Key, use.Address, "")
		choice = "address of another server"
	default:
		now, err = config.SetStructuredConfigValue(givenName, kind, link.Key, link.OffValue, "")
	}
	if err != nil {
		takeBack()
		return link.File, false, func() {}, core.ToError("could not keep the ELN's side of %s in line (%s of %s): %w", service, link.Key, link.File, err)
	}
	changed = changed || now
	core.LogDecision(givenName, "service eln file").Str("service", service).Str("file", link.File).
		Str("key", link.Key).Str("choice", choice).Str("source", use.Source).Bool("changed", changed).
		Msgf("%s: the ELN's %s has the %s", service, link.File, choice)
	return link.File, changed, undo, nil
}

// SyncElnFiles tells the ELN of a new instance which services it was made
// without: its image's files name the container of every one.
// What can't be written is a warning: the instance works without it.
func SyncElnFiles(givenName string) {
	services, err := ListInstanceServices(givenName)
	if err != nil {
		core.LogWarn(err, "Could not tell which services %s was made without", givenName)
		return
	}
	for _, s := range services {
		if s.Enabled || s.Source != core.ServiceOff {
			continue
		}
		if address, own, err := elnAddress(givenName, s.Name); err == nil && own && address == "" {
			continue
		}
		if _, _, _, err := syncElnFile(givenName, s.Name, ServiceUse{Source: core.ServiceOff}); err != nil {
			core.LogWarn(err, "%s was made without %s, but its ELN is not told and tries it in vain", givenName, s.Name)
		}
	}
}

// warnServiceOff says what stops working without a service that was turned
// off (console line + decision line): a warning, an info line for a service
// the ELN has a fallback for. "" for a service without a row.
func warnServiceOff(givenName, service string) string {
	link, ok := core.ServiceElnLinkFor(service)
	if !ok {
		return ""
	}
	level := zerolog.WarnLevel
	if link.Fallback {
		level = zerolog.InfoLevel
	}
	msg := core.ServiceOffMessage(service)
	core.LogInstance(givenName, level).Str("decision", "service off").Str("service", service).
		Str("stops", link.Stops).Msg(msg)
	return msg
}
