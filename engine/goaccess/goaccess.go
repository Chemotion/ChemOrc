// Package goaccess runs the Network Dashboard: GoAccess reading the reverse
// proxy's access log, which shows who visits the instances. It belongs to no
// proxy: it can be set up before there is one (it waits for the log to
// appear), and stays when the proxy's type changes, as every proxy writes
// the same log in a format it reads.
package goaccess

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/webtool"
)

// Tool is the Network Dashboard as a web tool. Its port carries only the
// WebSocket with the live figures, and only for the dashboard's server (see
// core.GoAccessOrigin); the page itself is a file (Report).
var Tool = webtool.Register(&webtool.Tool{
	Companion:     core.GoAccessCompanion,
	Title:         core.GoAccessTitle,
	DefaultPort:   core.GoAccessDefaultPort,
	PortPattern:   regexp.MustCompile(`"127\.0\.0\.1:(\d+):7890"`),
	BasePath:      core.GoAccessBasePath,
	DashboardOnly: true,
})

// SocketPath is where the page's WebSocket is served, under BasePath.
const SocketPath = core.GoAccessBasePath + "/ws"

// placeholderURL is the WebSocket address GoAccess writes into its page;
// Report puts the one of the browser's own address in its place.
const placeholderURL = "ws://" + core.ToolHost + SocketPath

// browserURL is a JavaScript expression: SocketPath at the address the page
// was opened at. The port is always written out, as GoAccess's script adds
// its own to an address without one.
const browserURL = `(location.protocol==="https:"?"wss://":"ws://")+location.hostname+":"+(location.port||(location.protocol==="https:"?"443":"80"))+"` + SocketPath + `"`

const (
	reportFolder = "report" // the page
	dataFolder   = "data"   // the figures, kept over restarts
	// keepDays: the figures of older days are dropped.
	keepDays = 365
	// anonymizeFlag removes the last part of each visitor's address.
	anonymizeFlag = " --anonymize-ip"
)

// Configure writes the Network Dashboard's compose file. anonymize: store
// and show the visitors' addresses without their last part.
//
// The container has no rights: an ordinary user (the owner of the files it
// writes), a read-only root, no capabilities. It reads the proxy's log
// folder, and writes its page and its figures in its own.
func Configure(port int, anonymize bool) (err error) {
	done := core.ActionStart(Tool.Companion.Name+" configure", "")
	defer func() { done(err, recover()) }()
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would configure the %s (port=%d anonymize=%t) - no files written, nothing started.", Tool.Title, port, anonymize)
		return nil
	}
	// made here, as Docker would make a missing folder as root
	if err = os.MkdirAll(core.ProxyCompanion.Dir().Join(core.ProxyLogFolder).String(), 0755); err != nil {
		return err
	}
	for _, folder := range []string{reportFolder, dataFolder} { // they name visitors
		if err = os.MkdirAll(filepath.Join(Tool.Companion.Dir().String(), folder), 0700); err != nil {
			return err
		}
	}
	core.LogDecision("", "goaccess settings").Int("port", port).Bool("anonymize", anonymize).Msgf("%s configured", Tool.Title)
	return Tool.WriteCompose(compose(port, anonymize))
}

func compose(port int, anonymize bool) string {
	log := "/logs/" + core.ProxyAccessLog
	// COMBINED reads the logs of nginx and Apache, and Traefik's
	command := "goaccess " + log + " --log-format=COMBINED --no-global-config --no-progress --real-time-html --html-report-title='" + core.GoAccessTitle + "'"
	if anonymize {
		command += anonymizeFlag
	}
	command += fmt.Sprintf(" --persist --restore --db-path=/data --keep-last=%d --origin=%s --ws-url=%s -o /report/%s", keepDays, core.GoAccessOrigin, placeholderURL, reportFile)

	var sb strings.Builder
	sb.WriteString("services:\n  goaccess:\n")
	sb.WriteString("    image: " + core.ImageGoAccess + "\n")
	sb.WriteString("    restart: always\n    init: true\n")
	if uid := os.Getuid(); uid >= 0 {
		sb.WriteString(fmt.Sprintf("    user: \"%d:%d\"\n", uid, os.Getgid()))
	} else { // Windows, where Docker Desktop shows files to every user
		sb.WriteString("    user: \"65534:65534\"\n")
	}
	// The image declares a volume for its web folder, which isn't used here:
	// without a mount there, every container made leaves an unnamed one behind.
	sb.WriteString("    read_only: true\n    tmpfs: [/tmp, /var/www/goaccess]\n    cap_drop: [ALL]\n    security_opt: [\"no-new-privileges:true\"]\n")
	// GoAccess ends when there is no log: wait for a proxy to write one
	sb.WriteString("    entrypoint: [\"/bin/sh\", \"-c\"]\n")
	sb.WriteString(fmt.Sprintf("    command: [\"until [ -s %s ]; do sleep 2; done; exec %s\"]\n", log, command))
	sb.WriteString(fmt.Sprintf("    ports:\n      - \"%s:%d:7890\"\n", core.LoopbackAddress, port))
	sb.WriteString("    volumes:\n")
	sb.WriteString("      - ../" + core.ProxyCompanion.Folder + "/" + core.ProxyLogFolder + ":/logs:ro\n")
	sb.WriteString("      - ./" + reportFolder + ":/report\n      - ./" + dataFolder + ":/data\n")
	sb.WriteString("    labels:\n" + webtool.LabelLines(core.GoAccessCompanion.Component))
	sb.WriteString(webtool.NetworkLines())
	return sb.String()
}

// Anonymizes reports whether the visitors' addresses are shortened; true
// while it isn't configured (the default).
func Anonymizes() bool {
	content := Tool.ComposeContent()
	return content == nil || strings.Contains(string(content), anonymizeFlag)
}

const reportFile = "index.html"

// HasVisits reports whether the proxy has logged a visit: until then
// there is nothing to show.
func HasVisits() bool {
	info, err := os.Stat(core.ProxyCompanion.Dir().Join(core.ProxyLogFolder, core.ProxyAccessLog).String())
	return err == nil && info.Size() > 0
}

// Report is GoAccess's page, which gets its live figures from SocketPath at
// the address it was opened at, with socketKey as its key (the page runs
// sandboxed, without the dashboard's session: see the dashboard's server).
func Report(socketKey string) ([]byte, error) {
	page, err := os.ReadFile(filepath.Join(Tool.Companion.Dir().String(), reportFolder, reportFile))
	if err != nil {
		return nil, err
	}
	quoted := `"` + placeholderURL + `"`
	if !strings.Contains(string(page), quoted) {
		return nil, core.ToError("the page of the %s names no WebSocket address; configure it again", Tool.Title)
	}
	return []byte(strings.Replace(string(page), quoted, browserURL+`+"?key=`+socketKey+`"`, 1)), nil
}
