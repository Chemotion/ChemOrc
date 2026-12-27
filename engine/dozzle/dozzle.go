package dozzle

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/webtool"
)

// Tool is Dozzle as a web tool: started, stopped and read like every other.
// Its compose file publishes it on the loopback address (the dashboard
// reaches it there; nothing else needs it).
var Tool = webtool.Register(&webtool.Tool{
	Companion:   core.DozzleCompanion,
	Title:       "Dozzle",
	DefaultPort: core.DozzleDefaultPort,
	PortPattern: regexp.MustCompile(`"(?:127\.0\.0\.1:)?(\d+):` + strconv.Itoa(core.DozzleInnerPort) + `"`),
	BasePath:    core.DozzleBasePath,
})

// dozzleBaseRegex matches the DOZZLE_BASE line of payload/compose/dozzle.yml,
// set to core.DozzleBasePath: Dozzle serves its pages, assets and
// streams under that path, which is where the dashboard proxies it.
var dozzleBaseRegex = regexp.MustCompile(`(?m)^(\s*- DOZZLE_BASE=)\S*$`)

// dozzleImageRegex matches the image line of payload/compose/dozzle.yml so
// ConfigureDozzle can set it to ImageDozzle - the constant stays the single
// source of truth even if the embedded file and the constant drift apart.
var dozzleImageRegex = regexp.MustCompile(`(?m)^(\s*image:\s*)\S+$`)

// dozzleScopeEnvironmentLine is the exact environment entry
// payload/compose/dozzle.yml ships by default (scoped to chemOrc-managed
// containers) — stripped out when the user opts into --scope-all instead of
// regenerating the whole file.
//
// It filters on the single net.chemotion.orc.managed=true marker label
// rather than net.chemotion.orc.project, because Docker's label filter ANDs
// together every label= filter passed to it (see moby's MatchKVList), so a
// filter combining both net.chemotion.orc.project (per-instance ELN
// containers) and net.chemotion.orc.component (chemOrc's own infra
// containers: proxy, dozzle, certbot, goaccess) would never match any single
// container — no container carries both label keys. net.chemotion.orc.managed
// is stamped on every chemOrc-created container (both families) specifically
// so a single DOZZLE_FILTER value can select all of them.
const dozzleScopeEnvironmentLine = "      - DOZZLE_FILTER=label=" + core.ManagedLabel + "\n"

// dozzleManagedLabelLine is the marker label of payload/compose/dozzle.yml;
// ConfigureDozzle adds the installation's label after it.
const dozzleManagedLabelLine = "      - " + core.ManagedLabel + "\n"

// dozzleLogService is the compose service that tails chemOrc's log: busybox
// (ImageBusybox) following chem_orc.log in the log folder of workDir,
// which is mounted read-only as a folder: `tail -F` follows the file's name, so a rotation
// (rename and a new file) is followed, which a mount of the single file
// would not (it stays on the old inode). The container has no network, a
// read-only root, no capabilities, and on Unix the user and group that own
// the log (it is 0600), so it can read the logs and nothing else: the rest of
// the work folder (chem_orc.yml with the installation key, the backup
// credentials) is not mounted. It carries the managed labels of Dozzle's own container, and
// the installation's label when there is one. It is one more entry at the
// end of the services of the Dozzle template.
func dozzleLogService(workDir string) string {
	name := core.DozzleLogService
	if id := core.InstallationID(); len(id) >= core.InstallationProxyIDChars {
		name += "-" + id[:core.InstallationProxyIDChars]
	}
	var sb strings.Builder
	sb.WriteString("  " + core.DozzleLogService + ":\n")
	sb.WriteString("    image: " + core.ImageBusybox + "\n")
	sb.WriteString("    container_name: " + name + "\n")
	sb.WriteString("    restart: always\n")
	// tail as process 1 would ignore SIGTERM, and every stop would wait
	// the whole timeout; an init process passes the signal on
	sb.WriteString("    init: true\n")
	if uid := os.Getuid(); uid >= 0 { // -1 on Windows, where Docker Desktop shows files to every user
		sb.WriteString(fmt.Sprintf("    user: \"%d:%d\"\n", uid, os.Getgid()))
	}
	sb.WriteString("    network_mode: none\n")
	sb.WriteString("    read_only: true\n")
	sb.WriteString("    cap_drop: [ALL]\n")
	sb.WriteString(fmt.Sprintf("    command: [\"tail\", \"-n\", \"%d\", \"-F\", \"%s\"]\n", core.DozzleLogTailLines, core.DozzleLogMountPath))
	sb.WriteString("    volumes:\n")
	sb.WriteString("      - type: bind\n")
	sb.WriteString("        source: '" + strings.ReplaceAll(filepath.Join(workDir, core.LogFolder), "'", "''") + "'\n")
	sb.WriteString("        target: " + core.DozzleLogMountDir + "\n")
	sb.WriteString("        read_only: true\n")
	sb.WriteString("    labels:\n")
	sb.WriteString(webtool.LabelLines(core.DozzleLogComponent))
	return sb.String()
}

// ConfigureDozzle configures the Dozzle log viewer service. Rather than
// building the compose YAML from scratch in Go, it starts from the plain,
// checked-in default at payload/compose/dozzle.yml (embedded into the binary
// via main.go's go:embed, exposed here as DefaultConfigsFS) and patches
// into it the port, the image, the path it is served at and whether it shows
// chemOrc's containers only, and adds the installation's labels and the
// container that shows chemOrc's own log.
func ConfigureDozzle(port int, scopeChemOrc bool) (err error) {
	done := core.ActionStart("dozzle configure", "")
	defer func() { done(err, recover()) }()
	if config.DefaultConfigsFS == nil {
		return fmt.Errorf("embedded filesystem is not initialized")
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would configure Dozzle (port=%d scopeChemOrc=%t) - no files written, nothing started.", port, scopeChemOrc)
		return nil
	}
	b, err := fs.ReadFile(config.DefaultConfigsFS, "payload/compose/dozzle.yml")
	if err != nil {
		return fmt.Errorf("failed to read embedded Dozzle compose template: %w", err)
	}
	composeContent := Tool.PortPattern.ReplaceAllString(string(b), fmt.Sprintf(`"127.0.0.1:%d:%d"`, port, core.DozzleInnerPort))
	composeContent = dozzleImageRegex.ReplaceAllString(composeContent, "${1}"+core.ImageDozzle)
	composeContent = dozzleBaseRegex.ReplaceAllString(composeContent, "${1}"+core.DozzleBasePath)
	if !scopeChemOrc {
		composeContent = strings.Replace(composeContent, dozzleScopeEnvironmentLine, "", 1)
	}
	// the installation's label, on the container and its network
	label := core.InstallationLabelValue()
	if label != "" {
		composeContent = strings.Replace(composeContent, dozzleManagedLabelLine, dozzleManagedLabelLine+"      - "+label+"\n", 1)
	}
	// the container that shows chemOrc's own log
	workDir, err := filepath.Abs(core.WorkDir)
	if err != nil {
		return err
	}
	composeContent += dozzleLogService(workDir)
	composeContent += webtool.NetworkLines()
	return Tool.WriteCompose(composeContent)
}
