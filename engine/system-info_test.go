package engine

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// TestDockerStartsAtBoot (GitHub #40): on Linux the answer comes from
// `systemctl is-enabled docker`, whose state is read even from a non-zero
// exit ("disabled" exits 1); no systemctl or no state is "unknown". Other
// platforms run nothing and point at Docker Desktop's setting.
func TestDockerStartsAtBoot(t *testing.T) {
	orig := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = orig })
	var ran []string
	stub := func(out string, err error) {
		core.ExecCommand = func(_ io.Reader, name string, args ...string) ([]byte, error) {
			ran = append(ran, name+" "+strings.Join(args, " "))
			return []byte(out), err
		}
	}
	exit1 := errors.New("exit status 1")

	for _, tc := range []struct {
		out     string
		err     error
		want    string
		comment string
	}{
		{"enabled\n", nil, "enabled", "enabled"},
		{"disabled\n", exit1, "disabled (instances stay down after a reboot", "disabled"},
		{"masked\n", exit1, "masked (", "masked"},
		{"", errors.New(`exec: "systemctl": executable file not found in $PATH`), "unknown", "no systemctl"},
		{"System has not been booted with systemd as init system (PID 1). Can't operate.\n", exit1, "unknown", "no systemd"},
	} {
		ran = nil
		stub(tc.out, tc.err)
		got := DockerStartsAtBoot("linux")
		if !strings.HasPrefix(got, tc.want) {
			t.Errorf("%s: DockerStartsAtBoot = %q, want it to start with %q", tc.comment, got, tc.want)
		}
		if len(ran) != 1 || ran[0] != "systemctl is-enabled docker" {
			t.Errorf("%s: ran %q, want systemctl is-enabled docker", tc.comment, ran)
		}
	}

	for _, goos := range []string{"darwin", "windows"} {
		ran = nil
		stub("enabled", nil)
		if got := DockerStartsAtBoot(goos); !strings.HasPrefix(got, "not checked (Docker Desktop: enable 'Start Docker Desktop when you sign in')") {
			t.Errorf("%s: DockerStartsAtBoot = %q", goos, got)
		}
		if len(ran) != 0 {
			t.Errorf("%s: ran %q, want nothing", goos, ran)
		}
	}

	stub("enabled\n", nil)
	if info := GetSystemInfo(); !strings.Contains(info, "\n- Docker starts at boot: ") {
		t.Errorf("GetSystemInfo lacks the Docker-at-boot line:\n%s", info)
	}
}

func TestGetSystemStatsAndSystemInfo(t *testing.T) {
	// Simply call GetSystemStats and GetSystemInfo to make sure they run and do not panic
	stats, err := GetSystemStats()
	if err != nil {
		t.Logf("GetSystemStats returned error (expected in some mock environments): %v", err)
	} else {
		if stats.CLIVersion == "" {
			t.Errorf("Expected CLIVersion to be set in SystemStats")
		}
	}

	info := GetSystemInfo()
	if info == "" {
		t.Errorf("Expected non-empty system info message")
	}
}

// TestGetSystemStats_DockerVersionStripped locks in that only the bare x.y.z
// version survives from `docker --version` output — the redundant "Docker
// version " phrase AND any trailing ", build <hash>" tag are both dropped at
// the source, so every caller (API/GUI, CLI) gets just the version number.
func TestGetSystemStats_DockerVersionStripped(t *testing.T) {
	origExecCommand := core.ExecCommand
	defer func() { core.ExecCommand = origExecCommand }()

	tests := []struct {
		raw  string
		want string
	}{
		{"Docker version 29.5.3, build d1c06ef", "29.5.3"},
		{"Docker version 26.1.3, build abcdef", "26.1.3"},
		{"docker version 20.10.12", "20.10.12"},
		{"DOCKER VERSION 24.0.0", "24.0.0"},
	}

	for _, tc := range tests {
		core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
			return []byte(tc.raw), nil
		}
		stats, err := GetSystemStats()
		if err != nil {
			t.Fatalf("GetSystemStats failed: %v", err)
		}
		if stats.DockerVersion != tc.want {
			t.Errorf("for raw %q: want DockerVersion %q, got %q", tc.raw, tc.want, stats.DockerVersion)
		}
	}
}

// The system details say what Docker runs as; nothing is refused for it.
func TestSystemDetailsSayTheDockerMode(t *testing.T) {
	origExecCommand := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExecCommand })
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "info" {
			return []byte("Docker Desktop [name=seccomp]\n"), nil
		}
		return []byte("Docker version 29.5.3, build d1c06ef"), nil
	}
	stats, err := GetSystemStats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.DockerMode != "Docker Desktop" {
		t.Errorf("DockerMode = %q", stats.DockerMode)
	}
	if info := GetSystemInfo(); !strings.Contains(info, "\n- Docker mode: Docker Desktop\n") {
		t.Errorf("GetSystemInfo lacks what Docker runs as:\n%s", info)
	}
}
