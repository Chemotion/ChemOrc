package signin

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// shibbolethFront is the Apache the browsers reach, as the setup sees it:
// chemOrc's own proxy, or one of the institution.
type shibbolethFront struct {
	core.ShibbolethSettings
	proxy      proxy.ProxySettings
	configured bool // chemOrc's proxy is
	// ready: as far as chemOrc decides it, the Apache does Shibboleth.
	ready bool
}

// readShibbolethFront is the Apache in use. The IdP and the contact of
// chemOrc's own one are the proxy's.
func readShibbolethFront() shibbolethFront {
	f := shibbolethFront{ShibbolethSettings: core.ReadShibbolethSettings()}
	f.proxy, f.configured = proxy.ReadProxySettings()
	switch f.Apache {
	case core.ShibbolethApacheOwn:
		f.ready = f.IdpMetadata != ""
	case core.ShibbolethApacheReady:
		f.ready, f.IdpMetadata, f.IdpEntityID = true, "", ""
	default:
		f.Elsewhere = false
		f.ready, f.IdpMetadata, f.IdpEntityID, f.Contact = f.proxy.Shibboleth, f.proxy.IdpMetadata, f.proxy.IdpEntityID, f.proxy.ShibbolethContact
	}
	return f
}

// ask puts a question to this Apache. One on this machine may listen on the
// machine's public address only, which is tried after loopback.
func (f shibbolethFront) ask(q proxy.ProxyQuestion) (proxy.ProxyAnswer, error) {
	q.Elsewhere = f.Elsewhere
	answer, err := proxy.AskProxy(q)
	if err != nil && f.Own() && !f.Elsewhere {
		q.Elsewhere = true
		if answer, errPublic := proxy.AskProxy(q); errPublic == nil {
			return answer, nil
		}
	}
	return answer, err
}

// notReady says what is missing before anything about an instance can be done.
func (f shibbolethFront) notReady() error {
	if f.ready {
		return nil
	}
	if f.Apache == core.ShibbolethApacheOwn {
		return shibbolethError("%s doesn't know your IdP yet, so there are no files for your Apache", core.NameCLI)
	}
	return shibbolethError("the proxy isn't set up for Shibboleth yet")
}

// spMetadata is the service provider's metadata of the instance at
// accessAddress, as the Apache serves it.
func (f shibbolethFront) spMetadata(accessAddress string, timeout time.Duration) ([]byte, error) {
	answer, err := f.ask(proxy.ProxyQuestion{PublicURL: core.ProxyPublicURL(accessAddress), Path: core.ShibbolethMetadataPath, Timeout: timeout})
	who := "the proxy"
	if f.Own() {
		who = "your Apache"
	}
	if err != nil {
		return nil, shibbolethError("%s doesn't answer. Is it running? (%w)", who, err)
	}
	entityID, _ := describeSP(answer.Body)
	switch {
	case answer.Status != http.StatusOK || entityID == "":
		return nil, shibbolethError("%s gave no Shibboleth metadata for %s (it answered %d). Its Shibboleth service may still be starting, or is not set up for this address", who, core.GetHost(accessAddress), answer.Status)
	case f.Apache != core.ShibbolethApacheReady && entityID != proxy.ShibbolethEntityID(accessAddress):
		return nil, shibbolethError("%s answers for %s, not for %s. It doesn't use the current files yet", who, entityID, proxy.ShibbolethEntityID(accessAddress))
	}
	return answer.Body, nil
}

// describeSP is the entity ID in the metadata of a service provider, and the
// address it takes the IdP's answers at; "" for what isn't there.
func describeSP(metadata []byte) (entityID, answersTo string) {
	var doc struct {
		XMLName  xml.Name `xml:"EntityDescriptor"`
		EntityID string   `xml:"entityID,attr"`
		Answers  []struct {
			Binding  string `xml:"Binding,attr"`
			Location string `xml:"Location,attr"`
		} `xml:"SPSSODescriptor>AssertionConsumerService"`
	}
	if xml.NewDecoder(bytes.NewReader(metadata)).Decode(&doc) != nil {
		return "", ""
	}
	for _, a := range doc.Answers {
		if strings.HasSuffix(a.Binding, ":bindings:HTTP-POST") {
			return doc.EntityID, a.Location
		}
	}
	return doc.EntityID, ""
}

// ChooseShibbolethApache stores which Apache the browsers reach: one of
// core.ShibbolethApaches, elsewhere when it can't reach this machine's
// loopback address. It makes the files of that Apache. restart names the
// running instances whose port is published differently after a restart.
func ChooseShibbolethApache(apache string, elsewhere bool) (restart []string, err error) {
	done := core.ActionStart("shibboleth apache", "")
	defer func() { done(err, recover()) }()
	if !slices.Contains(core.ShibbolethApaches, apache) {
		return nil, shibbolethError("%q is no choice of an Apache. Use one of: %s", apache, strings.Join(core.ShibbolethApaches, ", "))
	}
	s := core.ReadShibbolethSettings()
	before := s
	s.Apache, s.Elsewhere = apache, elsewhere && apache != core.ShibbolethApacheChemOrc
	if s.Own() && proxy.ProxyConfigured() {
		return nil, shibbolethError("%s's own reverse proxy is set up, and the addresses of the instances follow it. Stop it (`%s system plugins proxy stop`) and move its folder %s away first",
			core.NameCLI, core.CommandForCLI, core.ProxyCompanion.Dir())
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would set the Apache of the Shibboleth sign-in to %s (elsewhere=%t).", s.Apache, s.Elsewhere)
		return nil, nil
	}
	if s == before {
		return nil, proxy.WriteOwnApacheFiles()
	}
	core.SetShibbolethSettings(s)
	if err := core.WriteConfig(false); err != nil {
		core.SetShibbolethSettings(before)
		return nil, err
	}
	core.LogDecision("", "shibboleth apache").Str("before", before.Apache).Str("choice", s.Apache).Bool("elsewhere", s.Elsewhere).Str("reason", "asked for").Msg("Chose the Apache of the Shibboleth sign-in.")
	restart = rewritePortBindings()
	return restart, proxy.WriteOwnApacheFiles()
}

// rewritePortBindings writes the compose.orc.yml of every instance again and
// names the running ones for which it changed.
func rewritePortBindings() (changed []string) {
	instances, err := core.GetInstances()
	if err != nil {
		return nil
	}
	for name, inst := range instances {
		dir := core.WorkPath(core.InstancesWord, inst.Name)
		if exists, _ := core.PathExists(core.JoinPath(dir, core.ComposeFilename)); !exists {
			continue
		}
		path := core.JoinPath(dir, core.OrcComposeFilename)
		before, _ := os.ReadFile(path)
		if err := compose.WriteOverrideCompose(name, map[string]string{"name": inst.Name, "accessAddress": inst.AccessAddress}); err != nil {
			core.LogWarn(err, "Could not update the port of %s", name)
			continue
		}
		if after, _ := os.ReadFile(path); !bytes.Equal(before, after) && core.InstanceStatus(name) == core.StatusUp {
			changed = append(changed, name)
		}
	}
	slices.Sort(changed)
	return changed
}

// enableOwnShibboleth makes the files for the institution's Apache for the
// IdP whose metadata is at source, or is content (a file's).
func enableOwnShibboleth(f shibbolethFront, source string, content []byte) (report proxy.IdpReport, err error) {
	if len(content) == 0 && !strings.Contains(source, "://") {
		if content, err = proxy.ReadIdpMetadataFile(source); err != nil {
			return report, err
		}
	}
	if len(content) > 0 {
		source, report, err = proxy.StoreIdpMetadata(proxy.OwnApacheFolder(), content)
	} else {
		report, err = proxy.CheckIdpMetadata(source)
	}
	if err != nil {
		return report, err
	}
	s := f.ShibbolethSettings
	s.IdpMetadata, s.IdpEntityID = strings.TrimSpace(source), report.EntityID
	core.LogDecision("", "shibboleth idp").Str("idp", report.EntityID).Str("source", source).Str("choice", "make files for the institution's Apache").Str("reason", "asked for").Msg("Setting your Apache's files up for the IdP.")
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would make the Shibboleth files for your Apache in %s.", proxy.OwnApacheFolder())
		return report, nil
	}
	core.SetShibbolethSettings(s)
	if err := core.WriteConfig(false); err != nil {
		return report, err
	}
	return report, proxy.WriteOwnApacheFiles()
}

// DisableShibboleth takes Shibboleth off: chemOrc's proxy becomes a plain
// Apache, and the files for an Apache of the institution go. stillOn names
// the instances whose ELN still shows the button. The instances, their
// accounts and what the institution's Apache has stay.
func DisableShibboleth() (stillOn []string, err error) {
	done := core.ActionStart("shibboleth off", "")
	defer func() { done(err, recover()) }()
	f := readShibbolethFront()
	if f.Apache == core.ShibbolethApacheReady {
		return nil, shibbolethError("your Apache has a Shibboleth of its own, which %s doesn't change. Switch the button off in the ELN, then remove the lines from your Apache", core.NameCLI)
	}
	if !f.ready {
		return nil, shibbolethError("Shibboleth is not set up")
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would take Shibboleth off.")
		return nil, nil
	}
	stillOn = shownButtons()
	core.LogDecision("", "shibboleth idp").Str("choice", "off").Strs("buttons_still_on", stillOn).Str("reason", "asked for").Msg("Taking Shibboleth off.")
	if f.Apache == core.ShibbolethApacheOwn {
		s := f.ShibbolethSettings
		s.IdpMetadata, s.IdpEntityID = "", ""
		core.SetShibbolethSettings(s)
		if err := core.WriteConfig(false); err != nil {
			return stillOn, err
		}
		return stillOn, proxy.WriteOwnApacheFiles()
	}
	wasRunning := len(proxy.OwnPorts()) > 0
	if err := proxy.ConfigureProxyAt(0, "apache", f.proxy.HTTPPort, f.proxy.HTTPSPort, f.proxy.SSL, f.proxy.SSLEmail, false, "", 0, "", nil); err != nil {
		return stillOn, err
	}
	if !wasRunning {
		return stillOn, nil
	}
	if err := proxy.StopProxy(); err != nil {
		return stillOn, err
	}
	return stillOn, proxy.StartProxy()
}

// ShownButtons are the routed instances whose ELN shows, or may show, the
// Shibboleth button: their Shibboleth address must stay behind a proxy that
// guards it. It fails closed: a running instance that can't be asked counts,
// and so does a stopped one that was set up for Shibboleth, since the ELN
// reads its setting only when it starts.
func ShownButtons() []string { return shownButtons() }

// instanceUp reports whether an instance runs; a variable for tests.
var instanceUp = func(name string) bool { return core.InstanceStatus(name) == core.StatusUp }

func shownButtons() (names []string) {
	instances, err := core.GetInstances()
	if err != nil {
		return nil
	}
	for _, name := range proxy.RoutedInstances(instances) {
		if !instanceUp(name) {
			if inst := instances[name]; inst.ShibbolethEnabled || inst.ShibbolethAppID != "" || inst.ShibbolethRegistration != nil {
				names = append(names, name)
			}
			continue
		}
		if button, err := elnButton(name); err != nil || button != "" {
			names = append(names, name)
		}
	}
	return names
}

// sendsToIdp: the answer to a request for the ELN's Shibboleth address
// without a session sends the browser to the IdP, so mod_shib guards it.
// addresses are the IdP's, none when the IdP isn't known.
func sendsToIdp(answer proxy.ProxyAnswer, publicURL string, addresses []string) error {
	if len(addresses) > 0 {
		return leadsTo(answer, addresses)
	}
	if answer.Status == http.StatusOK && bytes.Contains(answer.Body, []byte("SAMLRequest")) {
		return nil
	}
	if to, err := url.Parse(answer.Location); err == nil && answer.Location != "" {
		own := to.Host == "" || strings.EqualFold(to.Hostname(), core.GetHost(publicURL))
		if !own || strings.HasPrefix(to.Path, "/Shibboleth.sso/") {
			return nil
		}
		return core.ToError("the button leads to %s, not to the IdP", answer.Location)
	}
	return core.ToError("the Apache answered %d instead of sending the browser to the IdP", answer.Status)
}

// guarded asks the Apache for the ELN's Shibboleth address without a session.
// The ELN believes the headers of every request that gets there, so it is
// switched on only behind an Apache that sends such a request to the IdP.
func (f shibbolethFront) guarded(publicURL string, addresses []string) error {
	answer, err := f.ask(proxy.ProxyQuestion{PublicURL: publicURL, Path: core.ElnShibbolethCallbackPath})
	if err != nil {
		return core.ToError("the Apache doesn't answer (%w)", err)
	}
	return sendsToIdp(answer, publicURL, addresses)
}

// refusesForged sends what somebody without an account at the IdP could send:
// a request that says itself who signs in, as a person who doesn't exist. The
// ELN would offer them an account; mod_shib refuses the request or sends it
// to the IdP.
func (f shibbolethFront) refusesForged(publicURL string, addresses []string) error {
	raw := make([]byte, 8)
	_, _ = rand.Read(raw)
	nobody := "nobody-" + hex.EncodeToString(raw) + "@example.org"
	headers := map[string]string{"Shib-Session-ID": "_" + hex.EncodeToString(raw), "Shib-Application-ID": "default", "eppn": nobody, "mail": nobody, "givenName": "Nobody", "sn": "Nobody"}
	for _, path := range []string{core.ElnShibbolethCallbackPath, core.ElnShibbolethCallbackPath + "/"} {
		answer, err := f.ask(proxy.ProxyQuestion{PublicURL: publicURL, Path: path, Headers: headers})
		if err != nil {
			return core.ToError("not tested: the Apache doesn't answer (%w)", err)
		}
		if answer.Status < http.StatusBadRequest && sendsToIdp(answer, publicURL, addresses) != nil {
			return errors.New("DANGER: a request with made-up names reached the ELN, so anybody can sign in as any user. Switch the sign-in off until your Apache uses the lines for this address")
		}
	}
	return nil
}

// elnPortOpen is the first of this machine's network addresses at which the
// port answers, "" when only this machine itself reaches it. A seam for tests.
var elnPortOpen = func(port uint64) string {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, a := range addresses {
		ipNet, ok := a.(*net.IPNet)
		if !ok || !ipNet.IP.IsGlobalUnicast() {
			continue
		}
		address := net.JoinHostPort(ipNet.IP.String(), strconv.FormatUint(port, 10))
		conn, err := net.DialTimeout("tcp", address, time.Second)
		if err == nil {
			conn.Close()
			return address
		}
	}
	return ""
}

// checkPort: nobody reaches the ELN past the Apache. good is the text when
// nothing is wrong.
func (f shibbolethFront) checkPort(port uint64) (good string, err error) {
	if f.Elsewhere {
		return core.ToSprintf("Your Apache needs port %d of this machine. Only that Apache may reach it: whoever else does can sign in as any user. %s can't test your firewall from here.", port, core.NameCLI), nil
	}
	if open := elnPortOpen(port); open != "" {
		return "", core.ToError("DANGER: the ELN answers at %s without the Apache, so whoever reaches that address can sign in as any user. Restart the instance; if it stays open, publish the port on %s only", open, core.LoopbackAddress)
	}
	return core.ToSprintf("Port %d of the ELN is open on this machine only.", port), nil
}
