package proxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func ownApacheFixture(t *testing.T, s core.ShibbolethSettings) {
	t.Helper()
	origConf, origDir := core.Conf, core.WorkDir
	t.Cleanup(func() { core.Conf, core.WorkDir = origConf, origDir })
	core.Conf, core.WorkDir = core.NewSafeViper(), t.TempDir()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "name"), "main-1234")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "port"), 4000)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "accessAddress"), "https://eln.example.org")
	core.SetShibbolethSettings(s)
}

func readOwn(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(OwnApacheFolder(), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestOwnApacheFiles(t *testing.T) {
	ownApacheFixture(t, core.ShibbolethSettings{Apache: core.ShibbolethApacheOwn, IdpMetadata: "https://idp.example.org/md", IdpEntityID: "https://idp.example.org/idp", Contact: "help@example.org"})
	if err := WriteOwnApacheFiles(); err != nil {
		t.Fatal(err)
	}
	sp := readOwn(t, core.ShibbolethSPFilename)
	for _, want := range []string{`url="https://idp.example.org/md"`, `entityID="https://idp.example.org/idp"`, `handlerSSL="true"`, `help@example.org`, `<ApplicationOverride id=`} {
		if !strings.Contains(sp, want) {
			t.Errorf("shibboleth2.xml lacks %q", want)
		}
	}
	for _, not := range []string{"UnixListener", "RequestMapper"} {
		if strings.Contains(sp, not) {
			t.Errorf("shibboleth2.xml has %s, which belongs to chemOrc's own container", not)
		}
	}
	own, err := DescribeOwnApache(core.ReadShibbolethSettings())
	if err != nil || len(own.Hosts) == 0 || len(own.Commands) != 2 {
		t.Fatalf("hosts %v, commands %d, %v", own.Hosts, len(own.Commands), err)
	}
	conf := readOwn(t, own.Hosts[0].Host+".conf")
	for _, want := range []string{"Require shib-session", "requireSession true", "applicationId ", "ProxyPass !", "ProxyPreserveHost On"} {
		if !strings.Contains(conf, want) {
			t.Errorf("the host's file lacks %q", want)
		}
	}
	install := readOwn(t, core.ShibbolethInstallFilename)
	for _, want := range []string{"shib-keygen", own.Hosts[0].Include, "http://127.0.0.1:", "shibd -t", "/etc/shibboleth.before-chemorc"} {
		if !strings.Contains(install, want) {
			t.Errorf("INSTALL.txt lacks %q", want)
		}
	}

	// back to chemOrc's own: the files go, a file of somebody else stays
	other := filepath.Join(OwnApacheFolder(), "notes.md")
	if err := os.WriteFile(other, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	// the IdP's metadata of an earlier choice goes with the others
	if err := os.WriteFile(filepath.Join(OwnApacheFolder(), core.IdpMetadataFilename), []byte("<old/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	core.SetShibbolethSettings(core.ShibbolethSettings{Apache: core.ShibbolethApacheChemOrc})
	if err := WriteOwnApacheFiles(); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(OwnApacheFolder())
	if len(entries) != 1 || entries[0].Name() != "notes.md" {
		t.Errorf("left in the folder: %v", entries)
	}
}

// An Apache with a service provider of its own gets only the lines of its
// virtual host, without an applicationId unless one is set, and no command
// that changes /etc/shibboleth.
func TestOwnApacheWithShibboleth(t *testing.T) {
	ownApacheFixture(t, core.ShibbolethSettings{Apache: core.ShibbolethApacheReady, Elsewhere: true})
	own, err := DescribeOwnApache(core.ReadShibbolethSettings())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range own.Files {
		if f.Name == core.ShibbolethSPFilename || f.Name == core.ShibbolethMapFilename {
			t.Errorf("made %s for an Apache that has its own", f.Name)
		}
		if strings.HasSuffix(f.Name, ".conf") && strings.Contains(f.Text, "applicationId") {
			t.Errorf("%s names an applicationId nobody set", f.Name)
		}
		if f.Name == core.ShibbolethInstallFilename && !strings.Contains(f.Text, "firewall") {
			t.Error("an Apache elsewhere needs the warning about the ELN's port")
		}
	}
	for _, c := range own.Commands {
		if strings.Contains(c.Lines, "/etc/shibboleth") || strings.Contains(c.Lines, "keygen") {
			t.Errorf("the commands for %s change the service provider:\n%s", c.For, c.Lines)
		}
	}
}

func TestNoOwnApacheFilesWithoutIdp(t *testing.T) {
	ownApacheFixture(t, core.ShibbolethSettings{Apache: core.ShibbolethApacheOwn})
	if err := WriteOwnApacheFiles(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(OwnApacheFolder()); !os.IsNotExist(err) {
		t.Error("made a folder before the IdP is known")
	}
}

// Setting up chemOrc's proxy ends the use of an own Apache: the addresses of
// the instances follow the proxy from then on.
func TestProxyEndsTheUseOfAnOwnApache(t *testing.T) {
	ownApacheFixture(t, core.ShibbolethSettings{Apache: core.ShibbolethApacheOwn, IdpMetadata: "https://idp.example.org/md"})
	stubNetworkDocker(t, nil)
	t.Chdir(core.WorkDir) // the lock of the configuration is made in the current folder
	config := core.WorkPath(core.DefaultConfigFilepath)
	if err := os.WriteFile(config, []byte("version: \""+core.VersionConfig+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(config)
	if err := WriteOwnApacheFiles(); err != nil {
		t.Fatal(err)
	}
	if err := ConfigureProxy("nginx", 80, 443, core.SSLSelfSigned, "", false, "", 0); err != nil {
		t.Fatal(err)
	}
	if s := core.ReadShibbolethSettings(); s.Own() || s.IdpMetadata == "" {
		t.Errorf("stored %+v", s)
	}
	if entries, _ := os.ReadDir(OwnApacheFolder()); len(entries) != 0 {
		t.Errorf("files left: %v", entries)
	}
}
