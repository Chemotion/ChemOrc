package proxy

import (
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// startScene is a work folder with a fake Docker: what `compose up` answers
// for each web server, and what `docker inspect` says of its container.
type startScene struct {
	upFails map[string]error  // by proxy type
	states  map[string]string // by proxy type, "running 0" when absent
	ups     []string          // the type of each `compose up`
	status  string            // what `compose ps` says
}

func newStartScene(t *testing.T) *startScene {
	t.Helper()
	stubNetworkDocker(t, nil)
	t.Chdir(t.TempDir())
	s := &startScene{upFails: map[string]error{}, states: map[string]string{}}
	origWorkDir, origExec, origCompose, origTime, origPoll := core.WorkDir, core.ExecCommand, core.CallVirtualizerDir, settleTime, settlePoll
	core.WorkDir, settleTime, settlePoll = ".", 0, 0
	t.Cleanup(func() {
		core.WorkDir, core.ExecCommand, core.CallVirtualizerDir, settleTime, settlePoll = origWorkDir, origExec, origCompose, origTime, origPoll
	})
	emptyProxyConf(t)
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		switch {
		case slices.Contains(args, "{{.Status}}"):
			return []byte(s.status), nil
		case args[0] == "inspect":
			settings, _ := ReadProxySettings()
			if args[len(args)-1] != proxyContainerName(settings.Type) {
				t.Errorf("asked about the container %s", args[len(args)-1])
			}
			if state := s.states[settings.Type]; state != "" {
				return []byte(state), nil
			}
			return []byte("running 0\n"), nil
		case args[0] == "logs":
			return []byte("bad configuration\n"), nil
		}
		return nil, nil
	}
	core.CallVirtualizerDir = func(_ string, args []string) error {
		if len(args) > 1 && args[1] == "up" {
			settings, _ := ReadProxySettings()
			s.ups = append(s.ups, settings.Type)
			return s.upFails[settings.Type]
		}
		return nil
	}
	return s
}

func configured(t *testing.T, proxyType string, port int) {
	t.Helper()
	if err := ConfigureProxy(ProxySettings{Type: proxyType, HTTPPort: port, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}
}

// A proxy that does not start with its new type, because `up` fails or
// because its web server ends right after, goes back to the one that worked.
func TestAFailedStartGoesBackToTheFormerProxy(t *testing.T) {
	for name, fail := range map[string]func(*startScene){
		"up fails":        func(s *startScene) { s.upFails["traefik"] = errors.New("port is already allocated") },
		"it ends at once": func(s *startScene) { s.states["traefik"] = "restarting 1" },
	} {
		t.Run(name, func(t *testing.T) {
			s := newStartScene(t)
			configured(t, "nginx", 8080)
			if err := StartProxy(); err != nil {
				t.Fatal(err)
			}
			before, _ := ReadProxySettings()
			files, err := os.ReadFile("proxy/nginx.conf")
			if err != nil {
				t.Fatal(err)
			}
			configured(t, "traefik", 8081)
			s.ups = nil
			fail(s)
			err = StartProxy()
			if !errors.Is(err, ErrWentBack) || !strings.Contains(err.Error(), "traefik proxy did not start") || !strings.Contains(err.Error(), "nginx proxy runs again") {
				t.Fatalf("the error does not tell what happened: %v", err)
			}
			if name == "it ends at once" && !strings.Contains(err.Error(), "bad configuration") {
				t.Errorf("the web server's own words are missing: %v", err)
			}
			if now, _ := ReadProxySettings(); now != before {
				t.Errorf("the settings are %+v, want %+v", now, before)
			}
			if again, _ := os.ReadFile("proxy/nginx.conf"); string(again) != string(files) {
				t.Error("nginx.conf is not as it was")
			}
			if !slices.Equal(s.ups, []string{"traefik", "nginx"}) {
				t.Errorf("started %v", s.ups)
			}
		})
	}
}

// Cancelling the download of the new proxy's images neither starts the former
// proxy again nor throws the new settings away.
func TestACancelledDownloadKeepsTheNewSettings(t *testing.T) {
	s := newStartScene(t)
	configured(t, "nginx", 8080)
	if err := StartProxy(); err != nil {
		t.Fatal(err)
	}
	configured(t, "traefik", 8081)
	s.ups = nil
	s.upFails["traefik"] = core.ErrPullCancelled
	if err := StartProxy(); !errors.Is(err, core.ErrPullCancelled) || errors.Is(err, ErrWentBack) {
		t.Errorf("the error is %v", err)
	}
	if now, _ := ReadProxySettings(); now.Type != "traefik" || !slices.Equal(s.ups, []string{"traefik"}) {
		t.Errorf("the settings are %+v, started %v", now, s.ups)
	}
}

// With the settings it worked with, or none known, a failed start is just
// an error; when the former proxy does not start either, both reasons are told.
func TestAFailedStartWithoutAWayBack(t *testing.T) {
	s := newStartScene(t)
	s.upFails["nginx"] = errors.New("first reason")
	configured(t, "nginx", 8080)
	if err := StartProxy(); err == nil || len(s.ups) != 1 {
		t.Errorf("nothing known: %v, started %v", err, s.ups)
	}
	delete(s.upFails, "nginx")
	if err := StartProxy(); err != nil {
		t.Fatal(err)
	}
	s.upFails["nginx"] = errors.New("first reason")
	s.ups = nil
	if err := StartProxy(); err == nil || strings.Contains(err.Error(), "went back") || len(s.ups) != 1 {
		t.Errorf("same settings: %v, started %v", err, s.ups)
	}
	configured(t, "traefik", 8080)
	s.upFails["traefik"] = errors.New("second reason")
	if err := StartProxy(); err == nil || !strings.Contains(err.Error(), "first reason") || !strings.Contains(err.Error(), "second reason") {
		t.Errorf("both fail: %v", err)
	}
}

// A proxy started by a chemOrc that kept no note has a way back too: the
// settings it runs with are noted when it is configured anew.
func TestTheRunningSettingsAreNotedBeforeAChange(t *testing.T) {
	s := newStartScene(t)
	configured(t, "nginx", 8080)
	s.status = "Up 2 days"
	configured(t, "traefik", 8080)
	s.upFails["traefik"] = errors.New("no")
	if err := StartProxy(); err == nil || !strings.Contains(err.Error(), "nginx proxy runs again") {
		t.Errorf("no way back: %v", err)
	}
	// a change that works becomes what is gone back to
	delete(s.upFails, "traefik")
	configured(t, "traefik", 8080)
	if err := StartProxy(); err != nil {
		t.Fatal(err)
	}
	if worked, ok := workedSettings(); !ok || worked.Type != "traefik" {
		t.Errorf("noted %+v", worked)
	}
}
