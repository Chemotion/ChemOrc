package cli

import (
	"os"
	"slices"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// Image cleanup in the CLI (GitHub #45): `system maintain
// cleanup` with the stale containers, volumes and networks; the one-off offer at
// the move to 3.0; uninstall's offer; the note after an upgrade or a
// service version change. Removal is interactive only: quiet mode lists
// nothing and removes none, a dry run lists without removing.

// listCandidates is engine.ListImageCandidates; tests replace it.
var listCandidates = engine.ListImageCandidates

// removeImages is engine.RemoveImages; tests replace it.
var removeImages = engine.RemoveImages

// humanSize is a size for people.
func humanSize(n int64) string {
	if n < 0 {
		n = 0
	}
	return core.HumanBytes(uint64(n))
}

// printImageGroup lists one group of candidates with their sizes.
func printImageGroup(title string, cs []engine.ImageCandidate) {
	if len(cs) == 0 {
		return
	}
	consolef("%s (%s):\n", title, humanSize(engine.ImagesSize(cs)))
	for _, c := range cs {
		note := ""
		if c.General {
			note = "; a general-purpose image, other software may use it"
		}
		consolef("  - %s  %s  (%s%s)\n", engine.ImageName(c), humanSize(c.Size), c.Reason, note)
	}
}

// chooseAndRemoveImages shows the candidates and offers to remove them
// (pickAndRemoveImages). It reports whether the user was asked.
func chooseAndRemoveImages(tracked, untracked []engine.ImageCandidate, oneOff bool, remove func([]string) ([]engine.RemovedImage, int64, error)) (asked bool, err error) {
	if quietMode() {
		core.LogDecision("", "image cleanup").Str("choice", "skipped").Str("reason", "quiet mode").
			Msg("Images are never removed in quiet mode")
		return false, nil
	}
	printImageCandidates(tracked, untracked)
	return pickAndRemoveImages(tracked, untracked, oneOff, remove)
}

// printImageCandidates lists the candidates in their two groups.
func printImageCandidates(tracked, untracked []engine.ImageCandidate) {
	if len(tracked)+len(untracked) == 0 {
		consoleln("No unused Chemotion images found.")
		return
	}
	printImageGroup("This installation's images, no longer used (selected)", tracked)
	printImageGroup("Chemotion images this installation didn't use (not selected)", untracked)
}

// pickAndRemoveImages lets the user pick among the listed candidates (this
// installation's selected, the others not), warns before the final yes when
// an untracked one is picked, and removes the picked ones. oneOff adds that
// chemOrc can't tell who downloaded them before 3.0. remove does the removal
// (engine.RemoveImages, or the uninstall's variant). It reports whether the
// user was asked. Never in quiet mode: the callers see to it.
func pickAndRemoveImages(tracked, untracked []engine.ImageCandidate, oneOff bool, remove func([]string) ([]engine.RemovedImage, int64, error)) (asked bool, err error) {
	if len(tracked)+len(untracked) == 0 {
		return false, nil
	}
	if core.DryRun() {
		consoleln("Dry run: no image is removed.")
		return false, nil
	}
	all := append(append([]engine.ImageCandidate{}, tracked...), untracked...)
	labels := make([]string, len(all))
	selected := make([]bool, len(all))
	for i, c := range all {
		group := "not used by this installation"
		if c.Tracked {
			group = "this installation's"
		}
		labels[i] = toSprintf("%s  %s  (%s)", engine.ImageName(c), humanSize(c.Size), group)
		selected[i] = c.Tracked
	}
	picked, err := prompter.MultiSelect("Which images should be removed? (space toggles, enter accepts)", labels, selected)
	if err != nil {
		return true, err
	}
	if len(picked) == 0 {
		core.LogDecision("", "image cleanup").Str("choice", "none picked").Msg("No image was picked for removal")
		consoleln("No image picked; nothing removed.")
		return true, nil
	}
	var ids []string
	var size int64
	others := 0
	for _, i := range picked {
		ids = append(ids, all[i].ID)
		size += all[i].Size
		if !all[i].Tracked {
			others++
		}
	}
	if others > 0 {
		warning := toSprintf("%d of these were not used by this installation — another %s folder or chemCLI on this computer may need them and would download them again; no container uses them now.", others, core.NameCLI)
		if oneOff {
			warning += toSprintf(" %s can't tell who downloaded images before 3.0.", core.NameCLI)
		}
		core.ZLog.Warn().Int("untracked", others).Msg(warning)
		consoleln("Warning: " + warning)
	}
	sure, err := prompter.Confirm(toSprintf("Remove %d image(s), %s?", len(ids), humanSize(size)), false)
	if err != nil {
		return true, err
	}
	if !sure {
		core.LogDecision("", "image cleanup").Str("choice", "declined").Int("picked", len(ids)).Msg("Image removal declined at the final question")
		consoleln("Nothing removed.")
		return true, nil
	}
	removed, freed, err := remove(ids)
	if err != nil {
		return true, toError("image removal failed: %w", err)
	}
	failed := 0
	for _, r := range removed {
		if r.Error != "" {
			failed++
			consolef("  not removed: %s (%s)\n", r.Name, r.Error)
		}
	}
	consolef("Removed %d image(s), freed %s.\n", len(removed)-failed, humanSize(freed))
	return true, nil
}

// scanImages lists the candidates for `system maintain cleanup`.
func scanImages() (engine.ImageCleanup, error) {
	listing, err := listCandidates()
	if err != nil {
		return engine.ImageCleanup{}, toError("cannot list the images: %w", err)
	}
	return listing, nil
}

// imageIDs are the IDs of the candidates of listing.
func imageIDs(listing engine.ImageCleanup) (ids []string) {
	for _, c := range append(append([]engine.ImageCandidate{}, listing.Tracked...), listing.Untracked...) {
		ids = append(ids, c.ID)
	}
	return ids
}

// imagesExcept is listing without the candidates ids names.
func imagesExcept(listing engine.ImageCleanup, ids []string) (rest engine.ImageCleanup) {
	named := func(c engine.ImageCandidate) bool { return slices.Contains(ids, c.ID) }
	rest.Tracked = slices.DeleteFunc(slices.Clone(listing.Tracked), named)
	rest.Untracked = slices.DeleteFunc(slices.Clone(listing.Untracked), named)
	return rest
}

// cleanupFreedImages offers, after retired instances were removed, the
// images that became unused: those in offered were offered already and are
// not asked about again.
func cleanupFreedImages(offered []string) error {
	listing, err := scanImages()
	if err != nil {
		return err
	}
	freed := imagesExcept(listing, offered)
	if len(freed.Tracked)+len(freed.Untracked) == 0 {
		return nil
	}
	consoleln("Images unused since the retired instances were removed:")
	_, err = chooseAndRemoveImages(freed.Tracked, freed.Untracked, false, removeImages)
	return err
}

// settleImageOneOff keeps the one-off's answer unless it has one.
func settleImageOneOff(answer string) {
	record, err := core.ReadImageRecord()
	if err != nil || record.OneOff != "" {
		return
	}
	if err := core.SetImageOneOff(answer); err != nil {
		core.ZLog.Debug().Err(err).Msgf("Could not update %s", core.ImageRecordFilename)
	}
}

// imageOneOffSkips are the commands the one-off never interrupts: cleanup
// does it itself, uninstall has its own offer. The commands that start the
// dashboard are not interrupted either.
var imageOneOffSkips = []string{"cleanup", "uninstall"}

// offerImageOneOff is the one-off image cleanup at the move to 3.0: on the
// first interactive run (right after a chemCLI takeover, the takeover's
// run), the images that are candidates are listed and offered; the answer
// is remembered in the image record and never asked again. Nothing to
// offer settles it too. Not in quiet mode, cron, a dry run, or without a
// terminal (a script's stdin is not an answer; asked next time instead).
func offerImageOneOff(cmd *cobra.Command) error {
	if quietMode() || !stdioIsTerminal() || core.DryRun() || os.Getenv(core.InvokedByEnv) == core.IfaceCron || core.PendingMigration != "" {
		return nil
	}
	if cmd != nil && (isSelfLocking(cmd) || core.ElementInSlice(cmd.Name(), &imageOneOffSkips) != -1) {
		return nil
	}
	if !core.ExistingFile(core.Conf.ConfigFileUsed()) {
		return nil
	}
	record, err := core.ReadImageRecord()
	if err != nil || record.OneOff != "" {
		return nil
	}
	release, ok := lockForOffer(cmd, "image one-off")
	if !ok {
		return nil
	}
	defer release()
	if !anyInstanceUp() {
		core.LogDecision("", "image one-off").Str("choice", "not offered").Str("reason", "no instance is up").Msg("The one-off image cleanup waits until an instance is up")
		return nil
	}
	listing, err := listCandidates()
	if err != nil {
		core.ZLog.Debug().Err(err).Msg("The one-off image cleanup could not list the images; it is offered again next time")
		return nil
	}
	if len(listing.Tracked)+len(listing.Untracked) == 0 {
		core.LogDecision("", "image one-off").Str("choice", core.ImageOneOffNone).Msg("The one-off image cleanup found nothing to offer")
		settleImageOneOff(core.ImageOneOffNone)
		return nil
	}
	all := append(append([]engine.ImageCandidate{}, listing.Tracked...), listing.Untracked...)
	consolef("%s 3.0 can remove Chemotion images no container uses: %d image(s), %s. This question is asked once; later, `%s system maintain cleanup` offers them.\n",
		core.NameCLI, len(all), humanSize(engine.ImagesSize(all)), core.CommandForCLI)
	look, err := prompter.Confirm("Look at them now?", false)
	if err != nil {
		return err
	}
	if !look {
		core.LogDecision("", "image one-off").Str("choice", core.ImageOneOffDeclined).Msg("The one-off image cleanup was declined")
		settleImageOneOff(core.ImageOneOffDeclined)
		return nil
	}
	if _, err := chooseAndRemoveImages(listing.Tracked, listing.Untracked, true, removeImages); err != nil {
		return err
	}
	core.LogDecision("", "image one-off").Str("choice", core.ImageOneOffDone).Msg("The one-off image cleanup was answered")
	settleImageOneOff(core.ImageOneOffDone)
	return nil
}

// offerUninstallImages offers, after an uninstall, the images of record (read
// before the uninstall removed it): this installation's, listed, default no.
func offerUninstallImages(record core.ImageRecord) error {
	if quietMode() || core.DryRun() {
		return nil
	}
	tracked, err := engine.RecordedImages(record)
	if err != nil {
		core.ZBoth.Warn().Err(err).Msg("Could not list this installation's images; `docker image ls` shows them")
		return nil
	}
	if len(tracked) == 0 {
		return nil
	}
	printImageGroup("Images this installation used", tracked)
	remove, err := prompter.Confirm(toSprintf("Also remove these %d image(s), %s? They can be big to download again.", len(tracked), humanSize(engine.ImagesSize(tracked))), false)
	if err != nil {
		return err
	}
	if !remove {
		core.LogDecision("", "uninstall images").Str("choice", "kept").Int("images", len(tracked)).Msg("Uninstall keeps this installation's images")
		return nil
	}
	ids := make([]string, len(tracked))
	for i, c := range tracked {
		ids[i] = c.ID
	}
	removed, freed, err := engine.RemoveRecordedImages(record, ids)
	if err != nil {
		return toError("image removal failed: %w", err)
	}
	failed := 0
	for _, r := range removed {
		if r.Error != "" {
			failed++
			consolef("  not removed: %s (%s)\n", r.Name, r.Error)
		}
	}
	consolef("Removed %d image(s), freed %s.\n", len(removed)-failed, humanSize(freed))
	return nil
}

// noteStaleImages is the one info line after an upgrade or a service
// version change: how many of this installation's images are no longer
// used. The record takes the new references first.
func noteStaleImages() {
	if quietMode() || core.DryRun() {
		return
	}
	engine.RecordImageReferences()
	if !anyInstanceUp() {
		core.LogDecision("", "stale images note").Str("choice", "not shown").Str("reason", "no instance is up").Msg("The note on unused images waits until an instance is up")
		return
	}
	if note := staleImagesNote(); note != "" {
		core.ZLog.Info().Msg(note)
		consoleln(note)
	}
}

// anyInstanceUp is engine.AnyInstanceRunning: the unasked suggestions to
// remove stale resources are made only while an instance is up; tests
// replace it.
var anyInstanceUp = engine.AnyInstanceRunning

// staleImagesNote is engine.StaleImagesNote; tests replace it.
var staleImagesNote = engine.StaleImagesNote
