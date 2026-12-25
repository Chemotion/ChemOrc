package core

// A dry run is either the whole process's (--dry-run, cli_state.dry-run in
// Conf) or one operation's: the dashboard runs a request with ?dry-run=true
// dry while it answers other requests for real at the same time. The
// operation's dry run belongs to the goroutine that runs it (Scoped), so
// DryRun answers per goroutine and no core function needs a parameter for
// it. A goroutine an operation starts runs dry with it only when started
// with Go.
var dryScope = new(ScopeKey)

// RunDry runs fn as a dry run on the calling goroutine: DryRun reports true
// to everything fn runs there (and on goroutines it starts with Go), and is
// unchanged everywhere else. What fn sets in Conf holds until it returns and is
// then put back: Conf outlives the operation. A write of the configuration
// file that another goroutine makes meanwhile leaves it out
// (SafeViper.withoutDryLocked).
func RunDry(fn func()) {
	run := &dryRun{}
	end := Scoped(dryScope, run)
	defer func() {
		end()
		Conf.undoDry(run)
	}()
	fn()
}

// dryRun is one RunDry; the settings changed in it are kept by the
// configuration they belong to (SafeViper.dry).
type dryRun struct{ _ byte } // not empty: two runs need two addresses

// currentDryRun is the RunDry the calling goroutine runs in, nil for none.
func currentDryRun() *dryRun {
	runs := ScopedValues(dryScope)
	if len(runs) == 0 {
		return nil
	}
	return runs[0].(*dryRun)
}

// runsDry reports whether the calling goroutine runs inside RunDry.
func runsDry() bool { return len(ScopedValues(dryScope)) > 0 }

// DryRun reports whether the caller runs in dry-run mode: commands and
// destructive filesystem/config changes are logged instead of executed. All
// execution seams (CallVirtualizerDir, ExecCommandDir) and destructive
// operations must consult this. It is true for the whole process under
// --dry-run, and inside RunDry for the operation that runs dry.
func DryRun() bool {
	return Conf.GetBool(JoinKey(StateWord, "dry-run")) || runsDry()
}

// DoneMessage is the message that reports the outcome of a change: done
// says it happened. Under a dry run nothing happened, so it is would
// instead, behind the dry-run marker ("[DRY-RUN] Would " + would). Both are
// formatted with args. An empty would (for a change whose own dry-run line
// was printed already) gives no message: ok is false.
func DoneMessage(done, would string, args ...any) (msg string, ok bool) {
	if !DryRun() {
		return sprintfIfArgs(done, args), true
	}
	if would == "" {
		return "", false
	}
	return sprintfIfArgs("[DRY-RUN] Would "+would, args), true
}

// LogDone logs the outcome of a change at info (see DoneMessage), to the log
// file and the interface as LogInfo does.
func LogDone(done, would string, args ...any) {
	if msg, ok := DoneMessage(done, would, args...); ok {
		LogInfo("%s", msg)
	}
}

// ShowDone is LogDone for the command line: the line goes to the terminal
// as well as to the log file.
func ShowDone(done, would string, args ...any) {
	if msg, ok := DoneMessage(done, would, args...); ok {
		ZBoth.Info().Msg(msg)
	}
}
