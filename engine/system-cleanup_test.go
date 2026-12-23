package engine

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// installThisInstallation gives the test's installation a key, with the
// previous id "0ld"; it returns the current id.
func installThisInstallation(t *testing.T) string {
	t.Helper()
	seed, id, err := core.NewInstallationKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := core.SetInstallation(seed, []string{"0ld"}); err != nil {
		t.Fatal(err)
	}
	return id
}

// cleanupOutput turns "id name label[ installation]" lines into what
// cleanupFormat prints: tab-separated, with id where no installation is
// given ("-" for none).
func cleanupOutput(lines, id string) []byte {
	var b strings.Builder
	for line := range strings.SplitSeq(strings.TrimSpace(lines), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		installation := id
		if len(f) > 3 {
			installation = strings.TrimPrefix(f[3], "-")
		}
		b.WriteString(f[0] + "\t" + f[1] + "\t" + f[2] + "\t" + installation + "\n")
	}
	return []byte(b.String())
}

// Cleanup removes only what carries this installation's id or a previous
// one; what looks stale but carries another id or none is listed apart and
// never removed (GitHub #45).
func TestStaleResourcesCleanup(t *testing.T) {
	coretest.CoreTestFixture(t)
	origExecCommand := core.ExecCommand

	defer func() {
		core.ExecCommand = origExecCommand
	}()

	// Configure active instances: only "activeinst" exists
	core.Conf.Set(core.JoinKey(core.InstancesWord, "activeinst", "name"), "activeinst-123")
	id := installThisInstallation(t)

	var execCalls []string
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		command := name + " " + strings.Join(args, " ")
		execCalls = append(execCalls, command)
		var out string
		switch {
		case strings.Contains(command, "ps -a") && strings.Contains(command, "net.chemotion.orc.project"):
			out = "c1 activeinst-eln activeinst-123\nc2 staleinst-eln staleinst-123\nf1 theirs-eln theirs-1 someoneelse\nf2 older-eln older-1 -\n"
		case strings.Contains(command, "ps -a") && strings.Contains(command, "net.chemotion.cli.project"):
			out = "c3 oldstaleinst-eln oldstaleinst-123 0ld\n"
		case strings.Contains(command, "volume ls") && strings.Contains(command, "net.chemotion.orc.project"):
			out = "v1 v1 activeinst-123\nv2 v2 staleinst-123\nfv fv theirs-1 someoneelse\n"
		case strings.Contains(command, "volume ls") && strings.Contains(command, "net.chemotion.cli.project"):
			out = "v3 v3 oldstaleinst-123\n"
		case strings.Contains(command, "network ls") && strings.Contains(command, "net.chemotion.orc.project"):
			out = "n1 activeinst-net activeinst-123\nn2 staleinst-net staleinst-123\n"
		case strings.Contains(command, "network ls") && strings.Contains(command, "net.chemotion.cli.project"):
			out = "n3 oldstaleinst-net oldstaleinst-123\n"
		}
		return cleanupOutput(out, id), nil
	}

	stale, foreign, err := ListCleanupResources()
	if err != nil {
		t.Fatalf("ListCleanupResources failed: %v", err)
	}

	// Stale and ours: c2, c3 (a previous id), v2, v3, n2, n3
	if len(stale) != 6 {
		t.Errorf("expected 6 stale resources, got %d: %+v", len(stale), stale)
	}
	// Another installation's (f1, fv) or older than the label (f2)
	var foreignIDs []string
	for _, r := range foreign {
		foreignIDs = append(foreignIDs, r.ID+"="+r.Installation)
	}
	if strings.Join(foreignIDs, " ") != "f1=someoneelse f2= fv=someoneelse" {
		t.Errorf("foreign = %v", foreignIDs)
	}
	if listed, _ := ListStaleResources(); len(listed) != len(stale) {
		t.Errorf("ListStaleResources lists %d, want the %d stale ones", len(listed), len(stale))
	}
	for _, call := range execCalls {
		if strings.Contains(call, "{{.Label \"net.chemotion.orc.installation\"}}") {
			continue
		}
		if strings.Contains(call, "--format") {
			t.Errorf("a listing does not ask for the installation label: %s", call)
		}
	}
	execCalls = nil

	// Trigger deletion of stale resources
	removed, errClean := RemoveStaleResources(stale)
	if errClean != nil || removed != len(stale) {
		t.Fatalf("RemoveStaleResources failed: %v", errClean)
	}
	for _, call := range execCalls {
		for _, never := range []string{"f1", "f2", "fv"} {
			if strings.HasSuffix(call, " "+never) {
				t.Errorf("removed a resource that is not this installation's: %s", call)
			}
		}
	}
	// Verify docker deletion commands were called for stale resources
	expectedRemovals := []string{
		"docker rm -f c2",
		"docker rm -f c3",
		"docker volume rm -f v2",
		"docker volume rm -f v3",
		"docker network rm n2",
		"docker network rm n3",
	}

	for _, expected := range expectedRemovals {
		found := false
		for _, call := range execCalls {
			if strings.Contains(call, expected) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected execution call to contain %q", expected)
		}
	}
}

// TestStaleComponentContainersCleanup covers net.chemotion.orc.component
// staleness, which (unlike net.chemotion.orc.project) can't be judged by
// "does an instance with this name exist" - the label value is a fixed
// component name ("dozzle", "proxy", "certbot", "goaccess"), so staleness is
// judged per-component against whatever chemOrc already tracks as configured.
func TestStaleComponentContainersCleanup(t *testing.T) {
	const nginxWithCertbot = "services:\n" +
		"  nginx:\n" +
		"    image: nginx:alpine\n" +
		"  certbot:\n" +
		"    image: certbot/certbot\n"

	const nginxPlain = "services:\n" +
		"  nginx:\n" +
		"    image: nginx:alpine\n"

	const traefikPlain = "services:\n" +
		"  traefik:\n" +
		"    image: traefik:v2.10\n"

	const apachePlain = "services:\n" +
		"  apache:\n" +
		"    image: httpd:alpine\n"

	tests := []struct {
		name             string
		dozzleConfigured bool
		proxyCompose     string // "" means no proxy compose file at all
		containers       string // raw `docker ps` mock output for the component label
		wantStaleNames   []string
	}{
		{
			name:             "dozzle not configured is stale",
			dozzleConfigured: false,
			containers:       "d1 dozzle dozzle\n",
			wantStaleNames:   []string{"dozzle"},
		},
		{
			name:             "dozzle configured is not stale",
			dozzleConfigured: true,
			containers:       "d1 dozzle dozzle\n",
			wantStaleNames:   nil,
		},
		{
			name:           "no proxy configured flags every component container stale",
			proxyCompose:   "",
			containers:     "p1 proxy-nginx proxy\nc1 proxy-certbot certbot\ng1 goaccess goaccess\n",
			wantStaleNames: []string{"proxy-nginx", "proxy-certbot", "goaccess"},
		},
		{
			name:           "leftover traefik container after switching to nginx is stale",
			proxyCompose:   nginxPlain,
			containers:     "p1 proxy-nginx proxy\np2 proxy-traefik-1 proxy\n",
			wantStaleNames: []string{"proxy-traefik-1"},
		},
		{
			name:           "leftover nginx container after switching to traefik is stale",
			proxyCompose:   traefikPlain,
			containers:     "p1 proxy-traefik-1 proxy\np2 proxy-nginx proxy\n",
			wantStaleNames: []string{"proxy-nginx"},
		},
		{
			// Regression coverage: checking only
			// nginx<->traefik leftovers would leave stale containers invisible
			// when switching to/from Apache, in both directions.
			name:           "leftover apache container after switching to nginx is stale",
			proxyCompose:   nginxPlain,
			containers:     "p1 proxy-nginx proxy\np2 proxy-apache proxy\n",
			wantStaleNames: []string{"proxy-apache"},
		},
		{
			name:           "leftover nginx container after switching to apache is stale",
			proxyCompose:   apachePlain,
			containers:     "p1 proxy-apache proxy\np2 proxy-nginx proxy\n",
			wantStaleNames: []string{"proxy-nginx"},
		},
		{
			name:           "leftover traefik container after switching to apache is stale",
			proxyCompose:   apachePlain,
			containers:     "p1 proxy-apache proxy\np2 proxy-traefik-1 proxy\n",
			wantStaleNames: []string{"proxy-traefik-1"},
		},
		{
			name:           "leftover apache container after switching to traefik is stale",
			proxyCompose:   traefikPlain,
			containers:     "p1 proxy-traefik-1 proxy\np2 proxy-apache proxy\n",
			wantStaleNames: []string{"proxy-apache"},
		},
		{
			name:           "certbot active in nginx compose is not stale",
			proxyCompose:   nginxWithCertbot,
			containers:     "p1 proxy-nginx proxy\nc1 proxy-certbot certbot\ng1 goaccess goaccess\n",
			wantStaleNames: []string{"goaccess"}, // a plugin of its own, not configured here
		},
		{
			name:           "certbot absent from active nginx compose is stale",
			proxyCompose:   nginxPlain,
			containers:     "p1 proxy-nginx proxy\nc1 proxy-certbot certbot\ng1 goaccess goaccess\n",
			wantStaleNames: []string{"proxy-certbot", "goaccess"},
		},
		{
			name:           "certbot absent under traefik is stale",
			proxyCompose:   traefikPlain,
			containers:     "p1 proxy-traefik-1 proxy\nc1 proxy-certbot certbot\ng1 goaccess goaccess\n",
			wantStaleNames: []string{"proxy-certbot", "goaccess"},
		},
		{
			name:           "unrecognized component value is left alone",
			proxyCompose:   nginxPlain,
			containers:     "u1 mystery-container mystery\n",
			wantStaleNames: nil,
		},
		{
			// The proxy compose file exists but matches neither known shape
			// (DetectProxyType returns an error). This must NOT be treated
			// the same as "no proxy configured at all" - that would flag
			// every proxy-labeled container as stale, the exact false
			// positive this feature is meant to avoid.
			name:           "proxy compose present but unrecognized is left alone",
			proxyCompose:   "services:\n  something-else:\n    image: whatever\n",
			containers:     "p1 proxy-nginx proxy\n",
			wantStaleNames: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			coretest.CoreTestFixture(t)
			origExecCommand := core.ExecCommand
			t.Cleanup(func() { core.ExecCommand = origExecCommand })

			if tc.dozzleConfigured {
				dozzleDir := core.JoinPath(core.WorkDir, "dozzle")
				if err := core.MkdirAllDefault(dozzleDir); err != nil {
					t.Fatalf("failed to create dozzle dir: %v", err)
				}
				if err := core.WriteFileDefault(core.JoinPath(dozzleDir, core.ComposeFilename), []byte("services:\n  dozzle:\n    image: amir20/dozzle\n")); err != nil {
					t.Fatalf("failed to write dozzle compose: %v", err)
				}
			}

			if tc.proxyCompose != "" {
				proxyDir := core.JoinPath(core.WorkDir, "proxy")
				if err := core.MkdirAllDefault(proxyDir); err != nil {
					t.Fatalf("failed to create proxy dir: %v", err)
				}
				if err := core.WriteFileDefault(core.JoinPath(proxyDir, core.ComposeFilename), []byte(tc.proxyCompose)); err != nil {
					t.Fatalf("failed to write proxy compose: %v", err)
				}
			}

			id := installThisInstallation(t)
			core.ExecCommand = func(_ io.Reader, name string, args ...string) ([]byte, error) {
				command := name + " " + strings.Join(args, " ")
				if strings.Contains(command, "ps -a") && strings.Contains(command, "net.chemotion.orc.component") {
					return cleanupOutput(tc.containers, id), nil
				}
				return []byte(""), nil
			}

			stale, err := ListStaleResources()
			if err != nil {
				t.Fatalf("ListStaleResources failed: %v", err)
			}

			var gotNames []string
			for _, r := range stale {
				gotNames = append(gotNames, r.Name)
			}

			if len(gotNames) != len(tc.wantStaleNames) {
				t.Fatalf("expected stale names %v, got %v", tc.wantStaleNames, gotNames)
			}
			for _, want := range tc.wantStaleNames {
				found := slices.Contains(gotNames, want)
				if !found {
					t.Errorf("expected %q to be flagged stale, got %v", want, gotNames)
				}
			}
		})
	}
}

// A container of a third companion is judged by the registry: stale while
// the companion is not configured, kept once its compose file exists.
func TestStaleComponentContainersOfEveryCompanion(t *testing.T) {
	for _, configured := range []bool{false, true} {
		t.Run(map[bool]string{false: "not configured", true: "configured"}[configured], func(t *testing.T) {
			coretest.CoreTestFixture(t)
			fake := coretest.FakeCompanion(t)
			if configured {
				if err := core.MkdirAllDefault(fake.Dir()); err != nil {
					t.Fatal(err)
				}
				if err := core.WriteFileDefault(core.JoinPath(core.WorkDir, fake.Folder, fake.ComposeFile), []byte("services: {}\n")); err != nil {
					t.Fatal(err)
				}
			}
			id := installThisInstallation(t)
			origExecCommand := core.ExecCommand
			t.Cleanup(func() { core.ExecCommand = origExecCommand })
			core.ExecCommand = func(_ io.Reader, name string, args ...string) ([]byte, error) {
				command := strings.Join(args, " ")
				if strings.Contains(command, "ps -a") && strings.Contains(command, core.ComponentLabel) {
					return cleanupOutput("t1 testcompanion-1 "+fake.Component+"\n", id), nil
				}
				return nil, nil
			}
			stale, err := ListStaleResources()
			if err != nil {
				t.Fatal(err)
			}
			flagged := len(stale) == 1 && stale[0].Name == "testcompanion-1" && stale[0].Instance == fake.Component
			if flagged == configured {
				t.Errorf("stale %+v", stale)
			}
		})
	}
}

func TestAnyInstanceRunning(t *testing.T) {
	orig := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = orig })
	for _, tc := range []struct {
		out  string
		err  error
		want bool
	}{{"inst-eln-1\n", nil, true}, {"\n", nil, false}, {"", io.ErrUnexpectedEOF, false}} {
		core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return []byte(tc.out), tc.err }
		if got := AnyInstanceRunning(); got != tc.want {
			t.Errorf("AnyInstanceRunning with %q, %v = %t, want %t", tc.out, tc.err, got, tc.want)
		}
	}
}

// A listing Docker refuses is an error, not "nothing stale"; what the other
// listings found is still returned.
func TestCleanupListingFailureIsReported(t *testing.T) {
	for _, failing := range []string{"ps -a", "volume ls", "network ls", core.ComponentLabel} {
		t.Run(failing, func(t *testing.T) {
			coretest.CoreTestFixture(t)
			orig := core.ExecCommand
			t.Cleanup(func() { core.ExecCommand = orig })
			core.ExecCommand = func(_ io.Reader, name string, args ...string) ([]byte, error) {
				if strings.Contains(strings.Join(args, " "), failing) {
					return nil, errors.New("docker does not answer")
				}
				return nil, nil
			}
			if _, _, err := ListCleanupResources(); err == nil || !strings.Contains(err.Error(), "docker does not answer") {
				t.Errorf("want the listing's error, got %v", err)
			}
		})
	}
}
