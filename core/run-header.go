package core

import (
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"

	"github.com/rs/zerolog"
)

// The versions of Docker Engine and Docker Compose this run found, kept by
// ConfirmVirtualizer and ConfirmCompose for the run header: "" until they
// ran (no extra docker call is made for the header).
var (
	foundEngineVersion  string
	foundComposeVersion string
)

var runHeaderOnce sync.Once

// BuildCommit is the commit chemOrc was built from (vcs.revision, with
// "-dirty" when the tree had changes), or "" when the build has none.
func BuildCommit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	var revision, modified string
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			modified = setting.Value
		}
	}
	if revision != "" && modified == "true" {
		revision += "-dirty"
	}
	return revision
}

// absWorkDir is the work folder as an absolute path, as given when that fails.
func absWorkDir() string {
	if abs, err := filepath.Abs(WorkDir); err == nil {
		return abs
	}
	return WorkDir
}

// LogRunHeader writes, once per run, the line that makes a log excerpt
// describe itself: chemOrc's version and commit, OS and architecture, the
// Docker Engine and Compose versions found, the work folder, installation id,
// configuration version, the run's modes and the command line (SecretFlags
// and secret-looking values redacted). The CLI calls it once the virtualizer
// is confirmed, and again before a failed run's last line (a no-op when it
// was written).
func LogRunHeader() {
	runHeaderOnce.Do(func() {
		event := ZLog.Info().Str("version", VersionCLI).Str("commit", BuildCommit()).
			Str("os", runtime.GOOS).Str("arch", runtime.GOARCH).
			Str("docker_engine", foundEngineVersion).Str("docker_compose", foundComposeVersion).
			Str("work_dir", absWorkDir()).Str("installation_id", InstallationID()).
			Str("config_version", Conf.GetString("version")).
			Bool("airgap", Airgapped()).Bool("quiet", QuietRun()).Bool("dry_run", DryRun()).
			Bool("accessible", AccessibleRun()).Bool("debug", zerolog.GlobalLevel() <= zerolog.DebugLevel).
			Str("command", redactedCommandLine(os.Args))
		if logFolderMade {
			event = event.Str("log_folder_created", WorkPath(LogFolder))
		}
		event.Msgf("%s %s started", NameCLI, VersionCLI)
	})
}
