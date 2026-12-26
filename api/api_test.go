package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/rs/zerolog"
)

var apiTestRunningState bool
var apiTestUserExists bool

func apiTestSetup(t *testing.T) func() {
	// Backup original state
	origConf := core.Conf
	origWorkDir := core.WorkDir
	origCurrentInstance := core.CurrentInstance
	origCallVirtualizer := core.CallVirtualizer
	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommandDir := core.ExecCommandDir
	origDownloadFile := core.DownloadFile
	origInstancePing := engine.InstancePing
	origGetLatestVersion := engine.GetLatestVersion
	origPingInterval := core.PingInterval
	origPingTimeoutExited := core.PingTimeoutExited
	origPingTimeoutDefault := core.PingTimeoutDefault
	origImageFileReader, origAppFileRestorer := config.ImageFileReader, config.AppFileRestorer
	apiTestImageFiles = map[string]string{}
	apiTestRestored = nil
	// the eln image's own files (none unless a test adds some) and the
	// restores into the app volume
	config.ImageFileReader = func(_, name string) (string, bool, error) {
		c, ok := apiTestImageFiles[name]
		return c, ok, nil
	}
	config.AppFileRestorer = func(_, name, _ string, _ bool) error {
		apiTestRestored = append(apiTestRestored, name)
		return nil
	}

	apiTestRunningState = false
	apiTestUserExists = false

	core.WorkDir = t.TempDir()
	core.Conf = core.NewSafeViper()
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	core.CurrentInstance = "testinst"

	if err := core.WriteConfig(true); err != nil {
		t.Fatalf("failed to write initial config: %v", err)
	}

	// Setup mock config
	core.Conf.Set("version", "2.2")
	core.Conf.Set(core.JoinKey(core.StateWord, "version"), core.VersionCLI)
	core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), "testinst")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "name"), "testinst-12345")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "accessAddress"), "http://localhost:4000")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "eln-image-3.1.2")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "port"), 4000)

	if err := core.WriteConfig(false); err != nil {
		t.Fatalf("failed to write updated config: %v", err)
	}

	// Override timers to avoid any delay
	core.PingInterval = 1 * time.Millisecond
	core.PingTimeoutExited = 5 * time.Millisecond
	core.PingTimeoutDefault = 10 * time.Millisecond

	// Mock logic functions
	core.DownloadFile = func(fileURL string, downloadLocation string) (string, error) {
		return downloadLocation, nil
	}
	engine.InstancePing = func(givenName string) string {
		return "200 OK"
	}
	engine.GetLatestVersion = func() string {
		return core.VersionCLI
	}

	core.CallVirtualizer = func(args []string) error {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "up -d") || strings.Contains(argsStr, "up --no-start") {
			apiTestRunningState = true
		}
		if strings.Contains(argsStr, "stop") || strings.Contains(argsStr, "kill") || strings.Contains(argsStr, "down") {
			apiTestRunningState = false
		}
		if strings.Contains(argsStr, "-czf /out/") {
			// the busybox external tar: write its archive into the /out mount
			for i, a := range args {
				if i > 0 && args[i-1] == "-v" && strings.HasSuffix(a, ":/out") {
					file, _, _ := strings.Cut(strings.SplitN(argsStr, "-czf /out/", 2)[1], " ")
					_ = os.MkdirAll(strings.TrimSuffix(a, ":/out"), 0755)
					_ = os.WriteFile(filepath.Join(strings.TrimSuffix(a, ":/out"), strings.Trim(file, "'")), []byte("dummy archive"), 0644)
				}
			}
		}
		return nil
	}

	core.CallVirtualizerDir = func(dir string, args []string) error {
		return core.CallVirtualizer(args)
	}

	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "--version") {
			return []byte("Docker version 28.3.3"), nil
		}
		if argsStr == "compose version --short" {
			return []byte("2.29.1"), nil
		}
		if strings.Contains(argsStr, "stats") {
			return []byte("elnid|50MiB / 2GiB|5%|1%"), nil
		}
		if strings.HasPrefix(argsStr, "ps ") && strings.HasSuffix(argsStr, "{{.ID}}") {
			return []byte("eln\telnid\n"), nil
		}
		if strings.HasPrefix(argsStr, "ps ") || argsStr == "ps" {
			if apiTestRunningState {
				return []byte("Up testinst-eln-1"), nil
			}
			return []byte("Exited testinst-eln-1"), nil
		}
		if strings.Contains(argsStr, "pg_isready") {
			return []byte("accepting connections"), nil
		}
		if strings.Contains(argsStr, "psql") {
			return []byte("success"), nil
		}
		if strings.Contains(argsStr, "volumes") {
			return []byte("testinst-12345_chemotion_app"), nil
		}
		if len(args) > 1 && args[len(args)-2] == "runner" {
			rubyScript := args[len(args)-1]
			var jsonInput map[string]any
			if stdin != nil {
				dec := json.NewDecoder(stdin)
				_ = dec.Decode(&jsonInput)
			}
			if strings.Contains(rubyScript, "unless found.size == 1") {
				// the user finder: the user is test@example.com, TT for short
				key, _ := jsonInput["user"].(string)
				if !apiTestUserExists || (key != "test@example.com" && !strings.EqualFold(key, "TT")) {
					return []byte(`{"found":[]}`), nil
				}
				found := `[{"id":1,"email":"test@example.com","abbr":"TT","name":"first last"}]`
				switch {
				case strings.Contains(rubyScript, "user.destroy"):
					apiTestUserExists = false
					return []byte(`{"found":` + found + `,"result":"@deleted"}`), nil
				case strings.Contains(rubyScript, "locked_at"):
					return []byte(`{"found":` + found + `,"result":"already"}`), nil
				case strings.Contains(rubyScript, "user.update"):
					return []byte(`{"found":` + found + `,"result":"true"}`), nil
				case strings.Contains(rubyScript, "user.type"):
					return []byte(`{"found":` + found + `,"details":{"firstname":"first","lastname":"last","type":"Person"}}`), nil
				}
				return []byte(`{"found":` + found + `}`), nil
			}
			if strings.Contains(rubyScript, "User.find_by") && strings.Contains(rubyScript, "user ? user.email : 'nil'") {
				if email, ok := jsonInput["email"].(string); ok {
					if email == "test@example.com" && apiTestUserExists {
						return []byte(`[{"email":"test@example.com","abbr":"TT","current":null,"last":null,"has_space":true,"used":0,"allocated":0}]`), nil
					}
				}
				return []byte("nil"), nil
			}
			if strings.Contains(rubyScript, "User.new(data)") {
				apiTestUserExists = true
				return []byte("true"), nil
			}
			if strings.Contains(rubyScript, "User.where(deleted_at: nil)") {
				return []byte(`[{"email":"test@example.com","abbr":"TT","current":null,"last":null,"has_space":true,"used":0,"allocated":0}]`), nil
			}
		}
		fullCmd := name + " " + strings.Join(args, " ")
		return apiTestFakeShellOutput(fullCmd)
	}

	return func() {
		core.Conf = origConf
		core.WorkDir = origWorkDir
		core.CurrentInstance = origCurrentInstance
		core.CallVirtualizer = origCallVirtualizer
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommandDir = origExecCommandDir
		core.DownloadFile = origDownloadFile
		engine.InstancePing = origInstancePing
		engine.GetLatestVersion = origGetLatestVersion
		core.PingInterval = origPingInterval
		core.PingTimeoutExited = origPingTimeoutExited
		core.PingTimeoutDefault = origPingTimeoutDefault
		config.ImageFileReader, config.AppFileRestorer = origImageFileReader, origAppFileRestorer
	}
}

// apiTestImageFiles are the eln image's own config files in API tests (path
// in the app folder -> content); apiTestRestored the files restored into the
// app volume.
var (
	apiTestImageFiles map[string]string
	apiTestRestored   []string
)

// apiTestFakeShellOutput reproduces the fake shell-command parsing logic of
// the ExecCommandDir stub. It is called directly by the ExecCommandDir stub's fallback branch.
func apiTestFakeShellOutput(command string) ([]byte, error) {
	if strings.Contains(command, "rails c") {
		_, after, ok := strings.Cut(command, "echo ")
		if ok {
			cmdPart := after
			before, _, ok := strings.Cut(cmdPart, " |")
			if ok {
				railsCmd := before
				railsCmd = strings.Trim(railsCmd, "\\\"'`")

				if strings.Contains(railsCmd, "User.create") {
					apiTestUserExists = true
					return []byte(railsCmd + "\n true"), nil
				}
				if strings.Contains(railsCmd, "User.find_by") && strings.Contains(railsCmd, "destroy") {
					apiTestUserExists = false
					return []byte(railsCmd + "\n@deleted"), nil
				}
				if strings.Contains(railsCmd, ".update") {
					return []byte(railsCmd + "\n true"), nil
				}
				if strings.Contains(railsCmd, "User.find_by") {
					if apiTestUserExists {
						return []byte(railsCmd + "\ntest@example.com"), nil
					}
					return []byte(railsCmd + "\nnil"), nil
				}
				if strings.Contains(railsCmd, "User.where") && strings.Contains(railsCmd, "deleted_at") {
					return []byte(railsCmd + "\n[\"test@example.com\"]"), nil
				}
				if strings.Contains(railsCmd, "User.where") && strings.Contains(railsCmd, "email") {
					return []byte(railsCmd + "\nfirst%last%abbrev%Person"), nil
				}
				return []byte(railsCmd + "\noutput"), nil
			}
		}
	}
	if strings.Contains(command, "ps") {
		if apiTestRunningState {
			return []byte("Up testinst-eln-1"), nil
		}
		return []byte("Exited testinst-eln-1"), nil
	}
	if strings.Contains(command, "volume ls -q") {
		return []byte("testinst_chemotion_db\ntestinst_chemotion_data\nother_volume\ndb-backup\ndata-backup\n"), nil
	}
	if strings.Contains(command, "volumes") || strings.Contains(command, "volume rm") {
		return []byte("testinst-12345_chemotion_app"), nil
	}
	return []byte("output"), nil
}

func TestAPIInstances(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	// Test GET /api/instances
	req := httptest.NewRequest("GET", "/api/instances", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	var list []string
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0] != "testinst" {
		t.Errorf("Expected ['testinst'], got %v", list)
	}

	// Test GET /api/instances/testinst
	req = httptest.NewRequest("GET", "/api/instances/testinst", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}
	// the backup freshness, as `instance check status` says it
	var status struct {
		BackupFreshness *backup.Freshness `json:"backupFreshness"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil || status.BackupFreshness == nil ||
		status.BackupFreshness.Instance != "testinst" || status.BackupFreshness.Limit != "7 days" {
		t.Errorf("backupFreshness: %+v (%v) in %s", status.BackupFreshness, err, rec.Body.String())
	}
}

func TestAPIInstanceControl(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	// Stop instance (should change status)
	req := httptest.NewRequest("POST", "/api/instances/testinst/stop", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	// Start instance
	req = httptest.NewRequest("POST", "/api/instances/testinst/start", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	// An upgrade that doesn't stop the instance ("upgrade-only") refuses a
	// running one with BadRequest (400) and doesn't crash; "all" stops it.
	apiTestRunningState = true
	bodyBytes, _ := json.Marshal(map[string]string{"use": "embedded", "action": "upgrade-only"})
	req = httptest.NewRequest("POST", "/api/instances/testinst/upgrade", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 when upgrading running instance, got %d", rec.Code)
	}
}

func TestAPIUsers(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	apiTestRunningState = true

	server := NewServer()

	// 1. Create a user
	body := CreateUserRequest{
		Email:        "test@example.com",
		Firstname:    "fn",
		Lastname:     "ln",
		Type:         "Person",
		Abbreviation: "ab",
		Password:     "password",
	}
	bBytes, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/instances/testinst/users", bytes.NewReader(bBytes))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("Expected status 201 Created, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 2. Get user details
	req = httptest.NewRequest("GET", "/api/instances/testinst/users/test@example.com", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 3. Update user details
	upBody := UpdateUserRequest{
		Firstname: "newfn",
	}
	upBytes, _ := json.Marshal(upBody)
	req = httptest.NewRequest("PUT", "/api/instances/testinst/users/test@example.com", bytes.NewReader(upBytes))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 4. Delete user
	req = httptest.NewRequest("DELETE", "/api/instances/testinst/users/test@example.com", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}

// TestAPIOriginGuard: only the dashboard's own origin (the Host the request
// was sent to) may call the API from a browser. Before, any localhost port
// passed, so a page on another local port (an ELN, Dozzle, a dev server)
// could drive the dashboard, and SameSite cookies don't separate ports.
func TestAPIOriginGuard(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()
	do := func(method, host, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/instances", nil)
		req.Host = host
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}

	cases := []struct {
		host, origin string
		want         int
	}{
		{"localhost:24366", "http://localhost:24366", http.StatusOK},
		{"127.0.0.1:24366", "http://127.0.0.1:24366", http.StatusOK},
		{"[::1]:24366", "http://[::1]:24366", http.StatusOK},
		{"LOCALHOST:24366", "http://localhost:24366", http.StatusOK},
		{"localhost:24366", "", http.StatusOK},                             // non-browser client
		{"localhost:24366", "http://localhost:3000", http.StatusForbidden}, // other local port
		{"localhost:24366", "http://127.0.0.1:24366", http.StatusForbidden},
		{"localhost:24366", "http://evil.com", http.StatusForbidden},
		{"localhost:24366", "null", http.StatusForbidden},
		{"localhost:24366", "file://localhost:24366", http.StatusForbidden},
	}
	for _, tc := range cases {
		if rec := do("GET", tc.host, tc.origin); rec.Code != tc.want {
			t.Errorf("GET Host %q Origin %q: status %d, want %d", tc.host, tc.origin, rec.Code, tc.want)
		}
	}

	// no CORS grant, ever
	rec := do("OPTIONS", "localhost:24366", "http://localhost:3000")
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-origin preflight: status %d, want 403", rec.Code)
	}
	if got := rec.Result().Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin %q, want none", got)
	}
	rec = do("GET", "localhost:24366", "http://localhost:24366")
	if got := rec.Result().Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin %q on a same-origin GET, want none", got)
	}
	for header, want := range map[string]string{
		"X-Frame-Options": "DENY",
		"Referrer-Policy": "no-referrer",
		"Cache-Control":   "no-store",
	} {
		if got := rec.Result().Header.Get(header); got != want {
			t.Errorf("%s: %q, want %q", header, got, want)
		}
	}
}

// TestAPIHostGuard: while bound to loopback, a request must name a loopback
// Host (DNS rebinding: evil.example resolving to 127.0.0.1 is same-origin
// with itself). Any port, since `gui connect` tunnels from another one.
func TestAPIHostGuard(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	origBind := bindHost
	t.Cleanup(func() { bindHost = origBind })

	server := NewServer()
	do := func(host string) int {
		req := httptest.NewRequest("GET", "/api/instances", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec.Code
	}

	bindHost = "127.0.0.1"
	for _, host := range []string{"localhost:24366", "127.0.0.1:24366", "[::1]:24366", "localhost:40001", "localhost"} {
		if code := do(host); code != http.StatusOK {
			t.Errorf("loopback bind, Host %q: status %d, want 200", host, code)
		}
	}
	for _, host := range []string{"evil.example:24366", "192.168.1.10:24366", "localhost.evil.example:24366"} {
		if code := do(host); code != http.StatusForbidden {
			t.Errorf("loopback bind, Host %q: status %d, want 403", host, code)
		}
	}

	// bound to all interfaces (explicit --token): any Host
	bindHost = "0.0.0.0"
	if code := do("server.example:24366"); code != http.StatusOK {
		t.Errorf("non-loopback bind, Host server.example: status %d, want 200", code)
	}
}

// TestAPICSRFHeaderGuard: with a token set, a state-changing API request
// needs the dashboard's X-Requested-With header or a Bearer token; a session
// cookie alone isn't enough (a form post or no-cors fetch can't add either),
// and a refused request doesn't count as a failed login.
func TestAPICSRFHeaderGuard(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	origAPIToken, origSession := APIToken, currentSessionCookieToken()
	t.Cleanup(func() { APIToken = origAPIToken; sessionCookieToken.Store(origSession) })
	APIToken = "supersecuretoken123"
	sessionCookieToken.Store("session-id-for-test")
	resetAuthFailures("192.0.2.1")

	server := NewServer()
	post := func(path string, set func(*http.Request)) int {
		req := httptest.NewRequest("POST", path, strings.NewReader(`{"token":"wrong"}`))
		req.Header.Set("Content-Type", "application/json")
		set(req)
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec.Code
	}
	cookie := func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "chemorc_session", Value: "session-id-for-test"})
	}

	if code := post("/api/system/credentials/download", cookie); code != http.StatusForbidden {
		t.Errorf("the credentials file with the cookie alone: %d", code)
	}
	get := httptest.NewRequest("GET", "/api/system/credentials/download", nil)
	cookie(get)
	answer := httptest.NewRecorder()
	if server.ServeHTTP(answer, get); strings.HasPrefix(answer.Header().Get("Content-Disposition"), "attachment") {
		t.Errorf("a GET answers the credentials file: %d", answer.Code)
	}
	if code := post("/api/instances/testinst/switch", cookie); code != http.StatusForbidden {
		t.Errorf("cookie-only POST: status %d, want 403", code)
	}
	if code := post("/api/auth/exchange", func(*http.Request) {}); code != http.StatusForbidden {
		t.Errorf("header-less exchange: status %d, want 403", code)
	}
	authFailuresLock.Lock()
	_, counted := authFailures["192.0.2.1"]
	authFailuresLock.Unlock()
	if counted {
		t.Error("a request refused by the guard counted as a failed login")
	}
	if code := post("/api/instances/testinst/switch", func(r *http.Request) {
		cookie(r)
		r.Header.Set(core.GUIRequestHeader, core.NameCLI)
	}); code == http.StatusForbidden || code == http.StatusUnauthorized {
		t.Errorf("cookie + %s POST: status %d, want it through", core.GUIRequestHeader, code)
	}
	if code := post("/api/instances/testinst/switch", func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer supersecuretoken123")
	}); code == http.StatusForbidden || code == http.StatusUnauthorized {
		t.Errorf("Bearer POST: status %d, want it through", code)
	}
	// reads need no header (downloads open in a new tab, the console is a websocket)
	req := httptest.NewRequest("GET", "/api/instances", nil)
	cookie(req)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("cookie-only GET: status %d, want 200", rec.Code)
	}
}

func TestAPINewEndpoints(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	// Ensure the config file exists on disk so WriteConfig(false) succeeds
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	_ = core.Conf.WriteConfig()

	server := NewServer()

	// 1. Get selected instance
	req := httptest.NewRequest("GET", "/api/instances/selected/name", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d", rec.Code)
	}
	var selectedRes map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &selectedRes)
	if selectedRes["selected"] != "testinst" {
		t.Errorf("Expected selected testinst, got %q", selectedRes["selected"])
	}

	// 2. Switch instance
	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-12345")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "port"), 4001)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "accessAddress"), "http://localhost:4001")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "image"), "eln-image-3.1.2")

	req = httptest.NewRequest("POST", "/api/instances/otherinst/switch", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	if core.CurrentInstance != "otherinst" {
		t.Errorf("Expected current instance to switch to otherinst, got %s", core.CurrentInstance)
	}

	// 3. Get system info
	req = httptest.NewRequest("GET", "/api/system/info", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d", rec.Code)
	}
	var systemInfo map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &systemInfo)
	if systemInfo["cliVersion"] != core.VersionCLI {
		t.Errorf("Expected CLI version %s, got %v", core.VersionCLI, systemInfo["cliVersion"])
	}
	if mode, _ := systemInfo["dockerMode"].(string); mode == "" {
		t.Error("Expected what Docker runs as")
	}
	if failures, ok := systemInfo["cronFailures"].([]any); !ok || len(failures) != 0 {
		t.Errorf("Expected an empty cronFailures list, got %v", systemInfo["cronFailures"])
	}

	if systemInfo["localAddress"] != core.AddressDefault {
		t.Errorf("Expected localAddress %s for the new-instance form, got %v", core.AddressDefault, systemInfo["localAddress"])
	}
	if admin, _ := systemInfo["defaultAdmin"].(map[string]any); admin["email"] != core.ELNDefaultAdminEmail {
		t.Errorf("Expected the default admin account for the new-instance form, got %v", systemInfo["defaultAdmin"])
	}

	if warnings, ok := systemInfo["certificateWarnings"].([]any); !ok || len(warnings) != 0 {
		t.Errorf("Expected an empty certificateWarnings list (not null), got %v", systemInfo["certificateWarnings"])
	}

	// 4. A failed scheduled job is shown until the dashboard clears it
	if err := core.RecordCronFailure("instance backup snapshot", "testinst", "run/op", errors.New("disk full")); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/info", nil))
	_ = json.Unmarshal(rec.Body.Bytes(), &systemInfo)
	if failures, _ := systemInfo["cronFailures"].([]any); len(failures) != 1 || !strings.Contains(failures[0].(string), "reference run/op") {
		t.Errorf("Expected the failure with its reference, got %v", systemInfo["cronFailures"])
	}
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("POST", "/api/system/cron-failures/clear", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("clear: %d %s", rec.Code, rec.Body)
	}
	if got, _ := core.CronFailures(); len(got) != 0 {
		t.Errorf("not cleared: %+v", got)
	}
}

func TestServicesAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instDir: %v", err)
	}
	mockCompose := []byte(`version: '3.9'
services:
  db:
    image: postgres:15
  eln:
    image: complat/chemotion:eln-4.0.2
  ketchersvc:
    image: complat/chemotion:ketchersvc-4.0.2
  spectra:
    image: complat/chemotion:spectra-4.0.2
  msconvert:
    image: complat/chemotion:msconvert-4.0.2
`)
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), mockCompose); err != nil {
		t.Fatalf("failed to write compose.yml: %v", err)
	}

	server := NewServer()

	// 1. Get services (should have db, eln, ketchersvc from mock setup)
	req := httptest.NewRequest("GET", "/api/instances/testinst/services", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var services []compose.ServiceStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &services); err != nil {
		t.Fatalf("failed to unmarshal services: %v", err)
	}

	foundKetcher := false
	for _, s := range services {
		if s.Name == "ketchersvc" {
			foundKetcher = true
			if !s.Enabled {
				t.Errorf("Expected ketchersvc to be enabled by default")
			}
		}
	}
	if !foundKetcher {
		t.Errorf("ketchersvc not found in services list: %v", services)
	}

	// 2. Toggle ketchersvc to disable it
	req = httptest.NewRequest("POST", "/api/instances/testinst/services/ketchersvc/toggle", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var toggleRes map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &toggleRes); err != nil {
		t.Fatalf("failed to unmarshal toggle result: %v", err)
	}
	if toggleRes["enabled"] != false {
		t.Errorf("Expected enabled false, got %v", toggleRes["enabled"])
	}
	// what stops working is in the answer (the table's text)
	if w, _ := toggleRes["warnings"].([]any); len(w) != 1 || w[0] != "ketchersvc is off: "+core.ServiceStops("ketchersvc") {
		t.Errorf("warnings: %v", toggleRes["warnings"])
	}

	// 3. Verify it is disabled in the services list
	req = httptest.NewRequest("GET", "/api/instances/testinst/services", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &services); err != nil {
		t.Fatalf("failed to unmarshal services: %v", err)
	}

	for _, s := range services {
		if s.Name == "ketchersvc" && s.Enabled {
			t.Errorf("Expected ketchersvc to be disabled after toggle")
		}
	}

	// 4. Try disabling core service eln via API (should return Bad Request)
	req = httptest.NewRequest("POST", "/api/instances/testinst/services/eln/toggle", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected 400 Bad Request when disabling eln, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// Try disabling core service db via API (should return Bad Request)
	req = httptest.NewRequest("POST", "/api/instances/testinst/services/db/toggle", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected 400 Bad Request when disabling db, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 5. Say where a service comes from: only the optional ones, and only
	// from what can be another server.
	post := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/instances/testinst/services/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}
	for _, c := range []struct {
		path, body string
		status     int
		answer     string
	}{
		{"ketchersvc/source", `{"source":"here"}`, http.StatusOK, `"source":"here"`},
		{"ketchersvc/source", `{"source":"off"}`, http.StatusOK, `"source":"off"`},
		{"ketchersvc/source", `{"source":"on"}`, http.StatusBadRequest, "source must be here, elsewhere or off"},
		{"ketchersvc/source", `{"source":"elsewhere","address":"somewhere"}`, http.StatusBadRequest, "full web address"},
		{"msconvert/source", `{"source":"off"}`, http.StatusBadRequest, "change spectra instead"},
		{"eln/source", `{"source":"off"}`, http.StatusBadRequest, "no service that can be turned off"},
		{"sources", `{"services":{"ketchersvc":{"source":"here"},"spectra":{"source":"off"}}}`, http.StatusOK, `"spectra":{`},
		{"sources", `{"services":{"ketchersvc":{"source":"off"},"spectra":{"source":"on"}}}`, http.StatusBadRequest, "source must be here, elsewhere or off"},
		{"sources", `{"services":{"eln":{"source":"off"}}}`, http.StatusBadRequest, "no service that can be turned off"},
		{"sources", `{}`, http.StatusBadRequest, "name the services"},
		{"ketchersvc/check", `{"address":"ftp://k.example.org"}`, http.StatusBadRequest, "full web address"},
		{"eln/check", `{"address":"https://k.example.org"}`, http.StatusBadRequest, "takes no address"},
		// the address as the ELN needs it; nothing runs here that could ask it
		{"ketchersvc/check", `{"address":"https://k.example.org"}`, http.StatusOK, `"address":"https://k.example.org/render/"`},
	} {
		if rec := post(c.path, c.body); rec.Code != c.status || !strings.Contains(rec.Body.String(), c.answer) {
			t.Errorf("%s %s: %d %s", c.path, c.body, rec.Code, rec.Body.String())
		}
	}
}

// An address in use is checked as the ELN has it, not completed.
func TestServiceCheckOfTheAddressInUse(t *testing.T) {
	defer apiTestSetup(t)()
	path := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", config.AllowedConfigs["config/converter.yml"])
	if err := core.MkdirAllDefault(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(path, []byte("production:\n  :url: https://c.example.org\n")); err != nil {
		t.Fatal(err)
	}
	server := NewServer()
	for address, want := range map[string]string{"https://c.example.org": "https://c.example.org", "https://d.example.org": "https://d.example.org/"} {
		req := httptest.NewRequest("POST", "/api/instances/testinst/services/converter/check", strings.NewReader(`{"address":"`+address+`"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"address":"`+want+`"`) {
			t.Errorf("%s: %d %s", address, rec.Code, rec.Body.String())
		}
	}
}

func TestBackupsAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	backupDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatalf("failed to create backupDir: %v", err)
	}

	now := time.Now()
	formatStamp := func(t time.Time) string {
		return t.Format(core.FileStampLayout)
	}

	// Create a backup from 2 days ago (keep)
	stamp2d := formatStamp(now.AddDate(0, 0, -2))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp2d+".sql.gz"), []byte("db 2d"))

	// Create 3 backups from 10 days ago (keep 2, prune 1)
	t10_0 := time.Date(now.Year(), now.Month(), now.Day()-10, 12, 0, 0, 0, time.Local) // at noon: the three lie in one calendar week
	t10_1 := t10_0.Add(-1 * time.Hour)
	t10_2 := t10_0.Add(-2 * time.Hour)
	stamp10_0 := formatStamp(t10_0)
	stamp10_1 := formatStamp(t10_1)
	stamp10_2 := formatStamp(t10_2)
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp10_0+".sql.gz"), []byte("db 10-0"))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp10_1+".sql.gz"), []byte("db 10-1"))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp10_2+".sql.gz"), []byte("db 10-2"))

	server := NewServer()

	// 1. GET /api/instances/testinst/backups
	req := httptest.NewRequest("GET", "/api/instances/testinst/backups", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var snapshots []backup.SnapshotInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &snapshots); err != nil {
		t.Fatalf("failed to unmarshal snapshots: %v", err)
	}
	if len(snapshots) != 4 {
		t.Errorf("Expected 4 snapshots, got %d", len(snapshots))
	}

	keepCount := 0
	pruneCount := 0
	for _, b := range snapshots {
		if b.Keep {
			keepCount++
		} else {
			pruneCount++
		}
	}
	if keepCount != 3 || pruneCount != 1 {
		t.Errorf("Expected 3 keep and 1 prune, got keep=%d prune=%d", keepCount, pruneCount)
	}

	// 2. POST /api/instances/testinst/backups/prune
	req = httptest.NewRequest("POST", "/api/instances/testinst/backups/prune", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var pruneRes map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &pruneRes); err != nil {
		t.Fatalf("failed to unmarshal prune result: %v", err)
	}
	if pruneRes["deletedCount"] != float64(1) {
		t.Errorf("Expected deletedCount 1, got %v", pruneRes["deletedCount"])
	}

	// Verify file is gone
	exists, _ := core.PathExists(core.JoinPath(backupDir, "testinst-12345-"+stamp10_2+".sql.gz"))
	if exists {
		t.Errorf("Expected testinst-12345-%s.sql.gz to be deleted", stamp10_2)
	}

	// 3. GET /api/instances/testinst/backups/schedule (mocked crontab)
	var mockCrontab string
	restoreMocks := core.SetCrontabMocksForTest(
		func() (string, error) { return mockCrontab, nil },
		func(c string) error { mockCrontab = c; return nil },
	)
	defer restoreMocks()

	req = httptest.NewRequest("GET", "/api/instances/testinst/backups/schedule", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var sched backup.BackupSchedule
	if err := json.Unmarshal(rec.Body.Bytes(), &sched); err != nil {
		t.Fatalf("failed to unmarshal schedule: %v", err)
	}

	if runtime.GOOS != "windows" {
		if !sched.Supported {
			t.Errorf("Expected supported to be true on non-Windows")
		}
		if sched.SnapshotEnabled || sched.Prunes.SnapshotLocal.Enabled {
			t.Errorf("Expected schedule to be disabled initially")
		}

		// 4. POST /api/instances/testinst/backups/schedule
		payload := `{"supported":true,"snapshotEnabled":true,"snapshotCron":"0 2 * * *","prunes":{"snapshot-local":{"enabled":true,"cron":"0 4 * * *"}}}`
		req = httptest.NewRequest("POST", "/api/instances/testinst/backups/schedule", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
		}

		// Fetch again to verify
		req = httptest.NewRequest("GET", "/api/instances/testinst/backups/schedule", nil)
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if err := json.Unmarshal(rec.Body.Bytes(), &sched); err != nil {
			t.Fatalf("failed to unmarshal schedule: %v", err)
		}
		if !sched.SnapshotEnabled || sched.SnapshotCron != "0 2 * * *" {
			t.Errorf("Expected snapshot enabled with '0 2 * * *', got enabled=%t cron=%q", sched.SnapshotEnabled, sched.SnapshotCron)
		}
		if !sched.Prunes.SnapshotLocal.Enabled || sched.Prunes.SnapshotLocal.Cron != "0 4 * * *" {
			t.Errorf("Expected prune enabled with '0 4 * * *', got enabled=%t cron=%q", sched.Prunes.SnapshotLocal.Enabled, sched.Prunes.SnapshotLocal.Cron)
		}
		// the tables of the prunes come with it
		var tables struct {
			PruneJobs     map[string]string `json:"pruneJobs"`
			PruneDefaults map[string]string `json:"pruneDefaults"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &tables); err != nil || tables.PruneJobs["archive-remote"] != core.ScheduleJobPruneArchiveRemote || tables.PruneDefaults["archive-local"] != "weekly" {
			t.Errorf("the prune tables: %+v, %v", tables, err)
		}
	}
}

func TestAPIConfigs(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	// Ensure instance folder exists
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instDir: %v", err)
	}

	// 1. GET /api/instances/testinst/configs -> list
	req := httptest.NewRequest("GET", "/api/instances/testinst/configs", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	var configs []config.ConfigFileInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &configs); err != nil {
		t.Fatalf("failed to unmarshal configs: %v", err)
	}
	if len(configs) != len(config.AllowedConfigNames()) {
		t.Errorf("Expected %d config files, got %d", len(config.AllowedConfigNames()), len(configs))
	}
	kinds := map[string]string{}
	for _, c := range configs {
		kinds[c.Name] = c.Kind
	}
	if kinds["config/ketcher_service.yml"] != "ketcher_service" || kinds["config/converter.yml"] != "converter" || len(kinds) != len(config.AllowedConfigNames()) {
		t.Errorf("kinds = %v", kinds)
	}

	// 2. POST /api/instances/testinst/configs/file?filename=config/indigo_service.yml -> save
	bodyBytes, _ := json.Marshal(SaveConfigRequest{
		Content: "production:\n  adapter: postgresql",
	})
	req = httptest.NewRequest("POST", "/api/instances/testinst/configs/file?filename=config/indigo_service.yml", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 3. GET /api/instances/testinst/configs/file?filename=config/indigo_service.yml -> read
	req = httptest.NewRequest("GET", "/api/instances/testinst/configs/file?filename=config/indigo_service.yml", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	var getRes map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &getRes)
	if getRes["content"] != "production:\n  adapter: postgresql" {
		t.Errorf("Expected content match, got %q", getRes["content"])
	}

	// 4. DELETE /api/instances/testinst/configs/file?filename=config/indigo_service.yml
	// -> the image's own file goes back into the app volume
	req = httptest.NewRequest("DELETE", "/api/instances/testinst/configs/file?filename=config/indigo_service.yml", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	if len(apiTestRestored) != 1 || apiTestRestored[0] != "config/indigo_service.yml" {
		t.Errorf("restored = %v", apiTestRestored)
	}

	// 4b. without a copy, GET shows the image's own file
	apiTestImageFiles["config/indigo_service.yml"] = "production:\n  adapter: image\n"
	req = httptest.NewRequest("GET", "/api/instances/testinst/configs/file?filename=config/indigo_service.yml", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	_ = json.Unmarshal(rec.Body.Bytes(), &getRes)
	if getRes["content"] != "production:\n  adapter: image\n" || getRes["source"] != config.SourceImage {
		t.Errorf("GET without a copy = %v", getRes)
	}

	// 5. Query parameter validation
	req = httptest.NewRequest("GET", "/api/instances/testinst/configs/file", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected 400 when filename parameter is missing, got %d", rec.Code)
	}

	req = httptest.NewRequest("GET", "/api/instances/testinst/configs/file?filename=../malicious.yml", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected 400 when path traversal is attempted, got %d", rec.Code)
	}
}

func TestFileCopy(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	// Create instances directory and instance directory structure
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}

	// 1. Test POST /api/instances/testinst/copy/in with multipart file
	var b bytes.Buffer
	w := multipart.NewWriter(&b)

	// Add destPath parameter
	if err := w.WriteField("destPath", "shared/pullin/testfile.txt"); err != nil {
		t.Fatalf("failed to write field destPath: %v", err)
	}

	// Add file parameter
	fw, err := w.CreateFormFile("file", "testfile.txt")
	if err != nil {
		t.Fatalf("failed to create form file: %v", err)
	}
	if _, err := fw.Write([]byte("hello world inside container")); err != nil {
		t.Fatalf("failed to write to form file: %v", err)
	}
	w.Close()

	req := httptest.NewRequest("POST", "/api/instances/testinst/copy/in", &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 2. Test GET /api/instances/testinst/copy/out?srcPath=shared/pullin/testfile.txt
	core.CallVirtualizer = func(args []string) error {
		argsStr := strings.Join(args, " ")
		t.Logf("CallVirtualizer called with: %s", argsStr)
		if strings.Contains(argsStr, ":/dest") {
			for _, part := range args {
				if before, ok := strings.CutSuffix(part, ":/dest"); ok {
					hostPath := before
					destFile := filepath.Join(hostPath, copyTarget(args))
					t.Logf("Mocking copy out: writing to %s", destFile)
					_ = os.WriteFile(destFile, []byte("hello world inside container"), 0644)
				}
			}
		}
		return nil
	}

	req = httptest.NewRequest("GET", "/api/instances/testinst/copy/out?srcPath=shared/pullin/testfile.txt", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "hello world inside container" {
		t.Errorf("Expected content %q, got %q", "hello world inside container", rec.Body.String())
	}
}

func TestLogs(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	origExecCommandDir := core.ExecCommandDir
	defer func() { core.ExecCommandDir = origExecCommandDir }()

	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		command := strings.Join(args, " ")
		if strings.Contains(command, "ps -a") || strings.Contains(command, "Names") {
			return []byte("eln\te1\nworker\tw1\n"), nil
		}
		if strings.Contains(command, "logs") {
			if strings.HasSuffix(command, " e1") {
				return []byte("eln container log content"), nil
			}
			if strings.HasSuffix(command, " w1") {
				return []byte("worker container log content"), nil
			}
		}
		return []byte(""), nil
	}

	// Create instances directory and instance directory structure
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}

	// 1. Test GET /api/instances/testinst/logs?service=eln
	req := httptest.NewRequest("GET", "/api/instances/testinst/logs?service=eln", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	var res map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}
	if res["logs"] != "eln container log content" {
		t.Errorf("Expected eln logs, got %q", res["logs"])
	}

	// 2. Test GET /api/instances/testinst/logs/dump
	logDir := core.JoinPath(instDir, "shared", "log")
	if err := core.MkdirAllDefault(logDir); err != nil {
		t.Fatalf("failed to create shared/log dir: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(logDir, "init.log"), []byte("init log content")); err != nil {
		t.Fatalf("failed to write init.log: %v", err)
	}

	req = httptest.NewRequest("GET", "/api/instances/testinst/logs/dump", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	contentType := rec.Header().Get("Content-Disposition")
	if !strings.Contains(contentType, "attachment; filename=logs-testinst-") {
		t.Errorf("Expected attachment header, got %q", contentType)
	}
}

// A dry run makes no log dump and says so, instead of a 404 for the file it
// never made.
func TestLogsDumpUnderDryRun(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	if err := core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/logs/dump?dry-run=true", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "[DRY-RUN] would dump the logs of testinst") {
		t.Errorf("dry-run dump: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Content-Disposition") != "" {
		t.Error("a dry run sent a file")
	}
}

func TestAPIRestic(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	// 1. Mock Restic execution via ExecCommandDir, falling back to the base
	// apiTestSetup stub (installed above) for anything restic-unrelated.
	origResticExecCommandDir := core.ExecCommandDir
	defer func() { core.ExecCommandDir = origResticExecCommandDir }()

	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "snapshots") {
			return []byte(`[{"id":"12345678","time":"2026-06-22T10:34:08Z","paths":["/archive"],"hostname":"test-host","username":"test-user"}]`), nil
		}
		if strings.Contains(argsStr, "backup") || strings.Contains(argsStr, "restore") || strings.Contains(argsStr, "forget") || strings.Contains(argsStr, "init") {
			return []byte("success"), nil
		}
		return origResticExecCommandDir(dir, stdin, name, args...)
	}

	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}
	// an existing restic repository (listing never creates one) and its password
	repoDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceArchiveFolder)
	if err := core.MkdirAllDefault(repoDir); err != nil {
		t.Fatalf("failed to create repo dir: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(repoDir, "config"), []byte("{}")); err != nil {
		t.Fatalf("failed to write repo config marker: %v", err)
	}
	coretest.SetArchivePassword(t, "testinst-12345", "test-password")

	// Test GET /api/instances/testinst/backups?type=archive
	req := httptest.NewRequest("GET", "/api/instances/testinst/backups?type=archive", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	var snapshots []backup.ResticSnapshotInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &snapshots); err != nil {
		t.Fatalf("failed to parse restic snapshots: %v", err)
	}
	if len(snapshots) != 1 || snapshots[0].ID != "12345678" {
		t.Errorf("Expected one snapshot with ID 12345678, got %v", snapshots)
	}
	// the key joins an archive with its copy elsewhere
	if len(snapshots) == 1 && !strings.Contains(rec.Body.String(), `"key":"`+snapshots[0].Hostname+"@") {
		t.Errorf("the archive is listed without its key: %s", rec.Body.String())
	}

	// Test POST /api/instances/testinst/backup with type=archive: an eln with
	// a data volume, and an executor that writes the database dump
	if err := core.MkdirAllDefault(core.JoinPath(instDir, "backup")); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte("services:\n  eln:\n    volumes:\n      - chemotion_data:/chemotion/data/\n")); err != nil {
		t.Fatal(err)
	}
	origArchiveCallVirtualizerDir := core.CallVirtualizerDir
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "chemotion backup") {
			_ = core.WriteFileDefault(core.JoinPath(instDir, "backup", "backup-2026-12-03T10-00.sql.gz"), archiveTestDump())
		}
		return origArchiveCallVirtualizerDir(dir, args)
	}
	bodyBytes, _ := json.Marshal(map[string]string{
		"portion": "full",
		"type":    "archive",
	})
	req = httptest.NewRequest("POST", "/api/instances/testinst/backup", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// Test POST /api/instances/testinst/restore/archive
	restoreBytes, _ := json.Marshal(map[string]any{
		"takeName":  true,
		"archiveId": "12345678",
	})
	// Mock postgres check
	origCallVirtualizerDir := core.CallVirtualizerDir
	defer func() { core.CallVirtualizerDir = origCallVirtualizerDir }()
	core.CallVirtualizerDir = func(dir string, args []string) error {
		return nil
	}
	// The handler reaches backup.ArchiveToSnapshotSet and returns its refusal (this
	// archive holds no compose file) as a 500 with the reason.
	req = httptest.NewRequest("POST", "/api/instances/testinst/replace", bytes.NewReader(restoreBytes))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "no compose.yml") {
		t.Errorf("Expected 500 with the archive restore's refusal, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// Test POST /api/instances/testinst/backups/prune?type=archive
	req = httptest.NewRequest("POST", "/api/instances/testinst/backups/prune?type=archive", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}

func TestAPITokenAuth(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	origAPIToken := APIToken
	defer func() {
		APIToken = origAPIToken
	}()
	APIToken = "supersecuretoken123"

	server := NewServer()

	// 1. Request WITHOUT token -> Expect 401 Unauthorized
	req := httptest.NewRequest("GET", "/api/instances", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401 Unauthorized on missing token, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("a refusal that is JSON must say so, Content-Type is %q", ct)
	}

	// 2. Request WITH CORRECT Bearer token -> Expect 200 OK
	req = httptest.NewRequest("GET", "/api/instances", nil)
	req.Header.Set("Authorization", "Bearer supersecuretoken123")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK on correct bearer token, got %d", rec.Code)
	}

	// 3. Request WITH CORRECT query param token -> Expect 200 OK
	req = httptest.NewRequest("GET", "/api/instances?token=supersecuretoken123", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200 OK on correct query parameter token, got %d", rec.Code)
	}

	// 4. Request WITH INCORRECT Bearer token -> Expect 401 Unauthorized
	req = httptest.NewRequest("GET", "/api/instances", nil)
	req.Header.Set("Authorization", "Bearer wrongtoken")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401 Unauthorized on incorrect bearer token, got %d", rec.Code)
	}

	// 5. OPTIONS preflight request WITHOUT token -> Expect 200 OK (OPTIONS is bypassed)
	req = httptest.NewRequest("OPTIONS", "/api/instances", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code == http.StatusUnauthorized {
		t.Errorf("Expected OPTIONS request to bypass token check, but got 401 Unauthorized")
	}
}

func TestAPITokenCookieAndLockout(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	origAPIToken := APIToken
	defer func() {
		APIToken = origAPIToken
	}()
	APIToken = "supersecuretoken123"

	// httptest requests come from this fixed address
	const testIP = "192.0.2.1"
	// Reset failed attempts at start
	resetAuthFailures(testIP)

	// helper to read the per-IP failure count
	failCount := func() int {
		authFailuresLock.Lock()
		defer authFailuresLock.Unlock()
		if state, ok := authFailures[testIP]; ok {
			return state.count
		}
		return 0
	}

	server := NewServer()

	// 1. Post to exchange with INVALID token -> expect 401 Unauthorized
	bodyInvalid, _ := json.Marshal(map[string]string{"token": "wrongtoken"})
	req := httptest.NewRequest("POST", "/api/auth/exchange", bytes.NewBuffer(bodyInvalid))
	req.Header.Set(core.GUIRequestHeader, core.NameCLI)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("Expected 401 Unauthorized, got %d", rec.Code)
	}

	// Verify the per-IP failure count is incremented to 1
	if attempts := failCount(); attempts != 1 {
		t.Errorf("Expected failed attempts to be 1, got %d", attempts)
	}

	// 2. Post to exchange with CORRECT token -> expect 200 OK and cookie
	bodyValid, _ := json.Marshal(map[string]string{"token": "supersecuretoken123"})
	req = httptest.NewRequest("POST", "/api/auth/exchange", bytes.NewBuffer(bodyValid))
	req.Header.Set(core.GUIRequestHeader, core.NameCLI)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200 OK, got %d", rec.Code)
	}

	// Verify the per-IP failure state is cleared on success
	if attempts := failCount(); attempts != 0 {
		t.Errorf("Expected failed attempts to reset to 0, got %d", attempts)
	}

	// Extract cookie from response
	cookies := rec.Result().Cookies()
	var sessionCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "chemorc_session" {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil {
		t.Fatalf("Expected chemorc_session cookie to be set in response")
	}
	// the cookie must carry a distinct session id, never the raw token
	if sessionCookie.Value == "supersecuretoken123" {
		t.Errorf("Session cookie must not contain the raw API token")
	}
	if sessionCookie.Value == "" {
		t.Errorf("Session cookie value is empty")
	}
	// and the cookie must authenticate requests on its own
	req = httptest.NewRequest("GET", "/api/instances", nil)
	req.AddCookie(&http.Cookie{Name: "chemorc_session", Value: sessionCookie.Value})
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200 using session cookie, got %d", rec.Code)
	}
	// a wrong cookie value must not authenticate
	req = httptest.NewRequest("GET", "/api/instances", nil)
	req.AddCookie(&http.Cookie{Name: "chemorc_session", Value: "forged-session-id"})
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("Expected 401 for forged session cookie, got %d", rec.Code)
	}
	if !sessionCookie.HttpOnly {
		t.Errorf("Expected cookie to have HttpOnly=true")
	}
	if sessionCookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("Expected cookie SameSite to be Strict")
	}

	// 3. Make request to /api/instances using the session cookie -> expect 200 OK
	req = httptest.NewRequest("GET", "/api/instances", nil)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200 OK with session cookie, got %d", rec.Code)
	}
}

// TestShutdownAcceptsSessionCookie covers the fallback added alongside the
// GUI's new Logout button: a client that only ever holds the session cookie
// (the common case post-reload — the raw pairing token is stripped from the
// URL right after /api/auth/exchange and never persisted, see App.svelte)
// must still be able to hit /api/shutdown, not just Bearer/query-token
// clients. A forged or missing cookie must still be rejected.
func TestShutdownAcceptsSessionCookie(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	origAPIToken := APIToken
	origSessionCookieToken := currentSessionCookieToken()
	defer func() {
		APIToken = origAPIToken
		sessionCookieToken.Store(origSessionCookieToken)
	}()
	APIToken = "supersecuretoken123"
	sessionCookieToken.Store("")

	server := NewServer()

	// No token, no cookie -> unauthorized, and no shutdown triggered.
	req := httptest.NewRequest("POST", "/api/shutdown", nil)
	req.Header.Set(core.GUIRequestHeader, core.NameCLI)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 with no credentials, got %d", rec.Code)
	}

	// Exchange to mint a real session cookie.
	body, _ := json.Marshal(map[string]string{"token": "supersecuretoken123"})
	req = httptest.NewRequest("POST", "/api/auth/exchange", bytes.NewBuffer(body))
	req.Header.Set(core.GUIRequestHeader, core.NameCLI)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("token exchange failed: got %d", rec.Code)
	}
	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "chemorc_session" {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatalf("expected a chemorc_session cookie from the exchange")
	}

	// A forged cookie must still be rejected.
	req = httptest.NewRequest("POST", "/api/shutdown", nil)
	req.Header.Set(core.GUIRequestHeader, core.NameCLI)
	req.AddCookie(&http.Cookie{Name: "chemorc_session", Value: "forged-session-id"})
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for a forged session cookie, got %d", rec.Code)
	}

	// The real session cookie alone (no Bearer/query token) must authorize
	// the shutdown request.
	req = httptest.NewRequest("POST", "/api/shutdown", nil)
	req.Header.Set(core.GUIRequestHeader, core.NameCLI)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 shutting-down response via session cookie alone, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestWorkspaceContainment(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	t.Chdir(core.WorkDir)

	server := NewServer()

	// 1. Create instances/testinst directory
	instDir := core.JoinPath(core.WorkDir, "instances", "testinst")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create inst dir: %v", err)
	}

	// Write a valid file inside instances/
	validFile := core.JoinPath(instDir, "config.yml")
	if err := core.WriteFileDefault(validFile, []byte("hello content")); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	// 2. Test GET valid file -> Expect 200 OK
	req := httptest.NewRequest("GET", "/api/workspace/file?path=instances/testinst/config.yml", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 3. Test GET invalid path escaping via ".." -> Expect 400 Bad Request
	req = httptest.NewRequest("GET", "/api/workspace/file?path=instances/testinst/../../../outside.txt", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", rec.Code)
	}

	// 4. Test GET file outside instances/ (unallowed) -> Expect 400 Bad Request
	req = httptest.NewRequest("GET", "/api/workspace/file?path=go.mod", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", rec.Code)
	}

	// 5. Test SAVE valid file -> Expect 200 OK
	saveBody := `{"content": "new hello content"}`
	req = httptest.NewRequest("POST", "/api/workspace/file?path=instances/testinst/config.yml", strings.NewReader(saveBody))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	// Verify content was written
	writtenContent, _ := os.ReadFile(validFile)
	if string(writtenContent) != "new hello content" {
		t.Errorf("Expected content 'new hello content', got %q", string(writtenContent))
	}

	// 6. Test symlink escape
	outsideFile := core.JoinPath(core.WorkDir, "outside.txt")
	_ = core.WriteFileDefault(outsideFile, []byte("secret stuff"))

	symlinkPath := core.JoinPath(instDir, "escapelnk")
	if err := os.Symlink(outsideFile, symlinkPath); err == nil {
		defer os.Remove(symlinkPath)
		// Try to GET via symlink path
		req = httptest.NewRequest("GET", "/api/workspace/file?path=instances/testinst/escapelnk", nil)
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("Expected symlink access to be blocked (400 Bad Request), got %d", rec.Code)
		}
	}
}

// The dashboard writes its in-memory copy of chem_orc.yml back on every
// change, so saving chem_orc.yml through the workspace view would be silently
// undone; it's refused, other files still save.
func TestWorkspaceRefusesToSaveConfigFile(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	t.Chdir(core.WorkDir)
	if err := os.WriteFile(core.DefaultConfigFilepath, []byte("version: \"3.0\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	server := NewServer()

	req := httptest.NewRequest("POST", "/api/workspace/file?path=chem_orc.yml", strings.NewReader(`{"content": "edited"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "files edit chem_orc.yml") {
		t.Errorf("saving chem_orc.yml: status %d body %s, want 403 pointing to the CLI", rec.Code, rec.Body.String())
	}
	if data, _ := os.ReadFile(core.DefaultConfigFilepath); string(data) != "version: \"3.0\"\n" {
		t.Errorf("chem_orc.yml changed: %q", data)
	}
}

// The upgrade response carries the API-client warning when the
// upgrade crosses into ELN 4, computed before the instance changes.
func TestAPIUpgradeWarnsWhenCrossingIntoELN4(t *testing.T) {
	for image, wantWarning := range map[string]bool{
		"complat/chemotion:eln-3.1.5": true,
		"complat/chemotion:eln-4.0.1": false,
	} {
		t.Run(image, func(t *testing.T) {
			teardown := apiTestSetup(t)
			defer teardown()
			core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), image)
			origFS := config.DefaultConfigsFS
			defer func() { config.DefaultConfigsFS = origFS }()
			config.DefaultConfigsFS = fstest.MapFS{"payload/compose.yml": &fstest.MapFile{
				Data: []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n"),
			}}
			server := NewServer()
			body, _ := json.Marshal(map[string]string{"use": "embedded", "action": "pull-only"})
			req := httptest.NewRequest("POST", "/api/instances/testinst/upgrade", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			server.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
			}
			var resp map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}
			warning, _ := resp["warning"].(string)
			if (warning != "") != wantWarning || (wantWarning && !strings.Contains(warning, core.ChemotionApiURL)) {
				t.Errorf("warning = %q, want a ChemotionApi warning: %v", warning, wantWarning)
			}
		})
	}
}

// An unreadable status (docker ps failed: "unknown") is not a shut-down
// instance; the upgrade is refused before anything is taken down.
func TestAPIUpgradeRefusesUnknownStatus(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	stubbed := core.ExecCommandDir
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "ps" {
			return nil, os.ErrNotExist
		}
		return stubbed(dir, stdin, name, args...)
	}
	if status := core.InstanceStatus("testinst"); status != "unknown" {
		t.Fatalf("setup: status = %q, want unknown", status)
	}
	var destructive []string
	core.CallVirtualizer = func(args []string) error {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "down") || strings.Contains(joined, "volume rm") {
			destructive = append(destructive, joined)
		}
		return nil
	}
	body, _ := json.Marshal(map[string]string{"use": "embedded", "action": "upgrade-only"})
	req := httptest.NewRequest("POST", "/api/instances/testinst/upgrade", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status %d (%s), want 400 for an instance whose status is unknown", rec.Code, rec.Body.String())
	}
	if len(destructive) > 0 {
		t.Errorf("ran %v on an instance whose status is unknown", destructive)
	}
	// "all" stops the instance itself, so it isn't refused up front; the
	// upgrade still refuses while the status stays unknown, before anything
	// destructive runs.
	body, _ = json.Marshal(map[string]any{"use": "embedded", "action": "all", "noBackup": true})
	req = httptest.NewRequest("POST", "/api/instances/testinst/upgrade", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	if rec.Code == http.StatusOK || len(destructive) > 0 {
		t.Errorf("all on an unknown status: %d (%s), destructive %v", rec.Code, rec.Body.String(), destructive)
	}
}

func TestParityAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	coretest.AllPortsFree(t) // the proxy's ports are named; the machine may use them

	server := NewServer()

	// 1. Test Proxy Status Endpoint
	req, _ := http.NewRequest("GET", "/api/system/proxy/status", nil)
	rr := httptest.NewRecorder()
	server.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rr.Code)
	}
	var proxyStatus map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &proxyStatus)
	if proxyStatus["sslEmail"] != "" || proxyStatus["letsEncryptEmailHelp"] != proxy.LetsEncryptEmailHelp || proxyStatus["letsEncryptHostHelp"] != proxy.LetsEncryptHostHelp {
		t.Errorf("want no address yet and the two explanations, got %v", proxyStatus)
	}

	// Let's Encrypt without an address, or with a wrong one, is refused.
	for _, email := range []string{"", "not an address"} {
		body, _ := json.Marshal(map[string]any{"proxyType": "nginx", "httpPort": 80, "httpsPort": 443, "sslType": "letsencrypt", "sslEmail": email})
		req, _ = http.NewRequest("POST", "/api/system/proxy/configure", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rr = httptest.NewRecorder()
		server.ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "email address") {
			t.Errorf("email %q: got %d %s, want 400 naming the email address", email, rr.Code, rr.Body.String())
		}
	}

	// 2. Test Dozzle Status Endpoint
	req, _ = http.NewRequest("GET", "/api/system/dozzle/status", nil)
	rr = httptest.NewRecorder()
	server.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rr.Code)
	}

	// 3. Test Stale Resources List Endpoint
	req, _ = http.NewRequest("GET", "/api/system/cleanup/stale", nil)
	rr = httptest.NewRecorder()
	server.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rr.Code)
	}
	// nothing stale is an empty list, never null (the dashboard reads its length)
	if body := strings.TrimSpace(rr.Body.String()); body != "[]" {
		t.Errorf("stale resources with none found = %s, want []", body)
	}

	// 4. Test Configure Proxy Endpoint
	payload := []byte(`{"proxyType":"nginx","httpPort":80,"httpsPort":443,"ssl":false}`)
	req, _ = http.NewRequest("POST", "/api/system/proxy/configure", bytes.NewBuffer(payload))
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	server.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	// 5. Test Console WS Endpoint route validation
	req, _ = http.NewRequest("GET", "/api/instances/invalid_inst_name_xyz/console/ws", nil)
	rr = httptest.NewRecorder()
	server.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 for invalid instance console/ws, got %d", rr.Code)
	}
}

// archiveTestDump is a gzipped plain-format pg_dump that passes the dump
// verification of an archive (header and completion trailer).
func archiveTestDump() []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte("--\n-- PostgreSQL database dump\n--\nSELECT 1;\n--\n-- PostgreSQL database dump complete\n--\n"))
	_ = w.Close()
	return b.Bytes()
}

// captureAPILog points core.ZLog at a buffer at trace level for one test.
func captureAPILog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	origLog, origLevel := core.ZLog, zerolog.GlobalLevel()
	t.Cleanup(func() { core.ZLog = origLog; zerolog.SetGlobalLevel(origLevel) })
	zerolog.SetGlobalLevel(zerolog.TraceLevel)
	core.ZLog = zerolog.New(&buf)
	return &buf
}

// A failed GUI login is a warning in chem_orc.log, and so is the lockout
// that repeated failures cause; the wrong token itself never is.
func TestFailedGUILoginIsAWarning(t *testing.T) {
	buf := captureAPILog(t)
	origToken, origIssued := APIToken, tokenIssuedAt
	t.Cleanup(func() {
		APIToken, tokenIssuedAt = origToken, origIssued
		authFailuresLock.Lock()
		authFailures = map[string]*authFailState{}
		authFailuresLock.Unlock()
	})
	SetToken("supersecuretoken123")
	authFailuresLock.Lock()
	authFailures = map[string]*authFailState{}
	authFailuresLock.Unlock()

	server := NewServer()
	for range authFailureThreshold {
		req := httptest.NewRequest("GET", "/api/instances?token=wrongguess", nil)
		req.RemoteAddr = "203.0.113.5:4444"
		server.ServeHTTP(httptest.NewRecorder(), req)
	}
	var failed, lockouts int
	for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if strings.Contains(line, `"security":"login-failed"`) {
			failed++
			if !strings.Contains(line, `"level":"warn"`) || !strings.Contains(line, `"remote":"203.0.113.5"`) {
				t.Errorf("failed login line = %s", line)
			}
		}
		if strings.Contains(line, `"security":"login-lockout"`) {
			lockouts++
		}
	}
	if failed != authFailureThreshold || lockouts != 1 {
		t.Errorf("%d failed-login and %d lockout lines, want %d and 1:\n%s", failed, lockouts, authFailureThreshold, buf)
	}
	if strings.Contains(buf.String(), "wrongguess") {
		t.Errorf("the guessed token reached the log:\n%s", buf)
	}
}

// Each GUI request is one trace line: method, path, status, duration — never
// the query string, which can carry the token.
func TestGUIRequestsAreLoggedAtTraceWithoutTheQuery(t *testing.T) {
	buf := captureAPILog(t)
	origToken := APIToken
	t.Cleanup(func() { APIToken = origToken })
	APIToken = ""
	server := NewServer()
	req := httptest.NewRequest("GET", "/api/operations/current?token=secrettoken", nil)
	server.ServeHTTP(httptest.NewRecorder(), req)

	var line string
	for l := range strings.SplitSeq(buf.String(), "\n") {
		if strings.Contains(l, `"message":"GUI request"`) {
			line = l
		}
	}
	for _, want := range []string{`"level":"trace"`, `"method":"GET"`, `"path":"/api/operations/current"`, `"status":200`, `"duration_ms":`} {
		if !strings.Contains(line, want) {
			t.Errorf("request line lacks %s: %q", want, line)
		}
	}
	if strings.Contains(buf.String(), "secrettoken") {
		t.Errorf("the query string reached the log:\n%s", buf)
	}
}

// copyTarget is the name the copy helper is told to write in /dest.
func copyTarget(args []string) string {
	for _, a := range args {
		if name, ok := strings.CutPrefix(a, "/dest/"); ok {
			return name
		}
	}
	return ""
}

// A downloaded file's name cannot break out of the Content-Disposition
// header, and an uploaded file keeps only its own name.
func TestFileCopyNamesStayInTheirPlace(t *testing.T) {
	defer apiTestSetup(t)()
	server := NewServer()
	if err := core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")); err != nil {
		t.Fatal(err)
	}
	const name = `we"ird; filename=evil.txt`
	core.CallVirtualizer = func(args []string) error {
		for _, part := range args {
			if host, ok := strings.CutSuffix(part, ":/dest"); ok {
				_ = os.WriteFile(filepath.Join(host, copyTarget(args)), []byte("data"), 0o644)
			}
		}
		return nil
	}
	req := httptest.NewRequest("GET", "/api/instances/testinst/copy/out?srcPath=shared/"+url.QueryEscape(name), nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d: %s", rec.Code, rec.Body.String())
	}
	disp, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
	if err != nil || disp != "attachment" || params["filename"] != name || len(params) != 1 {
		t.Errorf("Content-Disposition %q parses as %v %v (%v)", rec.Header().Get("Content-Disposition"), disp, params, err)
	}

	var sent []string
	core.CallVirtualizer = func(args []string) error { sent = args; return nil }
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("destPath", "shared/up.txt")
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="../../evil.txt"`)
	fw, _ := w.CreatePart(h)
	_, _ = fw.Write([]byte("x"))
	w.Close()
	req = httptest.NewRequest("POST", "/api/instances/testinst/copy/in", &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(sent) == 0 || sent[len(sent)-1] != "/src/evil.txt" {
		t.Errorf("upload: %d %v", rec.Code, sent)
	}
}

// Only a regular file leaves an instance through the download, and never the
// file with the storage credentials.
func TestFileDownloadRefusesLinksFoldersAndCredentials(t *testing.T) {
	defer apiTestSetup(t)()
	server := NewServer()
	if err := core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "host-secret")
	if err := os.WriteFile(secret, []byte("HOSTSECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	var made func(dest, target string) error
	calls := 0
	core.CallVirtualizer = func(args []string) error {
		calls++
		for _, part := range args {
			if host, ok := strings.CutSuffix(part, ":/dest"); ok {
				return made(host, copyTarget(args))
			}
		}
		return nil
	}
	get := func(srcPath string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/instances/testinst/copy/out?srcPath="+url.QueryEscape(srcPath), nil)
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}

	made = func(dest, target string) error { return os.Symlink(secret, filepath.Join(dest, target)) }
	if rec := get("shared/note.txt"); rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "HOSTSECRET") {
		t.Errorf("link: %d %s", rec.Code, rec.Body.String())
	}
	made = func(dest, target string) error {
		if err := os.Mkdir(filepath.Join(dest, target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dest, target, "a.txt"), []byte("a"), 0o600)
	}
	if rec := get("shared"); rec.Code != http.StatusBadRequest {
		t.Errorf("folder: %d %s", rec.Code, rec.Body.String())
	}
	before := calls
	for _, p := range []string{"archive/" + ("x" + core.SnapshotSecretsSuffix), "archive/../archive//" + ("x" + core.SnapshotSecretsSuffix), "shared/link/" + strings.ToUpper(("x" + core.SnapshotSecretsSuffix))} {
		if rec := get(p); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body.String())
		}
	}
	if calls != before {
		t.Error("the helper was run for a credentials file")
	}
	// paths that name the instance folder itself or leave it run no helper
	for _, p := range []string{"a/..", ".", "..", "../x", "/etc/passwd", "shared/../.."} {
		if rec := get(p); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body.String())
		}
	}
	if calls != before {
		t.Error("the helper was run for a path outside the instance folder")
	}
}

// An upload into an instance has a limit: past it the answer is 413 and
// nothing is copied.
func TestUploadIntoInstanceIsLimited(t *testing.T) {
	defer apiTestSetup(t)()
	was := copyInLimit
	copyInLimit = 1 << 10
	t.Cleanup(func() { copyInLimit = was })
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("destPath", "shared/pullin/big.bin")
	fw, _ := w.CreateFormFile("file", "big.bin")
	_, _ = fw.Write(bytes.Repeat([]byte("x"), 8<<10))
	w.Close()
	req := httptest.NewRequest("POST", "/api/instances/testinst/copy/in", &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("an upload past the limit: %d %s", rec.Code, rec.Body.String())
	}
}
