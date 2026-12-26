package api

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/gomarten/marten"
)

// handleListServices lists the services of an instance as
// `instance settings services list` shows them (compose.ServiceDetail: on/off,
// image, product, the matrix's options, pin, previous image, state).
func handleListServices(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	services, err := compose.ListServiceDetails(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(services)
}

func handleToggleService(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	service := c.Param("service")
	if service == "" {
		return c.BadRequest("service parameter is required")
	}

	if host, err := compose.GoesWith(name, service); err == nil && host != "" {
		return c.BadRequest(fmt.Sprintf("%s goes on and off with %s: switch %s instead.", service, host, host))
	}

	services, err := compose.ListInstanceServices(name)
	if err != nil {
		return c.ServerError(err.Error())
	}

	var found *compose.ServiceStatus
	for i := range services {
		if services[i].Name == service {
			found = &services[i]
			break
		}
	}
	if found == nil {
		return c.NotFound(fmt.Sprintf("Service %s not found in instance %s", service, name))
	}

	// Invert current status
	newEnabledState := found.Source == core.ServiceOff
	if !newEnabledState && (service == "eln" || service == "worker" || service == "db") {
		return c.BadRequest("eln, worker and db services are core services and cannot be disabled")
	}
	res, err := compose.ToggleService(name, service, newEnabledState)
	if err != nil {
		return c.ServerError(err.Error())
	}

	actionStr := "disabled"
	if newEnabledState {
		actionStr = "enabled"
	}

	// warnings: what stops working without the service (the dashboard shows
	// them beside the message, as it does for a version change);
	// elnFileChanged: the ELN's file was written, so a restart is due.
	return c.OK(marten.M{
		"message":        fmt.Sprintf("Service %s successfully %s. Restart the instance to apply changes.", service, actionStr),
		"enabled":        newEnabledState,
		"warnings":       res.Warnings,
		"elnFile":        res.ElnFile,
		"elnFileChanged": res.ElnFileChanged,
	})
}

// handleServiceSource is `instance settings services enable`, `disable` and
// `address` in one: {source: "here", "elsewhere" (with address) or "off"}.
// Unlike toggle it says what shall be, so asking twice changes nothing more.
func handleServiceSource(c *marten.Ctx) error {
	name, service := c.Param("name"), c.Param("service")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req serviceSource
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if err := req.check(name, service); err != nil {
		return c.BadRequest(err.Error())
	}
	res, err := compose.SetServiceUse(name, service, compose.ServiceUse(req))
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(res)
}

// serviceSource is where the ELN is to get a service, as a request says it.
type serviceSource struct {
	Source  string `json:"source"`
	Address string `json:"address"`
}

// check says why the service can't be had like that.
func (s serviceSource) check(instance, service string) error {
	if !slices.Contains([]string{core.ServiceHere, core.ServiceElsewhere, core.ServiceOff}, s.Source) {
		return fmt.Errorf("source must be %s, %s or %s", core.ServiceHere, core.ServiceElsewhere, core.ServiceOff)
	}
	if host, err := compose.GoesWith(instance, service); err == nil && host != "" {
		return fmt.Errorf("%s goes on and off with %s: change %s instead", service, host, host)
	}
	if _, ok := core.ServiceElnLinkFor(service); !ok {
		return fmt.Errorf("%s is no service that can be turned off or come from another server", service)
	}
	if s.Source == core.ServiceElsewhere {
		_, err := compose.CheckedServiceAddress(instance, service, s.Address)
		return err
	}
	return nil
}

// handleServiceSources is handleServiceSource for several services, which
// are changed together or not at all: {services: {<service>: {source,
// address}}}. The answer has the result of each.
func handleServiceSources(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Services map[string]serviceSource `json:"services"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if len(req.Services) == 0 {
		return c.BadRequest("name the services to change")
	}
	uses := map[string]compose.ServiceUse{}
	for _, service := range slices.Sorted(maps.Keys(req.Services)) {
		if err := req.Services[service].check(name, service); err != nil {
			return c.BadRequest(err.Error())
		}
		uses[service] = compose.ServiceUse(req.Services[service])
	}
	results, err := compose.SetServiceUses(name, uses)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"services": results})
}

// handleServiceCheck asks a server whether it is the service, before or after
// the ELN is given its address: {address}. The answer has the address that was
// asked: the one in use as it is, a new one as the ELN would get it.
func handleServiceCheck(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Address string `json:"address"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	address := strings.TrimSpace(req.Address)
	if address == "" || address != compose.AddressInUse(name, c.Param("service")) {
		var err error
		if address, err = compose.CheckedServiceAddress(name, c.Param("service"), address); err != nil {
			return c.BadRequest(err.Error())
		}
	}
	check := compose.ProbeService(name, c.Param("service"), address)
	return c.OK(marten.M{"address": address, "state": check.State, "text": check.Text})
}

// serviceChangeReply answers a version change or rollback: the result, and
// on failure the error beside it (400 when nothing was changed, 500 when
// the service was recreated and had to go back).
func serviceChangeReply(c *marten.Ctx, res compose.ServiceChangeResult, err error) error {
	if err == nil {
		return c.OK(res)
	}
	status := http.StatusBadRequest
	if res.Applied || res.RolledBack {
		status = http.StatusInternalServerError
	}
	return c.JSON(status, marten.M{"error": err.Error(), "result": res})
}

// handleServiceVersion is `instance settings services version`:
// {target: image or version, unsupported: bool}.
func handleServiceVersion(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Target      string `json:"target"`
		Unsupported bool   `json:"unsupported"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if req.Target == "" {
		return c.BadRequest("target (an image or a version) is required")
	}
	res, err := compose.ChangeServiceVersion(name, c.Param("service"), req.Target, req.Unsupported)
	return serviceChangeReply(c, res, err)
}

// handleServiceRollback is `instance settings services rollback`:
// {unsupported: bool}.
func handleServiceRollback(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Unsupported bool `json:"unsupported"`
	}
	{
		if err := bindOptional(c, &req); err != nil {
			return c.BadRequest("invalid request body: " + err.Error())
		}
	}
	res, err := compose.RollbackService(name, c.Param("service"), req.Unsupported)
	return serviceChangeReply(c, res, err)
}

// The known-bad notice: when the GUI server starts it moves every instance
// off the images the service matrix now lists as known bad
// (engine.ApplyKnownBadImages, as an interactive CLI run does) and keeps what
// it changed until the dashboard has shown it once (knownBadImages in
// GET /api/system/info, cleared by POST /api/system/known-bad-images/clear).
var knownBad struct {
	sync.Mutex
	notices []string
}

// applyKnownBadImages is engine.ApplyKnownBadImages; tests replace it.
var applyKnownBadImages = engine.ApplyKnownBadImages

// rememberKnownBadImages applies the known-bad replacements and keeps the
// notices for the dashboard.
func rememberKnownBadImages() {
	var notices []string
	for _, applied := range applyKnownBadImages() {
		for _, ch := range applied.Changes {
			notices = append(notices, fmt.Sprintf("%s of %s: %s is known to be bad with this ELN release (%s); %s now uses %s instead. Restart %s to use it.",
				ch.Service, applied.Instance, ch.Current, ch.Reason, core.NameCLI, ch.Image, applied.Instance))
		}
	}
	knownBad.Lock()
	defer knownBad.Unlock()
	knownBad.notices = append(knownBad.notices, notices...)
}

// knownBadNotices are the notices not yet shown.
func knownBadNotices() []string {
	knownBad.Lock()
	defer knownBad.Unlock()
	return append([]string{}, knownBad.notices...)
}

// handleClearKnownBadImages forgets the notices: the dashboard has shown them.
func handleClearKnownBadImages(c *marten.Ctx) error {
	knownBad.Lock()
	knownBad.notices = nil
	knownBad.Unlock()
	return c.OK(marten.M{"status": "cleared"})
}
