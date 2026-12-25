/*
Copyright © 2022 Peter Krauß, Shashank S. Harivyasi
All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

1. Redistributions of source code must retain the above copyright notice,
   this list of conditions and the following disclaimer.

2. Redistributions in binary form must reproduce the above copyright notice,
   this list of conditions and the following disclaimer in the documentation
   and/or other materials provided with the distribution.

3. Neither the name of the copyright holder nor the names of its contributors
   may be used to endorse or promote products derived from this software
   without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE
ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE
LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR
CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF
SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS
INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN
CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE)
ARISING IN ANY WAY OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE
POSSIBILITY OF SUCH DAMAGE.
*/

package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	spinner "charm.land/huh/v2/spinner"
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/alerts"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/patch"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/charmbracelet/x/term"
	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
)

var (
	toSprintf = fmt.Sprintf
	toError   = fmt.Errorf
)

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:         "", // set in init(), once CommandForCLI is known
	Annotations: traits(readOnly),
	Short:       "CLI for Chemotion ELN",
	Long:        "Chemotion ELN is an Electronic Lab Notebook solution.\nDeveloped for researchers, the software aims to work for you.\nSee, " + core.WebsiteProject + ".",
	Version:     core.VersionCLI,
	Args:        cobra.NoArgs,
	// The following lines are the action associated with a bare application run i.e. without any arguments.
	// With cobra.EnableTraverseRunHooks this fires for every command (root -> leaf); the menuDepth guard
	// keeps its expensive/user-visible work to once per top-level invocation (menu re-dispatch re-enters
	// root.Execute, and must not re-run the welcome / version check / virtualizer confirmation).
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		if core.CompletionRun() {
			return nil
		}
		if isStartupFree(cmd) {
			return nil // reads only its own files: see startupFree
		}
		lastCommand = cmd
		// Before the menuDepth guard: a command picked from a menu runs through a
		// nested Execute and must be checked too (the lock is taken once per
		// process and released when the top-level Execute returns).
		if err := lockConfigFor(cmd); err != nil {
			return err
		}
		// Under the locks: commit hand edits before an action (no-op
		// while the history of chemOrc's files is off).
		historyBeforeCommand(cmd)
		if menuDepth > 0 {
			return elnGuardFor(cmd)
		}
		if clientOnlyCommands[commandPath(cmd)] {
			// Runs on a machine that may hold no installation at all: no
			// Docker check, no identity key, no telemetry or image questions.
			core.LogRunHeader()
			core.ZLog.Debug().Msgf("`%s` is a client of another machine's installation: skipping the installation start-up", commandPath(cmd))
			core.ZBoth.Info().Msgf("Welcome to %s!", core.NameCLI)
			return nil
		}
		// Docker and Compose first: what a pending migration writes needs them
		// (Compose's !override and !reset tags).
		if err := core.ConfirmVirtualizer(core.MinimumVirtualizer); err != nil {
			return err
		}
		if err := core.ConfirmCompose(core.MinimumCompose); err != nil {
			return err
		}
		core.LogRunHeader() // once per run: version, Docker, modes, the command line
		// InitConf (OnInitialize) flags but does not run config migrations; confirm
		// and perform any pending one here before the command proceeds.
		migrated := false
		if core.PendingMigration != "" {
			if err := handlePendingMigration(); err != nil {
				return err
			}
			migrated = true
		}
		if zerolog.SetGlobalLevel(zerolog.InfoLevel); core.Conf.GetBool(core.JoinKey(core.StateWord, "debug")) {
			zerolog.SetGlobalLevel(zerolog.TraceLevel) // --debug: debug and trace lines too
			core.ZBoth.Debug().Msgf("Backing up current configuration to disk as chem_orc.debug.yml if possible")
			debugCopy := core.WorkPath("chem_orc.debug.yml")
			// The copy holds the settings, so it is private before it is written.
			if os.WriteFile(debugCopy, nil, core.PrivateFileMode) == nil && core.RestrictToOwner(debugCopy) == nil {
				_ = core.Conf.WriteConfigAs(debugCopy)
			}
			core.LogWhere()
		}
		core.ZBoth.Info().Msgf("Welcome to %s!", core.NameCLI)
		announceCronFailures()
		announceStaleBackups()
		if err := announceKnownBadImages(cmd); err != nil {
			return err
		}
		installationAtStart(cmd)
		// What this installation references before the command runs goes
		// into the image record; Execute records again after it.
		engine.RecordImageReferences()
		if err := offerImageOneOff(cmd); err != nil {
			return err
		}
		if core.CurrentInstance != "" {
			if err := core.InstanceValidate(core.CurrentInstance); err == nil {
				core.ZBoth.Info().Msgf("The instance you are currently managing is %s.", core.Paint(core.CurrentInstance, core.TextGreen))
			} else {
				return err
			}
		}
		if engine.AutoCheckUpdate() {
			core.ZBoth.Info().Msg(core.Paint(toSprintf("There is a new version of %s available.", core.NameCLI), core.TextYellow, core.TextBold))
		}
		announceCriticalPatches()
		announceCertificates()
		if toUpgrade := engine.UpgradeRequired(); len(toUpgrade) > 0 {
			core.ZBoth.Info().Msg(core.Paint(toSprintf("The following instance(s) can be upgraded: %s.", strings.Join(toUpgrade, ", ")), core.TextRed, core.TextBold))
		}
		if !migrated { // the migration has just named them
			warnBelowMinimumELN()
		}
		if err := telemetryAtStart(cmd); err != nil {
			return err
		}
		return elnGuardFor(cmd)
	},
	RunE: func(cmd *cobra.Command, _ []string) error {
		if startsInDashboard(cmd) {
			return startDashboard(cmd.Root())
		}
		var items []menuItem
		if core.CurrentInstance == "" {
			takeoverHint()
			if menuDepth == 0 {
				if err := offerOnboarding(cmd); err != nil {
					return err
				}
			}
		}
		if core.CurrentInstance == "" {
			items = append(items, menuItem{"install - " + core.NameProject, []string{"instance", "new", "fresh"}})
		} else {
			switch core.InstanceStatus(core.CurrentInstance) {
			case core.StatusUp:
				items = append(items, menuItem{"off", []string{"off"}}, menuItem{"restart", []string{"restart"}})
			case core.StatusExited, core.StatusCreated:
				items = append(items, menuItem{"on", []string{"on"}})
			default:
				items = append(items, menuItem{"on", []string{"on"}}, menuItem{"off", []string{"off"}}, menuItem{"restart", []string{"restart"}})
			}
			if len(core.AllInstances()) > 1 {
				items = append(items, menuItem{"switch", []string{"switch"}})
			}
			items = append(items, menuItem{"instance - " + core.CurrentInstance, []string{"instance"}})
		}
		items = append(items, menuItem{"system - the whole installation", []string{"system"}}, menuItem{"gui - the dashboard", []string{"gui"}})
		return runMenu(cmd, items, "")
	},
}

// Execute is called by main.main(). It runs the root command and returns any
// error; main owns the single os.Exit. Errors are logged once here (cobra is
// silenced via SilenceErrors/SilenceUsage) rather than printed by cobra. A engine
// logFatal (which panics rather than calling os.Exit) is recovered here into a
// returned error; any other panic is re-raised as a genuine bug.
func Execute() (err error) {
	if core.CompletionRun() {
		return answerCompletion()
	}
	menuDepth = 0 // fresh top-level invocation: ensure the root pre-run guard is open
	lastCommand = nil
	started := time.Now()
	defer core.ReleaseConfigLock()
	defer core.ReleaseOpsLock()
	// Record the last command's changes while the locks are still held,
	// after the recover below has turned a fatal into err.
	defer func() { historyAfterCommand(err) }()
	// after the command, also a failed one: a copy of a changed credentials file
	defer noticeCredentialsChanged()
	// A background telemetry send (Windows) gets a short while to end.
	defer engine.WaitTelemetryBackground(core.TelemetryExitWait)
	// A scheduled job's summary, after the recover below has set err.
	defer func() { cronJobEnded(lastCommand, err, started) }()
	// The images the command left referenced, into the image record
	// (after the recover below; nothing before a pre-run ran).
	defer func() {
		if lastCommand != nil {
			engine.RecordImageReferences()
		}
	}()
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok && errors.Is(e, errUserExit) {
				// user chose exit in a prompt without an error return; clean exit
				err = nil
				core.ZLog.Debug().Msgf("%s exited gracefully at user's request", core.NameCLI)
				return
			}
			if e, ok := r.(error); ok && errors.Is(e, errUserCancelled) {
				err = errUserCancelled
				announceCancelled()
				return
			}
			if fatal := core.FatalToError(r); fatal != nil {
				if errors.Is(fatal, core.ErrPullCancelled) {
					err = errUserCancelled
					announceCancelled()
					return
				}
				err = core.WithoutSecretArgs(fatal, os.Args[1:])
				logCommandFailure(lastCommand, err)
				return
			}
			panic(r) // not a controlled engine fatal — a real bug
		}
	}()
	var cmd *cobra.Command
	cmd, err = rootCmd.ExecuteC()
	err = core.WithoutSecretArgs(err, os.Args[1:])
	if cmd != nil {
		lastCommand = cmd
	}
	if err != nil {
		if errors.Is(err, errUserExit) || errors.Is(err, errMenuBack) {
			core.ZLog.Debug().Msgf("%s exited gracefully at user's request", core.NameCLI)
			return nil
		}
		if errors.Is(err, errUserCancelled) || errors.Is(err, core.ErrPullCancelled) {
			announceCancelled()
			return errUserCancelled
		}
		logCommandFailure(cmd, err)
	} else {
		core.LogRunHeader() // help, --version: no pre-run
		core.ZLog.Debug().Msgf("%s exited gracefully", core.NameCLI)
	}
	return err
}

// ExitCode is what the process ends with after Execute returned err: 0
// without one, ExitCodeCancelled when the user cancelled, the code of the
// signal when one interrupted the operation, else 1.
func ExitCode(err error) int {
	var interrupted *core.InterruptedError
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUserCancelled):
		return core.ExitCodeCancelled
	case errors.As(err, &interrupted):
		return interrupted.ExitCode()
	}
	return 1
}

// announceCancelled is the whole report of a cancelled prompt or download: one info line
// (the console, and the log unless quiet), no op reference.
func announceCancelled() {
	core.ZBoth.Info().Msg("Cancelled.")
}

// lastCommand is the command running, for the final error line when a
// fatal is recovered (cobra returns no command then); nil before the first
// pre-run.
var lastCommand *cobra.Command

// aboutUsers: cmd is one of `instance users`.
func aboutUsers(cmd *cobra.Command) bool {
	return cmd != nil && cmd.Parent() != nil && cmd.Parent().Name() == core.UsersCommand
}

// takesPersonalData: cmd has a flag that names a person, so an error of it
// may repeat an e-mail address.
func takesPersonalData(cmd *cobra.Command) bool {
	return aboutUsers(cmd) || slices.ContainsFunc(append([]string{core.RegisterEmailFlag}, core.PersonalFlags...), func(f string) bool { return cmd.Flags().Lookup(f) != nil })
}

// logCommandFailure writes the final line of a failed run: the command, the
// reference a user quotes ("<run>/<op>", see core.ReferenceFor) and
// where the details are, with the error after it. Nothing on the console in
// a quiet run (ZBoth is the file only then).
func logCommandFailure(cmd *cobra.Command, err error) {
	if cmd == nil {
		cmd = rootCmd
		if found, _, errFind := rootCmd.Find(os.Args[1:]); errFind == nil && found != nil {
			cmd = found
		}
	}
	core.LogRunHeader() // a no-op when the pre-run wrote it
	ref := core.ReferenceFor(err)
	if logged := engine.WithoutEmails(err); takesPersonalData(cmd) && logged.Error() != err.Error() {
		core.ZLog.Error().Err(logged).Str("ref", ref).Msgf("`%s` failed (reference %s)", cmd.CommandPath(), ref)
		core.ConsoleError(err, "`%s` failed (reference %s); details in %s", cmd.CommandPath(), ref, core.LogDisplayName)
		return
	}
	core.ZBoth.Error().Err(err).Str("ref", ref).Msgf("`%s` failed (reference %s); details in %s", cmd.CommandPath(), ref, core.LogDisplayName)
}

// cronJobEnded writes the one summary line of a scheduled job (a run with
// InvokedByEnv=cron): which job, for which instance, its result, how long it
// took and its reference. A failure is remembered until the next
// interactive run or dashboard visit says it (core.RecordCronFailure), and
// told by the alerts, if any are set up (engine/alerts); a success forgets
// an earlier failure of the same job. Other runs: nothing.
func cronJobEnded(cmd *cobra.Command, err error, started time.Time) {
	if os.Getenv(core.InvokedByEnv) != core.IfaceCron {
		return
	}
	if errors.Is(err, errUserExit) {
		err = nil
	}
	if cmd == nil {
		cmd = rootCmd
		if found, _, errFind := rootCmd.Find(os.Args[1:]); errFind == nil && found != nil {
			cmd = found
		}
	}
	job := strings.TrimSpace(strings.TrimPrefix(cmd.CommandPath(), rootCmd.Name()))
	instance := core.CurrentInstance
	if flag := cmd.Flags().Lookup(core.AllInstancesFlag); flag != nil && flag.Changed && flag.Value.String() == "true" {
		instance = core.AllInstancesLabel
	} else if flag := cmd.Flags().Lookup("name"); flag != nil && flag.Changed {
		instance = flag.Value.String()
	} else if job == "system telemetry send" || job == "system maintain check-installation" {
		instance = "" // the installation's own jobs
	}
	ref := core.ReferenceFor(err)
	event := core.ZLog.Info().Str("job", job).Str("instance", instance).Int64("duration_ms", time.Since(started).Milliseconds()).Str("ref", ref)
	if err != nil {
		event.Str("result", "failed").Err(err).Msgf("Scheduled job failed: %s", job)
		failure, errRecord := core.RecordedCronFailure(job, instance, ref, err)
		if errRecord != nil {
			core.ZLog.Warn().Err(errRecord).Msgf("Could not remember the failure in %s", core.CronFailuresFilename)
		}
		alerts.JobFailed(failure)
		return
	}
	event.Str("result", "done").Msgf("Scheduled job done: %s", job)
	remembered, errRead := core.CronFailures()
	if errRead != nil {
		core.ZLog.Debug().Err(errRead).Msgf("Could not read %s", core.CronFailuresFilename)
	}
	if errClear := core.ClearCronFailure(job, instance); errClear != nil {
		core.ZLog.Warn().Err(errClear).Msgf("Could not update %s", core.CronFailuresFilename)
	}
	alerts.JobWorks(remembered, job, instance)
}

// announceCronFailures tells, once, about the scheduled jobs that failed
// since the last interactive run, and forgets them. Not in a quiet run
// (nothing is printed; they wait for the next interactive one), nor in a
// scheduled job itself.
func announceCronFailures() {
	if core.QuietRun() || os.Getenv(core.InvokedByEnv) == core.IfaceCron {
		return
	}
	failures, err := core.TakeCronFailures()
	if err != nil {
		core.ZLog.Debug().Err(err).Msgf("Could not read %s", core.CronFailuresFilename)
		return
	}
	for _, failure := range failures {
		core.ZBoth.Warn().Str("job", failure.Job).Str("instance", failure.Instance).Str("ref", failure.Ref).Msg(core.CronFailureMessage(failure))
	}
}

// announceCriticalPatches prints one red line per critical feed patch an
// instance lacks, on every interactive run, as for overdue backups. Quiet
// runs and scheduled jobs say nothing here (the daily job logs them).
// Patches of lower severity show only in `instance check status`, `patch
// available` and the dashboard.
func announceCriticalPatches() {
	if core.QuietRun() || os.Getenv(core.InvokedByEnv) == core.IfaceCron {
		return
	}
	for _, c := range patch.CriticalPatches() {
		core.ZBoth.Warn().Str("check", "patch feed").Str("instance", c.Instance).Str("patch", c.ID).Msg(core.Paint(c.Message, core.TextRed, core.TextBold))
	}
}

// announceCertificates prints what is wrong with the proxy's certificates
// (proxy.CertificateWarnings), an expired one as an error, on every
// interactive run. The daily job logs the same.
func announceCertificates() {
	if core.QuietRun() || os.Getenv(core.InvokedByEnv) == core.IfaceCron {
		return
	}
	for _, w := range proxy.CertificateWarnings(time.Now()) {
		event := core.ZBoth.Warn()
		if w.Expired {
			event = core.ZBoth.Error()
		}
		event.Str("check", "certificates").Msg(w.Message)
	}
}

// announceStaleBackups says, in one line, which instances have backups
// older than their schedule promises (twice its interval), or older than
// core.BackupStaleDays without a schedule (backup.StaleBackupsWarning). It
// sits beside announceCronFailures: a failed job says so there; a job that
// never runs shows only here. As there: not in a quiet run, nor in a
// scheduled job itself.
func announceStaleBackups() {
	if core.QuietRun() || os.Getenv(core.InvokedByEnv) == core.IfaceCron {
		return
	}
	if warning := backup.StaleBackupsWarning(time.Now()); warning != "" {
		core.ZBoth.Warn().Str("check", "backup freshness").Msg(warning)
	}
}

// announceKnownBadImages tells, once, about the services a newer service
// matrix moved off a known-bad image (engine.ApplyKnownBadImages, which has
// already written the replacement into compose.orc.yml), and offers to
// restart each running instance so that it uses the replacement. Quiet
// mode, cron and a dry run say nothing and change nothing: the next start
// applies it. The dashboard's own commands leave it to the dashboard, which
// shows a notice.
func announceKnownBadImages(cmd *cobra.Command) error {
	if core.QuietRun() || core.DryRun() || os.Getenv(core.InvokedByEnv) == core.IfaceCron || core.PendingMigration != "" || cmd != nil && isSelfLocking(cmd) {
		return nil
	}
	release, ok := lockForOffer(cmd, "known-bad images")
	if !ok {
		return nil
	}
	defer release()
	for _, applied := range applyKnownBadImages() {
		for _, c := range applied.Changes {
			core.ZBoth.Warn().Str("instance", applied.Instance).Str("service", c.Service).Str("image", c.Image).Str("known_bad", c.Current).
				Msgf("%s of %s: %s is known to be bad with this ELN release (%s); %s now uses %s instead.", c.Service, applied.Instance, c.Current, c.Reason, core.NameCLI, c.Image)
		}
		status := core.InstanceStatus(applied.Instance)
		if core.ElementInSlice(status, &[]string{core.StatusExited, core.StatusCreated}) != -1 {
			core.ZBoth.Info().Msgf("%s is not running: it uses the replacement from its next start.", applied.Instance)
			continue
		}
		restart, err := prompter.Confirm("Restart "+applied.Instance+" now to use the replacement?", true)
		if err != nil {
			return err
		}
		if !restart {
			core.ZBoth.Info().Msgf("%s uses the replacement after `%s restart -i %s`.", applied.Instance, core.CommandForCLI, applied.Instance)
			continue
		}
		if err := restartInstance(applied.Instance); err != nil {
			return err
		}
	}
	return nil
}

// commandForCLI is how chemOrc names itself in the commands it suggests:
// as it was started (arg0). On Windows that is often the full path, with
// spaces that break a pasted command; there it is `.\chemOrc.exe` when the
// program is in the current folder (which runs in PowerShell and in cmd),
// and otherwise a path with spaces is quoted for PowerShell.
func commandForCLI(goos, arg0, wd string) string {
	if goos != "windows" {
		return arg0
	}
	dir, base := filepathWindowsSplit(arg0)
	if dir == "" || (wd != "" && strings.EqualFold(strings.TrimRight(dir, `\/`), strings.TrimRight(wd, `\/`))) {
		return `.\` + base
	}
	if strings.ContainsAny(arg0, " \t") {
		return `& "` + arg0 + `"`
	}
	return arg0
}

// filepathWindowsSplit splits a Windows path into folder and name, whatever
// the platform this runs on (so that it can be tested anywhere).
func filepathWindowsSplit(p string) (dir, base string) {
	i := strings.LastIndexAny(p, `\/`)
	if i < 0 {
		return "", p
	}
	return p[:i], p[i+1:]
}

// applyKnownBadImages is engine.ApplyKnownBadImages; tests replace it.
var applyKnownBadImages = engine.ApplyKnownBadImages

func init() {
	// Initialize engine global state
	wd, _ := os.Getwd()
	core.TakeScheduledRunArg()
	core.CommandForCLI = commandForCLI(runtime.GOOS, os.Args[0], wd)
	// rootCmd is built before init() runs, so its Use cannot read CommandForCLI.
	// cobra takes the command's name from Use's first word.
	rootCmd.Use = core.CommandForCLI
	if strings.ContainsAny(rootCmd.Use, " \t") {
		rootCmd.Use = filepath.Base(os.Args[0])
	}
	core.ColoredExit = core.Paint("exit", core.TextRed)

	// Set up the output callbacks engine uses (progress + notifications). Engine does
	// not prompt for input — all interaction lives in the CLI (prompter).
	core.StartSpinner = runWithSpinner
	core.NotifyUI = func(level string, message string) {
		if core.QuietRun() {
			return
		}
		if level == "debug" && !core.Conf.GetBool(core.JoinKey(core.StateWord, "debug")) {
			return
		}
		console := core.NewConsoleWriter(os.Stdout)
		logger := zerolog.New(console).With().Timestamp().Logger()
		switch level {
		case "debug":
			logger.Debug().Msg(message)
		case "info":
			logger.Info().Msg(message)
		case "warn":
			logger.Warn().Msg(message)
		case "error", "fatal":
			// Never zerolog's .Fatal(): it would os.Exit here, before
			// logFatal's panic reaches Execute's recover and deferred cleanups.
			logger.Error().Msg(message)
		}
		// trace (GUI polling, spinner chatter) is never shown on the console
	}

	// Run persistent pre-run hooks for every command in the chain (root -> leaf),
	// not just the closest one. This lets root's setup run for the instance/manage
	// subtrees without each parent manually chaining, and keeps it firing after the
	// menu re-dispatches through cobra. The menuDepth guard prevents re-running it.
	cobra.EnableTraverseRunHooks = true
	// We log errors ourselves in Execute(); don't let cobra print errors or usage on RunE failures.
	rootCmd.SilenceErrors = true
	rootCmd.SilenceUsage = true

	core.InitLog()                          // initialize logging
	initFlags()                             // initialize flags
	cobra.OnInitialize(initConf, bindFlags) // initialize configuration // bind the flag
	rootCmd.SetVersionTemplate(toSprintf("%s version %s\n", core.NameCLI, core.VersionCLI))
}

// stdioIsTerminal reports whether stdin and stdout are both terminals; a
// variable so tests can simulate either case.
var stdioIsTerminal = func() bool {
	return term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd())
}

// stdinIsTerminal reports whether stdin is a terminal, so that a question
// can be answered; a variable so tests can simulate either case.
var stdinIsTerminal = func() bool { return term.IsTerminal(os.Stdin.Fd()) }

// runWithSpinner runs action with a progress spinner when there is a terminal
// to draw it on, and directly otherwise. Without a terminal (cron, scripts,
// a dashboard started under nohup or systemd) the spinner fails at once with
// "could not open TTY" and never runs the action — `chemOrc -q on` then
// reported a ping timeout although the instance had come up.
func runWithSpinner(title string, action func(context.Context) error, ctx context.Context) error {
	if !stdioIsTerminal() {
		core.ZLog.Trace().Msg(strings.TrimSpace(title)) // progress: trace, the action's own lines say what happened
		return action(ctx)
	}
	return newSpinner(title).ActionWithErr(action).Context(ctx).Run()
}

// newSpinner builds the progress spinner, static (accessible mode) when this
// run is accessible.
func newSpinner(title string) *spinner.Spinner {
	return spinner.New().Title(title).Type(spinner.Points).WithAccessible(core.AccessibleRun())
}

// startDashboard opens the dashboard the way `gui` does. It is a variable so
// tests need not start the server.
var startDashboard = func(root *cobra.Command) error {
	return dispatch(root, []string{guiRootCmd.Name()})
}

// startsInDashboard decides what a start without a command opens: the
// dashboard (true) or the text menu. Only an interactive top-level start
// chooses; quiet mode, a dry run, and a run without a terminal keep the text
// menu's behaviour. --cli stores the text menu; otherwise the stored choice
// holds, and the very first plain start stores the dashboard where a display
// exists and the text menu where none does.
func startsInDashboard(cmd *cobra.Command) bool {
	if menuDepth > 0 || quietMode() || core.DryRun() || !stdioIsTerminal() {
		return false
	}
	if forced, _ := cmd.Flags().GetBool(startTextMenuFlag); forced {
		persistStartChoice(true)
		return false
	}
	if textMenu, stored := core.StartTextMenu(); stored {
		// without a display now (e.g. over ssh) the dashboard can't open
		// here; the stored choice stays for the next start that has one
		return !textMenu && core.DisplayAvailable()
	}
	dashboard := core.DisplayAvailable()
	persistStartChoice(!dashboard)
	return dashboard
}

func persistStartChoice(textMenu bool) {
	if err := core.PersistStartTextMenu(textMenu); err != nil {
		core.ZBoth.Warn().Err(err).Msg("Failed to store how to start; it will only apply to this invocation.")
	}
}
