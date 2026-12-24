package cli

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/parcel"
	"github.com/spf13/cobra"
)

var parcelAdvancedRootCmd = &cobra.Command{
	Use:         "parcel",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Build and use air-gap transfer parcels (Docker images for one instance); Beta",
	Long: `Build and use air-gap transfer parcels: the Docker images of one instance, carried to a host
without internet access. The air-gap features are Beta: expect rough edges, and test a parcel
on a spare instance before you rely on it.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		items := labeledSubItems(cmd,
			[2]string{"request", "request - write what this air-gapped host needs for an instance"},
			[2]string{"export", "export - build a parcel from a request or a compose/version spec"},
			[2]string{"import", "import - create a new instance from a parcel"},
			[2]string{"upgrade", "upgrade - upgrade an existing instance from a parcel"},
			[2]string{"image", "image - build a parcel of one service image"},
			[2]string{"load", "load - load the images of a parcel, nothing else"},
		)
		return runMenu(cmd, items, "Select a parcel operation:")
	},
}

var parcelRequestCmd = &cobra.Command{
	Use:         "request",
	Annotations: traits(usesInstance),
	Args:        cobra.NoArgs,
	Short:       "Write a parcel request: the images one instance of this host needs",
	Long: `Write a parcel request on the air-gapped host: a small YAML file that names the
chemOrc version, the instance, its services that run with their exact images
(pins of ` + "`instance settings services version`" + ` included), the target ELN version and
the platform of this host's Docker engine. Carry it to a network-connected machine
and run ` + "`system maintain parcel export --request <file>`" + ` there, with the same chemOrc
version: the parcel then carries exactly these images, for this platform.

The target ELN version is this chemOrc's own (for ` + "`parcel upgrade`" + `) unless
--eln-version names the version the instance runs now (to bring back its images
with ` + "`parcel load`" + `). The file holds no secrets.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		givenName, err := targetInstance(cmd)
		if err != nil {
			if quietMode() || flagChanged(cmd, "name") {
				return err
			}
			instances := core.AllInstances()
			if len(instances) == 0 {
				return toError("there is no instance to write a parcel request for")
			}
			if givenName, err = prompter.Select("Pick the instance the parcel is for:", instances); err != nil {
				return err
			}
		}

		target := flagVal(cmd, "eln-version")
		if targets := parcel.RequestTargetsFor(givenName); !flagChanged(cmd, "eln-version") && !quietMode() && len(targets) > 1 {
			labels := make([]string, len(targets))
			for i, version := range targets {
				labels[i] = toSprintf("ELN %s (the version %s runs now: to load its images again)", version, givenName)
				if version == core.LatestForThisCLIRelease {
					labels[i] = toSprintf("ELN %s (this %s's version: for parcel upgrade)", version, core.NameCLI)
				}
			}
			choice, err := prompter.Select("Which ELN version should the parcel bring?", labels)
			if err != nil {
				return err
			}
			i := slices.Index(labels, choice)
			if i < 0 {
				return toError("%q is no choice", choice)
			}
			target = targets[i]
		}

		out := flagVal(cmd, "out")
		if !flagChanged(cmd, "out") {
			out = givenName + core.ParcelRequestSuffix
			if !quietMode() {
				if out, err = prompter.String("Enter the path of the request file:", newPathValidate, out); err != nil {
					return err
				}
			}
		}

		req, err := parcel.WriteParcelRequest(givenName, target, flagVal(cmd, "format"), out)
		if err != nil {
			return toError("failed to write the parcel request: %w", err)
		}
		if core.DryRun() {
			return nil
		}
		core.ZBoth.Info().Msgf("Parcel request of %s (ELN %s, %s, %d service(s)) written to %s. Carry it to a network-connected machine and run `%s system maintain parcel export --request %s --out <parcel>` there.", givenName, req.TargetElnVersion, req.Platform, len(req.Services), out, core.CommandForCLI, filepath.Base(out))
		return nil
	},
}

var parcelExportCmd = &cobra.Command{
	Use:   "export",
	Args:  cobra.NoArgs,
	Short: "Build an air-gap parcel (Docker images) from a parcel request or a compose/version spec",
	Long: `Build an air-gap parcel on a network-connected machine. With --request, from the
parcel request an air-gapped host wrote (` + "`system maintain parcel request`" + `): exactly the
images it names, for its platform; the request must come from the same chemOrc
version. Without it, every image of the compose file given by --use, for --platform
(default: the platform of this machine's Docker engine). Either way the parcel also
carries the helper images chemOrc runs itself (snapshots, archives, file copies).`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if flagChanged(cmd, "request") {
			if flagChanged(cmd, "use") || flagChanged(cmd, "platform") {
				return toError("--request names the images and the platform; it can't be combined with --use or --platform")
			}
			request := flagVal(cmd, "request")
			if err := fileValidate(request); err != nil {
				return toError("cannot use the parcel request %q: %w", request, err)
			}
			out, err := resolveString(cmd, "out", "Enter the output parcel file path:", newPathValidate)
			if err != nil {
				return err
			}
			if err := parcel.ExportRequestParcel(request, out, flagVal(cmd, "format")); err != nil {
				return toError("failed to export parcel: %w", err)
			}
			if core.DryRun() {
				return nil
			}
			core.ZBoth.Info().Msgf("Parcel written to %s, its checksum to %s%s.", out, out, core.ParcelChecksumSuffix)
			return nil
		}

		use := flagVal(cmd, "use")
		if !flagChanged(cmd, "use") && !quietMode() {
			u, err := pickComposeToUse(engine.ComposeForNew, "", "export")
			if err != nil {
				return err
			}
			use = u
		}

		out, err := resolveString(cmd, "out", "Enter the output parcel file path:", newPathValidate)
		if err != nil {
			return err
		}

		if err := parcel.ExportParcel(use, out, flagVal(cmd, "platform"), flagVal(cmd, "format")); err != nil {
			return toError("failed to export parcel: %w", err)
		}
		if core.DryRun() {
			return nil
		}
		core.ZBoth.Info().Msgf("Parcel written to %s, its checksum to %s%s.", out, out, core.ParcelChecksumSuffix)
		return nil
	},
}

var parcelImportCmd = &cobra.Command{
	Use:         "import <parcel-file>",
	Annotations: traits(namesNewInstance),
	Args:        cobra.MaximumNArgs(1),
	Short:       "Create a new instance from an air-gap parcel",
	RunE: func(cmd *cobra.Command, args []string) error {
		parcelPath, err := resolvePositionalOrPrompt(args, 0, "Enter the path to the parcel file:")
		if err != nil {
			return err
		}
		if err := fileValidate(parcelPath); err != nil {
			return toError("cannot use parcel file %q: %w", parcelPath, err)
		}

		details := make(map[string]string)
		details["accessAddress"] = core.AddressDefault

		if flagChanged(cmd, "name") {
			details["givenName"] = flagVal(cmd, "name")
			if err := newInstanceValidate(details["givenName"]); err != nil {
				return toError("cannot create instance named %q: %w", details["givenName"], err)
			}
		} else if quietMode() {
			return toError("instance name must be provided via --name in quiet mode")
		} else {
			name, err := prompter.String("Please enter the name of the instance you want to create", newInstanceValidate)
			if err != nil {
				return err
			}
			details["givenName"] = name
		}

		if flagChanged(cmd, "address") {
			details["accessAddress"] = flagVal(cmd, "address")
			if err := addressValidate(details["accessAddress"]); err != nil {
				return toError("cannot accept the address %q: %w", details["accessAddress"], err)
			}
		} else if !quietMode() {
			wantAddr, err := prompter.Confirm("Will this instance have its own web-address?", true)
			if err != nil {
				return err
			}
			if wantAddr {
				addr, err := promptAddress("Please enter the web-address (e.g. https://eln.example.org or http://eln.example.org:4100)")
				if err != nil {
					return err
				}
				details["accessAddress"] = addr
			}
		}

		details["name"] = toSprintf("%s-%s", details["givenName"], core.GetNewUniqueID())

		if err := engine.ImportParcel(parcelPath, details); err != nil {
			return toError("failed to import parcel: %w", err)
		}
		core.ShowDone("Successfully created a new instance from parcel. Once switched on, it can be found at: %s", "", details["accessAddress"])
		return nil
	},
}

var parcelUpgradeCmd = &cobra.Command{
	Use:         "upgrade <parcel-file>",
	Annotations: traits(usesInstance),
	Args:        cobra.MaximumNArgs(1),
	Short:       "Upgrade an existing instance from an air-gap parcel",
	Long: `Upgrade an existing instance with the images of an air-gap parcel; no network
is used. A running instance is turned off for the upgrade, after the parcel is
verified and its images are loaded (a parcel that fails verification leaves the
instance running). Interactively, chemOrc asks before turning the instance
off; in quiet mode it turns it off without asking. Afterwards the instance is
started again with --start (interactively, chemOrc asks).`,
	RunE: func(cmd *cobra.Command, args []string) error {
		parcelPath, err := resolvePositionalOrPrompt(args, 0, "Enter the path to the parcel file:")
		if err != nil {
			return err
		}
		if err := fileValidate(parcelPath); err != nil {
			return toError("cannot use parcel file %q: %w", parcelPath, err)
		}

		givenName, err := targetInstance(cmd)
		if err != nil {
			return err
		}

		if _, shutDown := engine.InstanceShutDownStatus(givenName); !shutDown && !quietMode() {
			goOn, err := prompter.Confirm(toSprintf("%s is running and will be turned off for the upgrade. Go on?", givenName), false)
			if err != nil {
				return err
			}
			if !goOn {
				return errUserExit
			}
		}

		if err := engine.UpgradeFromParcel(parcelPath, givenName); err != nil {
			return toError("failed to upgrade from parcel: %w", err)
		}
		return offerStart(cmd, givenName, startNowQuestion)
	},
}

var parcelImageCmd = &cobra.Command{
	Use:   "image <image>",
	Args:  cobra.MaximumNArgs(1),
	Short: "Build an air-gap parcel of one image (a service's other version)",
	Long: `Build an air-gap parcel that carries one image, e.g. an alternative image of a
service that ` + "`instance settings services list`" + ` offers. On the air-gapped host,
` + "`system maintain parcel load`" + ` loads it and ` + "`instance settings services version`" + `
can then use it. Both hosts must run the same chemOrc version.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		image, err := resolvePositionalOrPrompt(args, 0, "Enter the image (e.g. complat/chemotion:spectra-4.0.1):")
		if err != nil {
			return err
		}
		out, err := resolveString(cmd, "out", "Enter the output parcel file path:", newPathValidate)
		if err != nil {
			return err
		}
		if err := parcel.ExportImageParcel(image, out, flagVal(cmd, "platform"), flagVal(cmd, "format")); err != nil {
			return toError("failed to export the parcel of %s: %w", image, err)
		}
		if core.DryRun() {
			return nil
		}
		core.ZBoth.Info().Msgf("Parcel of %s written to %s, its checksum to %s%s.", image, out, out, core.ParcelChecksumSuffix)
		return nil
	},
}

var parcelLoadCmd = &cobra.Command{
	Use:   "load <parcel-file>",
	Args:  cobra.MaximumNArgs(1),
	Short: "Load the images of an air-gap parcel, without creating or upgrading an instance",
	RunE: func(cmd *cobra.Command, args []string) error {
		parcelPath, err := resolvePositionalOrPrompt(args, 0, "Enter the path to the parcel file:")
		if err != nil {
			return err
		}
		if err := fileValidate(parcelPath); err != nil {
			return toError("cannot use parcel file %q: %w", parcelPath, err)
		}
		images, err := engine.LoadParcel(parcelPath)
		if err != nil {
			return toError("failed to load the parcel: %w", err)
		}
		if core.DryRun() {
			return nil
		}
		core.ZBoth.Info().Msgf("Loaded %s.", strings.Join(images, ", "))
		return nil
	},
}

func init() {
	platformHelp := toSprintf("Platform of the images (%s; default: that of this machine's Docker engine)", strings.Join(core.SupportedPlatforms, " or "))
	parcelImageCmd.Flags().String("out", "", "Output parcel file path")
	parcelImageCmd.Flags().String("platform", "", platformHelp)
	formatHelp := "Format of the parcel: tar.gz (compressed) or tar (default: tar.gz, or tar if the name of the file ends with .tar)"
	parcelImageCmd.Flags().String("format", "", formatHelp)
	parcelAdvancedRootCmd.AddCommand(parcelImageCmd)
	parcelAdvancedRootCmd.AddCommand(parcelLoadCmd)

	parcelRequestCmd.Flags().StringP("name", "n", "", "Name of the instance the parcel is for (defaults to the selected instance)")
	parcelRequestCmd.Flags().String("out", "", "Path of the request file (default: <instance>"+core.ParcelRequestSuffix+")")
	parcelRequestCmd.Flags().String("eln-version", "", "ELN version the parcel brings (default: this chemOrc's, "+core.LatestForThisCLIRelease+"; or the version the instance runs now)")
	parcelRequestCmd.Flags().String("format", "", "Format the parcel shall have: tar.gz (compressed) or tar (default: the exporting machine decides)")
	parcelAdvancedRootCmd.AddCommand(parcelRequestCmd)

	parcelExportCmd.Flags().String("use", core.ComposeEmbedded, composeUseHelp("export the images of"))
	parcelExportCmd.Flags().String("request", "", "Parcel request file from the air-gapped host: export exactly its images, for its platform")
	parcelExportCmd.Flags().String("platform", "", platformHelp)
	parcelExportCmd.Flags().String("format", "", formatHelp)
	parcelExportCmd.Flags().String("out", "", "Output parcel file path")

	parcelImportCmd.Flags().StringP("name", "n", "", "Name for the new instance")
	parcelImportCmd.Flags().String("address", "", "Web-address (or hostname) for accessing the instance")

	parcelUpgradeCmd.Flags().StringP("name", "n", "", "Name of the instance to upgrade (defaults to the selected instance)")

	parcelAdvancedRootCmd.AddCommand(parcelExportCmd)
	parcelAdvancedRootCmd.AddCommand(parcelImportCmd)
	parcelUpgradeCmd.Flags().Bool("start", false, "Start the instance once it is upgraded (default: ask, or don't in quiet mode)")
	parcelAdvancedRootCmd.AddCommand(parcelUpgradeCmd)
}
