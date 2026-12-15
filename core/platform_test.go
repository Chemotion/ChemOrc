package core

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestEnginePlatform(t *testing.T) {
	orig := ExecCommand
	t.Cleanup(func() { ExecCommand = orig })
	answer := "linux/arm64\n"
	var asked []string
	ExecCommand = func(_ io.Reader, name string, args ...string) ([]byte, error) {
		asked = args
		if answer == "" {
			return nil, errors.New("daemon down")
		}
		return []byte(answer), nil
	}
	if p, err := EnginePlatform(); err != nil || p != PlatformLinuxArm64 {
		t.Errorf("EnginePlatform = %q, %v", p, err)
	}
	if !slices.Equal(asked, EnginePlatformArgs()) || !slices.Contains(asked, EnginePlatformFormat) {
		t.Errorf("asked %v", asked)
	}
	answer = "windows/amd64"
	if _, err := EnginePlatform(); err == nil || !strings.Contains(err.Error(), "windows/amd64") {
		t.Errorf("an unsupported platform was taken: %v", err)
	}
	answer = ""
	if _, err := EnginePlatform(); err == nil {
		t.Error("a failed query gave a platform")
	}

	answer = "linux/amd64\n"
	if p, err := ImagePlatform("x:1"); err != nil || p != PlatformLinuxAmd64 || !slices.Equal(asked, ImagePlatformArgs("x:1")) {
		t.Errorf("ImagePlatform = %q, %v (asked %v)", p, err, asked)
	}
}

func TestPlatformValidate(t *testing.T) {
	for _, p := range SupportedPlatforms {
		if err := PlatformValidate(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, p := range []string{"", "amd64", "linux/arm/v7", "linux/amd64 "} {
		if PlatformValidate(p) == nil {
			t.Errorf("%q was taken", p)
		}
	}
}
