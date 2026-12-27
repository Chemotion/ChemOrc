package proxy

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
)

// refreshPublicURLs rewrites every instance's compose.orc.yml so its
// PUBLIC_URL follows the proxy configuration just written (see
// ProxyPublicURL). Instance starts rewrite it too, so a running instance
// picks the new value up at its next `restart` (or `on`).
func refreshPublicURLs() error {
	instances, err := core.GetInstances()
	if err != nil {
		return nil // no instances yet
	}
	var errs []error
	for _, inst := range sortedInstances(instances) {
		if exists, _ := core.PathExists(core.WorkPath(core.InstancesWord, inst.Instance.Name, core.ComposeFilename)); !exists {
			continue
		}
		if err := compose.RewriteOrcFile(inst.Name); err != nil {
			errs = append(errs, fmt.Errorf("could not update the public address (PUBLIC_URL) of %s: %w", inst.Name, err))
		}
	}
	return errors.Join(errs...)
}

// ProxiedInstances lists the instances (by name) that the configured proxy
// serves under a public address of their own, i.e. whose PUBLIC_URL differs
// from their access address.
func ProxiedInstances() []string {
	instances, err := core.GetInstances()
	if err != nil {
		return nil
	}
	var names []string
	for _, inst := range sortedInstances(instances) {
		if inst.PublicURL() != inst.AccessAddress {
			names = append(names, inst.Name)
		}
	}
	return names
}

// RoutedInstances lists, by name, the instances the proxy has or would have
// an entry for: those with a public address of their own.
func RoutedInstances(instances map[string]core.Instance) []string {
	names := []string{}
	for _, inst := range proxiedInstances(instances) {
		names = append(names, inst.Name)
	}
	return names
}

// shibbolethAppIDFormat: it is an XML id, and shibd names files after it.
var shibbolethAppIDFormat = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// CheckShibbolethAppID says why appID can't be givenName's applicationId:
// shibd refuses to start when two applications have the same one.
func CheckShibbolethAppID(givenName, appID string) error {
	if !shibbolethAppIDFormat.MatchString(appID) {
		return core.ToError("%q can't be an applicationId: use letters, digits, dots, hyphens and underscores", appID)
	}
	if appID == "default" {
		return core.ToError("the applicationId \"default\" belongs to the proxy itself")
	}
	instances, err := core.GetInstances()
	if err != nil {
		return err
	}
	for name, inst := range instances {
		used := inst.ShibbolethAppID
		if used == "" {
			used = name
		}
		if name != givenName && used == appID {
			return core.ToError("%s already has the applicationId %q", name, appID)
		}
	}
	return nil
}

// SetInstanceShibbolethAppID persists an instance's Shibboleth applicationId
// (used by the generated Apache vhost's ShibRequestSetting and
// shibboleth2.xml's ApplicationOverride).
func SetInstanceShibbolethAppID(name, appID string) error {
	return core.ReplaceAndWrite(core.JoinKey(core.InstancesWord, name, "shibboleth_app_id"), appID)
}

// namedInstance pairs an instance with its name (its key in chem_orc.yml).
type namedInstance struct {
	Name string
	core.Instance
}

// sortedInstances lists instances by name, so every generated proxy file
// comes out the same for the same configuration (map order is random,
// which also made configure's "did anything change?" check flap).
func sortedInstances(instances map[string]core.Instance) []namedInstance {
	list := make([]namedInstance, 0, len(instances))
	for name, inst := range instances {
		// a retired instance is never routed: the one that replaced it has
		// its address
		if inst.Retired != nil {
			continue
		}
		list = append(list, namedInstance{Name: name, Instance: inst})
	}
	slices.SortFunc(list, func(a, b namedInstance) int { return strings.Compare(a.Name, b.Name) })
	return list
}

// proxiedInstances lists, by name, the instances the proxy routes: those
// with a public host name, unless kept out (core.NoProxyKey). The proxy tells instances apart by host name
// only, so a localhost one (reached at its own port, see ProxyPublicURL)
// gets no entry; two of them gave nginx two `server_name localhost` blocks.
//
// A host name routes to one instance only: when several share one, the
// first by name gets it (proxyHostConflicts names the others).
func proxiedInstances(instances map[string]core.Instance) []namedInstance {
	var list []namedInstance
	taken := map[string]bool{}
	for _, inst := range sortedInstances(instances) {
		host := strings.ToLower(core.GetHost(inst.AccessAddress))
		if inst.NoProxy {
			continue // kept out on purpose: reached at its own port
		}
		if core.IsPublicHost(host) && !taken[host] {
			taken[host] = true
			list = append(list, inst)
		}
	}
	return list
}

// ProxyHostConflicts describes the instances the proxy leaves out because
// another one has the same host name; nil when there are none.
func ProxyHostConflicts(instances map[string]core.Instance) []string {
	owner := map[string]string{}
	for _, inst := range proxiedInstances(instances) {
		owner[strings.ToLower(core.GetHost(inst.AccessAddress))] = inst.Name
	}
	var conflicts []string
	for _, inst := range sortedInstances(instances) {
		host := strings.ToLower(core.GetHost(inst.AccessAddress))
		if first, ok := owner[host]; ok && first != inst.Name {
			conflicts = append(conflicts, core.ToSprintf("%s has the same host name (%s) as %s, so the proxy only routes %s; give %s a host name of its own", inst.Name, host, first, first, inst.Name))
		}
	}
	return conflicts
}

// warnProxyHostConflicts logs proxyHostConflicts for the current instances.
func warnProxyHostConflicts() {
	instances, err := core.GetInstances()
	if err != nil {
		return
	}
	for _, conflict := range ProxyHostConflicts(instances) {
		core.LogWarn(nil, "%s.", conflict)
	}
}

// warnEnvPublicURLConflicts warns about every instance whose own
// shared/pullin/.env sets a PUBLIC_URL other than the one chemOrc puts into
// its compose.orc.yml (see ProxyPublicURL). The eln image copies that
// .env to /chemotion/app/.env, but the variable set for the container wins:
// Rails loads .env with Dotenv.load, which never overrides the environment,
// and nmrium.sh reads ${PUBLIC_URL} before .env (bakery
// eln/additives/embed/scripts/{pgcartridge,nmrium}.sh). Only the image's own
// command-line tasks, which source .env into their shell, see the .env value.
func warnEnvPublicURLConflicts() {
	instances, err := core.GetInstances()
	if err != nil {
		return
	}
	for _, inst := range sortedInstances(instances) {
		raw, err := config.GetInstanceConfig(inst.Name, ".env")
		if err != nil {
			continue
		}
		userURL := envFilePublicURL(raw)
		ours := inst.PublicURL()
		if userURL == "" || strings.TrimRight(userURL, "/") == strings.TrimRight(ours, "/") {
			continue
		}
		core.LogWarn(nil, "The .env of %s sets PUBLIC_URL=%s, but chemOrc sets PUBLIC_URL=%s for its containers. The ELN uses %s (the container's setting wins over .env); only the image's command-line tasks read the .env value. Remove PUBLIC_URL from the .env (`%s instance settings config set .env -i %s`), or change the instance's address if %s is the one you want.",
			inst.Name, userURL, ours, ours, core.NameCLI, inst.Name, userURL)
	}
}

// envFilePublicURL returns the last PUBLIC_URL that a .env sets ("" if
// none), like nmrium.sh reads it: an `export ` prefix and quotes are
// dropped.
func envFilePublicURL(raw string) string {
	url := ""
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimPrefix(strings.TrimSpace(line), "export ")
		if value, ok := strings.CutPrefix(line, "PUBLIC_URL="); ok {
			url = strings.Trim(strings.TrimSpace(value), `'"`)
		}
	}
	return url
}

// proxyRoutes reports whether the proxy routes the instance givenName.
func proxyRoutes(givenName string) bool {
	instances, err := core.GetInstances()
	if err != nil {
		return false
	}
	for _, inst := range proxiedInstances(instances) {
		if inst.Name == givenName {
			return true
		}
	}
	return false
}
