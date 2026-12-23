package core

import "testing"

func TestDisplayAvailableOn(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		name string
		goos string
		env  map[string]string
		want bool
	}{
		{"macOS", "darwin", nil, true},
		{"Windows", "windows", nil, true},
		{"Linux X11", "linux", map[string]string{EnvDisplay: ":0"}, true},
		{"Linux Wayland", "linux", map[string]string{EnvWayland: "wayland-0"}, true},
		{"Linux no display", "linux", nil, false},
		{"WSL with display", "linux", map[string]string{EnvDisplay: ":0", WSLDistroEnv: "Ubuntu"}, false},
		{"WSL interop", "linux", map[string]string{EnvWayland: "wayland-0", WSLInteropEnv: "/run/WSL/1_interop"}, false},
		{"other", "freebsd", map[string]string{EnvDisplay: ":0"}, false},
	}
	for _, c := range cases {
		if got := displayAvailableOn(c.goos, env(c.env)); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
