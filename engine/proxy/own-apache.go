package proxy

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// The Shibboleth files for an Apache of the institution. chemOrc writes them
// into a folder of its own and names the commands that put them in place; it
// never touches the folders of that Apache, which need root.

// OwnApacheFile is one of the files.
type OwnApacheFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// OwnApacheCommands are the commands for one family of distributions.
type OwnApacheCommands struct {
	For   string `json:"for"`
	Lines string `json:"lines"`
}

// OwnApacheHost is the entry of one instance in the Apache's configuration.
type OwnApacheHost struct {
	Host string `json:"host"`
	// Include belongs into the HTTPS virtual host, after its <Location "/">.
	Include string `json:"include"`
	// Example is a whole virtual host, for an Apache without one.
	Example string `json:"example"`
}

// OwnApache is everything an administrator of such an Apache needs.
type OwnApache struct {
	Folder   string              `json:"folder"`
	Files    []OwnApacheFile     `json:"files"`
	Hosts    []OwnApacheHost     `json:"hosts"`
	Commands []OwnApacheCommands `json:"commands"`
}

// OwnApacheFolder is where the files are, as a full path for the commands.
func OwnApacheFolder() string {
	folder := core.WorkPath(core.ShibbolethWord)
	if abs, err := filepath.Abs(folder); err == nil {
		return abs
	}
	return folder
}

// apacheFamily is how a family of distributions names things.
type apacheFamily struct {
	name, install, keygen, dir, configtest, restart string
	extra                                           []string
}

var apacheFamilies = []apacheFamily{
	{
		name: "Debian, Ubuntu", install: "sudo apt install apache2 libapache2-mod-shib",
		keygen: "sudo shib-keygen -b -n sp", dir: "/etc/apache2/chemorc",
		extra:      []string{"sudo a2enmod shib ssl headers proxy proxy_http"},
		configtest: "sudo apache2ctl configtest", restart: "sudo systemctl restart shibd apache2",
	},
	{
		name: "Red Hat, Rocky, Alma, Fedora", install: "# the package shibboleth comes from the Shibboleth project: " + core.ShibbolethSPPackagesURL + "\nsudo dnf install httpd mod_ssl shibboleth",
		keygen: "sudo sh /etc/shibboleth/keygen.sh -b -n sp -o /etc/shibboleth -u shibd -g shibd", dir: "/etc/httpd/chemorc",
		extra:      []string{"sudo setsebool -P httpd_can_network_connect on"},
		configtest: "sudo apachectl configtest", restart: "sudo systemctl restart shibd httpd",
	},
}

// shellQuote quotes a path for the shown commands.
func shellQuote(path string) string { return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'" }

// DescribeOwnApache makes the files and commands for the settings and the
// current instances; it writes nothing. Without an IdP (own) there are none.
func DescribeOwnApache(s core.ShibbolethSettings) (OwnApache, error) {
	own := OwnApache{Folder: OwnApacheFolder(), Files: []OwnApacheFile{}, Hosts: []OwnApacheHost{}, Commands: []OwnApacheCommands{}}
	withSP := s.Apache == core.ShibbolethApacheOwn
	if !s.Own() || (withSP && s.IdpMetadata == "") {
		return own, nil
	}
	instances, err := core.GetInstances()
	if err != nil {
		instances = map[string]core.Instance{}
	}
	proxied := proxiedInstances(instances)
	if len(proxied) == 0 {
		return own, nil
	}
	var spFiles []string
	if withSP {
		own.Files = append(own.Files,
			OwnApacheFile{core.ShibbolethSPFilename, generateShibbolethConfig(instances, s.IdpMetadata, s.IdpEntityID, s.Contact, true, true)},
			OwnApacheFile{core.ShibbolethMapFilename, GenerateShibbolethAttributeMap()})
		spFiles = []string{core.ShibbolethSPFilename, core.ShibbolethMapFilename}
		if !isWebAddress(s.IdpMetadata) {
			content, err := os.ReadFile(s.IdpMetadata)
			if err != nil {
				return own, core.ToError("could not read the IdP's metadata: %w", err)
			}
			own.Files = append(own.Files, OwnApacheFile{core.IdpMetadataFilename, string(content)})
			spFiles = append(spFiles, core.IdpMetadataFilename)
		}
	}
	target := core.LoopbackAddress
	if s.Elsewhere {
		target = "<address of the machine with chemOrc>"
	}
	var confs []string
	for _, inst := range proxied {
		appID := inst.ShibbolethAppID // the own service provider decides, unless told
		if withSP {
			appID = shibbolethAppID(inst)
		}
		host := core.GetHost(inst.AccessAddress)
		conf := host + ".conf"
		confs = append(confs, conf)
		own.Files = append(own.Files, OwnApacheFile{conf, ownApacheHostConf(inst.Name, host, appID)})
		include := "Include " + apacheFamilies[0].dir + "/" + conf // install names the other family's folder
		own.Hosts = append(own.Hosts, OwnApacheHost{Host: host, Include: include, Example: ownApacheExample(host, target, inst.Port, include)})
	}
	for _, family := range apacheFamilies {
		own.Commands = append(own.Commands, OwnApacheCommands{family.name, family.commands(own.Folder, spFiles, confs, core.GetHost(proxied[0].AccessAddress), proxied[0].AccessAddress)})
	}
	own.Files = append(own.Files, OwnApacheFile{core.ShibbolethInstallFilename, own.install(s.Elsewhere, withSP)})
	return own, nil
}

func isWebAddress(source string) bool {
	return strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://")
}

// ownApacheHostConf is the file to include in an instance's virtual host.
func ownApacheHostConf(name, host, appID string) string {
	return "# Made by " + core.NameCLI + " for the instance " + name + ": the Shibboleth sign-in of " + host + ".\n" +
		"# Include it in the HTTPS <VirtualHost> of " + host + ", after <Location \"/\">.\n" +
		"ProxyPreserveHost On\n" +
		"RequestHeader set X-Forwarded-Proto \"https\"\n\n" +
		shibbolethLocations(appID, "")
}

// ownApacheExample is a whole virtual host for host.
func ownApacheExample(host, target string, port uint64, include string) string {
	address := core.ToSprintf("http://%s:%d/", target, port)
	return strings.Join([]string{
		"<VirtualHost *:443>",
		"    ServerName " + host,
		"    SSLEngine on",
		"    SSLCertificateFile    /etc/ssl/" + host + "/fullchain.pem",
		"    SSLCertificateKeyFile /etc/ssl/" + host + "/privkey.pem",
		core.ToSprintf("    ProxyTimeout %d", int(core.ProxyAnswerTimeout.Seconds())),
		"    <Location \"/\">",
		"        ProxyPass        \"" + address + "\" disablereuse=On retry=0",
		"        ProxyPassReverse \"" + address + "\"",
		"    </Location>",
		"    " + include,
		"</VirtualHost>",
		"",
	}, "\n")
}

// commands are the family's commands, up to the restart. Without spFiles the
// service provider is there already and stays as it is.
func (f apacheFamily) commands(folder string, spFiles, confs []string, host, entityAddress string) string {
	in := func(names []string) string {
		var paths []string
		for _, name := range names {
			paths = append(paths, shellQuote(filepath.Join(folder, name)))
		}
		return strings.Join(paths, " ")
	}
	var lines []string
	if len(spFiles) > 0 {
		lines = append(lines, f.install,
			"# keep what is there",
			"test -e /etc/shibboleth.before-chemorc || sudo cp -a /etc/shibboleth /etc/shibboleth.before-chemorc",
			"# a key pair, unless there is one",
			f.keygen+" -h "+shellQuote(host)+" -e "+shellQuote(ShibbolethEntityID(entityAddress)),
			"sudo install -m 644 "+in(spFiles)+" /etc/shibboleth/")
		lines = append(lines, f.extra...)
	}
	lines = append(lines,
		"sudo mkdir -p "+f.dir,
		"sudo install -m 644 "+in(confs)+" "+f.dir+"/",
		"# now add the Include line to the virtual host, then check and restart",
		"sudo shibd -t",
		f.configtest,
		f.restart)
	return strings.Join(lines, "\n") + "\n"
}

// install is the text of INSTALL.txt.
func (o OwnApache) install(elsewhere, withSP bool) string {
	var sb strings.Builder
	line := func(format string, args ...any) { sb.WriteString(core.ToSprintf(format, args...) + "\n") }
	line("Shibboleth sign-in of the ELN with your own Apache")
	line("==================================================")
	line("")
	line("%s made these files and changed nothing in your Apache. Put them in place with the", core.NameCLI)
	line("commands below. Do it again when the address, the IdP or the instances change.")
	if elsewhere {
		line("")
		line("Your Apache can't reach this machine's loopback address: copy this folder to it first, and")
		line("use the path there in the commands. Only that Apache may reach the port of the ELN: limit")
		line("it in the firewall. Whoever else reaches the port can sign in as any user.")
	}
	if withSP {
		line("")
		line("%s replaces the settings of a Shibboleth service provider that is there", core.ShibbolethSPFilename)
		line("already. If it serves other websites too, don't use this way: choose the Apache that has")
		line("Shibboleth already.")
	}
	for _, c := range o.Commands {
		line("")
		line("%s", c.For)
		line("%s", strings.Repeat("-", len(c.For)))
		sb.WriteString(c.Lines)
	}
	for _, h := range o.Hosts {
		line("")
		line("The virtual host of %s", h.Host)
		line("%s", strings.Repeat("-", len("The virtual host of ")+len(h.Host)))
		line("Add this line to its HTTPS <VirtualHost>, after <Location \"/\">")
		line("(with Red Hat and its relatives the folder is %s):", apacheFamilies[1].dir)
		line("")
		line("    %s", h.Include)
		line("")
		line("If Apache has no virtual host for it yet, this is a whole one:")
		line("")
		sb.WriteString(h.Example)
	}
	return sb.String()
}

// WriteOwnApacheFiles makes the files again for the stored settings and the
// current instances. It removes those of instances that are gone, and all of
// them when none are needed; a file that is as it should be is not touched.
// The IdP's metadata file stays as long as the settings name it: it is the
// only copy, and a later return to this Apache needs it.
func WriteOwnApacheFiles() error {
	settings := core.ReadShibbolethSettings()
	own, err := DescribeOwnApache(settings)
	if err != nil {
		return err
	}
	if core.DryRun() {
		return nil
	}
	wanted := map[string]string{}
	for _, f := range own.Files {
		wanted[f.Name] = f.Text
	}
	var written, removed []string
	entries, _ := os.ReadDir(own.Folder)
	for _, entry := range entries {
		name := entry.Name()
		made := strings.HasSuffix(name, ".conf") || name == core.ShibbolethSPFilename || name == core.ShibbolethMapFilename || name == core.ShibbolethInstallFilename || name == core.IdpMetadataFilename
		if _, ok := wanted[name]; ok || !made || entry.IsDir() {
			continue
		}
		if filepath.Join(own.Folder, name) == settings.IdpMetadata {
			continue
		}
		if err := os.Remove(filepath.Join(own.Folder, name)); err != nil {
			return err
		}
		removed = append(removed, name)
	}
	if len(wanted) > 0 {
		if err := os.MkdirAll(own.Folder, 0o755); err != nil {
			return err
		}
	}
	for name, text := range wanted {
		path := filepath.Join(own.Folder, name)
		if old, err := os.ReadFile(path); err == nil && string(old) == text {
			continue
		}
		if err := core.WriteFileAtomic(path, []byte(text), 0o644); err != nil {
			return err
		}
		written = append(written, name)
	}
	if len(written)+len(removed) > 0 {
		core.LogDecision("", "shibboleth files").Strs("written", written).Strs("removed", removed).Str("folder", own.Folder).
			Str("reason", "the choice of Apache, the IdP or the instances changed").
			Msgf("The Shibboleth files for your Apache changed. Put them in place again: see %s.", filepath.Join(own.Folder, core.ShibbolethInstallFilename))
	}
	return nil
}

// leaveOwnApache: the addresses of the instances follow chemOrc's proxy from
// now on, so an Apache of the institution no longer is the one in use. Its
// IdP is kept for a later return.
func leaveOwnApache() error {
	s := core.ReadShibbolethSettings()
	if !s.Own() {
		return nil
	}
	core.LogDecision("", "shibboleth apache").Str("before", s.Apache).Str("choice", core.ShibbolethApacheChemOrc).Str("reason", "chemOrc's reverse proxy is set up").
		Msg("The browsers reach chemOrc's reverse proxy now, not your own Apache.")
	s.Apache, s.Elsewhere = core.ShibbolethApacheChemOrc, false
	if err := SaveShibbolethSettings(s); err != nil {
		return err
	}
	return WriteOwnApacheFiles()
}

// SaveShibbolethSettings records s in chem_orc.yml; a failed write leaves the
// settings as they were.
func SaveShibbolethSettings(s core.ShibbolethSettings) error {
	return core.UpdateConfig(func(c *core.ConfigChange) error {
		c.KeepSetting(core.ShibbolethWord)
		core.SetShibbolethSettings(s)
		return nil
	})
}
