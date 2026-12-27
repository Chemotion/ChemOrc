package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/proxy"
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
	if _, err := core.RecordCronFailure("instance backup snapshot", "testinst", "run/op", errors.New("disk full")); err != nil {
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
