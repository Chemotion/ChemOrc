package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/Chemotion/chemOrc/engine/signin"
	"github.com/gomarten/marten"
)

// certificateBody is the user's own certificate in a request: the content of
// the PEM files.
type certificateBody struct {
	Certificate string `json:"certificate"`
	Key         string `json:"key"`
	Chain       string `json:"chain"`
}

func (b certificateBody) custom() proxy.CustomCertificate {
	return proxy.CustomCertificate{Certificate: []byte(b.Certificate), Key: []byte(b.Key), Chain: []byte(b.Chain)}
}

// handleCheckProxyCertificate describes a certificate before it is used.
// Nothing is stored; the answer and the log never hold the key.
func handleCheckProxyCertificate(c *marten.Ctx) error {
	var req certificateBody
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	report, err := proxy.CheckCustomCertificate(req.custom())
	if err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(report)
}

func handleGetProxyStatus(c *marten.Ctx) error {
	status, err := proxy.ProxyStatus()
	if err != nil {
		return c.ServerError(err.Error())
	}
	// sslEmail: the address given to Let's Encrypt before, "" when none;
	// letsEncryptEmailHelp and letsEncryptHostHelp: what the CLI says when it
	// asks for it. customCertificateHelp: the same for a custom certificate.
	// airgapped: the dashboard hides Let's Encrypt then, as the CLI does.
	// type: the configured proxy ("" when none); dashboardPath: where this
	// server serves Traefik's dashboard (tool-proxy.go), only for Traefik;
	// dashboardDefaultPort: the port the form offers for it.
	proxyType, _ := proxy.DetectProxyType()
	dashboardPath := ""
	if proxyType == "traefik" {
		dashboardPath = core.TraefikDashboardBasePath + "/"
	}
	settings, configured := proxy.ReadProxySettings()
	answer := marten.M{
		"status": status, "sslEmail": settings.SSLEmail, "letsEncryptEmailHelp": proxy.LetsEncryptEmailHelp, "letsEncryptHostHelp": proxy.LetsEncryptHostHelp, "customCertificateHelp": proxy.CustomCertificateHelp, "airgapped": core.Airgapped(),
		"type": proxyType, "dashboardPath": dashboardPath, "dashboardDefaultPort": core.TraefikDashboardDefaultPort,
	}
	// configured: what the proxy is set to, which the form starts from;
	// absent while there is none.
	if configured {
		answer["configured"] = marten.M{
			"proxyType": settings.Type, "httpPort": settings.HTTPPort, "httpsPort": settings.HTTPSPort, "sslType": settings.SSL, "dashboardPort": settings.DashboardPort,
			// the form only says that Shibboleth ends with another type
			"shibboleth": settings.Shibboleth,
		}
	}
	// shared: what containers of your own need to be routed by Traefik
	// (network, label), and otherContainers: those that use it now; only
	// with Traefik.
	if proxyType == "traefik" {
		others, errOthers := proxy.OtherContainers()
		if errOthers != nil || others == nil {
			others = []string{}
		}
		answer["shared"] = marten.M{"network": proxy.SharedNetworkName(), "label": proxy.RouteLabel(), "otherContainers": others}
	}
	// certificate: the user's own one in proxy/ssl, absent when there is none.
	if report, ok := proxy.CurrentCustomCertificate(); ok {
		answer["certificate"] = report
	}
	return c.OK(answer)
}

func handleStartProxy(c *marten.Ctx) error {
	if err := proxy.StartProxy(); err != nil {
		return proxyStartFailed(c, err)
	}
	return c.OK(marten.M{"status": "success"})
}

// proxyStartFailed answers a failed start; wentBack says that the former
// proxy runs again, so what the page shows of the settings is out of date.
func proxyStartFailed(c *marten.Ctx, err error) error {
	return c.JSON(http.StatusInternalServerError, marten.M{"error": err.Error(), "wentBack": errors.Is(err, proxy.ErrWentBack)})
}

// forceBody is the optional body of stop and remove: {"force": true} lets
// Traefik stop or go while containers that are not chemOrc's use it.
type forceBody struct {
	Force bool `json:"force"`
}

// bindForce reads forceBody; an empty body is no force.
func bindForce(c *marten.Ctx) (bool, error) {
	var req forceBody
	if err := bindOptional(c, &req); err != nil {
		return false, err
	}
	return req.Force, nil
}

// otherContainersConflict answers 409 with the containers that use Traefik
// ("otherContainers"), which the dashboard asks the user to confirm; false
// when err is not about them.
func otherContainersConflict(c *marten.Ctx, err error) (bool, error) {
	others, ok := errors.AsType[*proxy.OtherContainersError](err)
	if !ok {
		return false, nil
	}
	return true, c.JSON(http.StatusConflict, marten.M{"error": err.Error(), "confirm": "otherContainers", "otherContainers": others.Names})
}

func handleStopProxy(c *marten.Ctx) error {
	force, err := bindForce(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	if err := proxy.CheckOtherContainers("stops", force); err != nil {
		if conflict, errAnswer := otherContainersConflict(c, err); conflict {
			return errAnswer
		}
		return c.ServerError(err.Error())
	}
	if err := proxy.StopProxy(); err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"status": "success"})
}

// handleRemoveProxy takes the proxy away (proxy.RemoveProxy), after the same
// checks as the CLI: no Shibboleth on it, no ELN showing the Shibboleth
// button, and the other containers on Traefik confirmed. restartInstances:
// the running instances that keep the proxy's address until restarted.
func handleRemoveProxy(c *marten.Ctx) error {
	force, err := bindForce(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	settings, ok := proxy.ReadProxySettings()
	if !ok {
		return c.BadRequest("no reverse proxy is set up")
	}
	if settings.Shibboleth {
		return c.BadRequest(proxy.ErrProxyShibboleth.Error())
	}
	if shown := signin.ShownButtons(); len(shown) > 0 {
		return c.BadRequest(fmt.Sprintf("The ELN of %s shows the Shibboleth button, or may show it when it starts again (a stopped instance set up for Shibboleth, or one that doesn't answer). Switch it off first (Plugins → Sign-in → Shibboleth).", strings.Join(shown, ", ")))
	}
	if err := proxy.CheckOtherContainers("is removed", force); err != nil {
		if conflict, errAnswer := otherContainersConflict(c, err); conflict {
			return errAnswer
		}
		return c.ServerError(err.Error())
	}
	restart, err := proxy.RemoveProxy()
	if err != nil {
		return c.ServerError(err.Error())
	}
	if restart == nil {
		restart = []string{}
	}
	return c.OK(marten.M{"status": "success", "restartInstances": restart})
}

func handleConfigureProxy(c *marten.Ctx) error {
	var req struct {
		ProxyType string `json:"proxyType"`
		HTTPPort  int    `json:"httpPort"`
		HTTPSPort int    `json:"httpsPort"`
		// DashboardPort: Traefik's dashboard, on this machine's loopback
		// address; 0 (absent) keeps the one it has, else takes a free one.
		DashboardPort int    `json:"dashboardPort"`
		SSL           bool   `json:"ssl"`
		SSLType       string `json:"sslType"`
		SSLEmail      string `json:"sslEmail"`
		// Certificate: the user's own one, for sslType custom; absent keeps
		// the one there.
		Certificate *certificateBody `json:"certificate"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}

	sslType := req.SSLType
	if sslType == "" {
		if req.SSL {
			sslType = core.SSLSelfSigned
		} else {
			sslType = core.SSLNone
		}
	}

	var certificate *proxy.CustomCertificate
	if req.Certificate != nil {
		if sslType != core.SSLCustom {
			return c.BadRequest("a certificate of your own needs sslType " + core.SSLCustom)
		}
		given := req.Certificate.custom()
		if _, err := proxy.CheckCustomCertificate(given); err != nil {
			return c.BadRequest(err.Error())
		}
		certificate = &given
	}
	if sslType == core.SSLLetsEncrypt {
		if err := proxy.CheckLetsEncrypt(req.SSLEmail); err != nil {
			return c.BadRequest(err.Error())
		}
	}

	// The same check as the command line's: ports in use or a tool's are
	// refused before anything is written. The ports the running proxy holds
	// itself are no collision.
	ownPorts := proxy.OwnPorts()
	if err := proxy.CheckPorts(req.ProxyType, req.HTTPPort, req.HTTPSPort, req.DashboardPort, sslType); err != nil {
		return c.BadRequest(err.Error())
	}

	before, _ := proxy.ReadProxySettings()
	oldType := before.Type
	if err := proxy.CheckTypeSwitch(oldType, req.ProxyType); err != nil {
		return c.BadRequest(err.Error())
	}
	// Shibboleth has a guide of its own: here it stays as it is.
	shibboleth := req.ProxyType == "apache" && before.Shibboleth && !core.Airgapped()
	want := proxy.ProxySettings{
		Type: req.ProxyType, HTTPPort: req.HTTPPort, HTTPSPort: req.HTTPSPort, DashboardPort: req.DashboardPort,
		SSL: sslType, SSLEmail: req.SSLEmail,
		Shibboleth: shibboleth, IdpMetadata: before.IdpMetadata, ShibbolethKeyBits: before.ShibbolethKeyBits, ShibbolethContact: before.ShibbolethContact,
	}
	if err := proxy.ConfigureProxy(want, certificate); err != nil {
		return c.ServerError(err.Error())
	}
	// A running proxy is started again: its container keeps the old settings
	// until then.
	restarted := len(ownPorts) > 0
	if restarted {
		if err := proxy.RestartProxy(); err != nil {
			return proxyStartFailed(c, err)
		}
	}
	// proxiedInstances: the instances whose public address (PUBLIC_URL) now
	// is the proxy's — running ones see it only once restarted, which the
	// dashboard says, as the CLI does after configure.
	proxied := proxy.ProxiedInstances()
	if proxied == nil {
		proxied = []string{}
	}
	// warnings: what may keep an instance from a trusted certificate (the
	// CLI prints them from the log).
	warnings := []string{}
	if settings, ok := proxy.ReadProxySettings(); ok {
		warnings = append(warnings, proxy.ProxyWarnings(settings)...)
	}
	// restartInstances: the running instances that the proxy can't reach until
	// they are restarted, because it is new or of another type.
	restartInstances := proxy.InstancesToRestart(oldType)
	if restartInstances == nil {
		restartInstances = []string{}
	}
	return c.OK(marten.M{"status": "success", "restarted": restarted, "proxiedInstances": proxied, "restartInstances": restartInstances, "warnings": warnings})
}
