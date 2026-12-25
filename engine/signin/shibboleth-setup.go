package signin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// The states of a step of the Shibboleth setup.
const (
	StepDone    = "done"
	StepTodo    = "todo"
	StepWaiting = "waiting" // for somebody else, or for a restart
	StepProblem = "problem"
)

// SetupStep is one step of the Shibboleth setup. Its state comes from what is
// there, not from what was clicked: it is right after days, and after changes
// made elsewhere.
type SetupStep struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	State string `json:"state"`
	Text  string `json:"text"`
}

// ELNShibboleth is what the ELN's own setting (userProvider) says about the
// Shibboleth button. The last four name attributes the proxy passes on.
type ELNShibboleth struct {
	Enable    bool   `json:"enable"`
	Label     string `json:"label"`
	UID       string `json:"uid"`
	Email     string `json:"email"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

// ShibbolethInstance is the setup of one instance.
type ShibbolethInstance struct {
	Name        string `json:"name"`
	Address     string `json:"address"`
	EntityID    string `json:"entityId"`
	AnswersTo   string `json:"answersTo"` // the ACS address
	MetadataURL string `json:"metadataUrl"`
	AppID       string `json:"appId"`
	MailSubject string `json:"mailSubject"`
	MailBody    string `json:"mailBody"`
	// Registration is nil while there is none for this address and IdP.
	Registration *core.ShibbolethRegistration `json:"registration"`
	SignIn       ELNShibboleth                `json:"signIn"`
	// SignInRead: SignIn is what the ELN has, not the defaults because it
	// is off or didn't answer.
	SignInRead bool `json:"signInRead"`
	// OtherSignIns are other sign-in services switched on in the ELN.
	OtherSignIns []string    `json:"otherSignIns"`
	Accounts     int         `json:"accounts"` // that have signed in with Shibboleth
	Steps        []SetupStep `json:"steps"`
	// as is what the registration is of.
	as string
}

// ShibbolethGuide is the whole setup, as far as it is.
type ShibbolethGuide struct {
	Steps     []SetupStep          `json:"steps"`
	Instances []ShibbolethInstance `json:"instances"`
	// Apache is the Apache the browsers reach (core.ShibbolethApaches),
	// "" while nobody chose; Elsewhere: not on this machine.
	Apache    string `json:"apache"`
	Elsewhere bool   `json:"elsewhere"`
	// Own has the files and commands for an Apache of the institution.
	Own         proxy.OwnApache `json:"own"`
	Configured  bool            `json:"configured"` // the Apache is set up for Shibboleth, as far as chemOrc does it
	IdpMetadata string          `json:"idpMetadata"`
	IdpEntityID string          `json:"idpEntityId"`
	Contact     string          `json:"contact"`
	// Attributes are the ones the Apache passes on to the ELN. One with a
	// Shibboleth of its own may pass on others, too.
	Attributes []string `json:"attributes"`
}

// ShibbolethAttributes are the attributes the proxy passes on (the ids of its
// attribute map), the ELN's defaults first.
var ShibbolethAttributes = []string{"eppn", "mail", "givenName", "sn", "pairwise-id", "subject-id", "displayName"}

// ErrShibbolethSetup is what every error of the setup matches that the user
// can do something about; the error itself says what.
var ErrShibbolethSetup = errors.New("the Shibboleth setup can't go on like this")

type shibbolethSetupError struct{ reason error }

func (e shibbolethSetupError) Error() string        { return e.reason.Error() }
func (e shibbolethSetupError) Is(target error) bool { return target == ErrShibbolethSetup }
func (e shibbolethSetupError) Unwrap() error        { return e.reason }

var errNotRouted = shibbolethError("the instance has no public address of its own, such as https://eln.example.org")

func shibbolethError(format string, args ...any) error {
	return shibbolethSetupError{core.ToError(format, args...)}
}

// defaultELNShibboleth is what the ELN uses for what its setting leaves out.
func defaultELNShibboleth() ELNShibboleth {
	return ELNShibboleth{Label: "Shibboleth", UID: "eppn", Email: "mail", FirstName: "givenName", LastName: "sn"}
}

// withDefaults fills in what s leaves empty from d.
func (s ELNShibboleth) withDefaults(d ELNShibboleth) ELNShibboleth {
	for _, f := range []struct{ value, fallback *string }{{&s.Label, &d.Label}, {&s.UID, &d.UID}, {&s.Email, &d.Email}, {&s.FirstName, &d.FirstName}, {&s.LastName, &d.LastName}} {
		if *f.value = strings.TrimSpace(*f.value); *f.value == "" {
			*f.value = *f.fallback
		}
	}
	return s
}

// elnSignIns is what the ELN's database says about signing in.
type elnSignIns struct {
	Settings *ELNShibboleth `json:"settings"`
	Others   []string       `json:"others"`
	Accounts int            `json:"accounts"`
}

// elnSignInsQuery never reads other services' settings: they hold secrets.
const elnSignInsQuery = `WITH p AS (SELECT CASE WHEN jsonb_typeof(configs) = 'object' THEN configs ELSE '{}'::jsonb END AS c FROM matrices WHERE name = 'userProvider' AND deleted_at IS NULL)
SELECT json_build_object(
'settings', (SELECT c->'shibboleth' FROM p WHERE jsonb_typeof(c->'shibboleth') = 'object'),
'others', (SELECT coalesce(json_agg(e.key ORDER BY e.key), '[]'::json) FROM p, jsonb_each(p.c) e WHERE e.value->>'enable' = 'true' AND e.key NOT IN ('shibboleth', 'extra_rules')),
'accounts', (SELECT count(*) FROM users WHERE deleted_at IS NULL AND providers ? 'shibboleth'))`

// readELNSignIns asks the instance's database, which answers at once, unlike
// a Rails command.
func readELNSignIns(givenName string) (elnSignIns, error) {
	var found elnSignIns
	dir := core.WorkPath(core.InstancesWord, core.GetInternalName(givenName))
	out, err := core.ExecCommandDir(dir, nil, core.Virtualizer, "compose", "exec", "-T", core.ServiceDB,
		"psql", "-X", "-U", "postgres", "-d", core.ElnDatabaseName, "-v", "ON_ERROR_STOP=1", "-tA", "-c", elnSignInsQuery)
	if err != nil {
		return found, core.ToError("could not read the sign-in settings of %s: %w", givenName, err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &found); err != nil {
		return found, core.ToError("could not understand the sign-in settings of %s: %w", givenName, err)
	}
	return found, nil
}

// elnButton asks the running ELN for the label of its Shibboleth button, ""
// when it shows none: the ELN reads its setting only when it starts. A seam
// for tests.
var elnButton = func(givenName string) (label string, err error) {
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
	button, ok := answer.Providers["shibboleth"]
	if !ok {
		return "", nil
	}
	if button.Label == "" {
		return "Shibboleth", nil
	}
	return button.Label, nil
}

// registeredAs is what an IdP knows an instance by.
func registeredAs(entityID, answersTo, idp string) string {
	return strings.Join([]string{entityID, answersTo, idp}, " ")
}

// shibbolethInstance is what is known of an instance without asking it.
func shibbolethInstance(name string, inst core.Instance, f shibbolethFront) ShibbolethInstance {
	public := inst.PublicURL()
	s := ShibbolethInstance{
		Name: name, Address: public, EntityID: proxy.ShibbolethEntityID(inst.AccessAddress),
		AnswersTo: public + "/Shibboleth.sso/SAML2/POST", MetadataURL: public + core.ShibbolethMetadataPath,
		AppID: inst.ShibbolethAppID, SignIn: defaultELNShibboleth(), OtherSignIns: []string{},
	}
	if s.AppID == "" {
		s.AppID = name
	}
	s.as = registeredAs(s.EntityID, s.AnswersTo, f.IdpEntityID)
	if f.Apache == core.ShibbolethApacheReady {
		// only that Apache knows its names, which spMetadata asks for
		s.as = registeredAs(f.Apache, public, "")
		s.EntityID, s.AnswersTo = "", ""
	}
	if r := inst.ShibbolethRegistration; r != nil && r.As == s.as {
		s.Registration = r
	}
	return s
}

// registrationMail is the text for the people who run the IdP.
func (s *ShibbolethInstance) registrationMail() {
	id := "eduPersonPrincipalName (urn:oid:1.3.6.1.4.1.5923.1.1.1.6)"
	switch s.SignIn.UID {
	case "pairwise-id", "subject-id":
		id = s.SignIn.UID + " (urn:oasis:names:tc:SAML:attribute:" + s.SignIn.UID + ")"
	}
	s.MailSubject = "Registration of a SAML 2 service provider: " + core.GetHost(s.Address)
	entityID, answersTo := s.EntityID, s.AnswersTo
	if entityID == "" {
		entityID, answersTo = "(see the metadata)", "(see the metadata)"
	}
	s.MailBody = strings.Join([]string{
		"Hello,",
		"",
		"we run a Chemotion ELN, an electronic lab notebook, at " + s.Address + ". Our users should sign in to it with their account at your identity provider. Please register it as a SAML 2 service provider:",
		"",
		"  Entity ID:        " + entityID,
		"  ACS address:      " + answersTo,
		"  ACS binding:      HTTP-POST",
		"  Metadata:         attached, also at " + s.MetadataURL,
		"",
		"Please release these attributes to it, under these names (name format \"uri\"):",
		"",
		"  mail (urn:oid:0.9.2342.19200300.100.1.3), one value",
		"  " + id,
		"  givenName (urn:oid:2.5.4.42)",
		"  sn (urn:oid:2.5.4.4)",
		"",
		"They are used to find or create the user's account in the notebook. The e-mail address decides which account it is, so it has to be one your users can't change themselves.",
		"",
		"Is there a test account we can use?",
		"",
		"Thank you and best regards",
		"",
	}, "\n")
}

// ShibbolethSetup says how far the setup of the Shibboleth sign-in is. It
// changes nothing.
func ShibbolethSetup() (ShibbolethGuide, error) {
	f := readShibbolethFront()
	guide := ShibbolethGuide{Apache: f.Apache, Elsewhere: f.Elsewhere, Configured: f.ready, IdpMetadata: f.IdpMetadata, IdpEntityID: f.IdpEntityID,
		Contact: f.Contact, Attributes: ShibbolethAttributes, Instances: []ShibbolethInstance{}}
	var err error
	if guide.Own, err = proxy.DescribeOwnApache(f.ShibbolethSettings); err != nil {
		core.LogWarn(err, "Could not make the Shibboleth files for your Apache")
	}
	instances, err := core.GetInstances()
	if err != nil {
		return guide, err
	}
	routed := proxy.RoutedInstances(instances)
	running := false
	if f.configured {
		status, errStatus := proxy.ProxyStatus()
		running = errStatus == nil && status == "Running"
	}
	// an own Apache tells what it really does; it is asked once for each address
	served, notServed := map[string][]byte{}, []error{}
	if f.Own() && f.ready {
		for _, name := range routed {
			metadata, errSP := f.spMetadata(instances[name].AccessAddress, core.ShibbolethStatusTimeout)
			if errSP != nil {
				core.LogDebug("The Apache isn't ready for %s: %s", name, errSP)
				notServed = append(notServed, errSP)
				continue
			}
			served[name] = metadata
		}
	}
	guide.Steps = []SetupStep{shibApacheStep(f, instances, routed)}
	switch f.Apache {
	case core.ShibbolethApacheOwn:
		guide.Steps = append(guide.Steps, shibIdpStep(f), shibInstallStep(f, notServed, len(routed)))
	case core.ShibbolethApacheReady:
		guide.Steps = append(guide.Steps, shibInstallStep(f, notServed, len(routed)))
	default:
		guide.Steps = append(guide.Steps, shibProxyStep(f.proxy, f.configured, running, len(routed)), shibIdpStep(f))
	}
	for _, name := range routed {
		inst := shibbolethInstance(name, instances[name], f)
		ready := f.ready && (!f.Own() || served[name] != nil)
		if f.Apache == core.ShibbolethApacheReady && served[name] != nil {
			inst.EntityID, inst.AnswersTo = describeSP(served[name])
		}
		up := core.InstanceStatus(name) == core.StatusUp
		button := ""
		var errELN error
		if up {
			var found elnSignIns
			if found, errELN = readELNSignIns(name); errELN == nil {
				inst.SignInRead = true
				if found.Settings != nil {
					inst.SignIn = found.Settings.withDefaults(defaultELNShibboleth())
				}
				inst.OtherSignIns, inst.Accounts = append(inst.OtherSignIns, found.Others...), found.Accounts
				button, errELN = elnButton(name)
			}
			if errELN != nil {
				core.LogWarn(errELN, "Could not ask the ELN of %s about its Shibboleth sign-in", name)
			}
		}
		inst.registrationMail()
		inst.Steps = []SetupStep{shibRegisterStep(inst, ready), shibSignInStep(inst, f.Own(), ready, up, button, errELN), shibTestStep(inst, button)}
		guide.Instances = append(guide.Instances, inst)
	}
	return guide, nil
}

func shibApacheStep(f shibbolethFront, instances map[string]core.Instance, routed []string) SetupStep {
	step := SetupStep{Key: "apache", Title: "Choose the Apache the browsers reach", State: StepDone}
	switch f.Apache {
	case core.ShibbolethApacheOwn:
		step.Text = "It is your institution's own Apache. " + core.NameCLI + " makes the Shibboleth files for it."
	case core.ShibbolethApacheReady:
		step.Text = "It is your institution's own Apache, which has Shibboleth already."
	case core.ShibbolethApacheChemOrc:
		step.Text = "It is " + core.NameCLI + "'s own one."
		return step
	default:
		if f.configured {
			step.Text = "It is " + core.NameCLI + "'s own one, because its reverse proxy is set up."
			return step
		}
		step.State, step.Text = StepTodo, "Only Apache can do Shibboleth. Take "+core.NameCLI+"'s own one unless your institution has an Apache in front of the ELN."
		return step
	}
	if len(routed) == 0 {
		step.State, step.Text = StepTodo, "No instance has a public address, such as https://eln.example.org. Give it one in the instance's settings: your Apache serves the instance there."
		return step
	}
	for _, name := range routed {
		if address := instances[name].PublicURL(); !strings.HasPrefix(address, "https://") {
			step.State, step.Text = StepProblem, "The address of "+name+" is "+address+". Shibboleth needs https. Change the address in the instance's settings."
			return step
		}
	}
	return step
}

func shibInstallStep(f shibbolethFront, notServed []error, routed int) SetupStep {
	step := SetupStep{Key: "install", Title: "Put the files into your Apache", State: StepTodo}
	switch {
	case !f.ready:
		step.Text = "This comes after " + core.NameCLI + " knows your IdP."
	case routed == 0:
		step.Text = "This comes after an instance has a public address."
	case len(notServed) == 0:
		step.State, step.Text = StepDone, "Your Apache answers as a Shibboleth service provider for every instance."
	default:
		// one reason is enough to go on: the others mostly are the same
		reason := notServed[0].Error()
		step.Text = "The files are in " + proxy.OwnApacheFolder() + "; " + core.ShibbolethInstallFilename + " there has the commands. Not ready yet: " + reason + "."
	}
	return step
}

func shibProxyStep(settings proxy.ProxySettings, configured, running bool, routed int) SetupStep {
	step := SetupStep{Key: "proxy", Title: "Prepare the reverse proxy", State: StepDone}
	switch {
	case core.Airgapped():
		step.State, step.Text = StepProblem, "This installation is air-gapped, and the image for Shibboleth is built from downloaded packages. An Apache of your institution works here, too."
	case !configured:
		step.State, step.Text = StepTodo, "There is no reverse proxy yet. Set it up with Apache and HTTPS first."
	case routed == 0:
		step.State, step.Text = StepTodo, "No instance has a public address, such as https://eln.example.org. Give it one in the instance's settings: the IdP knows the instance by it."
	case !core.ProxyHTTPS(settings.SSL):
		step.State, step.Text = StepProblem, "The proxy has no HTTPS. Names and e-mail addresses would travel unencrypted, and most IdPs refuse such a service. Configure the proxy with a certificate first."
	case settings.Type != "apache":
		step.Text = core.ToSprintf("The proxy is %s. Only Apache can do Shibboleth, so the next step changes it to Apache and keeps its ports and the kind of certificate.", settings.Type)
	case !running:
		step.State, step.Text = StepTodo, "The proxy is configured, but it isn't running. Start it."
	default:
		step.Text = "Apache is running with HTTPS."
	}
	return step
}

func shibIdpStep(f shibbolethFront) SetupStep {
	step := SetupStep{Key: "idp", Title: "Name your IdP", State: StepTodo}
	switch {
	case f.ready && f.IdpEntityID != "":
		step.State, step.Text = StepDone, "Sign-ins go to "+f.IdpEntityID+"."
	case f.ready:
		step.State, step.Text = StepProblem, "The Apache doesn't know which IdP to use: its metadata describes several, or could not be read. Give the metadata of your institution's IdP alone."
	default:
		step.Text = "The people who run your institution's identity provider (IdP) have its metadata: an https address or a file. Ask them for the one of your IdP alone, not of the whole federation."
	}
	return step
}

func shibRegisterStep(inst ShibbolethInstance, ready bool) SetupStep {
	step := SetupStep{Key: "register", Title: "Register the instance with the IdP", State: StepTodo}
	switch {
	case inst.Registration != nil && inst.Registration.State == core.ShibbolethConfirmed:
		step.State, step.Text = StepDone, "Registered, as you noted on "+inst.Registration.Since+"."
	case inst.Registration != nil:
		step.State, step.Text = StepWaiting, "Sent on "+inst.Registration.Since+". The answer can take some days. Note it here when the IdP's people confirm it."
	case !ready:
		step.Text = "This comes after the Apache is ready for Shibboleth."
	default:
		step.Text = "Send the people who run the IdP the instance's metadata file and the text below. They have to register it before anybody can sign in."
	}
	return step
}

func shibSignInStep(inst ShibbolethInstance, own, ready, up bool, button string, err error) SetupStep {
	step := SetupStep{Key: "sign-in", Title: "Switch the sign-in on in the ELN", State: StepTodo}
	switch {
	case !up:
		step.Text = "The instance is off. Turn it on to see and change its sign-in."
	case err != nil:
		step.State, step.Text = StepWaiting, "The ELN doesn't answer yet. It may still be starting."
	case inst.SignIn.Enable && button == inst.SignIn.Label:
		step.State, step.Text = StepDone, "The start page has the button \"Login with "+button+"\"."
		if !ready {
			step.State, step.Text = StepProblem, "The ELN shows the button, but the Apache isn't ready for Shibboleth, so it leads nowhere. Make the Apache ready, or switch the button off."
			if own {
				step.Text = "The ELN shows the button, but your Apache isn't ready for Shibboleth. Switch the button off until it is: an Apache that passes everything on without the Shibboleth lines lets anybody sign in as any user."
			}
		}
	case inst.SignIn.Enable || button != "":
		step.State, step.Text = StepWaiting, "The setting is saved. Restart the instance: the ELN reads it only when it starts."
	default:
		step.Text = "The ELN shows no Shibboleth button yet. It has to be switched on and the instance restarted."
	}
	return step
}

func shibTestStep(inst ShibbolethInstance, button string) SetupStep {
	step := SetupStep{Key: "test", Title: "Try it", State: StepTodo}
	switch {
	case inst.Accounts == 1:
		step.State, step.Text = StepDone, "1 account has signed in with Shibboleth."
	case inst.Accounts > 1:
		step.State, step.Text = StepDone, core.ToSprintf("%d accounts have signed in with Shibboleth.", inst.Accounts)
	case button == "":
		step.Text = "This comes after the ELN shows its button."
	default:
		step.Text = "Nobody has signed in with Shibboleth yet. Run the checks, then sign in yourself in a private browser window."
	}
	return step
}

// routedInstance is an instance with an address of its own, and the Apache
// in front of it.
func routedInstance(givenName string) (core.Instance, shibbolethFront, error) {
	settings := readShibbolethFront()
	instances, err := core.GetInstances()
	if err != nil {
		return core.Instance{}, settings, err
	}
	if !slices.Contains(proxy.RoutedInstances(instances), givenName) {
		return core.Instance{}, settings, errNotRouted
	}
	return instances[givenName], settings, nil
}

// EnableShibboleth sets the Apache up for the IdP whose metadata is at source,
// or is content (a file's). For an Apache of the institution it makes the
// files; chemOrc's proxy becomes an Apache with Shibboleth. The ports,
// the kind of certificate and the size of the key stay. Metadata the guide
// would not accept is refused before anything changes. contact nil keeps the
// address the error pages name, keyBits 0 the size of the service provider's
// key (chemOrc's proxy only). oldType is what the proxy was before.
func EnableShibboleth(source string, content []byte, contact *string, keyBits int) (oldType string, report proxy.IdpReport, err error) {
	done := core.ActionStart("shibboleth idp", "")
	defer func() { done(err, recover()) }()
	f := readShibbolethFront()
	settings := f.proxy
	switch {
	case f.Apache == core.ShibbolethApacheReady:
		return "", report, shibbolethError("your Apache has a Shibboleth of its own, which knows its IdP already")
	case f.Own():
	case !f.configured:
		return "", report, shibbolethError("there is no reverse proxy yet. Set it up first")
	case core.Airgapped():
		return settings.Type, report, proxy.ErrShibbolethAirgapped
	}
	if contact != nil {
		f.Contact = strings.TrimSpace(*contact)
	}
	if err = proxy.ValidateShibbolethContact(f.Contact); err != nil {
		return settings.Type, report, shibbolethSetupError{err}
	}
	if f.Own() {
		if keyBits != 0 {
			return "", report, shibbolethError("the key of your own Apache is made there, with the commands in %s", core.ShibbolethInstallFilename)
		}
		report, err = enableOwnShibboleth(f, source, content)
		return "", report, err
	}
	if settings.SSL == core.SSLNone {
		return settings.Type, report, shibbolethError("the proxy has no HTTPS: the sign-in's cookies and addresses work over HTTPS only. Give the proxy a certificate first")
	}
	// before anything is written: the proxy's type may not change to Apache
	if err = proxy.CheckTypeSwitch(settings.Type, "apache"); err != nil {
		return settings.Type, report, shibbolethSetupError{err}
	}
	if keyBits == 0 {
		keyBits = settings.ShibbolethKeyBits
	}
	if len(content) > 0 {
		source, report, err = proxy.StoreProxyIdpMetadata(content)
		defer proxy.RemoveUnusedIdpMetadata()
	} else {
		report, err = proxy.CheckIdpMetadata(source)
	}
	if err != nil {
		return settings.Type, report, err
	}
	wasRunning := len(proxy.OwnPorts()) > 0
	core.LogDecision("", "shibboleth idp").Str("idp", report.EntityID).Str("source", source).Str("proxy_before", settings.Type).Bool("running", wasRunning).
		Str("choice", "configure the proxy").Str("reason", "asked for").Msg("Setting the proxy up for Shibboleth.")
	if err = proxy.ConfigureProxyAt(0, "apache", settings.HTTPPort, settings.HTTPSPort, settings.SSL, settings.SSLEmail, true, source, keyBits, f.Contact, nil); err != nil {
		return settings.Type, report, err
	}
	if core.DryRun() {
		return settings.Type, report, nil
	}
	// the running container keeps the old settings until it is made again
	if wasRunning {
		return settings.Type, report, proxy.RestartProxy()
	}
	return settings.Type, report, proxy.StartProxy()
}

// ShibbolethSPMetadata is the metadata file of an instance for the IdP, as
// the running Apache makes it.
func ShibbolethSPMetadata(givenName string) ([]byte, error) {
	inst, settings, err := routedInstance(givenName)
	if err != nil {
		return nil, err
	}
	if err := settings.notReady(); err != nil {
		return nil, err
	}
	return settings.spMetadata(inst.AccessAddress, 0)
}

// ShibbolethSPMetadataFilename names the metadata file of an instance.
func ShibbolethSPMetadataFilename(givenName string) string {
	return givenName + "-sp-metadata.xml"
}

// SetShibbolethRegistration notes how far the registration of an instance at
// the current IdP is: core.ShibbolethSent, core.ShibbolethConfirmed or
// "" for not at all.
func SetShibbolethRegistration(givenName, state string) (err error) {
	if state != "" && state != core.ShibbolethSent && state != core.ShibbolethConfirmed {
		return shibbolethError("%q is no state of a registration. Use %s or %s", state, core.ShibbolethSent, core.ShibbolethConfirmed)
	}
	inst, settings, err := routedInstance(givenName)
	if err != nil {
		return err
	}
	if state != "" {
		if err := settings.notReady(); err != nil {
			return err
		}
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would note the registration of %s as %q.", givenName, state)
		return nil
	}
	s := shibbolethInstance(givenName, inst, settings)
	return core.UpdateConfig(func(c *core.ConfigChange) error {
		c.KeepSetting(core.JoinKey(core.InstancesWord, givenName, core.ShibbolethRegistrationKey))
		core.SetShibbolethRegistration(givenName, core.ShibbolethRegistration{State: state, Since: time.Now().Format(time.DateOnly), As: s.as})
		core.LogDecision(givenName, "shibboleth registration").Str("idp", settings.IdpEntityID).Str("choice", state).Str("reason", "noted by the user").Msg("Noted the registration at the IdP.")
		return nil
	})
}

// ChangeShibbolethAppID sets an instance's applicationId and applies it to
// the proxy.
func ChangeShibbolethAppID(givenName, appID string) error {
	if err := proxy.CheckShibbolethAppID(givenName, appID); err != nil {
		return shibbolethSetupError{err}
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would change the Shibboleth applicationId of %s to %s.", givenName, appID)
		return nil
	}
	if err := proxy.SetInstanceShibbolethAppID(givenName, appID); err != nil {
		return err
	}
	core.LogDecision(givenName, "shibboleth applicationId").Str("choice", appID).Str("reason", "asked for").Msg("Changed the Shibboleth applicationId.")
	proxy.RefreshProxy()
	return nil
}

// elnShibbolethScript lays the given keys over the ELN's setting; a key that
// is null is taken out. Other sign-in services and other keys (icon) stay.
const elnShibbolethScript = `require 'json'
d = JSON.parse(STDIN.read)
m = Matrice.find_or_initialize_by(name: 'userProvider')
all = m.configs.is_a?(Hash) ? m.configs : {}
own = all['shibboleth'].is_a?(Hash) ? all['shibboleth'] : {}
m.configs = all.merge('shibboleth' => own.merge(d).compact)
m.save!
puts 'saved'`

// attributeFormat: the name of a header of the ELN's request.
var attributeFormat = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// SetELNShibboleth changes the ELN's setting of the Shibboleth sign-in. What
// is left empty gets the ELN's default. Other sign-in services stay. changed
// says whether anything is different now; the ELN reads it when it starts.
func SetELNShibboleth(givenName string, s ELNShibboleth) (changed bool, err error) {
	done := core.ActionStart("shibboleth sign-in", givenName)
	defer func() { done(err, recover()) }()
	defaults := defaultELNShibboleth()
	s = s.withDefaults(defaults)
	inst, f, errRouted := routedInstance(givenName)
	for _, attribute := range []string{s.UID, s.Email, s.FirstName, s.LastName} {
		if f.Apache == core.ShibbolethApacheReady {
			if !attributeFormat.MatchString(attribute) {
				return false, shibbolethError("%q can't be the name of an attribute: use letters, digits, dots, hyphens and underscores", attribute)
			}
			continue
		}
		if !slices.Contains(ShibbolethAttributes, attribute) {
			return false, shibbolethError("the proxy passes on no attribute %q. Use one of: %s", attribute, strings.Join(ShibbolethAttributes, ", "))
		}
	}
	if s.Enable {
		if errRouted != nil {
			return false, errRouted
		}
		if err := f.notReady(); err != nil {
			return false, err
		}
		if f.Own() {
			var addresses []string
			if f.Apache == core.ShibbolethApacheOwn {
				report, errIdp := proxy.CheckIdpMetadata(f.IdpMetadata)
				if errIdp != nil {
					return false, errIdp
				}
				addresses = report.SignInAddresses
			}
			if err := f.guarded(inst.PublicURL(), addresses); err != nil {
				return false, shibbolethError("your Apache doesn't guard the ELN's Shibboleth address yet: %w. Without that, anybody could sign in as any user, so the sign-in stays off", err)
			}
		}
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would change the Shibboleth sign-in of %s (enable=%t, label %q).", givenName, s.Enable, s.Label)
		return true, nil
	}
	if core.InstanceStatus(givenName) != core.StatusUp {
		return false, shibbolethError("%s is off. Turn it on first: the setting is in its database", givenName)
	}
	found, err := readELNSignIns(givenName)
	if err != nil {
		return false, err
	}
	was := defaults
	if found.Settings != nil {
		was = found.Settings.withDefaults(defaults)
	}
	if was == s {
		core.LogDecision(givenName, "shibboleth sign-in").Str("choice", "nothing to change").Str("reason", "it is already set like this").Msg("The ELN's Shibboleth sign-in stays as it is.")
		recordShibbolethEnabled(givenName, s.Enable)
		return false, nil
	}
	keys := map[string]any{"enable": s.Enable, "label": s.Label}
	for key, v := range map[string][2]string{"uid": {s.UID, defaults.UID}, "email": {s.Email, defaults.Email}, "first_name": {s.FirstName, defaults.FirstName}, "last_name": {s.LastName, defaults.LastName}} {
		if keys[key] = any(v[0]); v[0] == v[1] {
			keys[key] = nil
		}
	}
	input, err := json.Marshal(keys)
	if err != nil {
		return false, err
	}
	out, err := compose.RunRailsCommand(givenName, core.PrimaryService, elnShibbolethScript, input)
	if err != nil {
		return false, err
	}
	if out != "saved" {
		return false, core.ToError("the ELN of %s did not confirm the change of its sign-in", givenName)
	}
	core.LogDecision(givenName, "shibboleth sign-in").Bool("enable", s.Enable).Str("label", s.Label).Str("uid", s.UID).Strs("kept", found.Others).
		Str("choice", "saved").Str("reason", "asked for").Msg("Changed the ELN's Shibboleth sign-in; it applies after a restart.")
	recordShibbolethEnabled(givenName, s.Enable)
	return true, nil
}

// recordShibbolethEnabled keeps in chem_orc.yml whether the ELN of an
// instance has its Shibboleth sign-in on, so that an instance that is off
// still counts as showing the button (see shownButtons). A failure to write
// is a warning: the ELN's own setting is saved already.
func recordShibbolethEnabled(givenName string, enabled bool) {
	key := core.JoinKey(core.InstancesWord, givenName, core.ShibbolethEnabledKey)
	if core.Conf.GetBool(key) == enabled {
		return
	}
	err := core.UpdateConfig(func(c *core.ConfigChange) error { return c.Set(key, enabled) })
	if err != nil {
		core.LogWarn(err, "Could not record in %s that the Shibboleth sign-in of %s is %s", core.DefaultConfigFilepath, givenName, map[bool]string{true: "on", false: "off"}[enabled])
	}
}

// ShibbolethCheck is the result of one check of the finished setup.
type ShibbolethCheck struct {
	Title string `json:"title"`
	OK    bool   `json:"ok"`
	Text  string `json:"text"`
}

// CheckShibboleth tests what can be tested without a person who signs in:
// the IdP's metadata, the proxy, the ELN's button, and whether the button
// leads to the IdP.
func CheckShibboleth(givenName string) (checks []ShibbolethCheck, err error) {
	done := core.ActionStart("shibboleth check", givenName)
	defer func() { done(err, recover()) }()
	inst, settings, err := routedInstance(givenName)
	if err != nil {
		return nil, err
	}
	if err := settings.notReady(); err != nil {
		return nil, err
	}
	add := func(title string, failure error, good string) {
		check := ShibbolethCheck{Title: title, OK: failure == nil, Text: good}
		if failure != nil {
			check.Text = failure.Error()
		}
		core.LogDecision(givenName, "shibboleth check").Str("check", title).Bool("ok", check.OK).Msg(check.Text)
		checks = append(checks, check)
	}
	var report proxy.IdpReport
	if settings.Apache != core.ShibbolethApacheReady { // that one knows its IdP itself
		var errIdp error
		report, errIdp = proxy.CheckIdpMetadata(settings.IdpMetadata)
		add("The IdP's metadata", errIdp, strings.Join(append([]string{"It describes " + report.Name + "."}, report.Warnings...), " "))
	}
	metadata, errSP := ShibbolethSPMetadata(givenName)
	entityID, _ := describeSP(metadata)
	add("The Apache's Shibboleth service", errSP, "It answers for "+entityID+".")
	button, errButton := elnButton(givenName)
	if errButton == nil && button == "" {
		errButton = errors.New("the ELN shows none. Switch the sign-in on and restart the instance")
	}
	add("The button in the ELN", errButton, "The start page has \"Login with "+button+"\".")
	public := inst.PublicURL()
	errWay := settings.guarded(public, report.SignInAddresses)
	if errWay == nil && settings.Apache != core.ShibbolethApacheReady && len(report.SignInAddresses) == 0 {
		errWay = errors.New("not tested, because the IdP's address isn't known")
	}
	good := "A click on it leads to your IdP."
	if len(report.SignInAddresses) > 0 {
		good = "A click on it leads to " + hostOf(report.SignInAddresses[0]) + "."
	}
	add("The way to the IdP", errWay, good)
	add("Made-up names", settings.refusesForged(public, report.SignInAddresses), "A request that only claims to be signed in doesn't reach the ELN.")
	good, errPort := settings.checkPort(inst.Port)
	add("The ELN's own port", errPort, good)
	return checks, nil
}

func hostOf(address string) string {
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		return u.Host
	}
	return address
}

// leadsTo: the answer sends a browser to one of the addresses, with a
// redirect or with a form that posts itself.
func leadsTo(answer proxy.ProxyAnswer, addresses []string) error {
	for _, address := range addresses {
		if strings.HasPrefix(answer.Location, address) || (answer.Status == http.StatusOK && strings.Contains(string(answer.Body), address)) {
			return nil
		}
	}
	switch {
	case len(addresses) == 0:
		return errors.New("not tested, because the IdP's address isn't known")
	case answer.Location != "":
		return core.ToError("the button leads to %s, not to the IdP", hostOf(answer.Location))
	}
	return core.ToError("the Apache answered %d instead of sending the browser to the IdP", answer.Status)
}
