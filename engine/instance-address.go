package engine

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// InstanceSetProxyRouting says whether chemOrc's reverse proxy routes the
// instance (routed) or leaves it out, reached at its own port
// (core.NoProxyKey). Like an address change it rewrites the PUBLIC_URL in
// compose.orc.yml and refreshes the proxy; a running instance reads it on
// its next restart, which the caller offers. It returns the PUBLIC_URL.
func InstanceSetProxyRouting(givenName string, routed bool) (publicURL string, err error) {
	done := core.ActionStart("instance proxy routing", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("change of the proxy routing of " + givenName)(&err)
	inst, err := core.GetInstance(givenName)
	if err != nil {
		return "", err
	}
	key := core.JoinKey(core.InstancesWord, givenName, core.NoProxyKey)
	choice := "routed"
	if !routed {
		choice = "own port"
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would set the proxy routing of %s to %s and rewrite its %s", givenName, choice, core.OrcComposeFilename)
		return inst.PublicURL(), nil
	}
	// routed is the default: the key goes, so chem_orc.yml says nothing
	var value any
	if !routed {
		value = true
	}
	errOrc, err := setWithOrcFile(givenName, inst.Name, key, value, inst.AccessAddress)
	if errOrc != nil {
		return "", core.ToError("could not update PUBLIC_URL of %s: %w", givenName, err)
	}
	if err != nil {
		return "", core.ToError("could not save the proxy routing: %w", err)
	}
	proxy.RefreshProxy()
	publicURL = core.InstancePublicURL(givenName, inst.AccessAddress)
	core.LogDecision(givenName, "proxy routing").Str("choice", choice).
		Msgf("The proxy routing of %s is now: %s (PUBLIC_URL %s)", givenName, choice, publicURL)
	return publicURL, nil
}

// InstanceSetAddress changes the address an instance is reached at. It
// updates the instance's accessAddress in chem_orc.yml and the PUBLIC_URL in
// its compose.orc.yml (behind chemOrc's proxy, ProxyPublicURL decides
// what that is), then refreshes the proxy's files, which follow the
// instances' host names. A running instance needs a restart to read the new
// PUBLIC_URL; the caller offers it. It returns the access address as stored
// (a localhost address carries the instance's port) and the PUBLIC_URL.
//
// A localhost address carries the instance's port, as `instance new` makes it:
// a bare http://localhost gets the instance's port; another port is refused,
// since the instance listens on the port of its compose file.
func InstanceSetAddress(givenName, address string) (accessAddress, publicURL string, err error) {
	done := core.ActionStart("instance address", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("change of the address of " + givenName)(&err)
	if err = core.AddressValidate(address); err != nil {
		return "", "", core.ToError("invalid address %q: %w", address, err)
	}
	inst, err := core.GetInstance(givenName)
	if err != nil {
		return "", "", err
	}
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return "", "", core.ToError("instance %s does not exist", givenName)
	}
	accessAddress = strings.TrimSuffix(address, "/")
	_, host, port := core.SplitAddress(accessAddress)
	if host == "localhost" {
		switch {
		case inst.Port == 0:
			return "", "", core.ToError("%s has no port recorded, so a localhost address can't be built for it", givenName)
		case port == 0:
			accessAddress += core.ToSprintf(":%d", inst.Port)
		case port != inst.Port:
			return "", "", core.ToError("%s listens on port %d: use http://localhost or %s://localhost:%d", givenName, inst.Port, strings.SplitN(accessAddress, "://", 2)[0], inst.Port)
		}
	}
	publicURL = core.InstancePublicURL(givenName, accessAddress)
	if warning := core.PlainHTTPWarningFor(accessAddress); warning != "" {
		core.LogWarn(nil, "%s", warning)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would set the address of %s to %s (PUBLIC_URL %s)", givenName, accessAddress, publicURL)
		return accessAddress, publicURL, nil
	}

	key := core.JoinKey(core.InstancesWord, givenName, "accessAddress")
	errOrc, err := setWithOrcFile(givenName, name, key, accessAddress, accessAddress)
	if errOrc != nil {
		return "", "", core.ToError("could not update PUBLIC_URL of %s: %w", givenName, err)
	}
	if err != nil {
		return "", "", core.ToError("could not save the new address: %w", err)
	}
	proxy.RefreshProxy()
	core.LogInfo("The address of %s is now %s (PUBLIC_URL %s).", givenName, accessAddress, publicURL)
	return accessAddress, publicURL, nil
}

// setWithOrcFile sets key (nil removes it) and writes compose.orc.yml of the
// instance, whose folder is name, to follow it: both or neither. An instance
// without compose files has none. errOrc is set when compose.orc.yml was what
// failed.
func setWithOrcFile(givenName, name, key string, value any, accessAddress string) (errOrc, err error) {
	err = core.UpdateConfig(func(c *core.ConfigChange) error {
		if err := c.Set(key, value); err != nil {
			return err
		}
		if exists, _ := core.PathExists(core.WorkPath(core.InstancesWord, name, core.ComposeFilename)); !exists {
			return nil
		}
		if errOrc = c.KeepFile(core.WorkPath(core.InstancesWord, name, core.OrcComposeFilename)); errOrc == nil {
			errOrc = compose.WriteOverrideCompose(givenName, compose.OrcInput{Name: name, AccessAddress: accessAddress})
		}
		return errOrc
	})
	return errOrc, err
}
