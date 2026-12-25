package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// The guided OpenID Connect (OIDC) sign-in of an ELN. It works with any
// reverse proxy, or none: only the address of the instance counts, because
// the provider sends the user back to it. The steps and checks are those of
// the Shibboleth setup (SetupStep, ShibbolethCheck).

// ELNOIDC is what the ELN's own setting (userProvider, openid_connect) says.
// The client secret is never part of it: only whether one is stored.
type ELNOIDC struct {
	Enable    bool   `json:"enable"`
	Label     string `json:"label"`
	Issuer    string `json:"issuer"`
	ClientID  string `json:"clientId"`
	HasSecret bool   `json:"hasSecret"`
	// RedirectURI is where the ELN lets the provider send users back to.
	RedirectURI string `json:"redirectUri"`
}

// OIDCProvider is what a provider says about itself at
// <issuer>/.well-known/openid-configuration, as far as the ELN needs it.
type OIDCProvider struct {
	Issuer                string   `json:"issuer"`
	Scheme                string   `json:"scheme"`
	Host                  string   `json:"host"`
	AuthorizationEndpoint string   `json:"authorizationEndpoint"`
	TokenEndpoint         string   `json:"tokenEndpoint"`
	UserinfoEndpoint      string   `json:"userinfoEndpoint,omitempty"`
	Warnings              []string `json:"warnings"`
}

// OIDCInstance is the setup of one instance.
type OIDCInstance struct {
	Name        string  `json:"name"`
	Address     string  `json:"address"`
	Up          bool    `json:"up"`
	RedirectURI string  `json:"redirectUri"`
	MailSubject string  `json:"mailSubject"`
	MailBody    string  `json:"mailBody"`
	SignIn      ELNOIDC `json:"signIn"`
	// OtherSignIns are other sign-in services switched on in the ELN.
	OtherSignIns []string    `json:"otherSignIns"`
	Accounts     int         `json:"accounts"` // that have signed in with OpenID Connect
	Steps        []SetupStep `json:"steps"`
}

// OIDCGuide is the setup of every instance.
type OIDCGuide struct {
	Instances    []OIDCInstance `json:"instances"`
	Scopes       string         `json:"scopes"`
	DefaultLabel string         `json:"defaultLabel"`
}

// OIDCCheck is the result of one check of the finished setup.
type OIDCCheck = ShibbolethCheck

// ErrOIDCSetup is what every error of the setup matches that the user can do
// something about; the error itself says what.
var ErrOIDCSetup = errors.New("the OpenID Connect setup can't go on like this")

type oidcSetupError struct{ reason error }

func (e oidcSetupError) Error() string        { return e.reason.Error() }
func (e oidcSetupError) Is(target error) bool { return target == ErrOIDCSetup }
func (e oidcSetupError) Unwrap() error        { return e.reason }

func oidcError(format string, args ...any) error {
	return oidcSetupError{core.ToError(format, args...)}
}

// oidcAddressProblem says why an address of an instance is no good for the
// sign-in, "" if it is: the provider sends the user's browser back to it, so
// it has to be https. Only the machine itself may use http, for trying things
// out.
func oidcAddressProblem(address string) string {
	u, err := url.Parse(address)
	switch {
	case address == "" || err != nil || u.Hostname() == "":
		return "The instance has no usable address."
	case u.Scheme == "https":
		return ""
	case u.Scheme == "http" && core.IsLocalHost(u.Hostname()):
		return ""
	}
	return "The address " + address + " is not https. Providers send the user back to it, and almost all refuse an address without HTTPS. Give the instance an https address first."
}

// oidcRedirectURI is where the provider sends the user back to.
func oidcRedirectURI(address string) string {
	return strings.TrimRight(address, "/") + core.ELNOIDCCallbackPath
}

// oidcAddress is the address an instance is reached at, with any proxy.
func oidcAddress(inst core.Instance) string {
	return inst.PublicURL()
}

// registrationMail is the text for the people who run the provider.
func (s *OIDCInstance) registrationMail() {
	s.MailSubject = "Registration of an OpenID Connect client: " + core.GetHost(s.Address)
	s.MailBody = strings.Join([]string{
		"Hello,",
		"",
		"we run a Chemotion ELN, an electronic lab notebook, at " + s.Address + ". Our users should sign in to it with their account at your service. Please register it as an OpenID Connect client:",
		"",
		"  Redirect URI:     " + s.RedirectURI,
		"  Client type:      confidential (with a client secret)",
		"  Flow:             authorization code",
		"  Scopes:           " + core.OIDCScopes,
		"",
		"The ELN reads the e-mail address, the given name and the family name of the user. It recognises its users by the e-mail address alone, so please pass on only addresses that you have verified.",
		"",
		"Please send us the client ID, the client secret and the issuer address (the address that has /.well-known/openid-configuration below it).",
		"",
		"Is there a test account we can use?",
		"",
		"Thank you and best regards",
		"",
	}, "\n")
}

// ReadOIDCProvider reads what the provider with this issuer says about
// itself, and refuses what the ELN cannot work with. The ELN always uses
// https, the scopes "openid email profile" and the authorization
// code flow.
func ReadOIDCProvider(issuer string) (OIDCProvider, error) {
	issuer = strings.TrimSpace(issuer)
	u, err := url.Parse(issuer)
	switch {
	case issuer == "":
		return OIDCProvider{}, oidcError("the issuer is empty. It is an https address, as the provider gives it, such as %s", core.OIDCIssuerExample)
	case err != nil || u.Host == "" || u.Scheme == "":
		return OIDCProvider{}, oidcError("the issuer %q is no address. It is an https address, as the provider gives it, such as %s", issuer, core.OIDCIssuerExample)
	case u.Scheme != "https":
		return OIDCProvider{}, oidcError("the issuer has to be an https address: the provider's keys and your users' data travel there")
	case u.User != nil:
		return OIDCProvider{}, oidcError("the issuer may not have a user name or password in it")
	case u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(issuer, "#"):
		return OIDCProvider{}, oidcError("the issuer may not have a query (?...) or a fragment (#...) in it")
	case u.Hostname() == "":
		return OIDCProvider{}, oidcError("the issuer %q names no host", issuer)
	}
	body, status, err := fetchOIDCDocument(strings.TrimRight(issuer, "/") + core.OIDCDiscoveryPath)
	switch {
	case err != nil:
		return OIDCProvider{}, oidcError("could not read the description of the provider at %s%s: %w", strings.TrimRight(issuer, "/"), core.OIDCDiscoveryPath, err)
	case status != http.StatusOK:
		return OIDCProvider{}, oidcError("the provider answered %d at %s%s. Is the issuer right? It is the address that has %s below it", status, strings.TrimRight(issuer, "/"), core.OIDCDiscoveryPath, core.OIDCDiscoveryPath)
	case len(body) > core.OIDCDiscoveryMaxBytes:
		return OIDCProvider{}, oidcError("the description of the provider is larger than %d KiB, which no provider's is", core.OIDCDiscoveryMaxBytes>>10)
	}
	var doc struct {
		Issuer                string   `json:"issuer"`
		AuthorizationEndpoint string   `json:"authorization_endpoint"`
		TokenEndpoint         string   `json:"token_endpoint"`
		UserinfoEndpoint      string   `json:"userinfo_endpoint"`
		ResponseTypes         []string `json:"response_types_supported"`
		Scopes                []string `json:"scopes_supported"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return OIDCProvider{}, oidcError("what the provider answered at %s is no JSON. A web page is not the description of a provider", core.OIDCDiscoveryPath)
	}
	if doc.Issuer != issuer {
		if strings.TrimRight(doc.Issuer, "/") == strings.TrimRight(issuer, "/") {
			return OIDCProvider{}, oidcError("the provider names itself %q, not %q: the two differ by a slash at the end. Use exactly %q", doc.Issuer, issuer, doc.Issuer)
		}
		return OIDCProvider{}, oidcError("the provider names itself %q, not %q. Use the issuer the provider gave you; the ELN refuses answers from another one", doc.Issuer, issuer)
	}
	provider := OIDCProvider{Issuer: issuer, Scheme: "https", Host: u.Hostname(), Warnings: []string{}}
	for _, e := range []struct {
		name, value string
		target      *string
	}{{"authorization_endpoint", doc.AuthorizationEndpoint, &provider.AuthorizationEndpoint}, {"token_endpoint", doc.TokenEndpoint, &provider.TokenEndpoint}} {
		if err := oidcEndpointProblem(e.name, e.value); err != nil {
			return OIDCProvider{}, err
		}
		*e.target = e.value
	}
	if doc.UserinfoEndpoint != "" {
		if err := oidcEndpointProblem("userinfo_endpoint", doc.UserinfoEndpoint); err != nil {
			return OIDCProvider{}, err
		}
		provider.UserinfoEndpoint = doc.UserinfoEndpoint
	}
	if len(doc.ResponseTypes) > 0 && !slices.Contains(doc.ResponseTypes, "code") {
		return OIDCProvider{}, oidcError("the provider offers no authorization code flow (it lists %s). The ELN can use only that", strings.Join(doc.ResponseTypes, ", "))
	}
	if len(doc.Scopes) > 0 {
		if !slices.Contains(doc.Scopes, "openid") {
			return OIDCProvider{}, oidcError("the provider does not list the scope \"openid\" (it lists %s). It is no OpenID Connect provider then", strings.Join(doc.Scopes, ", "))
		}
		for _, scope := range []string{"email", "profile"} {
			if !slices.Contains(doc.Scopes, scope) {
				provider.Warnings = append(provider.Warnings, "The provider does not list the scope \""+scope+"\", which the ELN asks for. Sign-in may fail or lack data.")
			}
		}
	}
	return provider, nil
}

// oidcEndpointProblem checks an address the provider names.
func oidcEndpointProblem(name, value string) error {
	u, err := url.Parse(value)
	if value == "" || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return oidcError("the provider's %s is %q, which is no https address", name, value)
	}
	return nil
}

// fetchOIDCDocument asks for a provider's description: https only, a
// redirect is not followed, the certificate is checked, and no more than the
// size limit (plus a byte, to see it is exceeded) is read. A seam for tests.
var fetchOIDCDocument = func(address string) (body []byte, status int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), core.NetTimeouts.Request)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	client := core.NetClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err = io.ReadAll(io.LimitReader(resp.Body, core.OIDCDiscoveryMaxBytes+1))
	return body, resp.StatusCode, err
}

// elnOIDCState is what the ELN's database says about signing in.
type elnOIDCState struct {
	Settings *ELNOIDC `json:"settings"`
	Others   []string `json:"others"`
	Accounts int      `json:"accounts"`
}

// elnOIDCQuery answers only whether a secret is stored, never the secret, and
// never reads the settings of other services: they hold secrets too.
const elnOIDCQuery = `WITH p AS (SELECT CASE WHEN jsonb_typeof(configs) = 'object' THEN configs ELSE '{}'::jsonb END AS c FROM matrices WHERE name = 'userProvider' AND deleted_at IS NULL)
SELECT json_build_object(
'settings', (SELECT json_build_object('enable', coalesce(c->'openid_connect'->'enable' = 'true'::jsonb, false), 'label', coalesce(c->'openid_connect'->>'label', ''), 'issuer', coalesce(c->'openid_connect'->>'issuer', ''), 'clientId', coalesce(c->'openid_connect'->>'client_id', ''), 'hasSecret', coalesce(c->'openid_connect'->>'client_secret', '') <> '', 'redirectUri', coalesce(c->'openid_connect'->>'redirect_uri', '')) FROM p WHERE jsonb_typeof(c->'openid_connect') = 'object'),
'others', (SELECT coalesce(json_agg(e.key ORDER BY e.key), '[]'::json) FROM p, jsonb_each(p.c) e WHERE jsonb_typeof(e.value) = 'object' AND e.value->'enable' = 'true'::jsonb AND e.key NOT IN ('openid_connect', 'extra_rules')),
'accounts', (SELECT count(*) FROM users WHERE deleted_at IS NULL AND providers ? 'openid_connect'))`

// readELNOIDC asks the instance's database.
func readELNOIDC(givenName string) (elnOIDCState, error) {
	var found elnOIDCState
	dir := core.WorkPath(core.InstancesWord, core.GetInternalName(givenName))
	out, err := core.ExecCommandDir(dir, nil, core.Virtualizer, "compose", "exec", "-T", core.ServiceDB,
		"psql", "-X", "-U", "postgres", "-d", core.ElnDatabaseName, "-v", "ON_ERROR_STOP=1", "-tA", "-c", elnOIDCQuery)
	if err != nil {
		return found, core.ToError("could not read the sign-in settings of %s: %w", givenName, err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &found); err != nil {
		return found, core.ToError("could not understand the sign-in settings of %s: %w", givenName, err)
	}
	if found.Others == nil {
		found.Others = []string{}
	}
	return found, nil
}

// elnOIDCButton asks the running ELN for the label of its OpenID Connect
// button, "" when it shows none: the ELN reads its setting only when it
// starts. It asks the instance's own published port. A seam for tests.
var elnOIDCButton = func(givenName string) (label string, err error) {
	client := core.NetClient()
	client.Timeout = core.ShibbolethCheckTimeout
	resp, err := client.Get(strings.TrimRight(core.InstancePingURL(givenName), "/") + core.ELNSignInServicesPath)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the ELN answered %s", resp.Status)
	}
	var answer struct {
		Providers map[string]struct {
			Label string `json:"label"`
		} `json:"omniauth_providers"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, core.IdpMetadataMaxBytes)).Decode(&answer); err != nil {
		return "", err
	}
	button, ok := answer.Providers[core.ELNOIDCKey]
	if !ok {
		return "", nil
	}
	if button.Label == "" {
		return core.OIDCDefaultLabel, nil
	}
	return button.Label, nil
}

// oidcStartAnswer is what the ELN answers to the start of a sign-in.
type oidcStartAnswer struct {
	Status   int
	Location string
}

// elnOIDCStart asks the ELN where its button leads, without following it. It
// asks the instance's own published port, not the proxy: it works the same
// with any proxy. A seam for tests.
var elnOIDCStart = func(givenName string) (oidcStartAnswer, error) {
	client := core.NetClient()
	client.Timeout = core.ShibbolethCheckTimeout
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Get(strings.TrimRight(core.InstancePingURL(givenName), "/") + core.ELNOIDCStartPath)
	if err != nil {
		return oidcStartAnswer{}, err
	}
	defer resp.Body.Close()
	return oidcStartAnswer{Status: resp.StatusCode, Location: resp.Header.Get("Location")}, nil
}

// OIDCSetup says how far the OpenID Connect sign-in of every instance is. It
// changes nothing.
func OIDCSetup() (OIDCGuide, error) {
	guide := OIDCGuide{Instances: []OIDCInstance{}, Scopes: core.OIDCScopes, DefaultLabel: core.OIDCDefaultLabel}
	instances, err := core.GetInstances()
	if err != nil {
		return guide, err
	}
	for _, name := range slices.Sorted(maps.Keys(instances)) {
		inst := OIDCInstance{Name: name, Address: oidcAddress(instances[name]), OtherSignIns: []string{}, SignIn: ELNOIDC{Label: core.OIDCDefaultLabel}}
		inst.RedirectURI = oidcRedirectURI(inst.Address)
		inst.Up = core.InstanceStatus(name) == core.StatusUp
		button := ""
		var errELN error
		if inst.Up {
			var found elnOIDCState
			if found, errELN = readELNOIDC(name); errELN == nil {
				if found.Settings != nil {
					inst.SignIn = *found.Settings
					if inst.SignIn.Label == "" {
						inst.SignIn.Label = core.OIDCDefaultLabel
					}
				}
				inst.OtherSignIns, inst.Accounts = found.Others, found.Accounts
				button, errELN = elnOIDCButton(name)
			}
			if errELN != nil {
				core.LogWarn(errELN, "Could not ask the ELN of %s about its OpenID Connect sign-in", name)
			}
		}
		inst.registrationMail()
		inst.Steps = []SetupStep{oidcAddressStep(inst), oidcRegisterStep(inst), oidcSignInStep(inst, button, errELN), oidcTestStep(inst, button)}
		guide.Instances = append(guide.Instances, inst)
	}
	return guide, nil
}

func oidcAddressStep(inst OIDCInstance) SetupStep {
	step := SetupStep{Key: "address", Title: "Give the instance an https address", State: StepDone}
	if problem := oidcAddressProblem(inst.Address); problem != "" {
		step.State, step.Text = StepProblem, problem
		return step
	}
	step.Text = "The provider sends users back to " + inst.RedirectURI + "."
	if strings.HasPrefix(inst.Address, "http://") {
		step.Text += " This address is fit for trying things out on this machine only: most providers refuse it for real use."
	}
	return step
}

func oidcRegisterStep(inst OIDCInstance) SetupStep {
	step := SetupStep{Key: "register", Title: "Register the ELN with the provider", State: StepTodo}
	switch {
	case inst.SignIn.ClientID != "" && inst.SignIn.HasSecret:
		step.State, step.Text = StepDone, "A client ID and a client secret are saved in the ELN."
	case oidcAddressProblem(inst.Address) != "":
		step.Text = "This comes after the instance has an https address."
	default:
		step.Text = "Send the people who run the provider the text below, or register the ELN yourself if you may. You get a client ID and a client secret."
	}
	return step
}

// oidcMailWarning is what an administrator has to know before switching the
// sign-in on: the ELN compares nothing but the e-mail address, and does not
// look at the provider's email_verified.
const oidcMailWarning = "The ELN recognises people by the e-mail address the provider sends, and does not check that the provider has verified it: use only a provider whose users can't enter somebody else's address."

// oldReturnAddress: the ELN names another return address than the one the
// instance's address makes now.
func (inst OIDCInstance) oldReturnAddress() bool {
	return inst.SignIn.RedirectURI != "" && inst.SignIn.RedirectURI != inst.RedirectURI
}

func oidcSignInStep(inst OIDCInstance, button string, err error) SetupStep {
	step := SetupStep{Key: "sign-in", Title: "Switch the sign-in on in the ELN", State: StepTodo}
	switch {
	case !inst.Up:
		step.Text = "The instance is off. Turn it on to see and change its sign-in."
	case err != nil:
		step.State, step.Text = StepWaiting, "The ELN doesn't answer yet. It may still be starting."
	case inst.SignIn.Enable && inst.oldReturnAddress():
		step.State, step.Text = StepProblem, "The instance's address has changed: the provider is still told to send users back to "+inst.SignIn.RedirectURI+". Have the new redirect URI registered with the provider, save the sign-in again and restart the instance."
	case inst.SignIn.Enable && button == inst.SignIn.Label:
		step.State, step.Text = StepDone, "The start page has the button \"Login with "+button+"\". "+oidcMailWarning
	case inst.SignIn.Enable || button != "":
		step.State, step.Text = StepWaiting, "The setting is saved. Restart the instance: the ELN reads it only when it starts."
	case inst.SignIn.ClientID != "":
		step.Text = "The sign-in is saved but switched off."
	default:
		step.Text = "The ELN shows no OpenID Connect button yet. Give it the issuer, the client ID and the client secret, and restart the instance. " + oidcMailWarning
	}
	return step
}

func oidcTestStep(inst OIDCInstance, button string) SetupStep {
	step := SetupStep{Key: "test", Title: "Try it", State: StepTodo}
	switch {
	case inst.Accounts == 1:
		step.State, step.Text = StepDone, "1 account has signed in with OpenID Connect."
	case inst.Accounts > 1:
		step.State, step.Text = StepDone, core.ToSprintf("%d accounts have signed in with OpenID Connect.", inst.Accounts)
	case button == "":
		step.Text = "This comes after the ELN shows its button."
	default:
		step.Text = "Nobody has signed in with OpenID Connect yet. Run the checks, then sign in yourself in a private browser window."
	}
	return step
}

// elnOIDCScript lays the given keys over the ELN's setting, through the ELN's
// own model; a key that is null is taken out. Other sign-in services and
// other keys (icon, a stored secret) stay. It prints no setting.
const elnOIDCScript = `require 'json'
d = JSON.parse(STDIN.read)
m = Matrice.find_or_initialize_by(name: 'userProvider')
all = m.configs.is_a?(Hash) ? m.configs : {}
own = all['openid_connect'].is_a?(Hash) ? all['openid_connect'] : {}
new = own.merge(d).compact
m.configs = all.merge('openid_connect' => new)
m.save!
puts(new == own ? 'same' : 'saved')`

// writeELNOIDC puts block into the ELN's setting userProvider, under the key
// "openid_connect", over what is there: a key that is not in block stays, a
// key whose value is nil is taken out, other sign-in services stay as they
// are. An empty secret leaves the stored client secret alone. It says whether
// anything is different now. The secret goes to the ELN on standard input
// only: an argument could be read in the process list. A seam for tests.
var writeELNOIDC = func(givenName string, block map[string]any, secret string) (changed bool, err error) {
	keys := maps.Clone(block)
	if secret != "" {
		keys["client_secret"] = secret
	}
	input, err := json.Marshal(keys)
	if err != nil {
		return false, err
	}
	out, err := compose.RunRailsCommand(givenName, core.PrimaryService, elnOIDCScript, input)
	if err != nil {
		return false, err
	}
	if out != "saved" && out != "same" {
		return false, core.ToError("the ELN of %s did not confirm the change of its sign-in", givenName)
	}
	return out == "saved", nil
}

// oidcSecretProblem says why a client secret is not accepted, without quoting it.
func oidcSecretProblem(secret string) string {
	switch {
	case len(secret) > core.OIDCSecretMaxLength:
		return core.ToSprintf("The client secret is longer than %d characters.", core.OIDCSecretMaxLength)
	case strings.IndexFunc(secret, unicode.IsControl) >= 0:
		return "The client secret has a line break or another control character in it. Give only the secret itself."
	}
	return ""
}

// scrubSecret takes a secret out of an error's text.
func scrubSecret(err error, secret string) error {
	if err == nil || secret == "" || !strings.Contains(err.Error(), secret) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), secret, "[hidden]"))
}

// oidcInstanceFit is the address of an instance, if the sign-in can work
// with it.
func oidcInstanceFit(givenName string) (core.Instance, string, error) {
	instances, err := core.GetInstances()
	if err != nil {
		return core.Instance{}, "", err
	}
	inst, ok := instances[givenName]
	if !ok {
		return core.Instance{}, "", oidcError("there is no instance named %q", givenName)
	}
	address := oidcAddress(inst)
	if problem := oidcAddressProblem(address); problem != "" {
		return inst, address, oidcError("%s", problem)
	}
	return inst, address, nil
}

// SetELNOIDC changes the ELN's setting of the OpenID Connect sign-in. The
// issuer is read first, and anything the ELN cannot work with is refused. An
// empty secret keeps the stored one; there has to be one. Other sign-in
// services stay. changed says whether anything is different now; the ELN
// reads it when it starts. The secret is never logged or returned.
func SetELNOIDC(givenName string, s ELNOIDC, secret string) (changed bool, err error) {
	done := core.ActionStart("oidc sign-in", givenName)
	defer func() { err = scrubSecret(err, secret); done(err, recover()) }()
	s.Label, s.Issuer, s.ClientID = strings.TrimSpace(s.Label), strings.TrimSpace(s.Issuer), strings.TrimSpace(s.ClientID)
	if s.Label == "" {
		s.Label = core.OIDCDefaultLabel
	}
	switch {
	case len(s.Label) > core.OIDCLabelMaxLength || strings.IndexFunc(s.Label, unicode.IsControl) >= 0:
		return false, oidcError("the name on the button has to be one line of at most %d characters", core.OIDCLabelMaxLength)
	case s.ClientID == "":
		return false, oidcError("the client ID is empty. The provider gives it when the ELN is registered")
	case len(s.ClientID) > core.OIDCClientIDMaxLength || strings.IndexFunc(s.ClientID, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0:
		return false, oidcError("the client ID has to be one word of at most %d characters, without spaces", core.OIDCClientIDMaxLength)
	}
	if problem := oidcSecretProblem(secret); problem != "" {
		return false, oidcError("%s", problem)
	}
	_, address, err := oidcInstanceFit(givenName)
	if err != nil {
		return false, err
	}
	provider, err := ReadOIDCProvider(s.Issuer)
	if err != nil {
		return false, err
	}
	s.Issuer = provider.Issuer
	// a dry run asks neither Docker nor the database, so it ends here
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would change the OpenID Connect sign-in of %s (enable=%t, label %q, issuer %s).", givenName, s.Enable, s.Label, s.Issuer)
		return true, nil
	}
	if core.InstanceStatus(givenName) != core.StatusUp {
		return false, oidcError("%s is off. Turn it on first: the setting is in its database", givenName)
	}
	found, err := readELNOIDC(givenName)
	if err != nil {
		return false, err
	}
	stored := found.Settings != nil && found.Settings.HasSecret
	if secret == "" && !stored {
		return false, oidcError("there is no client secret yet. Give the one the provider gave you")
	}
	// always written: the return address and the provider's endpoints may have
	// changed although nothing that was asked for has
	block := map[string]any{
		"enable": s.Enable, "label": s.Label, "issuer": provider.Issuer, "scheme": provider.Scheme, "host": provider.Host,
		"authorization_endpoint": provider.AuthorizationEndpoint, "token_endpoint": provider.TokenEndpoint,
		"client_id": s.ClientID, "redirect_uri": oidcRedirectURI(address),
	}
	if changed, err = writeELNOIDC(givenName, block, secret); err != nil {
		return false, err
	}
	if !changed {
		core.LogDecision(givenName, "oidc sign-in").Str("choice", "nothing to change").Str("reason", "it is already set like this").Msg("The ELN's OpenID Connect sign-in stays as it is.")
		return false, nil
	}
	core.LogDecision(givenName, "oidc sign-in").Bool("enable", s.Enable).Str("label", s.Label).Str("issuer", s.Issuer).Str("client_id", s.ClientID).Bool("secret_given", secret != "").Strs("kept", found.Others).
		Str("choice", "saved").Str("reason", "asked for").Msg("Changed the ELN's OpenID Connect sign-in; it applies after a restart.")
	return changed, nil
}

// DisableELNOIDC switches the sign-in off in the ELN: the rest of its setting
// stays, so that it can be switched on again.
func DisableELNOIDC(givenName string) (changed bool, err error) {
	done := core.ActionStart("oidc sign-in off", givenName)
	defer func() { done(err, recover()) }()
	if _, err = oidcInstanceKnown(givenName); err != nil {
		return false, err
	}
	// a dry run asks neither Docker nor the database, so it ends here
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would switch the OpenID Connect sign-in of %s off.", givenName)
		return true, nil
	}
	if core.InstanceStatus(givenName) != core.StatusUp {
		return false, oidcError("%s is off. Turn it on first: the setting is in its database", givenName)
	}
	found, err := readELNOIDC(givenName)
	if err != nil {
		return false, err
	}
	if found.Settings == nil || !found.Settings.Enable {
		core.LogDecision(givenName, "oidc sign-in").Str("choice", "nothing to change").Str("reason", "it is off").Msg("The ELN's OpenID Connect sign-in is off already.")
		return false, nil
	}
	if changed, err = writeELNOIDC(givenName, map[string]any{"enable": false}, ""); err != nil {
		return false, err
	}
	core.LogDecision(givenName, "oidc sign-in").Strs("kept", found.Others).Str("choice", "switched off").Str("reason", "asked for").Msg("Switched the ELN's OpenID Connect sign-in off; it applies after a restart.")
	return changed, nil
}

func oidcInstanceKnown(givenName string) (core.Instance, error) {
	instances, err := core.GetInstances()
	if err != nil {
		return core.Instance{}, err
	}
	inst, ok := instances[givenName]
	if !ok {
		return inst, oidcError("there is no instance named %q", givenName)
	}
	return inst, nil
}

// CheckOIDC tests what can be tested without a person who signs in: the
// provider's description, whether the ELN's container reaches the provider,
// the ELN's button, and whether the button leads to the provider with the
// right client ID and return address. The ELN is asked at its own published
// port, so it works behind any proxy.
func CheckOIDC(givenName string) (checks []OIDCCheck, err error) {
	done := core.ActionStart("oidc check", givenName)
	defer func() { done(err, recover()) }()
	inst, err := oidcInstanceKnown(givenName)
	if err != nil {
		return nil, err
	}
	if core.InstanceStatus(givenName) != core.StatusUp {
		return nil, oidcError("%s is off. Turn it on first", givenName)
	}
	found, err := readELNOIDC(givenName)
	if err != nil {
		return nil, err
	}
	if found.Settings == nil || found.Settings.Issuer == "" {
		return nil, oidcError("%s has no OpenID Connect sign-in saved yet", givenName)
	}
	s := *found.Settings
	address := oidcAddress(inst)
	add := func(title string, failure error, good string) {
		check := OIDCCheck{Title: title, OK: failure == nil, Text: good}
		if failure != nil {
			check.Text = failure.Error()
		}
		core.LogDecision(givenName, "oidc check").Str("check", title).Bool("ok", check.OK).Msg(check.Text)
		checks = append(checks, check)
	}
	provider, errProvider := ReadOIDCProvider(s.Issuer)
	add("The provider's description", errProvider, "The provider at "+provider.Host+" describes itself as the ELN needs it."+strings.Join(append([]string{""}, provider.Warnings...), " "))

	hosts := []string{hostOf(s.Issuer)}
	if errProvider == nil {
		if h := hostOf(provider.TokenEndpoint); !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	add("The provider, from the ELN's container", oidcReachFromELN(givenName, hosts), "The ELN's container reaches "+strings.Join(hosts, " and ")+".")

	button, errButton := elnOIDCButton(givenName)
	if errButton == nil && button == "" {
		errButton = errors.New("the ELN shows none. Switch the sign-in on and restart the instance")
	} else if errButton == nil && button != s.Label && s.Label != "" {
		errButton = core.ToError("the ELN shows \"%s\", but the saved name is \"%s\". Restart the instance", button, s.Label)
	}
	add("The button in the ELN", errButton, "The start page has \"Login with "+button+"\".")

	var errWay error
	switch {
	case errProvider != nil:
		errWay = errors.New("not tested, because the provider's description is not available")
	default:
		answer, errStart := elnOIDCStart(givenName)
		if errStart != nil {
			errWay = core.ToError("the ELN doesn't answer (%w)", errStart)
		} else {
			errWay = oidcLeadsTo(answer, provider, s.ClientID, oidcRedirectURI(address))
		}
	}
	add("The way to the provider", errWay, "A click on the button leads to "+hostOf(provider.AuthorizationEndpoint)+", with the client ID and the return address of the ELN.")
	return checks, nil
}

// oidcReachFromELN asks, from the ELN's container, whether the hosts answer.
func oidcReachFromELN(givenName string, hosts []string) error {
	dir := core.WorkPath(core.InstancesWord, core.GetInternalName(givenName))
	found, err := core.ProbeInContainer(dir, core.PrimaryService, hosts)
	if err != nil {
		return core.ToError("the test could not run in the ELN's container: %w", err)
	}
	for _, host := range hosts {
		answer, ok := found[host]
		if !ok {
			return core.ToError("the ELN's container gave no answer for %s", host)
		}
		if status, text := core.ClassifyCurl(answer); status != core.AddressReachable {
			return core.ToError("%s: %s", host, text)
		}
	}
	return nil
}

// oidcLeadsTo: the ELN's answer sends a browser to the provider's
// authorization endpoint, with this client ID and return address.
func oidcLeadsTo(answer oidcStartAnswer, provider OIDCProvider, clientID, redirectURI string) error {
	if answer.Location == "" {
		if answer.Status == http.StatusNotFound || answer.Status == http.StatusMethodNotAllowed {
			return core.ToError("the ELN answered %d to a plain request at %s. It may start a sign-in only from a form: try the button in a browser", answer.Status, core.ELNOIDCStartPath)
		}
		return core.ToError("the ELN answered %d instead of sending the browser to the provider", answer.Status)
	}
	to, err := url.Parse(answer.Location)
	if err != nil {
		return errors.New("the ELN sends the browser to an address that is no address")
	}
	want, _ := url.Parse(provider.AuthorizationEndpoint)
	if to.Scheme != want.Scheme || to.Host != want.Host || to.Path != want.Path {
		return core.ToError("the button leads to %s, not to the provider's authorization endpoint %s", hostOf(answer.Location), hostOf(provider.AuthorizationEndpoint))
	}
	query := to.Query()
	if got := query.Get("client_id"); got != clientID {
		return core.ToError("the button leads to the provider with the client ID %q, but the saved one is %q. Restart the instance", got, clientID)
	}
	if got := query.Get("redirect_uri"); got != redirectURI {
		return core.ToError("the button asks the provider to send the user back to %s, but the instance's address now makes it %s. Save the sign-in again and restart the instance", got, redirectURI)
	}
	return nil
}
