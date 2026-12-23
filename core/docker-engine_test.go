package core

import (
	"errors"
	"io"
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
		says           string
	}{
		{"rootful", "linux", "Ubuntu 24.04 [name=apparmor name=seccomp,profile=builtin]", nil, DockerRootful, "root"},
		{"empty list of options", "linux", "Ubuntu []", nil, DockerRootful, "root"},
		{"rootless", "linux", "Ubuntu 24.04 [name=seccomp,profile=builtin name=rootless]", nil, DockerRootless, "rootless"},
		{"desktop on linux", "linux", "Docker Desktop [name=seccomp,profile=unconfined]", nil, DockerDesktop, "Docker Desktop"},
		{"not running", "linux", "", errors.New("daemon down"), DockerUnknown, "unknown"},
		{"unreadable", "linux", "something else", nil, DockerUnknown, "unknown"},
		{"macOS is not asked", "darwin", "Ubuntu [name=seccomp]", nil, DockerDesktop, "Docker Desktop"},
		{"Windows is not asked", "windows", "Ubuntu [name=seccomp]", nil, DockerDesktop, "Docker Desktop"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engineAnswers(t, tc.os, tc.info, tc.err)
			if got := EngineKind(); got != tc.want {
				t.Errorf("EngineKind() = %v, want %v", got, tc.want)
			} else if got.String() != tc.says {
				t.Errorf("says %q, want %q", got, tc.says)
			}
		})
	}
}
