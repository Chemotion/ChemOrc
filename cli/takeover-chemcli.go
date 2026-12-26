package cli

// This file is part of the chemCLI 0.2 takeover, which is deprecated: remove
// it once chemOrc is the standard (docs/development/removing-the-takeover.md, "Removing the
// chemCLI takeover").

import (
	"errors"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/history"
	"github.com/Chemotion/chemOrc/engine/takeover"
)

// The CLI side of the takeover of a chemCLI 0.2 folder (engine/takeover/chemcli.go):
// chemOrc started in a folder with chem_cli.yml and no chem_orc.yml. It runs
// before any command, interactively only.

// errTakeoverQuiet is the refusal in quiet mode: the takeover needs the
// user's decisions.
var errTakeoverQuiet = toError("this folder belongs to chemCLI 0.2; taking it over needs your confirmation: run %s here once without -q", core.NameCLI)

// takenOver is what the takeover did, for its report: the result and the
// instances that ran before it stopped them.
type takenOver struct {
	done       takeover.ChemCLITakeover
	wasRunning []takeover.ChemCLIInstance
}

// takeOverChemCLI previews the takeover, and runs it once the user agrees.
func takeOverChemCLI() (takenOver, error) {
	var result takenOver
	if quietMode() {
		core.ZLog.Warn().Msgf("A configuration file for chemCLI (%s) was found, but none for %s; quiet mode can't take the folder over.", core.ChemCLI02ConfigFilename, core.NameCLI)
		return result, errTakeoverQuiet
	}
	if err := lockForTakeover(); err != nil {
		return result, err
	}
	preview, err := takeover.PreviewChemCLITakeover()
	if err != nil {
		return result, toError("cannot look at this chemCLI folder: %w", err)
	}
	showTakeoverPreview(preview)
	if len(preview.Problems) > 0 {
		return result, toError("this chemCLI folder can't be taken over until these are fixed: %s", strings.Join(preview.Problems, "; "))
	}
	if core.DryRun() {
		core.ZBoth.Info().Msgf("The dry run found nothing that stops the takeover, and changed nothing. Run `%s` here without --dry-run to take the folder over.", core.CommandForCLI)
		return result, errUserExit // a clean end: the command waits for the takeover
	}
	ok, err := prompter.Confirm(toSprintf("Take this chemCLI folder over with %s now?", core.NameCLI), true)
	if err != nil {
		return result, err
	}
	if !ok {
		return result, toError("the folder belongs to chemCLI 0.2 and the takeover was declined; nothing was changed")
	}
	for _, in := range preview.Instances {
		if in.Running {
			result.wasRunning = append(result.wasRunning, in)
		}
	}
	if preview, err = stopChemCLIInstances(preview); err != nil {
		return result, err
	}
	if result.done, err = takeover.TakeOverChemCLI(preview); err != nil {
		return result, err
	}
	return result, nil
}

// lockForTakeover takes chem_orc.lock and the operation lock, which the
// command the takeover runs before may not take (the bare command and the
// read-only ones don't): two runs, or the dashboard, must not interleave
// with it. Execute releases them. A dry run changes nothing and doesn't
// lock.
func lockForTakeover() error {
	if core.DryRun() {
		return nil
	}
	if err := core.AcquireConfigLock(); err != nil {
		if errors.Is(err, core.ErrConfigLocked) {
			return toError("another %s (the dashboard, or a second run) is working in this folder; the takeover of this chemCLI folder needs it to itself. Stop the other one and try again", core.NameCLI)
		}
		return err
	}
	if err := core.AcquireOpsLock(core.OpsLockWait); err != nil {
		if errors.Is(err, core.ErrOpsLocked) {
			return toError("another %s operation is running in this folder (%w); the takeover of this chemCLI folder needs it to itself. Try again when it has finished", core.NameCLI, err)
		}
		return err
	}
	return nil
}

// reportTakeover says what the takeover did and how to go back, names the
// instances that stay down until `instance upgrade`, offers to start again
// the ones that ran before (ELN 4 and newer), and records the takeover in
// the history if it is on. It runs once chem_orc.yml is loaded. After an
// interruption it offers no start: chemOrc stops once it has reported.
func reportTakeover(t takenOver) {
	core.ZBoth.Info().Msg(core.Paint(toSprintf("%s has taken this folder over.", core.NameCLI), core.TextGreen, core.TextBold) + toSprintf(" chemCLI's files are archived in %s; %s is now %s.", t.done.Archive, core.ChemCLI02ConfigFilename, t.done.OldConfig))
	core.ZBoth.Info().Msgf("To go back to chemCLI 0.2: stop the instances (`%s off -i <name>`), delete %s and, in each instance folder, %s and %s; then unpack the archive here (`tar -xzf %s`) and use chemCLI %s (some older 0.2 releases no longer start).",
		core.CommandForCLI, core.DefaultConfigFilepath, strings.Join(core.InstanceComposeFiles, ", "), core.InstanceEnvFilename, t.done.Archive, core.ChemCLIRecommendedVersion)
	if len(t.done.RetiredPrograms) > 0 {
		core.ZBoth.Info().Msgf("chemCLI's program was set aside as %s and can no longer be run; rename it back (and make it executable) to use chemCLI again.", strings.Join(t.done.RetiredPrograms, ", "))
	}
	for _, in := range t.done.WithComposeFileExtras {
		core.ZBoth.Warn().Msgf("%s's %s named %s in %s; they were not carried. %s", in.GivenName, core.InstanceEnvFilename, strings.Join(in.ComposeFileExtras, ", "), core.ComposeFileEnv, composeFileExtrasAdvice(in))
	}
	for _, name := range t.done.PlainHTTP {
		core.ZBoth.Warn().Msgf("%s is served over plain HTTP. %s.", name, core.PlainHTTPWarning)
	}
	if len(t.done.ReservedNames) > 0 {
		core.ZBoth.Warn().Strs("reserved", t.done.ReservedNames).Msg(core.ReservedNamesWarning(t.done.ReservedNames, t.done.ReservedReasons))
	}
	if len(t.done.BelowMinimum) > 0 {
		core.ZBoth.Warn().Msgf("These instances stay down until you upgrade them: %s. Run `%s instance upgrade -i <name>` for each.", strings.Join(t.done.BelowMinimum, ", "), core.CommandForCLI)
	}
	var startable []string
	for _, in := range t.wasRunning {
		if !in.BelowMinimum {
			startable = append(startable, in.GivenName)
		}
	}
	if len(startable) > 0 && t.done.Interrupted {
		core.ZBoth.Info().Msgf("Start %s when you are ready: `%s on -i <name>`.", strings.Join(startable, ", "), core.CommandForCLI)
	} else if len(startable) > 0 {
		if ok, err := prompter.Confirm(toSprintf("Start %s again now, with %s?", strings.Join(startable, ", "), core.NameCLI), true); err == nil && ok {
			for _, name := range startable {
				if err := engine.InstanceStart(name); err != nil {
					core.LogWarn(err, "%s was not started; try `%s on -i %s`", name, core.CommandForCLI, name)
				}
			}
		} else {
			core.ZBoth.Info().Msgf("Start them when you are ready: `%s on -i <name>`.", core.CommandForCLI)
		}
	}
	if history.HistoryEnabled() {
		history.HistoryRecord("takeover from chemCLI 0.2", historyIface(), false)
	}
}

// stopChemCLIInstances stops every running instance, once the user agrees:
// the takeover needs them all down. Declining changes nothing. It returns
// the preview as it is after the stop.
func stopChemCLIInstances(preview takeover.ChemCLIPreview) (takeover.ChemCLIPreview, error) {
	running := preview.RunningInstances()
	if len(running) == 0 {
		return preview, nil
	}
	core.ZBoth.Info().Msgf("Every instance must be stopped for the takeover: running containers keep chemCLI's labels, which %s doesn't see, and the archive needs a still folder. Running: %s.", core.NameCLI, strings.Join(running, ", "))
	ok, err := prompter.Confirm(toSprintf("Stop %s now, with chemCLI's compose files (up to %s seconds each)? Their containers are removed; the data in the volumes stays.", strings.Join(running, ", "), core.StopTimeoutSeconds), true)
	if err != nil {
		return preview, err
	}
	if !ok {
		return preview, toError("the takeover needs every instance stopped and stopping them was declined; nothing was changed")
	}
	if err := takeover.StopChemCLIInstances(preview); err != nil {
		return preview, toError("%w; the takeover did not start, nothing else was changed", err)
	}
	// Docker's word, not the stop's exit code, says they are down.
	after, err := takeover.PreviewChemCLITakeover()
	if err != nil {
		return preview, toError("cannot look at this chemCLI folder: %w", err)
	}
	if still := after.RunningInstances(); len(still) > 0 {
		return preview, toError("these instances still run after the stop: %s; the takeover did not start", strings.Join(still, ", "))
	}
	core.ZBoth.Info().Msgf("Stopped: %s.", strings.Join(running, ", "))
	return after, nil
}

// showTakeoverPreview says what the takeover finds and will do.
func showTakeoverPreview(p takeover.ChemCLIPreview) {
	core.ZBoth.Info().Msgf("This folder belongs to chemCLI 0.2 (%s). %s takes it over in place: the instance folders stay where they are, their compose files get %s's names, and %s replaces %s. Everything it changes is archived first.", core.ChemCLI02ConfigFilename, core.NameCLI, core.NameCLI, core.DefaultConfigFilepath, core.ChemCLI02ConfigFilename)
	if len(p.Instances) == 0 {
		core.ZBoth.Info().Msg("Instances: none.")
	}
	for _, in := range p.Instances {
		state := "stopped"
		if in.Running {
			state = "running"
		} else if in.RunningUnknown {
			state = "running or not (a dry run doesn't ask Docker)"
		}
		line := toSprintf("Instance %s (%s): ELN %s, %s.", in.GivenName, in.Name, in.ELNVersion, state)
		if in.BelowMinimum {
			line += toSprintf(" Below ELN %s: it stays down until `%s instance upgrade -i %s`.", core.MinimumELNVersion, core.CommandForCLI, in.GivenName)
		}
		core.ZBoth.Info().Msg(line)
		if in.UpstreamSource != "" {
			core.ZBoth.Info().Msgf("  Upstream → %s: the compose file of ELN %s (%s, %s), with chemCLI's host port.", core.ComposeFilename, in.ELNVersion, in.UpstreamSource, in.UpstreamURL)
		}
		if len(in.ChemCLI) > 0 {
			core.ZBoth.Info().Msgf("  chemCLI → %s: %s.", core.OrcComposeFilename, strings.Join(in.ChemCLI, "; "))
		}
		if len(in.Hand) > 0 {
			core.ZBoth.Info().Msgf("  By hand → %s (yours, never rewritten): %s.", core.AdminComposeFilename, strings.Join(in.Hand, "; "))
		} else if in.UpstreamSource != "" {
			core.ZBoth.Info().Msgf("  By hand → %s: nothing.", core.AdminComposeFilename)
		}
		if in.BackupFolder != "" {
			core.ZBoth.Info().Msgf("  Backups → %s, mounted at %s by hand or linked as %s: the folder of its snapshots from now on (`instance settings backups snapshots folder`); its backups there become snapshot sets.", in.BackupFolder, core.BackupMountTarget, core.ChemCLIBackupFolder)
		}
		if len(in.ComposeFileExtras) > 0 {
			core.ZBoth.Warn().Msgf("  %s in %s also names %s, which the takeover doesn't carry: chemCLI's own commands never used them, only a hand-typed `docker compose`; they stay where they are and are archived. %s", core.ComposeFileEnv, core.InstanceEnvFilename, strings.Join(in.ComposeFileExtras, ", "), composeFileExtrasAdvice(in))
		}
		for _, shadow := range in.Shadows {
			core.ZBoth.Warn().Msgf("  %s sets over %s: %s.", core.AdminComposeFilename, core.NameCLI, shadow)
		}
		for _, refused := range in.RefusedAddresses {
			core.ZBoth.Warn().Msgf("  An address of a service needs your correction, in %s. It stays as it is; correct it with `%s instance settings services address` after the takeover.", refused, core.CommandForCLI)
		}
		if len(in.NotCarried) > 0 {
			core.ZBoth.Warn().Msgf("  Not carried over: %s.", strings.Join(in.NotCarried, "; "))
		}
	}
	if p.FreeErr != nil {
		core.ZBoth.Warn().Err(p.FreeErr).Msg("Free space in this folder: unknown.")
	} else {
		core.ZBoth.Info().Msgf("Free space in this folder: %s.", core.HumanBytes(p.FreeBytes))
	}
	if len(p.OwnedByOthers) > 0 {
		core.ZBoth.Info().Msgf("Folders that belong to another user (root, made by Docker for chemCLI); the takeover makes them yours: %s.", strings.Join(p.OwnedByOthers, ", "))
	}
	if len(p.Leftovers) > 0 {
		core.ZBoth.Info().Msgf("chemCLI's leftovers (archived, left in place): %s.", strings.Join(p.Leftovers, ", "))
	}
	if old := p.BelowMinimumInstances(); len(old) > 0 {
		core.ZBoth.Warn().Msg(core.Paint(toSprintf("%s manages ELN %s and newer only.", core.NameCLI, core.MinimumELNVersion), core.TextYellow, core.TextBold) + toSprintf(" %s %s down after the takeover until you upgrade %s with `%s instance upgrade`. To avoid that downtime, quit now and upgrade %s to ELN %s with chemCLI %s first (its `instance upgrade`), then run %s here again.", strings.Join(old, ", "), pluralWord(len(old), "stays", "stay"), pluralWord(len(old), "it", "them"), core.CommandForCLI, pluralWord(len(old), "it", "them"), core.ChemCLIRecommendedELN, core.ChemCLIRecommendedVersion, core.NameCLI))
	}
	for _, problem := range p.Problems {
		core.ZBoth.Error().Msgf("Can't take over: %s.", problem)
	}
}

// composeFileExtrasAdvice says what to do with the files an instance's
// COMPOSE_FILE named that the takeover did not carry.
func composeFileExtrasAdvice(in takeover.ChemCLIInstance) string {
	return toSprintf("If you want their settings for %s, copy them into %s/%s/%s, then restart it (`%s off -i %s`, then `%s on -i %s`).", in.GivenName, core.InstancesWord, in.Name, core.AdminComposeFilename, core.CommandForCLI, in.GivenName, core.CommandForCLI, in.GivenName)
}

// takeoverHint is said on the first run in a folder without chemOrc's
// configuration: a chemCLI 0.2 site is taken over in its own folder.
func takeoverHint() {
	if core.ExistingFile(core.Conf.ConfigFileUsed()) {
		return
	}
	core.ZBoth.Info().Msgf("Coming from chemCLI 0.2? Quit, and run %s in the chemCLI folder (the one with %s): it takes the site over there.", core.NameCLI, core.ChemCLI02ConfigFilename)
}

// pluralWord picks one or many by count, for messages that name instances.
func pluralWord(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// finishTakeover writes the taken-over instances' compose.orc.yml as chemOrc
// writes it (takeover.FinishTakeover); it runs once chem_orc.yml is loaded.
func finishTakeover() { takeover.FinishTakeover() }
