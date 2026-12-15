package engine

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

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
	publicURL = core.ProxyPublicURL(accessAddress)
	if warning := core.PlainHTTPWarningFor(accessAddress); warning != "" {
		core.LogWarn(nil, "%s", warning)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would set the address of %s to %s (PUBLIC_URL %s)", givenName, accessAddress, publicURL)
		return accessAddress, publicURL, nil
	}

	key := core.JoinKey(core.InstancesWord, givenName, "accessAddress")
	old := core.Conf.GetString(key)
	core.Conf.Set(key, accessAddress)
	if err = core.WriteConfig(false); err != nil {
		core.Conf.Set(key, old)
		return "", "", core.ToError("could not save the new address: %w", err)
	}
	if exists, _ := core.WorkDir.Join(core.InstancesWord, name, core.ComposeFilename).Exists(); exists {
		details := map[string]string{"name": name, "accessAddress": accessAddress}
		if err = compose.WriteOverrideCompose(givenName, details); err != nil {
			// keep the two files in step: take the address back
			core.Conf.Set(key, old)
			_ = core.WriteConfig(false)
			return "", "", core.ToError("could not update PUBLIC_URL of %s: %w", givenName, err)
		}
	}
	proxy.RefreshProxy()
	core.LogInfo("The address of %s is now %s (PUBLIC_URL %s).", givenName, accessAddress, publicURL)
	return accessAddress, publicURL, nil
}
