package glances

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/chigopher/pathlib"
)

// engine stands in for Docker and says what it runs on.
func engine(t *testing.T, info string, err error) {
	t.Helper()
	orig := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = orig })
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		if len(args) == 0 || args[0] != "info" {
			t.Errorf("unexpected docker %v", args)
		}
		return []byte(info), err
	}
}

// Where Docker doesn't share the machine's network, the port is published,
// and the plugins are off that would show the container's network.
func TestConfigure(t *testing.T) {
	origDir, origConf := core.WorkDir, core.Conf
	t.Cleanup(func() { core.WorkDir, core.Conf = origDir, origConf })
	dir := t.TempDir()
	core.WorkDir = *pathlib.NewPath(dir)
	core.Conf = core.NewSafeViper()
	engine(t, "Docker Desktop [name=seccomp,profile=unconfined]\n", nil)

	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	if err := Configure(24500); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("a dry run wrote %v", entries)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false)

	if err := Configure(24500); err != nil {
		t.Fatal(err)
	}
	got := string(Tool.ComposeContent())
	for _, want := range []string{
		"    image: " + core.ImageGlances + "\n", `"127.0.0.1:24500:61208"`,
		"    pid: host\n", "      - /var/run/docker.sock:/var/run/docker.sock:ro\n", "    cap_add: [SYS_PTRACE]\n", ",network,connections,ip,wifi\"", "    read_only: true\n", "    cap_drop: [ALL]\n", "no-new-privileges:true",
		"--disable-check-update", "      - ./disk:/chemorc:ro\n",
		"      - " + core.ComponentLabel + "=glances\n", "      - " + core.ManagedLabel + "\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	for _, never := range []string{"network_mode", "privileged: true", "/rootfs", "--disable-process"} {
		if strings.Contains(got, never) {
			t.Errorf("%q in:\n%s", never, got)
		}
	}
	if entries, err := os.ReadDir(filepath.Join(dir, "glances", "disk")); err != nil || len(entries) != 0 {
		t.Errorf("the mounted folder holds %v, %v", entries, err)
	}
	conf, err := os.ReadFile(filepath.Join(dir, "glances", "conf", "glances.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"url_prefix=/glances/\n", "webui_allowed_hosts=" + core.ToolHost + "\n", "cors_origins=http://" + core.ToolHost + "\n"} {
		if !strings.Contains(string(conf), want) {
			t.Errorf("no %q in:\n%s", want, conf)
		}
	}
	if Tool.Port() != 24500 || !Limited() {
		t.Errorf("port %d, limited %v", Tool.Port(), Limited())
	}
}

// On a Linux engine it shares the machine's network, where it listens on the
// loopback address only, and sees the machine's disks.
func TestConfigureOnTheMachineItself(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux engines share the machine's network")
	}
	origDir, origConf, origMounts := core.WorkDir, core.Conf, mountInfo
	t.Cleanup(func() { core.WorkDir, core.Conf, mountInfo = origDir, origConf, origMounts })
	core.WorkDir = *pathlib.NewPath(t.TempDir())
	core.Conf = core.NewSafeViper()
	mountInfo = filepath.Join(t.TempDir(), "mountinfo")
	engine(t, "Debian GNU/Linux 13 (trixie) [name=apparmor name=seccomp,profile=builtin name=cgroupns]\n", nil)

	for mounts, bind := range map[string]string{
		"22 1 8:1 / / rw,relatime shared:1 - ext4 /dev/sda1 rw\n": "      - /:/rootfs:ro,rslave\n",
		"22 1 8:1 / / rw,relatime - ext4 /dev/sda1 rw\n":          "      - /:/rootfs:ro\n",
	} {
		if err := os.WriteFile(mountInfo, []byte(mounts), 0600); err != nil {
			t.Fatal(err)
		}
		if err := Configure(24501); err != nil {
			t.Fatal(err)
		}
		got := string(Tool.ComposeContent())
		for _, want := range []string{"    network_mode: host\n", `"-B", "127.0.0.1", "-p", "24501"`, bind} {
			if !strings.Contains(got, want) {
				t.Errorf("no %q in:\n%s", want, got)
			}
		}
		for _, never := range []string{"ports:\n", "hostname:", "networks:", "0.0.0.0", "privileged: true", "connections"} {
			if strings.Contains(got, never) {
				t.Errorf("%q in:\n%s", never, got)
			}
		}
	}
	if Tool.Port() != 24501 || Limited() {
		t.Errorf("port %d, limited %v", Tool.Port(), Limited())
	}
}

func TestSharesHost(t *testing.T) {
	for info, want := range map[string]bool{
		"Ubuntu 24.04.1 LTS [name=seccomp,profile=builtin]":                runtime.GOOS == "linux",
		"Docker Desktop [name=seccomp,profile=unconfined]":                 false,
		"Debian GNU/Linux 13 [name=seccomp,profile=builtin name=rootless]": false,
	} {
		engine(t, info, nil)
		if got := sharesHost(); got != want {
			t.Errorf("%s: %v", info, got)
		}
	}
	engine(t, "", errors.New("no answer"))
	if sharesHost() {
		t.Error("an engine that doesn't answer was taken to share the network")
	}
}

// Of the machine's file systems, the disks are shown, not what containers,
// packages and the system mount.
func TestHiddenFileSystems(t *testing.T) {
	_, line, _ := strings.Cut(settings(true), "[fs]\nhide=")
	line, _, _ = strings.Cut(line, "\n")
	hidden := func(mount string) bool {
		for _, p := range strings.Split(line, ",") {
			if regexp.MustCompile("(?i)^(?:" + p + ")$").MatchString(mount) {
				return true
			}
		}
		return false
	}
	for mount, want := range map[string]bool{
		"/rootfs": false, "/rootfs/home": false, "/rootfs/boot": false, "/rootfs/var/lib/docker": false, "/rootfs/data/eln": false, "/rootfs/mnt/nas": false,
		"/rootfs/boot/efi": true, "/rootfs/snap/engine/1": true, "/rootfs/var/lib/docker/overlay2/x/merged": true, "/rootfs/mnt/wsl/docker-desktop-bind-mounts/x": true,
		"/etc/hosts": true, "/usr/lib/os-release": true, "/etc/glances": true, "/rootfs/run/user/1000": true,
	} {
		if hidden(mount) != want {
			t.Errorf("%s hidden: %v", mount, !want)
		}
	}
}

// A name Docker wouldn't take is left out; without the machine's files (not
// Linux) nothing is mounted for them.
func TestComposeLeavesOutWhatThereIsNot(t *testing.T) {
	got := compose(1, false, "büro pc", nil)
	if strings.Contains(got, "hostname:") || strings.Contains(got, "os-release:") {
		t.Errorf("%s", got)
	}
	got = compose(1, false, "eln-server.example.org", []string{"/etc/os-release"})
	if !strings.Contains(got, "    hostname: \"eln-server.example.org\"\n") || !strings.Contains(got, "/etc/os-release:/etc/os-release:ro") {
		t.Errorf("%s", got)
	}
}
