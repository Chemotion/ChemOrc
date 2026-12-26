package core

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/rs/zerolog"
)

const (
	NameProject   = "Chemotion ELN"
	NameCLI       = "chemOrc"
	VersionConfig = "3.0"
	// LogFolder is the folder of the work folder that holds chemOrc's own log
	// files (LogFilename, LogWarnFilename, their rotated files and
	// LogLockFilename), mode LogFolderMode. It is the only part of the work
	// folder the log tailer of Dozzle can read. LogDisplayName is how the
	// log is named in messages.
	LogFolder      = "logs"
	LogFolderMode  = 0o700
	LogFilename    = "chem_orc.log"
	LogDisplayName = LogFolder + "/" + LogFilename
	// The log rotates at LogMaxBytes into LogFilename.1.gz (newest) …
	// LogFilename.<LogKeepRotated>.gz; a rotated file is gzip-compressed
	// (LogGzipSuffix). Warn and error lines are also written to
	// LogWarnFilename, which is small and keeps its history much longer
	// (rotation at LogWarnMaxBytes, LogWarnKeepRotated files). Why these
	// numbers: developer guide, "Log rotation". LogLockFilename serialises
	// writes and rotation between processes, for both files.
	LogMaxBytes        = 5 << 20
	LogKeepRotated     = 30
	LogGzipSuffix      = ".gz"
	LogWarnFilename    = "chem_orc.warn.log"
	LogWarnMaxBytes    = 2 << 20
	LogWarnKeepRotated = 20
	LogLockFilename    = LockFilePrefix + LogFilename + LockFileSuffix
	// After a rotation fails (Windows refuses to rename a log another
	// process holds open) the next try is LogRotateRetry later.
	LogRotateRetry = time.Minute
	// ValueShorthands are the one-letter flags that take a value (-i, -H,
	// -p, -n): in a bundle such as -ih the rest after one of them is its
	// value, not more flags.
	ValueShorthands = "iHpn"
	// SelectedInstanceFlag is the long name of -i.
	SelectedInstanceFlag = "selected-instance"
	// The shells chemOrc can complete its commands in with Tab. The script for a shell
	// that does not look for it by itself lies in CompletionFolder of the
	// user's configuration folder, loaded by a block between these two
	// lines in the shell's start-up file.
	ShellBash            = "bash"
	ShellZsh             = "zsh"
	ShellFish            = "fish"
	ShellPowerShell      = "powershell"
	CompletionFolder     = "chemorc"
	CompletionBlockBegin = "# >>> chemOrc completion >>>"
	CompletionBlockEnd   = "# <<< chemOrc completion <<<"
	// The dashboard's log view (GET /api/system/log) returns the newest
	// LogViewDefaultLines lines that match, at most LogViewMaxLines.
	LogViewDefaultLines = 500
	LogViewMaxLines     = 5000
	// A failed command's output is kept as its first OpErrorHeadLines and its
	// last OpErrorTailLines lines (the error of a Ruby trace is at its top,
	// the summary at its end), "... N lines ..." between. outputHead/Tail
	// bytes bound what is held while the command runs.
	OpErrorHeadLines = 20
	OpErrorTailLines = 40
	OutputHeadBytes  = 8 << 10
	OutputTailBytes  = 16 << 10
	// OpIDBytes is how many random bytes an operation reference's `op` has
	// (shown as twice as many hex digits; see op-ref.go).
	OpIDBytes = 3
	// RefHeader is the response header in which the dashboard's server
	// returns a request's reference ("<run>/<req>"); JSON error bodies carry
	// it as `ref` too.
	RefHeader = "X-Chemorc-Ref"
	// InvokedByEnv names the interface a run serves when it isn't the CLI's
	// default: cron jobs set it to IfaceCron. Every log line carries it as
	// `iface`.
	InvokedByEnv = "CHEMORC_INVOKED_BY"
	// ScheduledRunArg, as the first argument, says the same as
	// InvokedByEnv=IfaceCron: a task of the Windows Task Scheduler can't set
	// an environment variable (TakeScheduledRunArg).
	ScheduledRunArg = "--scheduled"
	// ServerTokenEnv holds the dashboard's session token, as --token
	// does, but out of the process list.
	ServerTokenEnv = "CHEMORC_SERVER_TOKEN"
	// GUISessionEnv carries the dashboard's session id to the program that
	// takes over after an update of chemOrc, so the open page stays signed
	// in; it is read once and removed.
	GUISessionEnv = "CHEMORC_GUI_SESSION"
	// GUITokenEnv carries a generated session token the same way; a token
	// the operator gave travels as ServerTokenEnv.
	GUITokenEnv = "CHEMORC_GUI_TOKEN"
	IfaceCLI    = "cli"
	IfaceGUI    = "gui"
	IfaceCron   = "cron"
	// IfaceDashboard marks the lines the dashboard's own page reported
	// (POST /api/system/client-log): errors in the browser, not in the
	// server. ClientLogMaxBytes caps a report's body; at most
	// ClientLogRateLimit reports are taken per ClientLogRateWindow, the rest
	// are counted and dropped; the Max...Chars limits cut the text fields.
	IfaceDashboard        = "dashboard"
	ClientLogMaxBytes     = 8 << 10
	ClientLogRateLimit    = 20
	ClientLogRateWindow   = time.Minute
	ClientLogMaxMessage   = 1000
	ClientLogMaxStack     = 3000
	ClientLogMaxField     = 200
	DefaultConfigFilepath = "chem_orc.yml"
	// DebugConfigFilename: the copy of the configuration a debug run writes;
	// shown and compared with its secrets replaced, like chem_orc.yml.
	DebugConfigFilename     = "chem_orc.debug.yml"
	ChemCLI01ConfigFilename = "chemotion-cli.yml" // chemCLI 0.1's configuration file (version "1.0")
	ChemCLI01ConfigVersion  = "1.0"
	ChemCLI01Refusal        = "This folder belongs to chemCLI 0.1. Convert it with chemCLI 0.2.33 first (copy chemotion-cli.yml to chem_cli.yml and run chemCLI 0.2.33 here once, as its README describes), then run " + NameCLI + " again."
	ChemCLI02ConfigFilename = "chem_cli.yml" // chemCLI 0.2's configuration file, migrated to chem_orc.yml

	// The takeover of a chemCLI 0.2 folder (engine/takeover/chemcli.go).
	// chemCLI 0.2 labelled its containers and volumes with ChemCLILabelProject
	// and kept each instance's compose files under the ChemCLI* names; the
	// takeover moves them to ComposeFilename, OrcComposeFilename and
	// AdminComposeFilename, and
	// archives what it changes as ChemCLITakeoverArchivePrefix + stamp +
	// ChemCLITakeoverArchiveSuffix (FileStampLayout, host clock).
	//
	// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
	ChemCLILabelProject     = "net.chemotion.cli.project"
	ChemCLIComposeFilename  = "docker-compose.yml"
	ChemCLIOverrideFilename = "docker-compose.cli.yml"
	ChemCLILogFilename      = "chem_cli.log"
	// RetiredProgramSuffix is added to the name of a program that is set
	// aside: chemOrc's previous version after `system maintain update`, and
	// chemCLI's program after the takeover.
	RetiredProgramSuffix         = ".old"
	ChemCLITakeoverArchivePrefix = "migration-from-chemCLI-"
	ChemCLITakeoverArchiveSuffix = ".tar.gz"
	// ChemCLIBackupStampLayout is the stamp chemCLI's backup script puts in
	// its backup-<stamp> files (two-digit year): read only, to name the
	// snapshot set a taken-over backup becomes.
	ChemCLIBackupStampLayout = "060102-150405"
	// ChemCLIPullinFolder is an instance's shared/pullin (its .env and
	// config files are archived); ChemCLIRecommendedVersion and
	// ChemCLIRecommendedELN are what the takeover's preview recommends for
	// an instance below MinimumELNVersion: upgrade it with that chemCLI
	// first, so it isn't down until `instance upgrade`.
	//
	// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
	ChemCLIPullinFolder = "shared/pullin"
	// ChemCLIBackupFolder: where the image's backup script wrote for chemCLI
	// 0.2; the takeover moves those files into the instance's backup folder.
	ChemCLIBackupFolder       = "shared/backup"
	ChemCLIRecommendedVersion = "0.2.33"
	ChemCLIRecommendedELN     = "4.0.2"
	// ChemCLIComposeURLPrefix + commit + ChemCLIComposeURLSuffix is where
	// chemCLI 0.2 read the compose file of an ELN release
	// (ChemCLIComposeCommits).
	//
	// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
	ChemCLIComposeURLPrefix = "https://raw.githubusercontent.com/Chemotion/ChemOrc/"
	ChemCLIComposeURLSuffix = "/payload/docker-compose.yml"
	// ChemCLIReleaseComposeURLPrefix + tag + ChemCLIReleaseComposeURLSuffix
	// is the docker-compose.yml asset of a chemCLI release.
	//
	// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
	ChemCLIReleaseComposeURLPrefix = "https://github.com/Chemotion/ChemCLI/releases/download/"
	ChemCLIReleaseComposeURLSuffix = "/docker-compose.yml"
	// ChemCLIConfigVersions are the versions of chem_cli.yml (its top-level
	// version) chemCLI 0.2 wrote: 2.0 (0.2.0–0.2.4), 2.1 (0.2.5–0.2.12, adds
	// cli_state.latest_eln and later first_port), 2.2 (0.2.13–0.2.33, adds
	// cli_state.patches). Every one is taken over the same way.
	//
	// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
	ChemCLIConfigVersions = "2.0 2.1 2.2"

	ComposeFilename = "compose.yml"
	// An instance's compose files, merged in this order (InstanceComposeFiles):
	// ComposeFilename is the upstream pin; OrcComposeFilename is everything
	// chemOrc writes (labels, environment, secrets, volume names, the
	// service toggles, the routing of chemOrc's Traefik proxy), rewritten
	// freely and readable by its owner only; AdminComposeFilename is the
	// admin's own file: chemOrc creates it once, with only
	// AdminComposeContent, and never writes it again, and as the last file
	// it has the final say.
	OrcComposeFilename   = "compose.orc.yml"
	AdminComposeFilename = "compose.override.yml"
	// ProxyNetworkKey is the key, in the compose.orc.yml of an instance
	// chemOrc's proxy routes, of the instance's own network with the proxy
	// (ProxyRoute). Not "proxy": an admin's file may well use that key for
	// a network of its own, and the two would merge.
	ProxyNetworkKey = "chemorc-proxy"
	// InstanceEnvFilename is the .env of an instance folder (not
	// shared/pullin's): it names the compose files for Docker Compose
	// (ComposeFileEnv, ComposePathSeparatorEnv), so chemOrc's calls and a
	// hand-typed `docker compose` in the folder see the same files.
	InstanceEnvFilename     = ".env"
	ComposeFileEnv          = "COMPOSE_FILE"
	ComposePathSeparatorEnv = "COMPOSE_PATH_SEPARATOR"
	ComposePathSeparator    = ":"
	// AdminComposeContent is what a new AdminComposeFilename holds: an
	// explanation and an empty services map (Docker Compose wants a mapping).
	AdminComposeContent = "# Your own additions to this instance's Docker Compose configuration.\n" +
		"# chemOrc created this file once and never writes into it. Docker Compose\n" +
		"# merges it last, after compose.yml (the ELN release) and compose.orc.yml\n" +
		"# (what chemOrc writes): labels and environment merge by key and your\n" +
		"# values win; lists such as ports, cap_add and cap_drop are appended to,\n" +
		"# so tag one with !override to replace it or !reset [] to empty it (but\n" +
		"# not the top-level networks: chemOrc's Traefik proxy adds its own there).\n" +
		"services: {}\n"
	// PlainHTTPWarning is said when an instance gets a plain http:// address
	// on a host other than the local machine (PlainHTTPWarningFor): a warning
	// only, it blocks nothing.
	PlainHTTPWarning = "Always use HTTPS: set up a proxy (`system plugins proxy`)"
	StateWord        = "cli_state"
	SelectorWord     = "selected"  // key that is expected in the configFile to figure out the selected instance
	InstancesWord    = "instances" // the folder/key in which chemotion expects to find all the instances
	Virtualizer      = "docker"
	AddressDefault   = "http://localhost"
	// AddressPrefill is what a prompt for a web address starts with; the
	// user may delete or change it.
	AddressPrefill = "https://"
	// MinimumVirtualizer is the oldest Docker Engine chemOrc runs on
	// (ConfirmVirtualizer). An instance behind a proxy publishes its port on
	// 127.0.0.1 only. Engine 28.0.0 stopped hosts on the same network from
	// reaching ports bound to loopback; 28.3.3 fixed CVE-2025-54388, where a
	// firewalld reload made published ports, loopback-only ones included,
	// reachable from outside.
	MinimumVirtualizer = "28.3.3"
	MinimumCompose     = "2.24.0" // the override's !reset and !override tags need Docker Compose 2.24
	RepositoryGH       = "https://github.com/Chemotion/chemOrc"
	DocsSiteURL        = "https://chemotion.github.io/ChemOrc" // the docs folder of main, as web pages
	AirgapGuideURL     = RepositoryGH + "/blob/main/docs/computer/isolated-installations.md"
	// DockerPostinstallURL is Docker's guide to using it without sudo (the
	// docker group), the set-up chemOrc recommends on Linux.
	DockerPostinstallURL = "https://docs.docker.com/engine/install/linux-postinstall/"
	ChemotionApiURL      = "https://github.com/Chemotion/ChemotionApi"
	// Where the dashboard's Help page leads besides DocsSiteURL: the ELN's
	// documentation, the page for first steps with chemOrc on the same site,
	// and the Chemotion helpdesk.
	ElnDocsURL        = "https://chemotion.net/docs"
	GettingStartedURL = ElnDocsURL + "/eln/install-configure/ChemOrc"
	HelpdeskURL       = "https://chemotion.net/helpdesk"
	// LatestReleaseFiles is where a repository on GitHub has the files of its
	// latest full release. To a pre-release that can be an older chemOrc,
	// which doesn't have every file asked for.
	LatestReleaseFiles = "/releases/latest/download/"
	// LatestReleaseComposeURL is the compose file of chemOrc's latest
	// release. Only the release check reads it, to learn which ELN version
	// the latest release ships; it is never a source for creating or
	// upgrading an instance: chemOrc installs only the ELN versions it
	// ships itself (ComposeEmbedded, ElnComposeURLs).
	LatestReleaseComposeURL = RepositoryGH + LatestReleaseFiles + "compose.yml"
	// ComposeEmbedded is the "use" value of the compose file built into
	// chemOrc (payload/compose.yml, ELN LatestForThisCLIRelease): the
	// default source everywhere, and the one that needs no network.
	ComposeEmbedded = "embedded"
	// The service matrix (payload/matrix.yml, engine/compose/matrix.go): per
	// ELN release chemOrc supports, the image of each service, the other
	// images allowed for it and the known-bad ones. Embedded, and published
	// with every release like compose.yml: MatrixURL is the latest
	// release's, MatrixReleaseURLPrefix + tag + "/" + MatrixFilename a given
	// release's. chemOrc never reads anything of the ELN repository.
	MatrixFilename         = "matrix.yml"
	MatrixPayloadPath      = "payload/" + MatrixFilename
	MatrixURL              = RepositoryGH + LatestReleaseFiles + MatrixFilename
	MatrixReleaseURLPrefix = RepositoryGH + "/releases/download/"
	// The image history list (payload/image-history.yml,
	// engine/system-cleanup-images.go): every image chemCLI 0.2 and chemOrc
	// ever named, built at release time by tools/imagehistory. Embedded,
	// and published with every release like matrix.yml; ImageHistoryURL is
	// the latest release's, fetched once per run, the embedded copy the
	// fallback. ImageHistorySchema is the schema this chemOrc reads.
	ImageHistoryFilename    = "image-history.yml"
	ImageHistoryPayloadPath = "payload/" + ImageHistoryFilename
	ImageHistoryURL         = RepositoryGH + LatestReleaseFiles + ImageHistoryFilename
	ImageHistorySchema      = 1
	RollNum                 = 1 // the default index number assigned by virtualizer to every container
	PrimaryService          = "eln"
	ServiceWorker           = "worker"
	// ELNStartPeriod is the healthcheck's start_period of eln and worker in
	// compose.orc.yml: how long failing checks don't count after a start (a
	// passing one counts at once). The images say 5 to 20 minutes; a large
	// instance can need longer to migrate its database.
	ELNStartPeriod   = "1h"
	ServiceDB        = "db"
	ServiceDBUpgrade = "dbupgrade" // a one-off that migrates the database and exits
	// The colours of the items of the interactive menus, by what the item
	// does. They are ANSI palette numbers, so they follow the terminal's theme.
	MenuColorDiagnostic = "4" // blue: looks, changes nothing
	MenuColorUpgrade    = "2" // green: an upgrade or update
	MenuColorChanges    = "3" // yellow: changes something
	MenuColorAttention  = "1" // red: destructive or hard to undo
	// Accessible mode (--accessible): the items of the menus carry a marker
	// for what they do, so that the colour is not the only sign, and the
	// colours are the Okabe-Ito palette, which stays apart for the common
	// kinds of colour blindness (blue, bluish green, orange, vermillion).
	AccessibleColorDiagnostic = "#0072B2"
	AccessibleColorUpgrade    = "#009E73"
	AccessibleColorChanges    = "#E69F00"
	AccessibleColorAttention  = "#D55E00"
	MarkerDiagnostic          = "--"
	MarkerUpgrade             = "++"
	MarkerChanges             = "??"
	MarkerAttention           = "!!"
	// Text styles for Paint: ANSI colours 2, 1 and 3 of the terminal palette,
	// and the bold and dim attributes.
	TextGreen  = "green"
	TextRed    = "red"
	TextYellow = "yellow"
	TextBold   = "bold"
	TextDim    = "dim"
	// How a terminal without colour is recognised (NoColorTerminal).
	EnvNoColor = "NO_COLOR" // https://no-color.org: set and not empty
	EnvTerm    = "TERM"

	// Starting chemOrc without a command opens the dashboard where a display
	// exists, else the text menu. A Linux desktop session sets one of these
	// variables; WSL does not count as a display even when it sets them
	// (WSLDistroEnv is set inside a WSL distribution).
	EnvDisplay    = "DISPLAY"
	EnvWayland    = "WAYLAND_DISPLAY"
	WSLDistroEnv  = "WSL_DISTRO_NAME"
	WSLInteropEnv = "WSL_INTEROP"
	// StartTextMenuKey (below cli_state) stores the start choice: true is the
	// text menu, false the dashboard; absent until the first plain start.
	StartTextMenuKey = "text_menu"
	TermDumb         = "dumb"
	// LabelProject marks every container, volume and network of an instance
	// with its internal name; LabelComposeService is the label Docker Compose
	// puts on a container with its service's name.
	LabelProject        = "net.chemotion.orc.project"
	LabelComposeService = "com.docker.compose.service"
	// LabelManaged marks what chemOrc manages (value "true"): the services
	// and networks of an instance, its companions, and the volumes chemOrc
	// makes. A volume made before it was labelled keeps its labels (Docker
	// can't change them), so nothing may rely on a volume carrying it.
	LabelManaged = "net.chemotion.orc.managed"
	ManagedLabel = LabelManaged + "=true"
	// LabelDozzleURL: the label that makes Dozzle show a link to a
	// container's web page; the value is an absolute http(s) address.
	// chemOrc puts it on the eln service only, with the instance's public address.
	LabelDozzleURL = "dev.dozzle.url"
	// GUIRequestHeader: the dashboard sends it (value NameCLI) with every
	// API request; the GUI server refuses state-changing requests that carry
	// neither it nor a Bearer token (CSRF guard, api/csrf.go).
	GUIRequestHeader = "X-Requested-With"

	// StopTimeoutSeconds bounds every compose stop/down/restart that keeps the data
	// (from 0.2.31). Compose's default of 10 s SIGKILLs a large database mid-checkpoint;
	// the leftover postmaster.pid makes the image's dbupgrade skip its maintenance on
	// the next start. It is a maximum: services that stop sooner are not held up. Given
	// on the command line because an instance's compose file may predate the db's
	// stop_grace_period.
	StopTimeoutSeconds = "120"

	// MinimumELNVersion: chemOrc installs and manages ELN this version and
	// newer only; anything below must be upgraded to be compatible.
	// An older instance may only be upgraded, stopped, backed up, listed
	// or removed (RefuseBelowMinimumELN).
	MinimumELNVersion = "4.0.0"

	// instance settings patch wraps the eln image's `chemotion patch` (the bakery's
	// /embed/scripts/patch.sh). Patch files given
	// on the host are staged in PatchStagingFolder, below the instance
	// folder, which eln mounts (as /shared/patches) as PatchContainerFolder.
	// The staging is removed right after the add: eln copies shared/pullin
	// into its app folder at every start.
	PatchStagingFolder   = "shared/pullin/patches"
	PatchContainerFolder = "/shared/patches"
	// PatchUnsupportedMarker is the answer of `chemotion` in images that
	// lack the patch command. Kept with ELN 4 as the minimum: custom
	// images, whose version chemOrc can't read, are still allowed.
	PatchUnsupportedMarker = "Unknown command: patch"

	// The ELN patch feed (engine/patchfeed, engine/patch/feed.go): fixes the
	// maintainers publish between ELN releases on the PatchFeedBranch
	// branch of chemOrc's own repository, as PatchFeedFolder/<id>/v<n>.patch
	// files and PatchFeedIndexFilename, which tools/patchfeed writes.
	// chemOrc downloads only the index and the files it applies, over HTTPS
	// from raw.githubusercontent.com (no API rate limit), and checks each
	// file's sha256 against the index. The index is cached in the work
	// folder (PatchFeedCacheFilename); `patch add --feed` refreshes a copy
	// older than PatchFeedCacheMaxAge first. What the daily check found per
	// instance is kept in PatchFeedStateFilename (not chem_orc.yml, which is
	// locked while the dashboard runs). Both are private files that
	// uninstall removes.
	PatchFeedBranch        = "patches"
	PatchFeedFolder        = "patches"
	PatchFeedIndexFilename = "index.yml"
	PatchFeedRawURL        = "https://raw.githubusercontent.com/Chemotion/chemOrc/" + PatchFeedBranch + "/" + PatchFeedFolder + "/"
	PatchFeedIndexURL      = PatchFeedRawURL + PatchFeedIndexFilename
	PatchFeedCacheFilename = ".chemorc-patch-index.yml"
	PatchFeedStateFilename = ".chemorc-patch-feed.json"
	PatchFeedCacheMaxAge   = time.Hour
	PatchFeedMaxIndexBytes = 4 << 20
	PatchFeedMaxFileBytes  = 16 << 20
	// LocalPatchesKey is the list of an instance's local patches in its
	// section of chem_orc.yml: the patches added from a file or a
	// repository commit, which chemOrc records but does not check against
	// the feed's. LocalPatchSourceFound marks one chemOrc found in
	// `chemotion patch list` without having added it.
	LocalPatchesKey = "local_patches"
	// ShibbolethEnabledKey is the key in an instance's section of
	// chem_orc.yml that records the ELN's Shibboleth sign-in as switched on,
	// which a stopped instance can't be asked.
	ShibbolethEnabledKey  = "shibboleth_enabled"
	LocalPatchSourceFound = "found"

	// RdkitRebuildCommand is the eln image's `chemotion` command that rebuilds
	// rdkit.mols, the structure-search table, from the samples (the bakery's
	// /embed/scripts/rdkitrebuild.sh; ELN 4.0.2 images on). A database restore
	// runs it afterwards; images without it (ELN 4.0.0 and 4.0.1, still
	// supported) answer RdkitRebuildUnsupportedMarker.
	RdkitRebuildCommand           = "rdkit-rebuild"
	RdkitRebuildUnsupportedMarker = "Unknown command: " + RdkitRebuildCommand
	// RdkitRebuildSince is the first ELN release whose image has it.
	RdkitRebuildSince = "4.0.2"

	// What a snapshot holds: PortionFull (the default) is everything a
	// restore needs (see SnapshotSet); PortionDB only the database dump with
	// its keys, for quick manual use: not restorable on its own.
	PortionFull = "full"
	PortionDB   = "db"

	// Snapshot sets in instances/<internal-name>/backup/ (InstanceBackupFolder):
	// a set is every file named "<internal-name>-<elnVersion>-<stamp><suffix>";
	// chemOrc takes the stamp once per snapshot (FileStampLayout, host
	// clock) and names every file of the set itself.
	//
	// InstanceBackupFolder is also what the eln service mounts at
	// BackupMountTarget (compose.orc.yml overrides the release's
	// ./shared/backup by target), so the image's own backup script writes its
	// dump where the set lives. InstanceArchiveFolder holds the instance's
	// restic repository. Neither is ever backed up itself: snapshots, archives
	// and duplicates leave both out (BackupExcludedFolders).
	//
	// BackupFoldersKey records, in an instance's section of chem_orc.yml,
	// another folder on this computer chosen for a kind of its backups
	// (keyed by BackupKindSnapshot, BackupKindArchive), as an absolute path;
	// compose.orc.yml then mounts the snapshot folder at BackupMountTarget.
	// A kind without one is kept in the instance's folder.
	InstanceBackupFolder  = "backup"
	InstanceArchiveFolder = "archive"
	BackupMountTarget     = "/backup"
	BackupMountSource     = "./" + InstanceBackupFolder
	BackupFoldersKey      = "backup_folders"
	// NoProxyKey, in an instance's section of chem_orc.yml, true: chemOrc's
	// reverse proxy leaves the instance out, and it is reached at its own
	// port even with a public host name. Absent (or false): routed as any
	// instance with a public host name.
	NoProxyKey = "no_proxy"
	// BackupFolderCheckFile is the file the check of a chosen backup folder
	// writes and removes again, as the user and from a container.
	BackupFolderCheckFile = ".chemorc-write-check"
	// PartialFilePrefix, CopyingFilePrefix, MovingPathPrefix and
	// ArchiveComposeScratchPrefix start the hidden names chemOrc writes a
	// file or folder under until it is complete (a backup folder may hold
	// one an interrupted run left); FinderInfoFilename is the file macOS
	// leaves in a folder it shows. They are the only hidden names that
	// belong in a backup folder besides BackupFolderCheckFile.
	PartialFilePrefix           = ".partial-"
	CopyingFilePrefix           = ".copying-"
	MovingPathPrefix            = ".moving-"
	ArchiveComposeScratchPrefix = ".archive-compose-"
	// RestoreFolderScratchPrefix starts the folder in the work folder with the
	// decrypted instance folder of a snapshot while a restore reads it.
	RestoreFolderScratchPrefix = ".restore-folder-"
	// LostAndFoundFolder is in the root of an ext file system, for its repair.
	LostAndFoundFolder = "lost+found"
	FinderInfoFilename = ".DS_Store"
	// BackupFolderExample is the example of a full path a message gives.
	BackupFolderExample = "/mnt/backups/eln"
	// RemovedFolderInfix: `instance maintain remove` keeps the backups of an
	// instance, moved aside to instances/<internal-name>.removed-<date>/
	// (FileStampLayout), unless told to delete them.
	// AllInstancesFlag: snapshot, archive, prune and schedule act on every
	// instance (but retired ones) with --all-instances; AllInstancesLabel
	// names that target in logs, summaries and the memory of failed
	// scheduled jobs; AllInstancesCronPrefix starts the name of its crontab
	// blocks (AllInstancesCronName).
	AllInstancesFlag       = "all-instances"
	AllInstancesLabel      = "all instances"
	AllInstancesCronPrefix = "all-instances-"
	RemovedFolderInfix     = ".removed-"
	// FileStampLayout is the one layout of every date and time chemOrc puts
	// into a file or folder name: four-digit year, no separators within the
	// date or the time (YYYYMMDD-HHMMSS).
	FileStampLayout = "20060102-150405"
	// RetiredNameLayout is the day in a retired instance's name
	// (retired-<name>-YYYYMMDD); RetiredDayLayout the day it is marked
	// retired since, as people read it.
	RetiredNameLayout  = "20060102"
	RetiredDayLayout   = "2006-01-02"
	SnapshotDBSuffix   = ".sql.gz"
	SnapshotDataSuffix = ".data.tar.gz"
	// SnapshotFolderSuffix: the instance folder (compose files, .env,
	// shared/pullin, services/), without the backups (BackupExcludedFolders)
	// and the ELN's logs (shared/log).
	SnapshotFolderSuffix = ".folder.tar.gz"
	// SnapshotSettingsSuffix: the instance's section of chem_orc.yml
	// (address, service model and pins, networks, config keys); what opens
	// backups is only in the credentials file (CredentialsFilename).
	SnapshotSettingsSuffix = ".settings.yml"
	// SnapshotSecretsSuffix: the keys the set's database dump depends on
	// (OTP_SECRET_KEY, SECRET_KEY_BASE, the converter's SECRET_KEY), as
	// KEY=value lines; written with every snapshot that holds a dump.
	SnapshotSecretsSuffix = ".secrets.env"
	// SnapshotInstallationSuffix: a copy of the installation's key
	// (InstallationFilename's content), written with every snapshot.
	SnapshotInstallationSuffix = ".installation.yml"
	// SnapshotComposeSuffix: a gzipped tar of the instance's compose files
	// (InstanceComposeFiles, as they are) and ComposeConfigFilename, written
	// with every snapshot. Private like the rest of the set: compose.orc.yml
	// holds the instance's keys. A set without it (older snapshots) is still
	// complete.
	SnapshotComposeSuffix = ".compose.tar.gz"
	// SnapshotLogsSuffix: a gzipped tar of the last ContainerLogTail lines
	// of each of the instance's containers' logs (<service>.log, redacted),
	// written with every snapshot whose instance has containers. Kept for
	// diagnosis; a restore doesn't use it.
	SnapshotLogsSuffix = ".logs.tar.gz"
	// ComposeConfigFilename: the member of a compose archive
	// (SnapshotComposeSuffix, ResticArchiveCompose) holding the output of
	// `docker compose config`, what Compose actually ran; missing when
	// `config` failed.
	ComposeConfigFilename = "compose.config.yml"
	// AdminComposeSnapshotCopy: an in-place restore keeps the instance's
	// AdminComposeFilename and writes a snapshot's differing copy beside it
	// as AdminComposeSnapshotCopy + <stamp>.
	AdminComposeSnapshotCopy = AdminComposeFilename + ".snapshot-"
	// ExternalBackupFilename is the single in-place backup of an instance's
	// external folders (instances/<internal-name>/), separate from snapshots.
	ExternalBackupFilename = "external.tar.gz"
	// SnapshotFileMode: snapshot files hold the whole database; only the
	// user running chemOrc may read them.
	SnapshotFileMode = 0600
	// DefaultFileMode and DefaultDirMode: the modes for files and folders
	// created without a more specific one.
	DefaultFileMode = 0o644
	DefaultDirMode  = 0o755
	// SharedLogDirMode: an instance's shared/log is written by containers
	// running as other users, so everyone may write there; the sticky bit
	// keeps them from deleting each other's files.
	SharedLogDirMode = os.ModeSticky | 0o777
	// SupportBundlePrefix starts the name of the archive `system maintain
	// support-bundle` writes
	// (support-bundle-<installation id>-<time>.zip).
	SupportBundlePrefix = "support-bundle"
	// SupportBundleSuffix ends the name of a support bundle: a zip archive
	// opens on every system without extra tools.
	SupportBundleSuffix = ".zip"
	// ContainerLogTail: how many of the last lines of each container's log
	// the support bundle and every backup (SnapshotLogsSuffix,
	// ResticArchiveLogs) hold.
	ContainerLogTail = 500
	// SupportBundleELNLogTail: with --with-pii, how many of the last lines
	// of each of the ELN's own log files (shared/log) the support bundle
	// holds.
	SupportBundleELNLogTail = 5000
	// SupportBundleELNLogMaxBytes bounds what is read of one such file, so a
	// log without newlines can't fill the memory.
	SupportBundleELNLogMaxBytes = 16 << 20
	// SupportBundlePIIInfix marks the name of a bundle made with --with-pii
	// (support-bundle-with-pii-<installation id>-<time>.zip).
	SupportBundlePIIInfix = "-with-pii"
	// OpsLockFilename: the operation lock next to chem_orc.yml (see
	// AcquireOpsLock), separate from the configuration lock ConfigLockFilename.
	OpsLockFilename = LockFilePrefix + "chem_orc.ops" + LockFileSuffix
	// Lock files are dot files (hidden; on Windows also given the hidden
	// attribute): LockFilePrefix + name + LockFileSuffix. ConfigLockFilename
	// is the dashboard's lock on the configuration, next to chem_orc.yml.
	LockFilePrefix     = "."
	LockFileSuffix     = ".lock"
	ConfigLockFilename = LockFilePrefix + "chem_orc" + LockFileSuffix
	// UserCacheFolderName is chemOrc's folder in the user's cache folder
	// (os.UserCacheDir), for what belongs to the user rather than to one work
	// folder. CrontabLockFilename, in it, is held while the user's crontab is
	// read and written back; CrontabLockWait bounds the wait for it and
	// CrontabLockPoll is how often it is tried meanwhile.
	UserCacheFolderName = "chemorc"
	CrontabLockFilename = "crontab" + LockFileSuffix
	CrontabLockDirMode  = 0o700
	CrontabLockWait     = 10 * time.Second
	CrontabLockPoll     = 100 * time.Millisecond
	// MaxPort: the highest TCP port number.
	MaxPort = 65535
	// SSHDMaxIncludeDepth: how deep Include lines of the SSH server's
	// configuration are followed (the server's own limit).
	SSHDMaxIncludeDepth = 16
	// PortProbeDialTimeout bounds the connection attempt with which Windows
	// checks that nothing answers on a port (CheckPortAvailable).
	PortProbeDialTimeout = 300 * time.Millisecond
	// ReplaceFileWait: how long Windows keeps trying to put a newly written
	// file in the place of one another program holds open, every
	// ReplaceFileRetry (core/atomic-file_windows.go).
	ReplaceFileWait  = 5 * time.Second
	ReplaceFileRetry = 100 * time.Millisecond

	// instance statuses as reported by InstanceStatus (derived from docker ps)
	StatusUp      = "Up"
	StatusExited  = "Exited"
	StatusCreated = "Created"

	// Database restore (engine/backup/restore-db.go). The ELN's database
	// name, and the two comment lines every plain-format pg_dump writes:
	// the header near the top and the trailer as its very last words, so a
	// dump without the trailer was cut short.
	ElnDatabaseName = "chemotion"
	// ELNDefaultAdminEmail and ELNDefaultAdminAbbreviation are the admin
	// account every new ELN comes with, whose password is publicly known:
	// the dashboard offers to secure it (UserStat.DefaultAdmin).
	ELNDefaultAdminEmail        = "eln-admin@kit.edu"
	ELNDefaultAdminAbbreviation = "ADM"
	PgDumpHeader                = "PostgreSQL database dump"
	PgDumpTrailer               = "PostgreSQL database dump complete"

	// Container images chemOrc runs itself (helper containers and the
	// services in the compose files it generates). Every reference is
	// pinned to an exact release so a `docker pull` can't silently move
	// it; bump them here, nowhere else.
	// Disk-space preflight: what a long step needs is its estimate plus
	// DiskMarginPercent of it plus DiskMarginBytes; a step that needs more
	// than is free is refused before it starts. DiskPullEstimateBytes is the
	// guess for one image still to be pulled (the registry is not asked).
	// CertExpiryWarnDays: a certificate that ends within this many days is
	// warned about (an institute may need weeks to issue a new one), and
	// chemOrc's own self-signed one is renewed.
	// LetsEncryptWarnDays: the same for Let's Encrypt's, which are renewed
	// 30 days before their end; with less than this left, renewing fails.
	// SelfSignedCertDays is the validity of that one.
	CertExpiryWarnDays = 60
	// MinCertRSABits: OpenSSL in the web servers refuses a smaller RSA key.
	MinCertRSABits = 2048
	// CertFileMaxBytes: no certificate or key file is larger; a larger one
	// was picked by mistake and is not read into memory.
	CertFileMaxBytes      = 256 << 10
	LetsEncryptWarnDays   = 20
	SelfSignedCertDays    = 365
	ProxyCertOrganization = "Chemotion Managed Proxy"
	DiskMarginPercent     = 10
	DiskMarginBytes       = 256 << 20
	DiskPullEstimateBytes = 3 << 30
	PostgresDataDir       = "/var/lib/postgresql/data" // where the db service mounts its volume
	ImageBusybox          = "busybox:1.38.0"           // throwaway helper for file operations inside instance folders
	ImageRestic           = "restic/restic:0.20.0"     // backup engine for restic-based backups
	ImageHttpd            = "httpd:2.4.72-alpine"      // Apache reverse proxy (non-Shibboleth)
	ImageNginx            = "nginx:1.30.9-alpine"      // nginx reverse proxy
	ImageTraefik          = "traefik:v3.8.3"           // Traefik reverse proxy; v3.6.1+ negotiates the Docker API version (Docker 29 refuses the 1.24 that v2.10 spoke)
	ImageCertbot          = "certbot/certbot:v5.12.1"  // Let's Encrypt certificate renewal sidecar
	ImageGoAccess         = "allinurl/goaccess:1.13.1" // the Network Dashboard
	ImageGlances          = "nicolargo/glances:4.5.10" // the System Dashboard
	// Base of the Apache+Shibboleth proxy image chemOrc builds locally
	// (payload/proxy/apache-shib/Dockerfile). Deliberately the Debian
	// stable suite tag, not a dated one: the image is rebuilt with --pull on
	// every proxy configure so that it picks up Debian's security updates.
	ImageShibbolethBase = "debian:trixie-slim"
	// Dozzle log viewer; payload/compose/dozzle.yml carries the same tag
	// and ConfigureDozzle rewrites the image line to this value.
	ImageDozzle = "amir20/dozzle:v11.6.6"
	// DozzleDefaultPort: the host port Dozzle is offered on unless the user
	// picks another (payload/compose/dozzle.yml carries the same): the one
	// after DashboardPort, where few other programs listen and below the
	// ranges the systems use for outgoing connections (Linux from 32768,
	// Windows from 49152). Dozzle publishes it on the loopback address
	// only: the dashboard serves Dozzle under DozzleBasePath (Dozzle's own
	// DOZZLE_BASE, which payload/compose/dozzle.yml carries too), behind its
	// own authentication.
	DozzleDefaultPort = DashboardPort + 1
	DozzleBasePath    = "/dozzle"
	// GoAccess, the Network Dashboard: its port and the path the dashboard
	// serves it at, next to Dozzle's, and the name people know it by.
	GoAccessDefaultPort = DashboardPort + 2
	GoAccessBasePath    = "/goaccess"
	GoAccessTitle       = "Network Dashboard"
	// GoAccessNeedsProxy is why the Network Dashboard can't be set up while
	// there is no reverse proxy.
	GoAccessNeedsProxy = "The " + GoAccessTitle + " needs a reverse proxy, as it reads the proxy's log: set one up first"
	// Glances, the System Dashboard, likewise.
	GlancesDefaultPort = DashboardPort + 3
	GlancesBasePath    = "/glances"
	GlancesTitle       = "System Dashboard"
	// ToolHost is the only host name (Glances) and Origin (GoAccess) these
	// two answer to. No web page can have it (.invalid never resolves): the
	// dashboard's server sets it on the requests it passes on, after checking
	// the session, so a page in a browser on this machine can't read them.
	ToolHost       = "chemorc.invalid"
	GoAccessOrigin = "http://" + ToolHost
	// ProxyAccessLog is the log of visits each proxy type writes, in
	// ProxyLogFolder of the proxy's folder.
	ProxyLogFolder = "logs"
	ProxyAccessLog = "access.log"
	// ToolPortTries: how many ports, from its default on, are tried to find
	// a free one for a web tool (engine/webtool).
	ToolPortTries = 10
	// ImageQueryBatch: how many images or containers one `docker inspect`
	// of the image cleanup names, so that no command line grows past what
	// the system allows.
	ImageQueryBatch = 100
	// ToolSettleTime: how long a web tool that was started is given before
	// it is checked to be running (a container that can't bind its port
	// starts and ends at once).
	ToolSettleTime = 2 * time.Second

	// Onboarding (engine/onboarding.go): the short guided list offered before
	// the first instance exists, by the CLI's first interactive run and by
	// the dashboard alike. Each step's answer is stored once, under
	// cli_state.onboarding.<step> (OnboardingDone or OnboardingSkipped), so
	// that neither asks twice.
	OnboardingKey         = "onboarding"
	OnboardingHistory     = "history"
	OnboardingGlances     = "glances"
	OnboardingProxy       = "proxy"
	OnboardingDozzle      = "dozzle"
	OnboardingGoAccess    = "goaccess"
	OnboardingTelemetry   = "telemetry"
	OnboardingDone        = "done"
	OnboardingSkipped     = "skipped"
	OnboardingPending     = "pending"     // not answered yet: offered
	OnboardingUnavailable = "unavailable" // can't be done here now (an image missing while air-gapped): not offered

	// Air-gap parcels (engine/parcel). A parcel is a tar of two entries: the
	// manifest (JSON) and the `docker save` archive of its images.
	// ParcelChecksumSuffix names the detached checksum file written next to
	// a parcel (<parcel>.sha256). A parcel request (`system maintain parcel
	// request`) is a YAML file an air-gapped host writes for the connected
	// one; its default name is <instance>ParcelRequestSuffix.
	ParcelManifestEntry  = "manifest.json"
	ParcelImagesEntry    = "images.tar"
	ParcelChecksumSuffix = ".sha256"
	ParcelRequestSuffix  = ".parcel-request.yml"
	// ParcelFileSuffix ends the suggested name of a parcel file
	// (<instance>-<ELN version>-<platform>-<YYYYYYMMDD-HHMMSS>.parcel.tar.gz); the
	// format ends it.
	ParcelFileSuffix = ".parcel."
	// The formats of a parcel file. ParcelManifestLimit is more than any
	// manifest takes.
	ParcelFormatGzip    = "tar.gz"
	ParcelFormatTar     = "tar"
	ParcelManifestLimit = 1 << 20
	// ParcelTailLimit is the most a parcel may hold after its archive's end
	// marker (padding): more is not read.
	ParcelTailLimit = 1 << 20
	// ParcelRequestMaxBytes is more than any parcel request holds: the
	// most the dashboard may send of one.
	ParcelRequestMaxBytes = 64 << 10
	// ResticPasswordScratchPrefix, PlaceScratchPrefix (then the kind: env or
	// key) and BackupKeyScratchPrefix name the short-lived owner-only files
	// in the work folder that hand a secret to a container or to another
	// computer. A run that is killed leaves its own behind; one older than
	// SecretScratchAge is such a leftover.
	ResticPasswordScratchPrefix = ".restic-password-"
	PlaceScratchPrefix          = ".archive-"
	BackupKeyScratchPrefix      = ".backup-key-"
	SecretScratchAge            = 24 * time.Hour
	// ParcelDownloadPrefix and ParcelDownloadSuffix name the temporary
	// images archive of a parcel prepared for download; whatever has both in
	// the work folder when the dashboard's server starts is a leftover.
	ParcelDownloadPrefix = "chemorc-parcel-download-"
	ParcelDownloadSuffix = ".images.tar"
	// ParcelDownloadIDBytes is the randomness of a download's id, and
	// ParcelDownloadIDShown how much of the id the log gets.
	ParcelDownloadIDBytes = 16
	ParcelDownloadIDShown = 6
	// ParcelOperationName keys the lock and the output stream of a parcel
	// operation that names no instance (the dashboard's export, image and
	// load of a parcel).
	ParcelOperationName = "parcel"
	// ParcelRequestHeader opens every parcel request file (a YAML comment).
	ParcelRequestHeader = "# chemOrc parcel request: carry this file to a network-connected machine and run\n# `chemOrc system maintain parcel export --request <this file>` there, with the same chemOrc version.\n"

	// Platforms of Docker images, as `docker pull --platform` takes them and
	// the engine reports them (EnginePlatformFormat, ImagePlatformFormat).
	// A parcel records the platform its images were pulled for; it is used
	// only on an engine of the same platform.
	PlatformLinuxAmd64   = "linux/amd64"
	PlatformLinuxArm64   = "linux/arm64"
	EnginePlatformFormat = "{{.Server.Os}}/{{.Server.Arch}}"
	ImagePlatformFormat  = "{{.Os}}/{{.Architecture}}"

	// ArchiveKnownHostsFilename: the SSH host keys of an SFTP place, kept
	// from its first use on, in the folder of its kind on this computer (the
	// backup folder for snapshots, the archive folder for archives), not in
	// the credentials file: they are the server's public keys, no secret,
	// and ssh adds a new key itself, so restic's container gets them as a
	// file it can write to. They go wherever the folder goes; where they are
	// missing (a recovery on another machine) the server's key is learnt
	// again on first use. The remote places themselves, with their logins,
	// are in the credentials file (CredentialsFilename), and their sets and
	// archives in restic repositories opened with the instance's archive
	// password.
	ArchiveKnownHostsFilename = "archive-known-hosts"
	// RemoteSnapshotTag marks the restic snapshots of a remote snapshot place
	// that hold a snapshot set; the set's stamp is another tag. An archive
	// place holds none, and a snapshot place no untagged archive.
	RemoteSnapshotTag = "chemorc-snapshot"
	// RemoteSnapshotMount is where a restic container sees the backup folder
	// whose set it sends; RemoteFromRepoMount where it sees the archive
	// repository of this computer that `restic copy` reads from.
	RemoteSnapshotMount = "/snapshot"
	RemoteFromRepoMount = "/from-repo"
	// The kinds of backup, and the places a kind can be kept: this computer
	// (local) and one remote place per kind.
	BackupKindSnapshot = "snapshot"
	BackupKindArchive  = "archive"
	BackupPlaceLocal   = "local"
	BackupPlaceRemote  = "remote"
	// Where a listed backup is (its "where"): only on this computer, only at
	// the remote place of its kind, at both, or on this computer and not
	// sent there yet although its kind has a remote place.
	BackupWhereHere   = "here"
	BackupWhereThere  = "there"
	BackupWhereBoth   = "both"
	BackupWhereUnsent = "unsent"
	// BackupWhereTimeout bounds the look at a remote place that a list of
	// the backups here makes to tell where each one is: a place that doesn't
	// answer must not hold up the list.
	BackupWhereTimeout = 30 * time.Second
	// BackupSharedListingFor is how long the dashboard's lists use one look
	// at a remote place: long enough for the requests of one page.
	BackupSharedListingFor = 10 * time.Second
	// Where a restic container finds the key file of a location and those
	// host keys.
	PlaceKeyMount          = "/run/secrets/archive-key"
	ArchiveKnownHostsMount = "/run/archive/known_hosts"
	// PlaceReachSeconds is how long a location may take to let restic in
	// (which tries again and again, also after a refusal); the list of its
	// archives, or a new repository, then has ArchiveListSeconds.
	PlaceReachSeconds  = 20
	ArchiveListSeconds = 300
	// ArchiveHostPrefix starts the host name that archives carry in restic;
	// the instance's internal name follows.
	ArchiveHostPrefix = "chemorc-"
	// BackupScheduleKey records a backup schedule in chem_orc.yml, beside
	// the crontab that runs it: an instance's own under its section (so
	// every snapshot's settings file carries it and a recovery can offer to
	// recreate it), the "all instances" one under StateWord. It holds the
	// cron expression of each job that is on, keyed by ScheduleJob*.
	BackupScheduleKey   = "backup_schedule"
	ScheduleJobSnapshot = "snapshot"
	ScheduleJobArchive  = "archive"
	// The prune jobs, one per place of the backups (SchedulePruneJobs):
	// ScheduleJobPrune prunes the snapshots on this computer.
	ScheduleJobPrune               = "prune"
	ScheduleJobPruneSnapshotRemote = "prune_snapshot_remote"
	ScheduleJobPruneArchiveLocal   = "prune_archive_local"
	ScheduleJobPruneArchiveRemote  = "prune_archive_remote"
	// ScheduleSnapshotVerify is the record's flag (true) that the scheduled
	// snapshot runs with ScheduleVerifyFlag (`snapshot --verify`).
	ScheduleSnapshotVerify = "snapshot_verify"
	ScheduleVerifyFlag     = "verify"
	// RemoteFlag makes a backup command act on the remote place of its kind.
	RemoteFlag = "remote"
	// BackupRetentionKey records what a prune of an instance keeps, in its
	// section of chem_orc.yml; a value not set there is the default below.
	// Snapshots: all younger than keep_days; up to RetentionWeeklyUntilDays,
	// keep_weekly per calendar week; older, one per calendar month for the
	// newest keep_monthly months. Archives follow the same rules. The newest
	// restorable snapshot, and the newest archive, are kept whatever the
	// numbers say.
	BackupRetentionKey       = "backup_retention"
	RetentionKeepDaysKey     = "keep_days"
	RetentionKeepWeeklyKey   = "keep_weekly"
	RetentionKeepMonthlyKey  = "keep_monthly"
	RetentionKeepDays        = 7
	RetentionKeepWeekly      = 2
	RetentionKeepMonthly     = 12
	RetentionWeeklyUntilDays = 30
	RetentionMaxKeepDays     = 3650
	RetentionMaxKeepWeekly   = 7
	RetentionMaxKeepMonthly  = 1200
	// BackupRetentionPlacesKey records, in the instance's section, what a
	// prune keeps at each place other than its snapshots on this computer
	// (BackupRetentionKey): keyed by the place (BackupPlaces, "-" as "_").
	// A place without its own record follows BackupRetentionKey.
	BackupRetentionPlacesKey = "backup_retention_places"
	// ArchiveStampFilename: the time of an instance's newest archive, written
	// by chemOrc into the archive folder after each successful archive, so
	// that its age is known without opening the repository (restic, running
	// as root in its container, keeps its own files private).
	ArchiveStampFilename = "last-archive.txt"
	// SnapshotStampFilename: the time of the newest full snapshot sent to a
	// remote place that keeps the snapshots only there, written into the
	// snapshot folder, which then holds no set to tell it.
	SnapshotStampFilename = "last-snapshot.txt"
	// BackupVerifyFilename: the results of `instance backup verify`, kept in
	// the instance's backup folder beside the sets they are about.
	BackupVerifyFilename = "verify-results.json"
	// What a verification is of: a snapshot set or the archive repository.
	VerifyKindSnapshot = "snapshot"
	VerifyKindArchive  = "archive"
	// BackupStaleDays: without a backup schedule, an instance whose newest
	// backup (full snapshot or archive) is older than this many days gets a
	// warning; with one, the limit is twice the schedule's interval.
	BackupStaleDays = 7

	// Paths inside the restic container of `manage archive` (engine/backup/restic.go).
	// Every archive snapshot holds exactly ResticArchiveRoot, with the three parts below
	// it; restic records these container paths, so they are the layout of the snapshot.
	ResticPasswordMount   = "/run/chemorc/restic-password"             // read-only mount of the 0600 password file
	ResticArchiveRoot     = "/archive"                                 // the one path every archive snapshot holds
	ResticArchiveInstance = ResticArchiveRoot + "/instance"            // instances/<name>/ (compose files, shared/, services/)
	ResticArchiveDBDump   = ResticArchiveRoot + "/db/chemotion.sql.gz" // database dump taken just before archiving
	ResticArchiveData     = ResticArchiveRoot + "/data"                // the ELN data volume (attachments, images)
	// a copy of the installation's key (InstallationFilename), when it exists
	ResticArchiveInstallation = ResticArchiveRoot + "/installation.yml"
	// the instance's compose files and `docker compose config` (SnapshotComposeSuffix)
	ResticArchiveCompose = ResticArchiveRoot + "/compose.tar.gz"
	// the last lines of the containers' logs, as a snapshot set holds them
	// (SnapshotLogsSuffix)
	ResticArchiveLogs = ResticArchiveRoot + "/logs.tar.gz"
	// the instance's section of chem_orc.yml and the keys of its dump, as a
	// snapshot set holds them (SnapshotSettingsSuffix, SnapshotSecretsSuffix)
	ResticArchiveSettings = ResticArchiveRoot + "/settings.yml"
	ResticArchiveSecrets  = ResticArchiveRoot + "/secrets.env"
	ElnDataDir            = "/chemotion/data" // where the eln service mounts its data volume
	ElnAppDir             = "/chemotion/app"  // where the eln service mounts its app volume (rebuilt from the image)

	// Config files chemOrc edits (engine/config). PullinFolder is the instance
	// folder eln copies over ElnAppDir at every start (its configure.sh), so
	// a file there replaces the image's own file whole. ConfigImageMarker
	// starts the line that tells, in the output of the container that reads
	// a file from the eln image, whether the image has the file.
	PullinFolder      = "shared/pullin"
	ConfigImageMarker = "chemorc-image-file:"
	// PulledInFileMode: a file there holds passwords and keys. The eln
	// container reads it as root (tar in configure.sh), which needs no more
	// than the owner's bit under rootless Docker and the DAC_OVERRIDE
	// capability otherwise.
	PulledInFileMode = 0600

	// FirstInstancePort is the first host port an instance is offered, unless
	// the configuration names another (cli_state.first_port).
	FirstInstancePort = 4000
	// The ports the reverse proxy listens on unless told otherwise.
	ProxyDefaultHTTPPort  = 80
	ProxyDefaultHTTPSPort = 443
	// DozzleInnerPort is the port Dozzle listens on inside its container.
	DozzleInnerPort = 8080

	// Reverse proxy (engine/manage-proxy*.go). ElnContainerPort is where the
	// eln service listens inside its own container, whatever host port the
	// instance publishes; a proxy on the container network must target it.
	// The Traefik dashboard is published on the loopback address only (it
	// has no authentication); the dashboard serves it under
	// TraefikDashboardBasePath, behind its own authentication. It is offered
	// on TraefikDashboardDefaultPort, the one after the other tools', or on
	// the next free port (ToolPortTries are tried, as for them); inside
	// Traefik's container it is TraefikInnerPort.
	ElnContainerPort            = 4000
	TraefikDashboardDefaultPort = DashboardPort + 4
	TraefikInnerPort            = 8080
	TraefikDashboardBasePath    = "/traefik"
	// DashboardPort is where `gui` serves the dashboard unless --port says
	// otherwise: "chemo" on a phone keypad.
	DashboardPort = 24366
	// The proxy's kinds of HTTPS (`--ssl-type`, the API's sslType, the stored
	// setting). Let's Encrypt is the provider; certbot, which asks it for
	// the certificates with nginx and Apache, and Traefik's own client are
	// the tools.
	SSLNone        = "none"
	SSLSelfSigned  = "self-signed"
	SSLLetsEncrypt = "letsencrypt"
	SSLCustom      = "custom"
	// LoopbackAddress is where an instance behind chemOrc's proxy publishes
	// its port (compose.orc.yml): an IP, which Compose needs, not "localhost".
	LoopbackAddress = "127.0.0.1"
	// AllAddresses is the bind host that listens on every address of the
	// machine (IPv4 and IPv6 alike, where both exist): `gui --insecure`.
	AllAddresses = ""
	// ProxyCertificatesFolderPrefix starts the name (+ FileStampLayout) of the
	// folder in the work folder that the uninstall copies the user's own
	// proxy certificate and key to before it deletes the proxy's folder.
	ProxyCertificatesFolderPrefix = "proxy-certificates-"
	// ProxyPublicKey is the top-level compose extension (Docker ignores x-*
	// keys) recording where the proxy serves the instances: the scheme and
	// port of their public address, which ProxyPublicURL turns into PUBLIC_URL.
	// The compose file is the only record of the proxy's settings.
	ProxyPublicKey = "x-chemorc-public"
	// ProxyProjectPrefix starts the proxy's compose project, container and
	// network names; ProxyProjectName adds the start of the installation id.
	ProxyProjectPrefix = "chemorc-proxy"
	// ProxySharedNetworkSuffix ends the name of the network containers of
	// your own join to be routed by chemOrc's Traefik (proxy.SharedNetworkName).
	ProxySharedNetworkSuffix = "shared"
	// ToolProjectPrefix likewise starts the compose project name of a web
	// tool (its companion's name and the start of the installation id
	// follow), so each installation on a host runs its own.
	ToolProjectPrefix = "chemorc-"
	// Dozzle's compose project also runs a small log container (busybox,
	// ImageBusybox) that follows chemOrc's own log file, so that chemOrc's log
	// shows in Dozzle beside the services' logs. It mounts the log folder
	// (LogFolder of the work folder, not the file) read-only at DozzleLogMountDir, so that `tail -F` follows
	// the name across the log's rotation. Its
	// service and container name start with DozzleLogService (the container
	// name adds the start of the installation id), its ComponentLabel value
	// is DozzleLogComponent; it starts with the last DozzleLogTailLines
	// lines of the file (DozzleLogMountPath).
	DozzleLogService   = "chemorc-log"
	DozzleLogComponent = "dozzle-log"
	DozzleLogMountDir  = "/chemorc"
	DozzleLogMountPath = DozzleLogMountDir + "/" + LogFilename
	DozzleLogTailLines = 200
	// ProxyPagesFolder holds, in the proxy's folder, what the proxy says while
	// it can't reach an ELN; ProxyPagesComponent is the helper container that
	// serves it behind Traefik.
	ProxyPagesFolder = "pages"
	// What the proxy answers while no instance is routed, and to an address
	// that no instance has: a page in its own folder under ProxyPagesFolder.
	// The documents are chemOrc's, on GitHub with the rest of them.
	ProxyDefaultPageFolder    = "_default"
	ProxyDefaultPageTitle     = "chemOrc"
	ProxyDefaultPageText      = "Create an ELN instance to continue."
	ProxyDefaultPageHint      = "Open the chemOrc dashboard, or run `chemOrc instance new`, to create one."
	ProxyDocsFirstInstanceURL = DocsSiteURL + "/start/install.html#creating-your-first-instance"
	ProxyDocsReverseProxyURL  = DocsSiteURL + "/computer/reverse-proxy.html"
	// ProxyLoadedFile, in the proxy's folder, holds the fingerprint of the
	// configuration its web server last started with.
	ProxyLoadedFile = ".loaded"
	// ProxyWorkedFile, in the proxy's folder, holds the settings the proxy
	// last started with, which it goes back to when it does not start with
	// others. After a change it is watched for ProxySettleTime.
	ProxyWorkedFile     = ".worked.yml"
	ProxySettleTime     = 5 * time.Second
	ProxySettlePoll     = time.Second
	ProxyPagesComponent = "proxy-pages"
	// StatePageReload is how often such a page reloads. StatePageLease is how
	// long "starting" and "under maintenance" hold unless chemOrc renews
	// them: an interrupted chemOrc must not leave them for ever.
	StatePageReload = 15 * time.Second
	StatePageLease  = 15 * time.Minute
	// ConverterVocabularyHost is where the converter fetches three vocabulary
	// files at each start. It holds the same files itself and uses them when
	// the host can't be reached, but a firewall that answers with a page of
	// its own makes it crash at every start, and one that drops packets delays
	// it. So the converter is sent to its own loopback address, where nothing
	// answers.
	ConverterVocabularyHost = "www.w3.org"
	// DiskLowBytes is the free space below which the status of an instance
	// warns: a full disk stops its database.
	DiskLowBytes = 10 << 30
	// JobsListed is how many failing and lost jobs the status names.
	JobsListed = 5
	// ProxyAnswerTimeout is how long the nginx and Apache proxies wait for the
	// ELN's next byte: their own default of 60 s ended long exports and
	// imports with an error page. Traefik waits without a limit.
	ProxyAnswerTimeout = 300 * time.Second
	// ProxyUploadTimeout is how long Traefik lets one request take to arrive,
	// body included: its default of 60 s cut off large uploads. nginx and
	// Apache only limit the time without any data.
	ProxyUploadTimeout = time.Hour
	// ProxyMaxBodySize is the largest request body the nginx proxy accepts
	// (nginx's own default, 1m, broke uploads); matches Apache's default.
	ProxyMaxBodySize = "1g"
	// ProxyContentSecurityPolicy is the Content-Security-Policy the nginx
	// and Apache proxies send. Frames come from the ELN's own origin only:
	// ELN 4 images serve the NMRium wrapper themselves (/nmrium/<version>/),
	// so nmrium.nmrxiv.org is not allowed.
	// connect-src also has what the ELN's pages fetch themselves: the TIB
	// terminology service (ontologies of devices) and NMRium's databases and
	// prediction.
	// A browser enforces this policy on top of the ELN's own, so it must not
	// take away what the ELN's pages need: img-src allows data: and blob:
	// (structures and reaction schemes shown as <img> from data: URLs) and
	// https: (the ELN itself doesn't restrict images).
	ProxyContentSecurityPolicy = "default-src 'self' 'unsafe-inline' 'unsafe-eval' ; worker-src 'self' blob: ; connect-src 'self' ws: blob: commonchemistry.cas.org dx.doi.org doi.org api.crossref.org service.tib.eu data.cheminfo.org nmr-prediction.service.zakodium.com; font-src 'self' data: ; frame-src 'self' ; img-src 'self' data: blob: https: ; upgrade-insecure-requests;"

	// External services and built-in defaults (next to RepositoryGH and
	// LatestReleaseComposeURL above): one named constant each, never inline literals.
	WebsiteProject            = "https://www.chemotion.net"                          // project homepage shown in the CLI's help text
	GitHubAPIURL              = "https://api.github.com"                             // base of the GitHub REST API (update check)
	ShibbolethDefaultEntityID = "https://chemorc.local/shibboleth"                   // SP entityID in the generated shibboleth2.xml defaults
	ShibbolethSPKeyBits       = 3072                                                 // default RSA size of the SP key (Shibboleth keygen's default); see ShibbolethSPKeyBitsAllowed
	ShibbolethSPCertYears     = 10                                                   // validity of the SP's self-signed certificate
	IdpMetadataFetchTimeout   = 30 * time.Second                                     // reading an IdP metadata URL at proxy configure
	IdpMetadataFilename       = "idp-metadata.xml"                                   // an IdP metadata file given as a file; in proxy/ with a digest of its content in the name
	IdpMetadataMaxBytes       = 2 << 20                                              // no single IdP's metadata is larger; a federation's is
	IdpMetadataExpiryWarn     = 60 * 24 * time.Hour                                  // metadata valid for less than this gets a warning
	ShibbolethClockSkew       = 3 * time.Minute                                      // how far the IdP's clock may be off (shibboleth2.xml)
	ShibbolethMetadataPath    = "/Shibboleth.sso/Metadata"                           // where the Apache serves an instance's SP metadata
	ShibbolethSPFilename      = "shibboleth2.xml"                                    // the service provider's settings
	ShibbolethMapFilename     = "attribute-map.xml"                                  // the attributes the service provider passes on
	ShibbolethInstallFilename = "INSTALL.txt"                                        // what to do with the files for an own Apache
	ShibbolethSPPackagesURL   = "https://shibboleth.net/downloads/service-provider/" // the packages for Red Hat and its relatives
	ELNSignInServicesPath     = "/api/v1/public/omniauth_providers"                  // the sign-in services the running ELN offers
	ShibbolethCheckTimeout    = 20 * time.Second                                     // one question to the proxy or the ELN while the Shibboleth setup is checked
	ShibbolethStatusTimeout   = 4 * time.Second                                      // the same while the state of the setup is shown
	// ElnShibbolethCallbackPath is where the ELN's Shibboleth button leads and
	// the ELN (omniauth-shibboleth, header mode) reads who signs in from the
	// request's headers, without any proof. So only an Apache whose mod_shib
	// guards this address may pass it on: every other proxy has to refuse it,
	// and nobody may reach the ELN's own port.
	ElnShibbolethCallbackPath = "/users/auth/shibboleth/callback"

	// Outbound requests (NetClient, DownloadFile, NetGetBytes in
	// net-client.go): every request has a time limit and a decided way to
	// carry on when it fails. The variables of NetTimeouts start from these
	// and are the ones tests shorten.
	NetConnectTimeout = 5 * time.Second  // dialling, TLS and the first byte of the answer
	NetStallTimeout   = 30 * time.Second // a download that receives no byte for this long is cut off
	NetRequestTimeout = 15 * time.Second // a whole small API or JSON request
	// Reaching GitHub is recorded in the state section of chem_orc.yml, so
	// that a connection that has been missing for GitHubUnreachableWarnDays
	// is said out loud (GitHubUnreachableNotice). The success time is
	// rewritten only when it moved by GitHubReachedWriteInterval.
	GitHubUnreachableWarnDays  = 7
	GitHubReachedWriteInterval = time.Hour
	GitHubReachedKey           = "github_reached_on"     // last successful request to GitHub
	GitHubFailingSinceKey      = "github_failing_since"  // first failure since that, empty while it works
	PingTimeout                = 2 * time.Second         // one request to an instance (manage ping)
	PortProbeTimeout           = 2 * time.Second         // the one request `on` sends to an instance's published port before starting it
	GUIProbeTimeout            = 2 * time.Second         // one request from `gui connect` to the dashboard it tunnels to, to find or stop it
	GUIConnectLimit            = 10 * time.Second        // how long `gui connect` waits for the remote dashboard to answer
	UpdateCheckCacheTTL        = 10 * time.Minute        // how long the dashboard keeps the answer to "is a newer chemOrc released" before asking GitHub again
	UpdateRestartDelay         = 500 * time.Millisecond  // after the update is answered, the pause before the dashboard hands over to the new program: the answer reaches the page first
	GUIReconnectFirstPause     = time.Second             // `gui connect`: the pause before the first attempt to reconnect the tunnel; it doubles after each failed one
	GUIReconnectPollInterval   = 100 * time.Millisecond  // `gui connect`: how often a new tunnel's local port is tried while it comes up
	GUIReconnectLimit          = 20 * time.Second        // `gui connect`: how long a new tunnel gets to come up before it is ended and tried again
	GUIReconnectMaxPause       = 30 * time.Second        // the longest pause between two attempts to reconnect
	GUIDeadLinkGrace           = 40 * time.Second        // how long the remote dashboard may stay silent through a tunnel that has not been seen to end (a dead link is found within SSHKeepAliveInterval x SSHKeepAliveMisses) before `gui connect` gives up
	SSHKeepAliveInterval       = 10                      // seconds between the keep-alive messages of the tunnel
	SSHKeepAliveMisses         = 3                       // unanswered keep-alive messages after which ssh ends the tunnel: a dead link is found within about 30 seconds
	NetMaxJSONBytes            = 1 << 20                 // the most a small API answer may be
	GitHubDomain               = "github.com"            // this and its subdomains count as GitHub
	GitHubUserContentDomain    = "githubusercontent.com" // raw.githubusercontent.com and friends
	ReleaseDigestPrefix        = "sha256:"               // how GitHub's release API starts the digest of an asset
	NetPartialSuffix           = ".part"                 // a download's temporary file, renamed when complete
	CorruptStateSuffix         = ".corrupt"              // the state file kept aside when it cannot be parsed

	// Cryptography (user-facing docs/reference/security.md, developer guide
	// "Cryptography"). Every algorithm chemOrc chooses is named here, once,
	// so that switching one is a change of a constant (crypto agility). The
	// rule: hybrid post-quantum where it exists (key exchange: that is what
	// protects recorded traffic); the classical algorithms stay what clients
	// and CAs expect (P-256, Ed25519), not pushed further: a larger
	// curve (P-384) adds no quantum safety; symmetric crypto (AES-256, scrypt) is
	// already quantum-safe.
	// The TLS settings (TLSVersions, TLSGroups) are written explicitly into
	// every proxy configuration, so an image update can't quietly change
	// them; core/crypto.go renders them in each server's spelling.
	//
	// CertKeyCurve is the ECDSA curve of the keys chemOrc has made for its
	// own TLS certificates: the self-signed certificate (CertCurve) and
	// certbot's --elliptic-curve (with --key-type CertbotKeyType). Traefik's
	// ACME client names its key TraefikACMEKeyType ("" leaves Traefik's
	// default). P-256 is what chemOrc and certbot made before, so nothing
	// changes at a renewal; P-384 ("secp384r1", "EC384") is a switch of
	// these constants. Certificates that exist are kept: a new key type
	// arrives with the next renewal or regeneration, never by a forced
	// reissue.
	CertKeyCurve       = "secp256r1"
	CertbotKeyType     = "ecdsa"
	TraefikACMEKeyType = ""
	// ShibbolethSPKeyAlgorithm: the Shibboleth SP signs requests with
	// RSA-SHA256 and IdPs encrypt assertions to an RSA key (an ECDSA key
	// failed every login), so it stays RSA; its size is
	// a proxy setting (ShibbolethSPKeyBits, ShibbolethSPKeyBitsAllowed).
	ShibbolethSPKeyAlgorithm = "RSA"
	// SSH: chemOrc never names SSH algorithms (no -o KexAlgorithms,
	// HostKeyAlgorithms, Ciphers, ...; guarded by internal/guards): the
	// tunnels and the remote duplicate use the system's ssh with OpenSSH's
	// own defaults, which move to hybrid post-quantum on their own.
	//
	// Signatures (core/signature.go): the installation's identity key
	// and the telemetry reports it signs. SignatureAlgMLDSA44Ed25519 is the
	// hybrid of ML-DSA-44 (FIPS 204, Go's crypto/mldsa) and Ed25519, whose
	// public keys and signatures are the components' concatenated in that
	// order, and which verifies only when both halves do; SignatureAlgMLDSA44
	// and SignatureAlgEd25519 name its components. A stored key names its
	// algorithm (`alg:`), which must be InstallationKeyAlg. Every component's
	// key comes from the one stored seed of SignatureSeedBytes: Ed25519 takes
	// the seed as it is, any other component the HKDF-SHA256 of it with the
	// info SignatureSeedInfo + the component's name.
	SignatureAlgEd25519        = "ed25519"
	SignatureAlgMLDSA44        = "mldsa44" // a component of the hybrid only
	SignatureAlgMLDSA44Ed25519 = SignatureAlgMLDSA44 + "-" + SignatureAlgEd25519
	InstallationKeyAlg         = SignatureAlgMLDSA44Ed25519
	SignatureSeedBytes         = 32
	SignatureSeedInfo          = "chemorc signature seed "
	// Backup encryption (engine/backup/encryption.go): per
	// instance, off by default, for snapshot sets only (restic archives are
	// always encrypted by restic, whose password is their key). Every file
	// of an encrypted set is an age file (BackupEncryptionFormat,
	// filippo.io/age: the files the standalone `age -d` reads) named with
	// BackupEncryptedSuffix after its own suffix; beside them a plain
	// manifest (BackupManifestSuffix) says the format, the algorithm, the
	// recipient and its key id. New keys get BackupEncryptionAlg, age's
	// hybrid post-quantum recipient (ML-KEM-768 + X25519, "age1pq1…"), which
	// `age` reads from BackupAgeMinVersion on (age's classical X25519 keys,
	// which are not post-quantum, are never made). A key is the content of an
	// age identity file (as age-keygen writes it), kept in the credentials
	// file (CredentialsFilename), outside every backup/ so that a copy of
	// the backups alone can't be decrypted. An exported copy of a key
	// (`key export --output`) is a new file, BackupKeyFileMode (read-only);
	// a key file shipped for a restore elsewhere is named with
	// BackupKeyFileSuffix. A key
	// id is the first BackupKeyIDLength hex digits of the SHA-256 of the
	// recipient. An instance's record is BackupEncryptionKey in its section
	// of chem_orc.yml (enabled, algorithm, recipient, key_id).
	BackupEncryptionFormat = "age"
	BackupEncryptionAlg    = "mlkem768x25519"
	BackupAgeMinVersion    = "1.3.0"
	BackupEncryptedSuffix  = ".age"
	BackupManifestSuffix   = ".manifest.yml"
	BackupKeyFileMode      = 0400
	BackupKeyFileSuffix    = ".age-key"
	BackupKeyIDLength      = 12
	BackupEncryptionKey    = "backup_encryption"
	// BackupKeyLossWarning is shown when
	// encryption is switched on, when an archive is first set up, in
	// `backup list` for encrypted sets, in the dashboard and in the docs.
	BackupKeyLossWarning = "Encrypted backups can only be restored with their key, which is kept in " + CredentialsFilename + ". If the key is lost, the backups are lost — nobody, including the chemOrc developers, can recover them. Keep a copy of " + CredentialsFilename + " somewhere safe, apart from the backups."

	// CredentialsFilename: the one file of an installation that holds what
	// opens its backups (core/credentials.go): per instance folder, the
	// archive password (one for every restic repository of the instance),
	// the remote place of each kind (location, logins, key file) and the
	// backup keys of encrypted snapshots. It is in the work folder, beside
	// chem_orc.yml, CredentialsFileMode, YAML (CredentialsFileVersion);
	// nothing else keeps a copy of these secrets, and no snapshot, archive,
	// duplicate, parcel, support bundle, history or log holds it. The secrets
	// the ELN runs on (the OTP key, SECRET_KEY_BASE) stay with the instance.
	CredentialsFilename    = "chem_orc.credentials"
	CredentialsFileMode    = 0600
	CredentialsFileVersion = 1
	// CredentialsSavedFilename records the version (CredentialsVersion) of
	// the credentials file a copy was last saved of: while the file is
	// another version, the user is told to save a copy. A hash only, never
	// a secret; a private file in the work folder with its own lock, not
	// chem_orc.yml (recording it never writes that), removed by uninstall.
	CredentialsSavedFilename = ".chemorc-credentials-saved"
	// CredentialsVersionLength: the hex digits of a version as it is shown.
	CredentialsVersionLength = 12
	// CredentialsLossWarning is shown wherever the credentials file is
	// offered for safekeeping, and in the docs.
	CredentialsLossWarning = "Keep a copy of " + CredentialsFilename + " somewhere safe, apart from the backups, and a new copy whenever it changes. " +
		"Without it the remote places, the archives and the encrypted snapshots cannot be opened: it holds their passwords, logins and keys, " +
		"and nobody, including the chemOrc developers, can recover them."

	// Telemetry (engine/telemetry.go; the contract is the receiver's CONTRACT.md,
	// the user-facing text docs/reference/privacy-telemetry.md). TelemetryURL is the base
	// address of the receiver, with no trailing path. Nothing is asked or
	// sent while the receiver doesn't answer TelemetryHealthPath within
	// TelemetryProbeTimeout (checked once per run). CHEMORC_TELEMETRY_URL
	// overrides it on the machine that sets it, for tests.
	TelemetryURL          = "https://chemorc.telemetry.chemotion.net"
	TelemetryURLEnv       = "CHEMORC_TELEMETRY_URL"
	TelemetryHealthPath   = "/healthz"
	TelemetryProbeTimeout = 3 * time.Second
	// TelemetryProbeTTL: how long the receiver's answer is trusted before it
	// is asked again (a dashboard runs for days).
	TelemetryProbeTTL = 15 * time.Minute
	// A test installation marks its reports with test_install, so the
	// receiver keeps them out of its statistics: set by
	// cli_state.telemetry.test_install in chem_orc.yml (TelemetryTestInstallKey),
	// or for one run by TelemetryTestInstallEnv set to a true value
	// (strconv.ParseBool).
	TelemetryTestInstallKey = "test_install"
	TelemetryTestInstallEnv = "CHEMORC_TEST_INSTALL"
	TelemetryPrivacyURL     = RepositoryGH + "/blob/main/docs/reference/privacy-telemetry.md"
	TelemetryWord           = "telemetry" // chem_orc.yml section below cli_state
	TelemetryReportPath     = "/v1/report"
	TelemetryWithdrawPath   = "/v1/withdraw"
	// TelemetryPreviewRedacted stands for the public key in a displayed
	// preview; TelemetryPreviewNote says what the display leaves out.
	TelemetryPreviewRedacted    = "<redacted here>"
	TelemetryPreviewNote        = "The public key and the signature headers are added when the report is sent."
	TelemetrySignatureHeader    = "X-Telemetry-Signature"     // base64 of the signature over the exact body
	TelemetrySignatureAlgHeader = "X-Telemetry-Signature-Alg" // the key's algorithm (InstallationKeyAlg)
	TelemetryTimeout            = 10 * time.Second            // one request
	TelemetryExitWait           = 3 * time.Second             // how long a command waits at exit for a background send (Windows)
	InterruptCleanupWait        = 2 * time.Second             // how long an interrupted operation gets to clean up before the process exits
	ExitCodeSignalBase          = 128                         // an interrupted run exits with this plus the signal's number
	ExitCodeCancelled           = ExitCodeSignalBase + 2      // the user cancelled a prompt or a download: as after Ctrl-C (SIGINT)
	TelemetryNonceBytes         = 16
	TelemetryFailureNotice      = 3 // consecutive failures after which the next interactive command says so
	TelemetryUnknownVersion     = "unknown"
	TelemetryMaxAnswerBytes     = 4096
	// The daily cron job runs at an hour in [TelemetryCronHourFrom,
	// TelemetryCronHourFrom+TelemetryCronHourSpan) and a minute taken from
	// the install id, so that installations don't all call at the same time.
	TelemetryCronHourFrom = 2
	TelemetryCronHourSpan = 4
	TelemetryCronJob      = "TELEMETRY"

	// Registering for the mailing list (engine/register.go; the user-facing
	// text docs/reference/privacy-telemetry.md): an e-mail address alone, POSTed to the
	// receiver telemetry uses (TelemetryURL or CHEMORC_TELEMETRY_URL) at
	// RegisterPath. chemOrc never stores or logs the address; RegisterCommand
	// names the command whose RegisterEmailFlag is kept out of the log.
	RegisterPath           = "/v1/register"
	RegisterTimeout        = 10 * time.Second // one request
	RegisterEmailMaxLength = 254
	RegisterCommand        = "register"
	RegisterEmailFlag      = "email"
	// UsersCommand is the command word of `instance users`, NewEmailFlag its
	// flag for another address: what names a user stays out of the log.
	UsersCommand = "users"
	// AlertsCommand is the command word of `system plugins alerts`.
	AlertsCommand = "alerts"
	NewEmailFlag  = "new-email"
	// AdminEmailFlag, AdminFirstNameFlag and AdminLastNameFlag name the admin
	// account of a new instance; their values are kept out of the log.
	AdminEmailFlag     = "admin-email"
	AdminFirstNameFlag = "admin-first-name"
	AdminLastNameFlag  = "admin-last-name"

	// The installation's identity (core/installation-key.go,
	// engine/installation-check.go): one Ed25519 key per work folder, made on the
	// first run or at a chemCLI takeover. Its id is the lowercase hex of the
	// first InstallationIDBytes bytes of the public key's SHA-256; telemetry
	// reports it as install_id (only while telemetry is on), and every
	// container, volume and network chemOrc creates carries it as
	// InstallationLabel. The key lives in the InstallationWord section of
	// chem_orc.yml, with copies in InstallationFilename (mode 0600), in
	// every snapshot set (SnapshotInstallationSuffix) and in every restic
	// archive (ResticArchiveInstallation). The proxy's names take the first
	// InstallationProxyIDChars characters of the id. A daily job
	// (InstallationCronJob, at InstallationCronHour and a minute from the
	// id) checks the copies.
	InstallationWord = "installation"
	// ShibbolethWord is the section of chem_orc.yml with ShibbolethSettings,
	// and the folder with the files made for an institution's own Apache.
	ShibbolethWord           = "shibboleth"
	InstallationLabel        = "net.chemotion.orc.installation"
	InstallationFilename     = ".chemorc-installation"
	InstallationIDBytes      = 16
	InstallationProxyIDChars = 8
	InstallationCronJob      = "INSTALLATION"
	// Windows has no cron: the scheduled jobs are Task Scheduler tasks made
	// with the built-in SchtasksBinary (core/schtasks.go), one per
	// job, in the folder SchtasksRootFolder\<installation id> (the folder
	// SchtasksUnkeyedFolder until the installation has an id), named
	// <job><SchtasksNameSeparator><owner>.
	// A task is made from an XML definition (/TR is limited to 261 characters);
	// SchtasksStartDate is the date its triggers start on.
	SchtasksBinary        = "schtasks"
	SchtasksRootFolder    = "chemOrc"
	SchtasksUnkeyedFolder = "default"
	SchtasksNameSeparator = "."
	SchtasksStartDate     = "2000-01-01"
	SchtasksXMLNamespace  = "http://schemas.microsoft.com/windows/2004/02/mit/task"
	InstallationCronHour  = 1
	// CronFailuresFilename remembers the scheduled jobs that failed until
	// the user has been told (core/cron-failures.go): a private
	// file in the work folder, removed by uninstall.
	CronFailuresFilename = ".chemorc-cron-failures.json"

	// Alerts about failed scheduled jobs (engine/alerts): AlertsWord is
	// their section of chem_orc.yml, AlertMail and AlertWebhook its ways. The
	// mail password and the webhook's address are in the credentials file.
	// A job that keeps failing is told about once per AlertRepeatAfter.
	AlertsWord        = "alerts"
	AlertMail         = "mail"
	AlertWebhook      = "webhook"
	AlertRepeatAfter  = 20 * time.Hour // a daily job is told about on each day it fails
	AlertTimeout      = 20 * time.Second
	AlertsMaxAnswer   = 4096
	AlertMailPort     = 587
	AlertMailPortTLS  = 465
	ELNMailPort       = 25 // the ELN's own, when its settings name none
	AlertMailStartTLS = "starttls"
	AlertMailTLS      = "tls"
	AlertMailPlain    = "none"
	// ImageRecordFilename is the record of the images this installation
	// referenced (core/image-record.go): a private file in the
	// work folder next to InstallationFilename, schema ImageRecordSchema,
	// not part of snapshots, removed by uninstall.
	ImageRecordFilename = ".chemorc-images.json"
	ImageRecordSchema   = 1
	// ImageServiceLabel is on every image the Chemotion bakery builds
	// (eln, spectra, …: ptrxyz/, complat/ and local builds alike); cleanup
	// counts an image with it as a Chemotion image.
	ImageServiceLabel = "chemotion.internal.service.id"
	// How Docker lists an image reference (core.NormaliseImageRef):
	// without the default registry and its library/ namespace, with the
	// default tag when none is named.
	ImageDefaultRegistry = "docker.io/"
	ImageLibraryPrefix   = "library/"
	ImageDefaultTag      = "latest"
)

// SchedulePeriods maps each backup job (ScheduleJob*) and periodicity word
// to the cron expression that period stands for; the times differ per job to
// keep the jobs apart. The CLI and the dashboard both read it.
var SchedulePeriods = map[string]map[string]string{
	ScheduleJobSnapshot: {"hourly": "0 * * * *", "daily": "0 2 * * *", "weekly": "0 2 * * 0", "monthly": "0 2 1 * *"},
	ScheduleJobArchive:  {"hourly": "30 * * * *", "daily": "0 3 * * *", "weekly": "0 3 * * 0", "monthly": "0 3 1 * *"},
	ScheduleJobPrune:    {"hourly": "45 * * * *", "daily": "0 4 * * *", "weekly": "0 4 * * 0", "monthly": "0 4 1 * *"},
	// the remote place and the archives after the snapshots here
	ScheduleJobPruneSnapshotRemote: {"hourly": "50 * * * *", "daily": "15 4 * * *", "weekly": "15 4 * * 0", "monthly": "15 4 1 * *"},
	ScheduleJobPruneArchiveLocal:   {"hourly": "55 * * * *", "daily": "30 4 * * *", "weekly": "30 4 * * 0", "monthly": "30 4 1 * *"},
	ScheduleJobPruneArchiveRemote:  {"hourly": "58 * * * *", "daily": "45 4 * * *", "weekly": "45 4 * * 0", "monthly": "45 4 1 * *"},
}

// SchedulePruneJobs is the prune job (ScheduleJob*) of each place of the
// backups (BackupPlaces): each place is pruned on a schedule of its own.
var SchedulePruneJobs = map[string]string{
	PlaceName(BackupKindSnapshot, BackupPlaceLocal):  ScheduleJobPrune,
	PlaceName(BackupKindSnapshot, BackupPlaceRemote): ScheduleJobPruneSnapshotRemote,
	PlaceName(BackupKindArchive, BackupPlaceLocal):   ScheduleJobPruneArchiveLocal,
	PlaceName(BackupKindArchive, BackupPlaceRemote):  ScheduleJobPruneArchiveRemote,
}

// SchedulePruneDefaults is the period a prune of each place starts with when
// it is turned on without one: the snapshots daily; the archives weekly,
// since a prune of a restic repository (`restic forget --prune`) rewrites
// its packs and is heavy, while an archive past its retention costs little.
var SchedulePruneDefaults = map[string]string{
	PlaceName(BackupKindSnapshot, BackupPlaceLocal):  "daily",
	PlaceName(BackupKindSnapshot, BackupPlaceRemote): "daily",
	PlaceName(BackupKindArchive, BackupPlaceLocal):   "weekly",
	PlaceName(BackupKindArchive, BackupPlaceRemote):  "weekly",
}

// ScheduleJobName is the name the scheduler gives the job of a schedule
// record key (ScheduleJob*): "prune_archive_local" is PRUNE-ARCHIVE-LOCAL.
func ScheduleJobName(key string) string {
	return strings.ToUpper(strings.ReplaceAll(key, "_", "-"))
}

// BackupPlaces are the places of an instance's backups, by kind and place:
// what has its own schedule and its own retention.
var BackupPlaces = []string{
	PlaceName(BackupKindSnapshot, BackupPlaceLocal), PlaceName(BackupKindSnapshot, BackupPlaceRemote),
	PlaceName(BackupKindArchive, BackupPlaceLocal), PlaceName(BackupKindArchive, BackupPlaceRemote),
}

// ChemotionImageRepos are the repositories of Chemotion's own images (and
// indigo-service, which every ELN compose file names). An image only the
// history list names is an untracked cleanup candidate only under one of
// them; the list's other images (postgres:13, pgautoupgrade of old chemCLI
// compose files) are general-purpose: candidates only when this
// installation used them.
var ChemotionImageRepos = []string{"complat/", "ptrxyz/", "epmlsop/indigo-service:"}

const (
	// What referenced an image, in the record: an instance's compose files,
	// or a helper image constant; a companion's compose file is recorded
	// under the companion's Name.
	ImageByInstance = "instance"
	ImageByHelper   = "helper"
	// The one-off image cleanup at the move to 3.0, as the record keeps it:
	// offered and answered (yes or no), or nothing to offer then.
	ImageOneOffDeclined = "declined"
	ImageOneOffDone     = "done"
	ImageOneOffNone     = "nothing to offer"

	// History of chemOrc's own files (engine/history/history.go): a local git
	// repository with no remote, off by default, turned on with `advanced
	// history enable`. It uses the system git binary; HistoryMinGitVersion is
	// the oldest that honours GIT_CONFIG_GLOBAL, which keeps the user's own
	// git configuration out. The repository lives in HistoryDirName below the
	// work folder (never a top-level .git), readable by its owner only: it
	// keeps compose.orc.yml (the instances' secret keys) and
	// chem_orc.yml (restic passwords) for as long as the history does.
	HistoryWord           = "history" // chem_orc.yml section; history.enabled turns the feature on
	HistoryEnabledDefault = false
	HistoryDirName        = ".chemorc"
	HistoryGitDirName     = "history.git"
	HistoryBranch         = "main"
	HistoryAuthorName     = NameCLI
	HistoryAuthorEmail    = "chemorc@localhost"
	HistoryMinGitVersion  = "2.32.0"
	// What is said wherever the history is asked for without a usable git:
	// git missing, or too old (the %s are the oldest version, as the
	// message shows it (2.32), and the one found).
	HistoryGitMissingMsg = "git must be installed and available in PATH for this feature to work."
	HistoryGitOldMsg     = "git %s or newer must be installed and available in PATH for this feature to work (found %s)."
	HistoryMaxFileSize   = 1 << 20 // an allowlisted file above this is skipped with a warning
	HistoryGitTimeout    = 2 * time.Minute
	// Commit subjects chemOrc writes itself (besides "<action> <instance>: <summary>").
	HistoryMsgEnabled = "state when history was turned on"
	HistoryMsgOutside = "changes made outside chemOrc"
	HistoryMsgRestore = "restore to %s"
	HistoryMsgPruned  = "history pruned: restarted at the current state"
)

// Shared variables
var (
	// BackupExcludedFolders are the folders of an instance folder that no
	// backup ever holds: the backups themselves (no recursive backup). Every
	// copy of an instance folder (the folder part of a snapshot, a restic
	// archive, a duplicate) leaves them out.
	BackupExcludedFolders = []string{InstanceBackupFolder, InstanceArchiveFolder}
	// NetworkFileSystems words the network file systems a backup folder can
	// be on, by the type the system gives them (core.FolderFileSystem).
	NetworkFileSystems = map[string]string{
		"nfs": "NFS", "nfs4": "NFS", "fuse.sshfs": "sshfs", "sshfs": "sshfs", "osxfuse": "a FUSE mount (sshfs?)", "macfuse": "a FUSE mount (sshfs?)",
		"cifs": "SMB", "smb3": "SMB", "smbfs": "SMB",
	}
	// InstanceHostFolders are the folders of an instance chemOrc makes as
	// the user before any container starts: otherwise Docker makes a bind
	// mount's missing source as root.
	InstanceHostFolders = []string{"shared/pullin", InstanceBackupFolder, "services/converter/profiles", "services/converter/datasets"}
	// TLSVersions are the TLS versions chemOrc's reverse proxy accepts,
	// oldest first (see "Cryptography" in the constants above).
	TLSVersions = []string{"1.2", "1.3"}
	// TLSGroups are the key-exchange groups the proxy offers, in order of
	// preference: the hybrid post-quantum X25519MLKEM768 first, then the
	// classical X25519, P-256 and P-384 for clients without it (some, e.g.
	// FIPS-only ones, know only the NIST curves). OpenSSL (nginx, Apache)
	// and Traefik both accept these names.
	TLSGroups = []string{"X25519MLKEM768", "X25519", "secp256r1", "secp384r1"}
	// ShibbolethSPKeyBitsAllowed are the RSA sizes the Shibboleth SP key
	// may have (`--shibboleth-key-bits`); ShibbolethSPKeyBits is the default.
	ShibbolethSPKeyBitsAllowed = []int{3072, 4096}
	// version number, here to allow override
	VersionCLI = "3.0.0"
	// currently selected instance
	CurrentInstance string
	// stores the configuration of the CLI. A *SafeViper (RWMutex-guarded
	// *viper.Viper), not a plain viper.Viper — see core/safe-viper.go for why.
	Conf = NewSafeViper()
	// off-screen logger. Until InitLog points it at chem_orc.log it writes
	// nowhere but is enabled, so core's helpers still reach NotifyUI (a
	// zero-value logger would drop every line before its hooks run).
	ZLog = zerolog.New(io.Discard)
	// off-screen + on-screen logger
	ZBoth zerolog.Logger
	// path of the working directory
	WorkDir = "."
	// how the executable was called
	CommandForCLI string
	// to have exit where required
	ColoredExit string
	// PingInterval is the delay between ping attempts, here to allow override in tests
	PingInterval = 1 * time.Second
	// ParcelDownloadKept is how long a parcel prepared for download stays
	// after the last attempt to download it; here to allow override in tests
	ParcelDownloadKept = time.Hour
	// PingTimeoutExited is the timeout duration when starting an exited instance, here to allow override in tests
	PingTimeoutExited = 60 * time.Second
	// PingTimeoutDefault is the timeout duration when starting a new instance, here to allow override in tests
	PingTimeoutDefault = 120 * time.Second
	// JobWaitLimit is how long a job of the ELN may wait for the worker before
	// the status calls it stuck.
	JobWaitLimit = 15 * time.Minute
	// JobRunLimit is the longest the ELN lets a job run (its
	// Delayed::Worker.max_run_time): one held for longer lost its worker.
	JobRunLimit = time.Hour
	// RecentRestart is how long a restart of a container by Docker stays in
	// the status of the instance.
	RecentRestart = time.Hour
	// ServiceHealthTimeout bounds the wait for a service that got a new
	// image (`instance settings services version|rollback`) to become
	// healthy, or running when its image has no healthcheck; past it the
	// change is rolled back. ServiceRunSettle is how long a service without
	// a healthcheck must keep running to count as up. Variables for tests.
	ServiceHealthTimeout = 3 * time.Minute
	ServiceRunSettle     = 15 * time.Second
	// ELNPrepareLimit bounds the wait for an ELN that is at work before its
	// program starts (migrating the database, compiling the assets);
	// ELNPreparePoll is how often it is looked at. Variables for tests.
	ELNPrepareLimit = 6 * time.Hour
	ELNPreparePoll  = 10 * time.Second
	// ELNBootLimit is how long its program may then take until it answers.
	ELNBootLimit = 5 * time.Minute
	// ELNUnhealthyLimit bounds the wait for an ELN container that still runs
	// and that Docker calls unhealthy after the services waiting for it gave
	// up (a first start can be slower than its health check allows, with
	// nothing chemOrc can name it by). Variable for tests.
	ELNUnhealthyLimit = 45 * time.Minute
	// StartRetryPause is the pause before `instance on` runs compose up
	// again after the ELN got healthy (StartUnhealthyRetries). Variable for
	// tests.
	StartRetryPause = 5 * time.Second
	// ELNLogsHintAfter is how long a start has waited for the ELN before
	// the user is told once to look at its log. Variable for tests.
	ELNLogsHintAfter = 25 * time.Minute
	// OpsLockWait is how long a CLI command waits for another chemOrc
	// operation in the same folder (a dashboard action, a scheduled backup)
	// to finish before giving up.
	OpsLockWait = 30 * time.Minute
	// Supported ELN versions: 4.0.2, the default. Nothing below
	// MinimumELNVersion may be installed or upgraded to; older instances can still be upgraded *from*. The URL
	// pins the compose file the 0.2 line released for that version
	// (0.2.33). Services don't share the ELN version: 4.0.2 runs eln-4.0.2
	// with every other service at 4.0.1, so the ELN version is read from
	// the eln image only.
	LatestForThisCLIRelease = "4.0.2"
	OrderVersions           = []string{LatestForThisCLIRelease}
	ElnComposeURLs          = map[string]string{
		LatestForThisCLIRelease: "https://raw.githubusercontent.com/Chemotion/ChemOrc/5b60739c50ef2742b518615ac57ccec4bc7dc1cc/payload/docker-compose.yml",
	}
	// ReleaseAssets names the executable a release publishes for each
	// GOOS/GOARCH. The release workflow (.github/workflows/release-cli.yml)
	// builds exactly these; a test keeps the two in step. Self-update picks
	// the asset from here, not from the running binary's own file name.
	ReleaseAssets = map[string]string{
		"linux/amd64":   "chemOrc",
		"darwin/arm64":  "chemOrc.arm.osx",
		"darwin/amd64":  "chemOrc.amd.osx",
		"windows/amd64": "chemOrc.exe",
	}
	// HelperImages are the images chemOrc runs itself with `docker run`,
	// outside any compose file: busybox (snapshots' external backup, file
	// copies, `instance maintain remove`) and restic (archives). `system maintain parcel
	// export` bundles them, so these work on an air-gapped host. The proxy
	// and Dozzle images are not included: they are optional extras.
	HelperImages = []string{ImageBusybox, ImageRestic}
	// SupportedPlatforms are the platforms a parcel can be built for.
	SupportedPlatforms = []string{PlatformLinuxAmd64, PlatformLinuxArm64}
	// CompletionShells are the shells with completion by Tab.
	CompletionShells = []string{ShellBash, ShellZsh, ShellFish, ShellPowerShell}
	// ParcelFormats are the formats a parcel can be written in, the default
	// first.
	ParcelFormats = []string{ParcelFormatGzip, ParcelFormatTar}
	// InstanceComposeFiles are an instance's compose files in merge order
	// (see OrcComposeFilename); the admin's file is last and wins.
	InstanceComposeFiles = []string{ComposeFilename, OrcComposeFilename, AdminComposeFilename}
	// ChemCLILeftovers are what chemCLI 0.2 leaves in its folder besides
	// chem_cli.yml and the compose files (filepath.Match patterns, in the
	// work folder): its log and debug copy of the configuration, backup.sh
	// (a release asset, and the temporary copy for ELN 1.3.1), the old
	// configurations of the 0.1 → 0.2 conversion and temporary compose
	// downloads. ChemCLIInstanceLeftovers are those in an instance folder:
	// the compose files `instance upgrade` replaced, and copies of the override
	// file an admin kept (docker-compose.cli.yml.<suffix>). The takeover's preview
	// names them and its archive holds them; nothing removes them.
	//
	// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
	// ChemCLIProgramNames are chemCLI's program files, which the takeover
	// sets aside.
	//
	// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
	ChemCLIProgramNames = []string{"chemCLI", "chemCLI.exe"}
	ChemCLILeftovers    = []string{
		ChemCLILogFilename,
		"chem_cli.debug.yml",
		"backup.sh",
		"temp.backup.sh",
		"old.*." + ChemCLI02ConfigFilename,
		ChemCLI01ConfigFilename,
		"*." + ChemCLIComposeFilename,
	}
	// ChemCLIComposeCommits is how chemCLI 0.2.33 knew the compose file of
	// each ELN release: the commit of its repository whose
	// payload/docker-compose.yml shipped it (ChemCLIComposeURL). Copied from
	// chemCLI 0.2.33's elnComposeFiles (cli/root-instance-new.go, branch
	// version-0.2 of github.com/Chemotion/ChemCLI); the takeover reads an
	// instance's upstream compose file from it, nothing else does.
	//
	// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
	ChemCLIComposeCommits = map[string]string{
		"4.0.2":  "5b60739c50ef2742b518615ac57ccec4bc7dc1cc",
		"4.0.1":  "d2f3dc95f76e24e346a8a86f72d9de772bac77c1",
		"3.1.5":  "d9ffaba347174f52e44cd49d37a3e3c2a715aed1",
		"3.1.4":  "d1d181e09a3aa4494e4acbbb4f78bc04398a881f",
		"3.1.2":  "df94de05d9011322604c2273666d72461793cea2",
		"3.0.0":  "666a9f9bf1c0a985942c653972adfeaccbad1b52",
		"2.2.0":  "ece196c567e6505afee853f4acf7baedfdd0770e",
		"2.1.1":  "8b8765e1279b9b4fbd2748245a3819abd67bae93",
		"1.10.5": "3a9339fe7156da32d786975482aa97c993a997b9",
		"1.9.3":  "b7ad83fba1e1db6c5525a11b06bf7eed59a769f6",
		"1.9.2":  "f30d8ae2dfdfb0160c3ceef30d5540e404c4f23a",
		"1.8.2":  "7a62248a40416586e5d5e7d1a77adb6fe4f360fe",
		"1.8.1":  "681cab48409d6c9a6be51ac5903e04890467d998",
		"1.8.0":  "0664a5667d06da7898e83a11e31e4b471235daf1",
		"1.7.3":  "b8bb1280a6e042b96b8d3e71d030709b113686bc",
		"1.7.2":  "b07becc0f421a76aaee6f9e32ed6bf49f942258b",
		"1.6.2":  "e577832edaba14fa21ee9aa9288e4b00052729c8",
		"1.5.4":  "548ead617a552307f30d5051e72c01d95e99b30f",
	}
	// ChemCLIReleaseComposeTags name, for the ELN versions an older chemCLI
	// 0.2.x installed that ChemCLIComposeCommits lacks, the chemCLI release
	// whose docker-compose.yml asset installed it (the last one, where
	// several did): ChemCLIReleaseComposeURLPrefix + tag +
	// ChemCLIReleaseComposeURLSuffix.
	//
	// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
	ChemCLIReleaseComposeTags = map[string]string{
		"1.5.1": "0.2.2",
		"1.5.2": "0.2.3",
		"1.5.3": "0.2.5",
		"1.6.0": "0.2.8",
		"1.7.0": "0.2.10",
		"2.0.1": "0.2.22",
		"3.1.1": "0.2.28",
	}
	// ChemCLIEmbeddedCompose are the upstream compose files of ELN 4.0.2 and
	// 3.1.5 in chemOrc's payload, byte for byte as published at their
	// ChemCLIComposeCommits (pinned by their SHA-256): the takeover falls back
	// to them when it can't fetch the file. payload/compose.yml is chemOrc's
	// own 4.0.2 file; payload/chemcli/compose-3.1.5.yml is there for the
	// takeover only, never for an install, upgrade or rollback.
	//
	// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
	ChemCLIEmbeddedCompose = map[string]EmbeddedFile{
		"4.0.2": {Path: "payload/compose.yml", SHA256: "9f676bb9f1e5993db51194dfdc3a7f6d3361dde52581dee764a6c77fd71ff620"},
		"3.1.5": {Path: "payload/chemcli/compose-3.1.5.yml", SHA256: "25958655f19dda5492a65ac6674f0b66d2e8ca66fb6c87d02ed6484c9dd9b20f"},
	}
	// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
	ChemCLIInstanceLeftovers = []string{"old.*." + ChemCLIComposeFilename, ChemCLIOverrideFilename + ".*"}
	// ConsoleTypes are the `chemotion <type>` consoles that `instance maintain console`
	// and the dashboard's console may open in the eln container; nothing
	// else is ever passed to `chemotion`.
	ConsoleTypes = []string{"shell", "railsc", "psql"}
	// HistoryAllowlist is every file the history keeps (gitignore patterns,
	// rooted at the work folder); nothing else is ever committed. To track
	// another file, add its pattern here. Each pattern names files, never a
	// whole folder: backups, logs, parcels, restic repositories and TLS keys
	// must stay out.
	HistoryAllowlist = []string{
		DefaultConfigFilepath,
		InstancesWord + "/*/" + ComposeFilename,
		InstancesWord + "/*/" + OrcComposeFilename,
		InstancesWord + "/*/" + AdminComposeFilename,
		InstancesWord + "/*/old.*." + ComposeFilename,
		InstancesWord + "/*/shared/pullin/*.yml",
		InstancesWord + "/*/shared/pullin/config/*.yml", // the pulled-in copies chemOrc keeps (AllowedConfigs)
		InstancesWord + "/*/shared/pullin/.env",
		InstancesWord + "/*/" + PullinFolder + "/" + WelcomeMessagePath,
		// and every companion's files (Companion.FilePatterns; HistoryPatterns)
	}
	// HistoryNeverTrack wins over the allowlist (matched against the file
	// name): private keys, certificates and what opens the backups must not
	// live on in the history.
	HistoryNeverTrack = []string{"*.key", "*.pem", "*.crt", "*.p12", "*.pfx", "acme.json", "*.lock", CredentialsFilename}
	// SecretFlags are the command-line flags whose values never reach the
	// log (the command line is logged at every start).
	SecretFlags = []string{"password", "token", "value"}
	// SecretCommandFlags are flags whose values never reach the log when the
	// command line holds the command word they are listed under.
	SecretCommandFlags = map[string][]string{RegisterCommand: {RegisterEmailFlag}}
	// PersonalFlags are flags whose values name a person: they are left out
	// of the logged command line.
	PersonalFlags = []string{AdminEmailFlag, AdminFirstNameFlag, AdminLastNameFlag, "to", "ssl-email"}
	// PersonalCommandFlags are the same for one command word: elsewhere such
	// a flag names something else (the attribute an identity provider sends).
	PersonalCommandFlags = map[string][]string{
		UsersCommand:  {"user", "email", NewEmailFlag, "firstname", "lastname"},
		AlertsCommand: {"from", "username"},
	}
)

// Privileges of an instance (engine/compose/privileges.go), recorded in
// chem_orc.yml (PrivilegesKey). "standard" is the images' own settings (the
// default); "minimal" drops every Linux capability of each service in
// PrivilegeSets, forbids gaining new ones and adds back only what the
// service was found to need: chemOrc writes cap_drop, cap_add and
// security_opt into those services in OrcComposeFilename.
const (
	PrivilegesMinimal  = "minimal"
	PrivilegesStandard = "standard"
	// PrivilegesNoNewPrivileges is the security_opt entry of minimal
	// privileges.
	PrivilegesNoNewPrivileges = "no-new-privileges:true"
	// OneOffCapability is added to every one-off eln run (ElnOneOffArgv):
	// root in the container needs it to write the host user's /backup folder,
	// also when the admin's compose.override.yml takes it from the eln
	// service. Docker's default set has it, so with standard privileges it
	// changes nothing.
	OneOffCapability = "DAC_OVERRIDE"
)

// PrivilegeSet is what one service needs under minimal privileges, as found
// on real Docker for the image Image with the digest Digest (tools/privileges,
// docs/development/eln-releases.md "Determining privileges"): after `cap_drop: [ALL]`
// and `no-new-privileges`, the capabilities CapAdd. Why says why a capability
// is there; Missing what happens without them (often nothing visible).
// InPayload marks a service whose compose.yml already drops everything: it
// gets nothing from chemOrc.
type PrivilegeSet struct {
	Service   string
	Image     string
	Digest    string
	CapAdd    []string
	Why       string
	Missing   string
	InPayload bool
}

// PrivilegeSets are the per-service sets of minimal privileges, determined
// live on 2026-12-14 for the images of payload/compose.yml. They are only
// valid for these images: re-run the privilege determination whenever a pin
// in payload/compose.yml changes (TestPrivilegeSetsMatchThePayload fails
// until this table names the new images).
var PrivilegeSets = []PrivilegeSet{
	{Service: ServiceDBUpgrade, Image: "complat/chemotion:dbupgrade-4.0.1",
		Digest: "sha256:896038cfcdbab504fdbbb25381452490025bdda1746da0f4f18e551c2dcaed4b",
		CapAdd: []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "SETGID", "SETUID"},
		Why:    "runs as root, chowns the data folder and switches to postgres (gosu)",
		Missing: "with no capabilities it exits 0 without upgrading or maintaining the database; " +
			"without CHOWN it fails, without FOWNER it skips its chmod, without SETUID/SETGID gosu fails"},
	{Service: ServiceDB, Image: "complat/chemotion:db-4.0.1",
		Digest:  "sha256:780e0d574fb4c8334cf383cfe674e899cb0265ad68fdc829590baf0b20613435",
		CapAdd:  []string{"DAC_OVERRIDE", "SETGID", "SETUID"},
		Why:     "the postgres entrypoint starts as root and switches to postgres",
		Missing: "the database restarts in a loop (chmod/find: permission denied, failed switching to 'postgres')"},
	{Service: "msconvert", Image: "complat/chemotion:msconvert-4.0.1",
		Digest: "sha256:75dae1b4f5a745d2b8814c435059939904e01240bc862ede8d73a30977cc58d2"},
	{Service: "spectra", Image: "complat/chemotion:spectra-4.0.1",
		Digest: "sha256:c9641876e3b277dc805df7cc625e779f116428c9c573ab7d7110f630a589c876"},
	{Service: ServiceWorker, Image: "complat/chemotion:eln-4.0.2",
		Digest:  "sha256:9dc3ac7fbfe492a74bcca3d3a4c8e6335e58b987afb6c580a51627f11ffd91b9",
		CapAdd:  []string{"DAC_OVERRIDE"},
		Why:     "the folders of local data collectors are mounted from the host and belong to its users",
		Missing: "a local data collector can't read its folder or can't remove what it collected; only datacollector.log says so"},
	{Service: PrimaryService, Image: "complat/chemotion:eln-4.0.2",
		Digest:  "sha256:9dc3ac7fbfe492a74bcca3d3a4c8e6335e58b987afb6c580a51627f11ffd91b9",
		CapAdd:  []string{"DAC_OVERRIDE"},
		Why:     "the host user owns ./shared/pullin, which is copied into the app folder at every start",
		Missing: "a file in ./shared/pullin only its owner may read (a key) is left out while the start reports success"},
	{Service: "ketchersvc", Image: "complat/chemotion:ketchersvc-4.0.1",
		Digest: "sha256:a7e8c6917ff8c00a20bd6c368f6c5efa9066f0272f114cdcebaa44b1a134a134"},
	{Service: "converter", Image: "complat/chemotion:converter-4.0.1",
		Digest:  "sha256:d1ffd068aa29d78714abcb497d07353293b664fb5134d94759e41d1a645a594e",
		CapAdd:  []string{"DAC_OVERRIDE"},
		Why:     "only because ./services/converter/profiles belongs to the host user; with a root-owned folder it needs none",
		Missing: "creating a converter profile fails with HTTP 500 and nothing in the log"},
	{Service: "pdftext", Image: "complat/chemotion:pdftext-4.0.1",
		Digest:    "sha256:ec30d931f790baeba49990284b09810fcb89fea1108701867ae0f516aa4f87d7",
		InPayload: true},
	{Service: "indigo_service", Image: "epmlsop/indigo-service:1.46.0",
		Digest:  "sha256:a868674fd902fa6eb28446a02b4a1313051aa858ac39f1e98d058fe5e854924d",
		CapAdd:  []string{"DAC_OVERRIDE"},
		Why:     "its redis writes /var/log/redis",
		Missing: "redis fails (EACCES /var/log/redis) while the container keeps running and renders still work"},
}

// A download of images: when its standstill is said, how long it gets to
// end after a cancel, how many lines of it are remembered, and what the
// dashboard's button for it is called.
const (
	PullStallAfter  = 5 * time.Minute
	PullCancelGrace = 10 * time.Second
	PullLinesSeen   = 20000
	PullCancelLabel = "Cancel pull"
)

// What of a running change's output is kept for whoever waits for it.
const (
	ProgressLinesKept = 12
	ProgressLineBytes = 300
)

// Output callbacks to decouple logic from the presentation layer. Core does NOT
// prompt for input (all interaction lives in the CLI); it only reports progress
// (StartSpinner) and messages (NotifyUI).
var (
	StartSpinner func(string, func(context.Context) error, context.Context) error
	NotifyUI     func(level string, message string)
)

// String helper shortcuts

// ToSprintf is fmt.Sprintf.
var ToSprintf = fmt.Sprintf

// ToError is fmt.Errorf.
var ToError = fmt.Errorf

var toLower = strings.ToLower

// EmbeddedFile is a file of chemOrc's embedded payload (its path in the
// repository) and the SHA-256 it must have.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
type EmbeddedFile struct {
	Path   string
	SHA256 string
}

// The networks of an instance (instances.<name>.networks in
// chem_orc.yml). NetworksShared, the default, is the ELN release's own: every
// service on compose.yml's one network ("chemotion"). NetworksPerLink, opt-in,
// gives each link of ServiceLinks its own network and every service only the
// networks of its links (compose.orc.yml, `networks: !override`).
// LinkNetworkPrefix and EgressNetworkPrefix start the keys of those networks,
// so a later generation can find and drop them.
const (
	NetworksShared      = "shared"
	NetworksPerLink     = "per-link"
	LinkNetworkPrefix   = "link-"
	EgressNetworkPrefix = "egress-"
)

// ServiceLink is one network of an instance in per-link mode: the services
// in Callers call Callee over it (Callee "" for a network that only gives
// its members the internet). Internal is false when a member needs the
// internet (Docker's `internal: true` cuts a network off from it, and a
// published port needs a network that isn't internal). Why says what the
// callers need it for, from the call graph of the ELN release's services.
type ServiceLink struct {
	Key      string
	Callers  []string
	Callee   string
	Internal bool
	Why      string
}

// ServiceLinks is who calls whom among the services of payload/compose.yml,
// one network per callee with its callers. Update it when the call graph
// changes (docs/development/compose-and-services.md, "Per-link networks"):
// TestServiceLinksCoverThePayload fails for a service of payload/compose.yml
// that is in no link and not in NoNetworkServices. A missing link fails
// silently at run time (the ELN rescues the errors), so every path is
// exercised live after a change.
//
// No link where the call graph shows no use: ketchersvc doesn't call eln (it
// renders with the Ketcher bundled in its image; its depends_on is start
// order only), eln and worker don't talk to each other (they share the
// database), and chemOrc's one-off `compose run --no-deps eln` reaches db
// over eln's own link.
var ServiceLinks = []ServiceLink{
	{Key: "egress-eln-worker", Callers: []string{PrimaryService, ServiceWorker},
		Why: "the internet: PubChem and other look-ups, mail, data collectors; eln's published port"},
	{Key: "link-eln-worker-db", Callers: []string{PrimaryService, ServiceWorker}, Callee: ServiceDB, Internal: true,
		Why: "database.yml; also chemOrc's one-off eln runs (backup, restore)"},
	{Key: "link-eln-worker-ketchersvc", Callers: []string{PrimaryService, ServiceWorker}, Callee: "ketchersvc", Internal: true,
		Why: "structure images (lib/chemotion/svg_renderer.rb); a failure falls back to Indigo silently"},
	{Key: "link-eln-worker-indigo_service", Callers: []string{PrimaryService, ServiceWorker}, Callee: "indigo_service", Internal: true,
		Why: "structure images after Ketcher (svg_renderer.rb); a failure falls back to OpenBabel silently"},
	{Key: "link-eln-worker-spectra", Callers: []string{PrimaryService, ServiceWorker}, Callee: "spectra",
		Why: "JCAMP and raw files (lib/chemotion/jcamp.rb, chem_spectra_api.rb), the worker's data collectors; not internal: spectra's NMR prediction calls NMRShiftDB (URL_NSHIFTDB)"},
	{Key: "link-eln-worker-converter", Callers: []string{PrimaryService, ServiceWorker}, Callee: "converter",
		Why: "Labimotion::AttachmentConverter, converter_client.rb; not internal: converter-app fetches the RDF vocabulary at start (falls back) and the OLS terms when it migrates an old profile (fails without)"},
	{Key: "link-eln-worker-pdftext", Callers: []string{PrimaryService, ServiceWorker}, Callee: "pdftext", Internal: true,
		Why: "the text of safety data sheets (SdsExtractor, web requests only); the bakery gives pdftext its own internal network too"},
	{Key: "link-spectra-msconvert", Callers: []string{"spectra"}, Callee: "msconvert", Internal: true,
		Why: "MSC_HOST=msconvert, MSC_PORT=4000 (the files go through their shared volume)"},
}

// Where the ELN gets a service: from the container of this instance, from
// another server (its address is in the ELN's file), or not at all.
const (
	ServiceHere      = "here"
	ServiceElsewhere = "elsewhere"
	ServiceOff       = "off"
)

// ConfigNoValue as the value of a key of a YAML file is YAML's null: the key
// has no value. An empty text is a value to some of the ELN's code.
const ConfigNoValue = "~"

// ServiceElnLink is what an ELN file has to say about one service: where the
// ELN is told the service's address (File, Key: the file of the app folder
// and the key in it, "" where there is none), what chemOrc writes there when
// the service goes off (OffValue), and Stops, what stops working without the
// service, the end of "<service> is off: ...". Fallback: the ELN does the
// work itself then. A new service (a module of ELN 5) adds a row here and no
// code. TestServiceElnLinksCoverThePayload fails for an optional service of
// payload/compose.yml without a row.
type ServiceElnLink struct {
	Service string
	// Purpose is one line on what the service is for, shown where a new
	// instance's optional services are chosen.
	Purpose  string
	File     string
	Key      string
	OffValue string
	// AddressEnd is what the address of another server ends in, besides the
	// "/" every such address ends in: the page the ELN asks, where the ELN
	// appends none itself. "" for none.
	AddressEnd string
	// NeedsSlash: the ELN puts the page it asks right behind the address, so
	// one without a "/" at its end can't work. For the others it adds the "/".
	NeedsSlash bool
	// OldKeys are former keys of the address the ELN still reads.
	OldKeys  []string
	Fallback bool
	Stops    string
	Probe    ServiceProbe
}

// ServiceProbe is how to see that an address is the service, and works: what
// is asked (Path after the address; Body: a POST of it, else a GET) and what
// a good answer (HTTP 200) contains. Each is what the service's own image
// takes for its health check, or the nearest that changes nothing.
type ServiceProbe struct {
	Path     string
	Body     string
	Contains string
}

// ServiceProbeRedirects is how many redirects such a question follows.
const ServiceProbeRedirects = 5

// ServiceProbeSeconds bounds one such question.
const ServiceProbeSeconds = 10

// probeMolecule is ethane, for a service that draws structures.
const probeMolecule = `{"molfile":"\n  chemOrc\n\n  2  1  0  0  0  0  0  0  0  0999 V2000\n    0.0000    0.0000    0.0000 C   0  0  0  0  0  0  0  0  0  0  0  0\n    1.2990    0.7500    0.0000 C   0  0  0  0  0  0  0  0  0  0  0  0\n  1  2  1  0\nM  END"}`

// ServiceElnLinks has a row for every optional service of payload/compose.yml
// (eln, worker, db and dbupgrade can't be turned off). pdftext is the only
// one with an ELN fallback (measured on the 4.x images): with `:url:` of
// sds_text_service.yml set the ELN never runs Ghostscript and answers 503
// when pdftext is gone; an empty `:url:` makes it use Ghostscript in its own
// container. The converter takes an empty text for an address, so off is no
// value at all.
var ServiceElnLinks = []ServiceElnLink{
	{Service: "spectra", Purpose: "Shows spectra and predicts NMR spectra", File: "config/spectra.yml", Key: "chemspectra.url", OffValue: ConfigNoValue,
		OldKeys: []string{"url", "port"},
		Stops:   "spectra viewing, NMR prediction and raw MS files (msconvert goes with it) stop working",
		Probe:   ServiceProbe{Path: "/ping", Contains: "pong"}},
	{Service: "msconvert", Purpose: "Converts raw mass-spectrometry files for the spectra viewer",
		Stops: "raw MS files can no longer be converted for spectra"},
	{Service: "converter", Purpose: "Converts uploaded files to other formats", File: "config/converter.yml", Key: "url", OffValue: ConfigNoValue,
		NeedsSlash: true,
		Stops:      "file conversion stops working",
		Probe:      ServiceProbe{Path: "/", Contains: `"status"`}},
	{Service: "ketchersvc", Purpose: "Draws structures with the Ketcher editor", File: "config/ketcher_service.yml", Key: "url", OffValue: ConfigNoValue,
		AddressEnd: "render",
		Stops:      "structure rendering with Ketcher stops working (Indigo and OpenBabel draw the images)",
		Probe:      ServiceProbe{Body: probeMolecule, Contains: "<svg"}},
	{Service: "indigo_service", Purpose: "Draws and searches structures with Indigo", File: "config/indigo_service.yml", Key: "indigo_service_url", OffValue: ConfigNoValue,
		NeedsSlash: true,
		Stops:      "structure rendering with Indigo stops working (OpenBabel draws the images)",
		Probe:      ServiceProbe{Path: "/v2/indigo/info", Contains: `"Indigo"`}},
	{Service: "pdftext", Purpose: "Reads the text of safety data sheets (PDF)", File: "config/sds_text_service.yml", Key: "url", OffValue: "", Fallback: true,
		Stops: "nothing stops working: the ELN reads safety data sheets with Ghostscript in its own container instead",
		Probe: ServiceProbe{Path: "/health", Contains: "ok"}},
}

// ServicePurposes is one line on what each service without a row in
// ServiceElnLinks is for (those with one carry their Purpose there).
var ServicePurposes = map[string]string{
	PrimaryService:   "The ELN itself: the web application",
	ServiceWorker:    "Runs the ELN's background jobs: imports, exports and mails",
	ServiceDB:        "The PostgreSQL database with the ELN's data",
	ServiceDBUpgrade: "Upgrades the database files during an ELN upgrade",
}

// EnvFilePurpose is one line on what the instance's .env, the editable file
// that belongs to no service, holds.
const EnvFilePurpose = "Environment settings of the ELN, such as e-mail delivery"

// The ELN's welcome message: the name the config commands and the API know it
// by, its path in the ELN's app folder, what it is, and who gets to see it.
const (
	WelcomeMessageFile    = "welcome-message.md"
	WelcomeMessagePath    = "public/" + WelcomeMessageFile
	WelcomeMessagePurpose = "Text on the ELN's start page, written in Markdown"
	// WelcomeMessageMaxBytes is far more than a start page or a mail holds.
	WelcomeMessageMaxBytes = 64 << 10
	WelcomeMessageNote     = "Anyone who can open the start page sees this text. New users also get it by e-mail."
)

// NoNetworkServices get no network at all in per-link mode
// (`network_mode: none`): dbupgrade upgrades the database files in its own
// volume with a postgres of its own, before db starts.
var NoNetworkServices = []string{ServiceDBUpgrade}

// What `instance users list` shows where there is no number: a user who never
// signed in, space that is not tracked (both columns 0 or empty), and space
// of an ELN whose users table lacks the columns.
const (
	UserNeverSignedIn = "never"
	UserSpaceNotSet   = "not set"
	UserSpaceUnknown  = "n/a"
	UserSpaceNoQuota  = "no limit"
)

// RemoteBackend is a kind of storage that can hold archives instead of the
// instance's folder: what restic's location starts with (Scheme), and what it
// needs to get in, as restic's environment variables and perhaps a key file.
type RemoteBackend struct {
	Scheme  string          `json:"scheme"`
	Title   string          `json:"title"`
	Example string          `json:"example"`
	Vars    []PlaceVariable `json:"variables"`
	// KeyFile says what the key file holds; "" when there is none.
	KeyFile         string `json:"keyFile"`
	KeyFileRequired bool   `json:"keyFileRequired"`
	// Prefixes start the names of the other variables restic reads for it.
	Prefixes []string `json:"prefixes"`
}

// PlaceVariable is one environment variable of a RemoteBackend.
type PlaceVariable struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Secret   bool   `json:"secret"`
	Required bool   `json:"required"`
	// Hint says in a line where to find the value; "" when there is none.
	Hint string `json:"hint,omitempty"`
}

// RemoteBackends are the storages restic reaches with a location,
// environment variables and at most one key file.
var RemoteBackends = []RemoteBackend{
	{Scheme: "s3", Title: "S3 (AWS or your institute's S3 storage)", Example: "s3:https://s3.example.org/my-bucket/my-eln", Prefixes: []string{"AWS_"}, Vars: []PlaceVariable{
		{Name: "AWS_ACCESS_KEY_ID", Label: "Access Key ID", Required: true,
			Hint: "AWS: IAM > Users > Security credentials > Access keys. MinIO: Access Keys in its console. Wasabi: Access Keys in its console. Backblaze B2 (S3 API): the keyID of an application key."},
		{Name: "AWS_SECRET_ACCESS_KEY", Label: "Secret Access Key", Secret: true, Required: true,
			Hint: "Shown once, when the access key is created (AWS, MinIO, Wasabi); for Backblaze B2 the applicationKey, shown once when the key is created."},
		{Name: "AWS_DEFAULT_REGION", Label: "Region (if your storage needs one)"},
	}},
	{Scheme: "sftp", Title: "SFTP (any server you reach with SSH)", Example: "sftp://backup@server.example.org:22//backups/my-eln",
		KeyFile: "The private SSH key that may sign in there, without a passphrase", KeyFileRequired: true, Vars: []PlaceVariable{}, Prefixes: []string{}},
	{Scheme: "rest", Title: "restic REST server", Example: "rest:https://backup.example.org:8000/my-eln/", Prefixes: []string{"RESTIC_REST_"}, Vars: []PlaceVariable{
		{Name: "RESTIC_REST_USERNAME", Label: "User name"},
		{Name: "RESTIC_REST_PASSWORD", Label: "Password", Secret: true},
	}},
	{Scheme: "azure", Title: "Microsoft Azure Blob Storage", Example: "azure:my-container:/my-eln", Prefixes: []string{"AZURE_"}, Vars: []PlaceVariable{
		{Name: "AZURE_ACCOUNT_NAME", Label: "Account name", Required: true},
		{Name: "AZURE_ACCOUNT_KEY", Label: "Account key", Secret: true},
		{Name: "AZURE_ACCOUNT_SAS", Label: "SAS token (instead of the key)", Secret: true},
	}},
	{Scheme: "gs", Title: "Google Cloud Storage", Example: "gs:my-bucket:/my-eln", Prefixes: []string{"GOOGLE_"},
		KeyFile: "The JSON key file of a service account", KeyFileRequired: true, Vars: []PlaceVariable{
			{Name: "GOOGLE_PROJECT_ID", Label: "Project id"},
		}},
	{Scheme: "b2", Title: "Backblaze B2", Example: "b2:my-bucket:my-eln", Prefixes: []string{"B2_"}, Vars: []PlaceVariable{
		{Name: "B2_ACCOUNT_ID", Label: "Key id", Required: true},
		{Name: "B2_ACCOUNT_KEY", Label: "Application key", Secret: true, Required: true},
	}},
	{Scheme: "swift", Title: "OpenStack Swift", Example: "swift:my-container:/my-eln", Prefixes: []string{"OS_", "ST_"}, Vars: []PlaceVariable{
		{Name: "OS_AUTH_URL", Label: "Sign-in address", Required: true},
		{Name: "OS_REGION_NAME", Label: "Region"},
		{Name: "OS_APPLICATION_CREDENTIAL_ID", Label: "Application credential id", Required: true},
		{Name: "OS_APPLICATION_CREDENTIAL_SECRET", Label: "Application credential secret", Secret: true, Required: true},
	}},
}

// CopyScript is what the helper container runs to copy a file or folder into
// or out of an instance's folder (engine/instance-files.go). It is constant: the paths arrive
// as positional parameters ("$1" the destination, "$2" the source), so no file
// name is ever read as shell code. Into a folder that is there, the source
// goes under its own name. The permissions of the copy, and of nothing else
// in the folder, are then opened up, so that the ELN container and the host
// user can both use it.
const CopyScript = `mkdir -p -- "$(dirname -- "$1")" && made=$1 && if [ -d "$1" ]; then made=$1/$(basename -- "$2"); fi && cp -rf -- "$2" "$1" && (find "$made" -type d -exec chmod 777 {} + || true) && (find "$made" -type f -exec chmod 666 {} + || true)`

// Limits of the dashboard's API server. A request body that isn't an upload
// (multipart: files and patches keep their own limits) may be at most
// APIBodyMaxBytes; the sign-in's, which anyone who reaches the port can send,
// at most APIAuthBodyMaxBytes; a file saved through the file explorer at most
// APIFileSaveMaxBytes. The server gives a client APIHeaderTimeout to send its
// request headers; it sets no overall read or write timeout, as downloads,
// streams and uploads may run long.
const (
	APIBodyMaxBytes     = 1 << 20
	APIAuthBodyMaxBytes = 4 << 10
	APIFileSaveMaxBytes = 32 << 20
	// The IdP's metadata comes as text in JSON, where quotes and line ends
	// take two bytes; the text itself is at most IdpMetadataMaxBytes.
	APIIdpBodyMaxBytes = 2*IdpMetadataMaxBytes + 4<<10
	APIHeaderTimeout   = 10 * time.Second
)

// Who contacts an internet address.
const (
	AddressWhoELN     = "eln"     // the ELN's containers (eln, worker)
	AddressWhoSpectra = "spectra" // the spectra service
	AddressWhoBrowser = "browser" // a user's browser, from the ELN's pages
	AddressWhoChemOrc = "chemorc" // chemOrc on this machine
	AddressWhoDocker  = "docker"  // Docker on this machine
)

// TelemetryAddressWhen says when the telemetry receiver is contacted.
const TelemetryAddressWhen = "only when sending usage numbers is switched on"

// OutgoingAddress is one internet address that the ELN, its services, the
// users' browsers or chemOrc contact. Port is 0 for 443. When is "" if the
// address is contacted all the time, else the one case in which it is.
type OutgoingAddress struct {
	Host    string `json:"host"`
	Port    int    `json:"port,omitempty"`
	Who     string `json:"who"`
	For     string `json:"for"`
	Without string `json:"without"`
	When    string `json:"when,omitempty"`
}

// OutgoingAddressWhoOrder is the order in which the table is shown.
var OutgoingAddressWhoOrder = []string{AddressWhoELN, AddressWhoSpectra, AddressWhoBrowser, AddressWhoChemOrc, AddressWhoDocker}

// OutgoingAddresses is every internet address that chemOrc's installations
// contact, besides what an administrator sets up (a mail server, an archive,
// an identity provider, data collectors) and the telemetry receiver, which
// core adds when one is set. A test keeps the hosts of chemOrc's own
// addresses equal to the constants they come from (GitHubAPIURL,
// PatchFeedRawURL, RepositoryGH) and those of the browsers to the
// content security policy.
var OutgoingAddresses = []OutgoingAddress{
	{Host: "pubchem.ncbi.nlm.nih.gov", Who: AddressWhoELN, For: "names, CAS numbers and safety data of molecules", Without: "no look-up of molecules in PubChem"},
	{Host: "commonchemistry.cas.org", Who: AddressWhoELN, For: "CAS look-up", Without: "no CAS look-up", When: "only with a CAS API key"},
	{Host: "dx.doi.org", Who: AddressWhoELN, For: "literature by DOI", Without: "no literature by DOI"},
	{Host: "doi.org", Who: AddressWhoELN, For: "literature by DOI", Without: "no literature by DOI"},
	{Host: "rest.uniprot.org", Who: AddressWhoELN, For: "proteins of sequence-based samples", Without: "no protein data for sequence-based samples"},
	{Host: "www.chemotion-repository.net", Who: AddressWhoELN, For: "publishing to the Chemotion repository", Without: "no publishing to the Chemotion repository"},
	{Host: "www.sigmaaldrich.com", Who: AddressWhoELN, For: "download of safety data sheets", Without: "no download of safety data sheets from this maker"},
	{Host: "www.fishersci.com", Who: AddressWhoELN, For: "download of safety data sheets", Without: "no download of safety data sheets from this maker"},
	{Host: "documents.thermofisher.com", Who: AddressWhoELN, For: "download of safety data sheets", Without: "no download of safety data sheets from this maker"},
	{Host: "orcid.org", Who: AddressWhoELN, For: "sign-in with ORCID", Without: "no sign-in with ORCID", When: "only with ORCID sign-in (off by default)"},
	{Host: "pub.orcid.org", Who: AddressWhoELN, For: "sign-in with ORCID", Without: "no sign-in with ORCID", When: "only with ORCID sign-in (off by default)"},
	{Host: "nmrshiftdb.nmr.uni-koeln.de", Who: AddressWhoSpectra, For: "NMR prediction", Without: "no NMR prediction"},
	{Host: "service.tib.eu", Who: AddressWhoBrowser, For: "ontology search in device descriptions", Without: "no ontology search in device descriptions"},
	{Host: "data.cheminfo.org", Who: AddressWhoBrowser, For: "databases in NMRium", Without: "no databases in NMRium"},
	{Host: "nmr-prediction.service.zakodium.com", Who: AddressWhoBrowser, For: "NMR prediction in NMRium", Without: "no NMR prediction in NMRium"},
	{Host: "api.github.com", Who: AddressWhoChemOrc, For: "the check for a new chemOrc", Without: "no notice of a new chemOrc"},
	{Host: "github.com", Who: AddressWhoChemOrc, For: "download of a new chemOrc", Without: "no download of a new chemOrc"},
	{Host: "release-assets.githubusercontent.com", Who: AddressWhoChemOrc, For: "download of a new chemOrc", Without: "no download of a new chemOrc"},
	{Host: "raw.githubusercontent.com", Who: AddressWhoChemOrc, For: "patches for the ELN and compose files", Without: "no patches and no new compose files"},
	{Host: "registry-1.docker.io", Who: AddressWhoDocker, For: "images of the ELN and its services", Without: "no images; only parcels work"},
	{Host: "auth.docker.io", Who: AddressWhoDocker, For: "sign-in to the image registry", Without: "no images; only parcels work"},
	{Host: "production.cloudfront.docker.com", Who: AddressWhoDocker, For: "download of image layers (Docker uses one of these two, or both)", Without: "no images; only parcels work"},
	{Host: "production.cloudflare.docker.com", Who: AddressWhoDocker, For: "download of image layers (Docker uses one of these two, or both)", Without: "no images; only parcels work"},
	{Host: "acme-v02.api.letsencrypt.org", Who: AddressWhoChemOrc, For: "certificates from Let's Encrypt", Without: "no certificate from Let's Encrypt", When: "only with Let's Encrypt certificates"},
	{Host: "deb.debian.org", Who: AddressWhoChemOrc, For: "building the Apache and Shibboleth proxy image", Without: "no Apache proxy with Shibboleth", When: "only when that proxy image is built"},
}

// The outcome of testing one outgoing address.
const (
	AddressReachable   = "reachable"   // any HTTP answer, also 401, 403 or 404, or an encrypted connection without one
	AddressBlocked     = "blocked"     // no answer: name not found, timed out, refused
	AddressCertificate = "certificate" // answered, but with a certificate that is not the host's own
	AddressBrowser     = "browser"     // not tested: only a user's browser can say
	AddressNotTested   = "not tested"  // not tried, for the reason given
)

// Limits of the test of outgoing addresses.
const (
	AddressTestSeconds = 10 // each address, from a container or from here
	// AddressTestScript is run once in a container, with the hosts as
	// positional arguments (never put into the script), and prints a line
	// "host curl-exit-code http-status connected" per host. curl's exit codes
	// mean: 6 name not found, 7 refused, 28 timed out, 60 certificate not
	// trusted. connected is above 0 if the encrypted connection was made: some
	// servers take it and then leave a plain request without an answer. With
	// no curl it uses python3 and reports the same codes; with neither it
	// prints NOTOOL.
	AddressTestScript = `if command -v curl >/dev/null 2>&1; then
  for h in "$@"; do
    ( c=$(curl -sS -o /dev/null -m 10 -w '%{http_code} %{time_appconnect}' "https://$h/" 2>/dev/null); printf '%s %s %s\n' "$h" "$?" "$c" ) &
  done
  wait
elif command -v python3 >/dev/null 2>&1; then
  python3 -c '
import sys, socket, ssl, threading, urllib.request, urllib.error
def probe(h):
    rc, code, up = 0, 0, 1
    try:
        urllib.request.urlopen("https://" + h + "/", timeout=10)
        code = 200
    except urllib.error.HTTPError as e:
        code = e.code
    except Exception as e:
        r = getattr(e, "reason", e)
        up = 0 if isinstance(e, urllib.error.URLError) else 1
        if isinstance(r, ssl.SSLCertVerificationError): rc = 60
        elif isinstance(r, socket.gaierror): rc = 6
        elif isinstance(r, (socket.timeout, TimeoutError)): rc = 28
        elif isinstance(r, ConnectionRefusedError): rc = 7
        else: rc = 1
    sys.stdout.write("%s %d %d %d\n" % (h, rc, code, up))
    sys.stdout.flush()
ts = [threading.Thread(target=probe, args=(h,)) for h in sys.argv[1:]]
[t.start() for t in ts]
[t.join() for t in ts]
' "$@"
else
  echo NOTOOL
fi`
)

// The OpenID Connect sign-in of an ELN (engine/signin/oidc-setup.go).
const (
	ELNOIDCKey            = "openid_connect"                        // the ELN's name for the sign-in service, in its setting userProvider
	ELNOIDCStartPath      = "/users/auth/openid_connect"            // where the ELN's button leads to
	ELNOIDCCallbackPath   = "/users/auth/openid_connect/callback"   // where the provider sends the user back to
	OIDCDiscoveryPath     = "/.well-known/openid-configuration"     // added to the issuer: the provider describes itself there
	OIDCDiscoveryMaxBytes = 256 << 10                               // no provider's description is larger
	OIDCDefaultLabel      = "OpenID Connect"                        // name on the button when none is given
	OIDCLabelMaxLength    = 60                                      // longest name on the button
	OIDCClientIDMaxLength = 256                                     // longest client ID
	OIDCSecretMaxLength   = 2048                                    // longest client secret
	OIDCIssuerExample     = "https://login.example.org/realms/main" // shown as an example of an issuer
	OIDCScopes            = "openid email profile"                  // what the ELN asks the provider for; it cannot be changed
)

// WorkspaceFileMaxBytes is the largest file the dashboard's file view shows
// and edits; a larger one is downloaded.
const WorkspaceFileMaxBytes = 8 << 20

// ActiveUserMonths: an active user signed in within this many months.
const ActiveUserMonths = 6

// OverviewAtOnce is how many instances the overview of all looks at at a time.
const OverviewAtOnce = 4

// GivenFileMaxBytes is the largest credentials or key file chemOrc reads from
// a path the user gives.
const GivenFileMaxBytes = 1 << 20

// WorkspaceLogReadOnly is why the explorers do not save a log.
const WorkspaceLogReadOnly = "a log is read-only here: chemOrc appends to it and it records what happened"

// CopyInMaxBytes is the most a file uploaded into an instance (the
// dashboard's copy in) may hold, a form's own fields included.
const CopyInMaxBytes = 4 << 30

// StartUnhealthyRetries is how many times `instance on` runs compose up
// again after it failed on an unhealthy ELN that then got healthy; a
// failure on another unhealthy service is never retried.
const StartUnhealthyRetries = 3

// TimeoutExitCode is the exit status of `timeout` when the command it ran
// was over its time; SIGTERMExitCode that of a program ended by SIGTERM
// without handling it (128 + 15).
const (
	TimeoutExitCode = 124
	SIGTERMExitCode = 143
)

// AllInstancesUpkeep offers one schedule, and the prune, for every instance
// at once: `--all-instances` of `instance backup schedule` and `prune`, and
// their API routes. It is off: both act on, and delete from, every instance,
// so they are set for each one. What is scheduled already can still be read
// and turned off. A variable only for the tests of what it keeps back.
var AllInstancesUpkeep = false
