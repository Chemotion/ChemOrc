package compose

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/rs/zerolog"
)

// ServiceToggleResult is what turning a service on or off did beside the
// container side: the ELN file it wrote (ElnFile, "" when none), whether
// that changed the file (the ELN reads it at boot, so a restart is due), and
// Warnings, what stops working without the service, for the interfaces that
// don't show the log line.
type ServiceToggleResult struct {
	ElnFile        string   `json:"elnFile,omitempty"`
	ElnFileChanged bool     `json:"elnFileChanged"`
	Warnings       []string `json:"warnings,omitempty"`
}

// syncElnFile keeps the ELN's side of one service in line with it, as the
// service's row of core.ServiceElnLinks says: a service that goes off
// and has an off value gets it written into the ELN file through the config
// editor; a service that comes back on gets the image's value back (the key
// is deleted). A service without such a row does nothing. changed says
// whether the file changed.
func syncElnFile(givenName, service string, enable bool) (file string, changed bool, err error) {
	link, ok := core.ServiceElnLinkFor(service)
	if !ok || !link.WritesOff {
		return "", false, nil
	}
	kind, ok := config.ConfigKindForFilename(link.File)
	if !ok {
		return "", false, core.ToError("%s is not a file chemOrc edits key by key, so the ELN's side of %s can't be kept in line", link.File, service)
	}
	choice := "off value"
	if enable {
		changed, err = config.DeleteStructuredConfigKey(givenName, kind, link.Key, "")
		choice = "image's value"
	} else {
		changed, err = config.SetStructuredConfigValue(givenName, kind, link.Key, link.OffValue, "")
	}
	if err != nil {
		return link.File, false, core.ToError("could not keep the ELN's side of %s in line (%s of %s): %w", service, link.Key, link.File, err)
	}
	core.LogDecision(givenName, "service eln file").Str("service", service).Str("file", link.File).
		Str("key", link.Key).Str("choice", choice).Bool("enabled", enable).Bool("changed", changed).
		Msgf("%s is %s: the ELN's %s has %s", service, onOffWord(enable), link.File, choice)
	return link.File, changed, nil
}

func onOffWord(enable bool) string {
	if enable {
		return "on"
	}
	return "off"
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
	if link.WritesOff {
		level = zerolog.InfoLevel
	}
	msg := core.ServiceOffMessage(service)
	core.LogInstance(givenName, level).Str("decision", "service off").Str("service", service).
		Str("stops", link.Stops).Msg(msg)
	return msg
}
