package api

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/gomarten/marten"
)

// The dashboard's side of `instance settings address`: the address the
// instance is reached at, and the change. The restart the CLI offers is the
// dashboard's own (POST /instances/:name/restart), asked for when
// restartNeeded is true.

// addressResponse is the address plus what the dashboard needs to offer.
type addressResponse struct {
	Address       string `json:"address"`
	PublicURL     string `json:"publicUrl,omitempty"`
	Changed       bool   `json:"changed"`
	RestartNeeded bool   `json:"restartNeeded"`
	Message       string `json:"message,omitempty"`
	// Routed: chemOrc's reverse proxy routes the instance now; NoProxy: it
	// is kept out on purpose (core.NoProxyKey). Both false: no proxy, or a
	// localhost address.
	Routed  bool `json:"routed"`
	NoProxy bool `json:"noProxy"`
}

func handleGetAddress(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	inst, err := core.GetInstance(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(addressResponse{Address: inst.AccessAddress, PublicURL: inst.PublicURL(), Routed: instanceRouted(name), NoProxy: inst.NoProxy})
}

// instanceRouted says whether chemOrc's reverse proxy, if configured,
// routes the instance.
func instanceRouted(name string) bool {
	if _, ok := proxy.ReadProxySettings(); !ok {
		return false
	}
	instances, err := core.GetInstances()
	if err != nil {
		return false
	}
	return slices.Contains(proxy.RoutedInstances(instances), name)
}

// handleSetProxyRouting routes the instance through chemOrc's reverse
// proxy, or keeps it out ({routed: false}), as `instance settings address --route` or `--no-route`.
func handleSetProxyRouting(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Routed *bool `json:"routed"`
	}
	if err := c.Bind(&req); err != nil || req.Routed == nil {
		return c.BadRequest("the body must say routed: true or false")
	}
	before := core.InstanceNoProxy(name)
	publicURL, err := engine.InstanceSetProxyRouting(name, *req.Routed)
	if err != nil {
		return c.ServerError(err.Error())
	}
	dry := core.DryRun()
	changed := before == *req.Routed && !dry
	status := core.InstanceStatus(name)
	running := core.ElementInSlice(status, &[]string{core.StatusExited, core.StatusCreated}) == -1
	inst, _ := core.GetInstance(name)
	res := addressResponse{Address: inst.AccessAddress, PublicURL: publicURL, Changed: changed, RestartNeeded: changed && running,
		Routed: instanceRouted(name), NoProxy: core.InstanceNoProxy(name)}
	switch {
	case dry:
		res.Message = "[DRY-RUN] the proxy routing would change."
	case !changed:
		res.Message = "The proxy routing is so already."
	case running:
		res.Message = fmt.Sprintf("Saved: %s is reached at %s. Restart the instance so that it uses it.", name, publicURL)
	default:
		res.Message = fmt.Sprintf("Saved: %s is reached at %s from its next start.", name, publicURL)
	}
	return c.OK(res)
}

func handleSetAddress(c *marten.Ctx) error {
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
	if err := core.AddressValidate(address); err != nil {
		return c.BadRequest("invalid address: " + err.Error())
	}
	before, err := core.GetInstance(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	accessAddress, publicURL, err := engine.InstanceSetAddress(name, address)
	if err != nil {
		return c.ServerError(err.Error())
	}
	dry := core.DryRun()
	changed := accessAddress != before.AccessAddress && !dry
	status := core.InstanceStatus(name)
	running := core.ElementInSlice(status, &[]string{core.StatusExited, core.StatusCreated}) == -1
	res := addressResponse{Address: accessAddress, PublicURL: publicURL, Changed: changed, RestartNeeded: changed && running,
		Routed: instanceRouted(name), NoProxy: core.InstanceNoProxy(name)}
	switch {
	case dry:
		res.Message = fmt.Sprintf("[DRY-RUN] the address would be %s.", accessAddress)
	case !changed:
		res.Message = fmt.Sprintf("The address is %s already.", accessAddress)
	case running:
		res.Message = fmt.Sprintf("Address set to %s. Restart the instance so that it uses it.", accessAddress)
	default:
		res.Message = fmt.Sprintf("Address set to %s; the instance uses it from its next start.", accessAddress)
	}
	if warning := core.PlainHTTPWarningFor(accessAddress); warning != "" && !dry {
		res.Message += " " + warning
	}
	core.ZLog.Info().Str("instance", name).Str("decision", "address").Str("choice", accessAddress).Str("reason", "dashboard").
		Bool("restart_needed", res.RestartNeeded).Msg("The address was changed in the dashboard.")
	return c.OK(res)
}
