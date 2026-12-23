package core

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func engineAnswers(t *testing.T, os, info string, err error) {
	t.Helper()
	origOS, origExec := hostOS, ExecCommand
	t.Cleanup(func() { hostOS, ExecCommand = origOS, origExec })
	hostOS = os
	ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		if len(args) == 0 || args[0] != "info" {
			t.Errorf("unexpected docker %v", args)
		}
		return []byte(info), err
	}
}

func TestEngineKind(t *testing.T) {
	for _, tc := range []struct {
		name, os, info string
		err            error
		want           DockerKind
	}{
		{"rootful", "linux", "Ubuntu 24.04 [name=apparmor name=seccomp,profile=builtin]", nil, DockerRootful},
		{"empty list of options", "linux", "Ubuntu []", nil, DockerRootful},
		{"rootless", "linux", "Ubuntu 24.04 [name=seccomp,profile=builtin name=rootless]", nil, DockerRootless},
		{"desktop on linux", "linux", "Docker Desktop [name=seccomp,profile=unconfined]", nil, DockerDesktop},
		{"not running", "linux", "", errors.New("daemon down"), DockerUnknown},
		{"unreadable", "linux", "something else", nil, DockerUnknown},
		{"macOS is not asked", "darwin", "Ubuntu [name=seccomp]", nil, DockerDesktop},
		{"Windows is not asked", "windows", "Ubuntu [name=seccomp]", nil, DockerDesktop},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engineAnswers(t, tc.os, tc.info, tc.err)
			if got := EngineKind(); got != tc.want {
				t.Errorf("EngineKind() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRootfulDockerRefusalAndWarning(t *testing.T) {
	origConf := Conf
	t.Cleanup(func() { Conf = origConf })
	Conf = NewSafeViper()
	engineAnswers(t, "linux", "Ubuntu [name=seccomp]", nil)

	err := RootfulDockerRefusal()
	if err == nil || !strings.Contains(err.Error(), "--accept-rootful-docker") || !strings.Contains(err.Error(), RootlessGuideURL) {
		t.Fatalf("refusal %v", err)
	}
	if RootfulDockerWarning() != "" {
		t.Errorf("warns before the risk is accepted")
	}
	Conf.Set(JoinKey(StateWord, "accept-rootful-docker"), true)
	if RootfulDockerRefusal() != nil || !strings.Contains(RootfulDockerWarning(), RootlessGuideURL) {
		t.Errorf("accepted: refusal %v, warning %q", RootfulDockerRefusal(), RootfulDockerWarning())
	}
	engineAnswers(t, "linux", "Ubuntu [name=rootless]", nil)
	if RootfulDockerRefusal() != nil || RootfulDockerWarning() != "" {
		t.Errorf("a rootless engine is neither refused nor warned of")
	}
}
