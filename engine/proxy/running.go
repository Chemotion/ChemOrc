package proxy

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// OwnPorts are the ports the running proxy itself holds, none while it isn't
// running: configuring it again for them is no collision.
func OwnPorts() []int {
	settings, ok := ReadProxySettings()
	if !ok {
		return nil
	}
	if status, err := ProxyStatus(); err != nil || status != "Running" {
		return nil
	}
	return settings.ports()
}

// StartProxy starts the proxy container. When the proxy does not start with
// settings other than those it last worked with, it goes back to those
// (goBack) and still returns an error. A download that was cancelled changes
// nothing: the proxy that runs goes on, and the new settings wait for the next
// start. Once the images are there, a change of settings is finished or taken
// back whatever signal comes: ending in between would leave a web server that
// fails, or the files of one proxy with the container of the other.
func StartProxy() (err error) {
	done := core.ActionStart("proxy start", "")
	defer func() { done(err, recover()) }()
	if _, err := os.Stat(core.ProxyCompanion.ComposePath()); os.IsNotExist(err) {
		return fmt.Errorf("proxy is not configured. Please run configure first")
	}
	settings, known := ReadProxySettings()
	worked, hasWayBack := workedSettings()
	hasWayBack = hasWayBack && known && worked != settings
	err = pullProxyImages()
	if err == nil {
		if hasWayBack {
			defer core.HoldInterrupt("start of the reverse proxy")(&err)
		}
		err = bringUp(settings)
	}
	if err == nil && hasWayBack {
		if err = watchStart(settings); err != nil {
			err = fmt.Errorf("failed to start proxy service: %w", err)
		}
	}
	if err != nil && hasWayBack && !errors.Is(err, core.ErrPullCancelled) {
		return goBack(settings, worked, err)
	}
	if err == nil && known {
		noteWorked(settings)
	}
	return err
}

// RestartProxy stops the proxy that runs and starts it with the files in its
// folder, after a change of its settings. The images are downloaded while
// the former proxy still serves. From its stop on, a signal is held until a
// proxy runs again: ending in between would leave none.
func RestartProxy() (err error) {
	done := core.ActionStart("proxy restart", "")
	defer func() { done(err, recover()) }()
	if err := pullProxyImages(); err != nil {
		return err
	}
	defer core.HoldInterrupt("restart of the reverse proxy")(&err)
	// a Ctrl-C of the terminal ends the stop as well; the start then puts
	// right what is left
	if err := StopProxy(); err != nil && core.Interrupted() == nil {
		return err
	}
	return StartProxy()
}

// pullProxyImages downloads the images of the proxy that are not here yet.
func pullProxyImages() error {
	if err := core.PullMissing("", core.ProxyCompanion.Dir()); err != nil {
		return fmt.Errorf("failed to download the images of the proxy: %w", err)
	}
	return nil
}

// bringUp starts the proxy with the files in its folder, which were written
// for settings (the zero value for a compose file without them). Its images
// were downloaded before (pullProxyImages).
func bringUp(settings ProxySettings) error {
	proxyDir := core.ProxyCompanion.Dir()
	// a self-signed certificate near its end is replaced before the web
	// server reads it
	if !core.DryRun() && (settings.SSL == core.SSLSelfSigned || settings.SSL == core.SSLCustom) {
		if err := ensureProxyCertificate(proxyDir, settings.SSL, settings.Type); err != nil {
			core.LogWarn(err, "Could not renew the proxy's self-signed certificate")
		}
	}
	status, _ := ProxyStatus()
	// the external networks its compose file names (also Traefik's shared one)
	ensureProxyNetworks()
	if err := core.CallVirtualizerDir(proxyDir, []string{"compose", "up", "-d", "--remove-orphans"}); err != nil {
		return fmt.Errorf("failed to start proxy service: %w", err)
	}
	// `up` leaves a running web server alone when only its files changed,
	// and it reads them at start only
	if settings.Type != "" && status == "Running" && loadedWebFiles() != webFilesDigest() {
		if err := restartWebServer(proxyDir, settings); err != nil {
			return fmt.Errorf("failed to restart the proxy with its new configuration: %w", err)
		}
		core.LogDecision("", "proxy start").Str("choice", "restart the web server").Str("reason", "its configuration changed since it started").Msg("Restarted the reverse proxy to apply its new configuration.")
	}
	noteWebFilesLoaded()
	return nil
}

// restartWebServer restarts what reads proxyWebServerFiles: behind Traefik
// that is the server of the state pages, which runs for routed instances only.
func restartWebServer(proxyDir string, settings ProxySettings) error {
	service := settings.Type
	if service == "traefik" {
		if len(ProxiedInstances()) == 0 {
			return nil
		}
		service = core.ProxyPagesComponent
	}
	return core.CallVirtualizerDir(proxyDir, []string{"compose", "restart", service})
}

// webFilesDigest is the fingerprint of the files the web server reads when
// it starts; loadedWebFiles is that of the files it last started with, as
// noteWebFilesLoaded wrote it down.
func webFilesDigest() string {
	snapshot := proxyFilesSnapshot()
	delete(snapshot, core.ProxyCompanion.ComposePath())
	sum := sha256.New()
	for _, path := range slices.Sorted(maps.Keys(snapshot)) {
		fmt.Fprintf(sum, "%s %d\n%s\n", filepath.Base(path), len(snapshot[path]), snapshot[path])
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func loadedWebFiles() string {
	data, _ := os.ReadFile(filepath.Join(core.ProxyCompanion.Dir(), core.ProxyLoadedFile))
	return strings.TrimSpace(string(data))
}

func noteWebFilesLoaded() {
	if core.DryRun() {
		return
	}
	path := filepath.Join(core.ProxyCompanion.Dir(), core.ProxyLoadedFile)
	if err := os.WriteFile(path, []byte(webFilesDigest()+"\n"), 0o644); err != nil {
		core.LogWarn(err, "Could not write down which configuration the reverse proxy runs with")
	}
}

// StopProxy stops the proxy container.
func StopProxy() (err error) {
	done := core.ActionStart("proxy stop", "")
	defer func() { done(err, recover()) }()
	proxyDir := core.ProxyCompanion.Dir()
	composeFile := filepath.Join(proxyDir, core.ComposeFilename)
	if _, err := os.Stat(composeFile); os.IsNotExist(err) {
		return nil
	}
	// Orphans too: after a change of the type, the running container is the
	// old type's, which the compose file no longer names.
	if err := core.CallVirtualizerDir(proxyDir, []string{"compose", "down", "--remove-orphans"}); err != nil {
		return fmt.Errorf("failed to stop proxy service: %w", err)
	}
	return nil
}

// ProxyStatus gets the status of the proxy service.
func ProxyStatus() (string, error) {
	proxyDir := core.ProxyCompanion.Dir()
	composeFile := filepath.Join(proxyDir, core.ComposeFilename)
	if _, err := os.Stat(composeFile); os.IsNotExist(err) {
		return "Not Configured", nil
	}
	res, err := core.ExecCommand(nil, core.Virtualizer, "compose", "-f", composeFile, "ps", "--format", "{{.Status}}")
	if err != nil {
		return "Unknown", err
	}
	status := strings.TrimSpace(string(res))
	if status == "" {
		return "Stopped", nil
	}
	if strings.Contains(status, core.StatusUp) || strings.Contains(status, "Running") {
		return "Running", nil
	}
	return "Stopped", nil
}

// retireRenamedProxy stops the proxy's compose project when its compose
// file names another project than ProxyProjectName: the installation's id
// changed (a key made anew, or taken over from a backup), and the project
// under the new name would find the ports taken. It reports
// whether that proxy was running, so the caller starts it again under its
// new name once its files are written.
func retireRenamedProxy(proxyDir string) (wasRunning bool) {
	doc, err := core.ReadYamlNode(filepath.Join(proxyDir, core.ComposeFilename))
	if err != nil || len(doc.Content) == 0 {
		return false
	}
	name := core.FindMapValue(doc.Content[0], "name")
	if name == nil || name.Value == "" || name.Value == ProxyProjectName() {
		return false
	}
	status, _ := ProxyStatus()
	core.LogInfo("The reverse proxy is now named %s, after this installation's id (it was %s); stopping it under its old name.", ProxyProjectName(), name.Value)
	if err := core.CallVirtualizerDir(proxyDir, []string{"compose", "down"}); err != nil {
		core.LogWarn(err, "Could not stop the reverse proxy %s; stop its containers by hand", name.Value)
	}
	return status == "Running"
}
