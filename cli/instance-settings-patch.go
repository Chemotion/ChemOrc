package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/patch"
	"github.com/spf13/cobra"
)

// instance settings patch mirrors the eln image's `chemotion patch`: the
// patches are git commits in the instance's app volume, applied at the
// next start of eln and worker.

const patchLong = `Patch the ELN code of an instance with commits from a chemotion_ELN repository, or
with ` + "`git format-patch`" + ` files, without a new image. It runs the image's own
` + "`chemotion patch`" + ` (ELN 4.0 and later).

Patches live in the instance's app volume: a restart keeps them, an upgrade (new image)
or ` + "`instance maintain reset`" + ` drops them, and backups do not contain them: add them again
after going back to a snapshot. A change takes effect when eln and worker start again,
which runs the patch's migrations and recompiles the assets (several minutes).
Each add, revert and reset takes a snapshot first. Patches that change dependencies
(Gemfile, package.json, yarn.lock) need a new image and are refused.

The maintainers publish fixes between ELN releases in the patch feed: ` + "`available`" + ` lists
those for an instance, ` + "`add --feed <id>`" + ` applies one with what it requires. Patches added
from a file or a commit are local patches: chemOrc records them and warns before mixing them
with feed patches, but does not check whether they fit together.`

var patchRootCmd = &cobra.Command{
	Use:         "patch",
	Annotations: traits(readOnly),
	Short:       "Patch the ELN code of an instance (" + "`chemotion patch`" + " in the image)",
	Long:        patchLong,
	Args:        cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, labeledSubItems(cmd,
			[2]string{"list", "list the patches"},
			[2]string{"available", "patches from the feed for this instance"},
			[2]string{"add", "add patches"},
			[2]string{"revert", "revert a patch"},
			[2]string{"reset", "remove all patches"},
		), "Choose a patch operation:")
	},
}

// patchSay prints to the terminal, or only to the log in quiet mode.
func patchSay(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if quietMode() {
		core.ZLog.Info().Msg(msg)
		return
	}
	consoleln(msg)
}

var patchListCmd = &cobra.Command{
	Use:         "list",
	Annotations: traits(readOnly),
	Short:       "List the patches of an instance",
	Args:        cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		list, err := patch.ListPatches(instanceName)
		if err != nil {
			return err
		}
		if len(list.Patches) == 0 {
			patchSay("No patches applied.")
			return nil
		}
		patch.SyncLocalTrace(instanceName, list)
		fi := patch.FeedIndexCached()
		patchSay("Patches of %s on top of %s (oldest first):", instanceName, list.Release)
		for _, p := range list.Patches {
			status := "applied"
			if p.Reverted {
				status = "reverted by " + p.RevertedBy
			}
			patchSay("  %s  %s  %-20s  %s%s", p.SHA, p.Date, status, p.Subject, feedMark(fi, p))
			if p.Source != "" {
				patchSay("      from: %s", p.Source)
			}
		}
		return nil
	},
}

var patchAddCmd = &cobra.Command{
	Use:   "add <repo-url> <sha>... | add <file|folder> | add --feed <id>",
	Short: "Add patches: from the feed, commits of a repository, or git format-patch files",
	Long: `Add patches to an instance, in one of three forms:

  add --feed <id>           a patch of the ELN patch feed (see ` + "`available`" + `), with the patches
                            it requires; each file's sha256 is checked against the feed's
                            index. Air-gapped: --from <folder> with a copy of the feed
  add <repo-url> <sha>...   commits of a chemotion_ELN repository, by full 40-character
                            SHA; the container fetches them (refused when air-gapped)
  add <file|folder>         a ` + "`git format-patch`" + ` file, or the *.patch files in a folder
                            (applied in name order); works air-gapped

The last two are local patches: chemOrc records them in chem_orc.yml and, before it puts
local and feed patches together, says so and asks (--local-patches-checked in quiet mode).
A version upgrade of a feed patch, or one that supersedes an applied patch, reverts the old
one first; one snapshot covers the whole change.`,
	Args: cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		feedID := flagVal(cmd, "feed")
		if feedID != "" {
			if len(args) > 0 {
				return toError("--feed takes no other arguments")
			}
			return addFeedPatch(cmd, instanceName, feedID)
		}
		if flagChanged(cmd, "with-requires") || flagChanged(cmd, "from") {
			return toError("--with-requires and --from go with --feed")
		}
		if len(args) == 0 {
			if args, err = promptPatchAddArgs(); err != nil {
				return err
			}
			if len(args) == 2 && args[0] == "--feed" {
				return addFeedPatch(cmd, instanceName, args[1])
			}
		}
		checked := core.ToBool(flagVal(cmd, "local-patches-checked"))
		add := func(checked bool) (string, error) {
			_, statErr := os.Stat(args[0])
			switch {
			case len(args) == 1 && statErr == nil:
				return patch.AddPatchFromPath(instanceName, args[0], checked)
			case len(args) == 1:
				return "", toError("%s is not a file or folder on this host; for commits of a repository give the URL followed by their SHAs", args[0])
			case statErr == nil:
				return "", toError("%s is a file or folder on this host; it takes no SHAs", args[0])
			default:
				return patch.AddPatchFromRepo(instanceName, args[0], args[1:], checked)
			}
		}
		out, err := add(checked)
		if need, ok := errors.AsType[*patch.ConfirmationNeeded](err); ok {
			ok, errAsk := askConfirmation(need, false, "Add the local patch anyway?")
			if errAsk != nil || !ok {
				return errAsk
			}
			out, err = add(true)
		}
		if out != "" {
			patchSay("%s", out)
		}
		if err != nil {
			return err
		}
		return afterPatchChange(cmd, instanceName)
	},
}

// askConfirmation asks once for what a patch change needs (given: the
// command line already said yes). Quiet mode can't ask: it goes on only
// when the command line said so, or when naming the patch is the request
// (no flag), and otherwise stops with the reason and the flag.
func askConfirmation(need *patch.ConfirmationNeeded, given bool, question string) (bool, error) {
	if given {
		core.ZLog.Info().Str("confirmation", need.Kind).Strs("items", need.Items).Msgf("Agreed on the command line: %s", need.Message)
		return true, nil
	}
	if quietMode() {
		if need.Flag == "" {
			core.ZLog.Info().Str("confirmation", need.Kind).Strs("items", need.Items).Msgf("Quiet mode: naming the patch is the request (%s)", need.Message)
			return true, nil
		}
		return false, need
	}
	consoleln(need.Message + ":")
	for _, item := range need.Items {
		consoleln("  - " + item)
	}
	return prompter.Confirm(question, false)
}

// addFeedPatch is `add --feed <id>`: it shows the plan (the index, the
// patch, the requirements in order, what is reverted first), asks for
// what needs the admin's agreement, and applies it after a snapshot.
// --dry-run shows the plan and checks the files of a local feed.
func addFeedPatch(cmd *cobra.Command, instanceName, id string) error {
	plan, err := patch.PlanFeedPatch(instanceName, id, flagVal(cmd, "from"))
	if err != nil {
		return err
	}
	for _, line := range plan.Describe() {
		patchSay("%s", line)
	}
	if core.DryRun() {
		if err := plan.Fetch(); err != nil {
			return err
		}
		patchSay("[DRY-RUN] would take a snapshot of %s and apply the steps above.", instanceName)
		return nil
	}
	opts := patch.FeedOptions{
		WithRequires:        core.ToBool(flagVal(cmd, "with-requires")),
		LocalPatchesChecked: core.ToBool(flagVal(cmd, "local-patches-checked")),
	}
	for _, need := range plan.Confirmations() {
		var ok bool
		switch need.Kind {
		case patch.ConfirmRequires:
			ok, err = askConfirmation(need, opts.WithRequires, "Apply them too?")
			opts.WithRequires = ok
		case patch.ConfirmPrivate:
			ok, err = askConfirmation(need, false, "Apply the private patch "+plan.Target.ID+"?")
			opts.PrivateConfirmed = ok
		case patch.ConfirmLocalPatches:
			ok, err = askConfirmation(need, opts.LocalPatchesChecked, "Go on and apply "+plan.Target.ID+"?")
			opts.LocalPatchesChecked = ok
		}
		if err != nil {
			return err
		}
		if !ok {
			patchSay("Nothing was applied.")
			return nil
		}
	}
	out, err := patch.ApplyFeedPlan(plan, opts)
	if out != "" {
		patchSay("%s", out)
	}
	if err != nil {
		return err
	}
	return afterPatchChange(cmd, instanceName)
}

var patchAvailableCmd = &cobra.Command{
	Use: "available",
	// writes only the record of local patches, through WriteConfig's own
	// lock when free, and its own files in the work folder
	Annotations: traits(readOnly),
	Short:       "List the patches of the feed for an instance, as a dependency tree",
	Long: `List the patches the maintainers published in the ELN patch feed for an instance:
those that apply to its ELN version and that it lacks or has at an older version, and those
it has. Each patch is indented under the patches it requires. With --all it also lists
private, superseded, withdrawn and inapplicable patches, each with the reason.

It downloads the feed's index first; offline (or air-gapped) it uses the last copy. On an
air-gapped installation, --from reads a copy of the feed from a folder. While the feed
has published no index yet it says so; that is no error.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		report, err := patch.AvailablePatches(instanceName, core.ToBool(flagVal(cmd, "all")), flagVal(cmd, "from"))
		if err != nil {
			return err
		}
		printAvailable(report)
		return nil
	},
}

// printAvailable prints the tree of feed patches and the note about
// local patches.
func printAvailable(r *patch.AvailableReport) {
	if r.NotPublished {
		patchSay("No patches published yet.")
		return
	}
	patchSay("Patches for %s (ELN %s), from the index of %s:", r.Instance, r.ELN, r.Generated.Format("2006-01-02 15:04"))
	if len(r.Lines) == 0 {
		patchSay("No patches available for ELN %s.", r.ELN)
	}
	for _, l := range r.Lines {
		e := l.Entry
		severity := l.ChainSeverity
		if severity != e.Severity {
			severity += " (via a patch that requires it)"
		}
		status := l.Status()
		if l.Upgrade() && l.Offered {
			status += toSprintf("  (v%d applied)", l.Applied)
		}
		if len(l.Replaces) > 0 && l.Offered {
			status += "  (replaces " + strings.Join(l.Replaces, ", ") + ")"
		}
		if e.Scope == "private" {
			status += "  private"
		}
		line := toSprintf("%s%s v%d  %-8s  %s", strings.Repeat("  ", l.Depth+1), e.ID, e.Version, severity, status)
		if e.Advisory != "" {
			line += "  " + e.Advisory
		}
		patchSay("%s", line)
		patchSay("%s    %s", strings.Repeat("  ", l.Depth+1), e.Subject)
	}
	if r.UnknownSchema > 0 {
		patchSay("%d patch(es) of the feed need a newer %s.", r.UnknownSchema, core.NameCLI)
	}
	if n := len(r.LocalPatches); n > 0 {
		patchSay("%s has %d local patch(es) — check compatibility yourself:", r.Instance, n)
		for _, lp := range r.LocalPatches {
			patchSay("  %s  %s  (from %s)", lp.SHA, lp.Subject, lp.Source)
		}
	}
	patchSay("Apply one with `%s instance settings patch add --feed <id> --name %s`.", core.CommandForCLI, r.Instance)
}

// feedMark is what `patch list` shows after a patch the feed knows (its
// id, version and severity) or a local patch.
func feedMark(fi *patch.FeedIndex, p patch.PatchEntry) string {
	id, v, ok := patch.ParseFeedSubject(p.Subject)
	if !ok {
		if p.Reverted {
			return ""
		}
		return "  [local]"
	}
	if fi != nil {
		if e := fi.Lookup(id); e != nil {
			return toSprintf("  [feed %s v%d, %s]", id, v, e.Severity)
		}
	}
	return toSprintf("  [feed %s v%d]", id, v)
}

// promptPatchAddArgs asks for what `add` takes on the command line; a
// patch of the feed comes back as ["--feed", id].
func promptPatchAddArgs() ([]string, error) {
	if quietMode() {
		return nil, toError("give a repository URL and SHAs, or a file or folder, or --feed <id>, in quiet mode")
	}
	const fromFiles, fromRepo, fromFeed = "git format-patch file or folder on this host", "commits of a repository (needs network access)", "a patch of the ELN patch feed, by its id"
	choice, err := prompter.Select("Add patches from:", []string{fromFiles, fromRepo, fromFeed})
	if err != nil {
		return nil, err
	}
	if choice == fromFeed {
		id, err := prompter.String("Id of the feed patch (CP-YYYY-NNNN, see `instance settings patch available`):", textValidate)
		return []string{"--feed", strings.TrimSpace(id)}, err
	}
	if choice == fromFiles {
		path, err := prompter.String("Path of the patch file or folder:", func(v string) error {
			if _, err := os.Stat(v); err != nil {
				return toError("there is no file or folder %s", v)
			}
			return nil
		})
		return []string{path}, err
	}
	url, err := prompter.String("Repository URL:", textValidate)
	if err != nil {
		return nil, err
	}
	shas, err := prompter.String("Full SHAs of the commits, separated by spaces:", shaListValidate)
	return append([]string{url}, strings.Fields(shas)...), err
}

var patchRevertCmd = &cobra.Command{
	Use:   "revert <sha>",
	Short: "Revert a patch",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		var sha string
		if len(args) == 1 {
			sha = args[0]
		} else if sha, err = selectPatchToRevert(instanceName); err != nil {
			return err
		}
		out, err := patch.RevertPatch(instanceName, sha)
		if out != "" {
			patchSay("%s", out)
		}
		if err != nil {
			return err
		}
		return afterPatchChange(cmd, instanceName)
	},
}

// selectPatchToRevert offers the patches in effect.
func selectPatchToRevert(instanceName string) (string, error) {
	if quietMode() {
		return "", toError("give the SHA of the patch to revert (see `instance settings patch list`)")
	}
	list, err := patch.ListPatches(instanceName)
	if err != nil {
		return "", err
	}
	var options []string
	for _, p := range list.Patches {
		if !p.Reverted {
			options = append(options, fmt.Sprintf("%s  %s  %s", p.SHA, p.Date, p.Subject))
		}
	}
	if len(options) == 0 {
		return "", toError("%s has no patch to revert", instanceName)
	}
	choice, err := prompter.Select("Patch to revert:", options)
	if err != nil {
		return "", err
	}
	return strings.Fields(choice)[0], nil
}

var patchResetCmd = &cobra.Command{
	Use:   "reset",
	Short: "Remove all patches (back to the release)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		ok, err := confirmAction(toSprintf("Remove all patches of %s? Migrations they ran stay in the database.", instanceName), true, "")
		if err != nil || !ok {
			return err
		}
		out, err := patch.ResetPatches(instanceName)
		if out != "" {
			patchSay("%s", out)
		}
		if err != nil {
			return err
		}
		return afterPatchChange(cmd, instanceName)
	},
}

// afterPatchChange restarts eln and worker when asked to (--restart, or
// interactively), so that the change takes effect now; otherwise it says
// that it waits for the next start.
func afterPatchChange(cmd *cobra.Command, instanceName string) error {
	if core.DryRun() {
		return nil // nothing changed, so nothing waits for a restart
	}
	running, err := patch.ELNRunning(instanceName)
	if err != nil {
		return err
	}
	if !running {
		core.ZBoth.Info().Msgf("%s is not running: the change takes effect at its next start (`%s on -i %s`).", instanceName, core.CommandForCLI, instanceName)
		return nil
	}
	restart, _ := cmd.Flags().GetBool("restart")
	if !cmd.Flags().Changed("restart") {
		if restart, err = resolveConfirm("Restart eln and worker now to apply the change? Starting runs migrations and recompiles the assets, which takes several minutes", false); err != nil {
			return err
		}
	}
	if !restart {
		core.ZBoth.Info().Msgf("Restart needed: the change takes effect when eln and worker of %s start again (`%s restart -i %s`, or `--restart` next time).", instanceName, core.CommandForCLI, instanceName)
		return nil
	}
	return patch.RestartAfterPatch(instanceName)
}

func init() {
	for _, c := range []*cobra.Command{patchListCmd, patchAvailableCmd, patchAddCmd, patchRevertCmd, patchResetCmd} {
		c.Flags().StringP("name", "n", "", "Name of the instance")
	}
	patchAvailableCmd.Flags().Bool("all", false, "Also list private, superseded, withdrawn and inapplicable patches, with the reason")
	patchAvailableCmd.Flags().String("from", "", "Read the feed from this folder (a copy of index.yml and the patch files, for air-gapped installations)")
	patchAddCmd.Flags().String("feed", "", "Apply this patch of the ELN patch feed (CP-YYYY-NNNN) with what it requires")
	patchAddCmd.Flags().Bool("with-requires", false, "With --feed: also apply the patches it requires that are missing (default: ask, or stop in quiet mode)")
	patchAddCmd.Flags().String("from", "", "With --feed: read the feed from this folder (air-gapped installations)")
	patchAddCmd.Flags().Bool("local-patches-checked", false, "Local and feed patches go together: you made sure they work together (default: ask, or stop in quiet mode)")
	for _, c := range []*cobra.Command{patchAddCmd, patchRevertCmd, patchResetCmd} {
		c.Flags().Bool("restart", false, "Restart eln and worker afterwards, so that the change takes effect now (default: ask, or no in quiet mode)")
	}
	patchRootCmd.AddCommand(patchListCmd, patchAvailableCmd, patchAddCmd, patchRevertCmd, patchResetCmd)
}
