package core

// Airgapped reports whether this installation is marked air-gapped
// (cli_state.airgap in chem_orc.yml, settable via the persistent --airgap
// flag - see cli/initialize.go). Unlike --quiet/--debug, this is meant to be
// a STICKY, persistent property of the installation once set: WriteConfig
// deliberately does not reset it on every write the way it does for
// quiet/debug (see its firstRun branch), so passing --airgap once (even on
// the very first run, before chem_orc.yml exists) keeps the installation
// air-gapped on every later invocation, with or without the flag - until it
// is explicitly changed again by passing --airgap=false, which is the only
// way back other than hand-editing chem_orc.yml.
//
// When true, every outbound-network call site this package controls must
// refuse before attempting anything: DownloadFile, GetLatestVersion, and the
// explicit `docker ... pull`/`docker compose ... pull` call sites
// (ExportParcel, parseComposeWithPull's pull branch). Docker's own implicit
// pulls (`run`, `compose up` with a missing image) are stopped in one place,
// airgapPullPolicy (core/virtualize.go), which both virtualizer exec seams
// apply: `--pull never`, and a clear error for a missing helper image. Known
// rough edge: a URL-valued --use (which
// is the DEFAULT for `instance new fresh`) reaches DownloadFile's refusal through
// parseComposeWithPull, whose signature returns no error, so it surfaces via
// LogFatal rather than a clean returned error - loud and caught by
// cli/root.go's panic recovery, but not as tidy as the other refusals.
func Airgapped() bool {
	return Conf.GetBool(JoinKey(StateWord, "airgap"))
}

// PersistAirgap records whether this installation is air-gapped and persists
// it to chem_orc.yml immediately - call once, when --airgap is explicitly
// passed on the command line (see cli/initialize.go's bindFlags).
//
// The flag's actual value is honored rather than assumed true: pflag marks a
// flag Changed for `--airgap=false` just as much as for a bare `--airgap`, so
// hardcoding true here inverted the flag (`--airgap=false` switched air-gap
// mode ON). Honoring it also gives the only escape hatch - without it a
// mistyped --airgap on a networked machine could be undone only by hand-editing
// chem_orc.yml. A call that doesn't change the stored value is a no-op, so
// re-passing --airgap on an already-air-gapped installation writes nothing, and
// `--airgap=false` on a fresh machine doesn't create a chem_orc.yml just to
// record the default.
//
// airgap is deliberately NOT bound via Conf.BindPFlag the way quiet/debug/
// dry-run are: WriteConfig's AllSettings()-based serialization unconditionally
// merges in a bound pflag's live value on every future WriteConfig call
// (confirmed against Viper's source, see WriteConfig's own comment) -
// regardless of whether the flag was actually passed that time - which would
// silently reset a sticky true back to false on the very next unrelated
// command. The same holds for
// -i/--selected-instance, which is not bound either. Setting it directly here, once, and leaving
// Conf.GetBool read it back from the file on every future invocation
// (InitConf loads the whole file into Conf, unbound keys included, same as
// cli_state.version/first_port) is the reliable, sticky-by-design
// alternative.
func PersistAirgap(airgapped bool) error {
	if Airgapped() == airgapped {
		return nil
	}
	Conf.Set(JoinKey(StateWord, "airgap"), airgapped)
	if PendingMigration != "" {
		return nil // the takeover of the chemCLI folder writes chem_orc.yml with it
	}
	return WriteConfig(!ExistingFile(Conf.ConfigFileUsed()))
}
