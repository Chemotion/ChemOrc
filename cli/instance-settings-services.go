package cli

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/spf13/cobra"
)

// servicesInstanceCmd represents the services command
var servicesInstanceCmd = &cobra.Command{
	Use:   "services",
	Short: "Manage modular services (enable/disable) for an instance",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, subItems(cmd, "list", "enable", "disable", "address", "version", "rollback"), "Choose a services operation:")
	},
}

// listServicesCmd lists the instance's services: on or off, the image each
// runs and why, the matrix's other images, the pin and the container state.
var listServicesCmd = &cobra.Command{
	Use:   "list",
	Short: "List the services of an instance: on/off, image, allowed versions, pin and state",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		details, err := compose.ListServiceDetails(instanceName)
		if err != nil {
			return toError("failed to list services for instance %s: %w", instanceName, err)
		}
		lines := append([]string{toSprintf("Services of %s:", instanceName)}, serviceListLines(details)...)
		for _, line := range lines {
			if quietMode() {
				core.ZBoth.Info().Msg(line)
			} else {
				consoleln(line)
			}
		}
		return nil
	},
}

// imageWhyText says why a service runs its image; "" when it is the one the
// ELN release comes with, the usual case.
func imageWhyText(why, reason string) string {
	texts := map[string]string{
		compose.ImageDefault:   "",
		compose.ImagePinned:    "chosen for this instance",
		compose.ImageUnsupport: "chosen for this instance, not a supported image",
		compose.ImagePinBack:   "the release's own image, chosen although it has a known problem",
		compose.ImageKnownBad:  "used because the release's own image has a known problem",
		compose.ImageRefused:   "the image chosen for this instance can't be used",
	}
	text, known := texts[why]
	if !known {
		text = why
	}
	if text != "" && reason != "" {
		text += ": " + reason
	}
	return text
}

// serviceListLines renders the services, a few lines each.
func serviceListLines(details []compose.ServiceDetail) []string {
	var lines []string
	for _, d := range details {
		onOff := map[string]string{core.ServiceHere: "on", core.ServiceElsewhere: "on, from another server", core.ServiceOff: "off"}[d.Source]
		state := d.Runtime.State
		if state == "" {
			state = "no container"
		}
		if d.Runtime.Health != "" {
			state += ", " + d.Runtime.Health
		}
		if d.Source == core.ServiceElsewhere && !d.Enabled {
			lines = append(lines, toSprintf("  %s: %s", d.Name, onOff))
		} else {
			lines = append(lines, toSprintf("  %s: %s, %s", d.Name, onOff, state))
		}
		if d.Address != "" && d.GoesWith == "" {
			label := "    address: "
			if d.Source == core.ServiceOff {
				label = "    came from: "
			}
			lines = append(lines, label+d.Address)
		}
		if d.Unused && d.GoesWith == "" {
			remove := "disable " + d.Name
			if d.Source == core.ServiceElsewhere {
				remove = "address " + d.Name + " " + d.Address
			}
			lines = append(lines, toSprintf("    its container here is not used by the ELN; `%s instance settings services %s` removes it", core.CommandForCLI, remove))
		}
		image := "    runs "
		if !d.Enabled {
			image = "    here it would run "
		}
		image += d.Image
		if d.Product != "" {
			image += " (" + d.Product + ")"
		}
		lines = append(lines, image)
		if why := imageWhyText(d.ImageWhy, d.ImageReason); why != "" {
			lines = append(lines, "    "+why)
		}
		if d.Default != "" && d.Default != d.Image {
			lines = append(lines, "    this ELN release comes with: "+d.Default)
		}
		var others []string
		for _, o := range d.Options {
			if o.Relation == "current" {
				continue
			}
			text := o.Image
			var notes []string
			if o.Product != "" {
				notes = append(notes, o.Product)
			}
			if o.Relation != "" {
				notes = append(notes, o.Relation)
			}
			if len(notes) > 0 {
				text += " (" + strings.Join(notes, ", ") + ")"
			}
			others = append(others, text)
		}
		switch {
		case !d.Movable:
			lines = append(lines, "    changes only with a full ELN upgrade")
		case len(others) > 0:
			lines = append(lines, "    allowed: "+strings.Join(others, "; "))
		}
		if len(d.MovesWith) > 1 {
			lines = append(lines, "    moves together with: "+strings.Join(d.MovesWith, ", "))
		}
		if d.Stops != "" {
			lines = append(lines, "    without it: "+d.Stops)
		}
		if d.PreviousImage != "" {
			lines = append(lines, "    previous: "+d.PreviousImage+" (rollback goes back to it)")
		}
	}
	return lines
}

// addressHere is what `services address` takes for the container of the
// instance.
const addressHere = "here"

// addressServiceCmd says where the ELN gets a service.
var addressServiceCmd = &cobra.Command{
	Use:   "address <service> <address|here>",
	Short: "Let the ELN get a service from another server, or from this instance again",
	Long: `Let the ELN get a service from another server: give the web address the ELN shall use
for it. The service then has no container in this instance. ` + "`here`" + ` brings the
container back.

chemOrc asks the server first whether it is that service and works; the ELN must run for
that. The files the service works on leave this computer, so use a server you trust. A
service of another ELN release may not fit this one. Settings of the converter that belong
to the other server (profile, secret_key) are in ` + "`instance settings config`" + `.

` + "`disable`" + ` keeps the address, and ` + "`enable`" + ` goes back to it.`,
	Args: cobra.MaximumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		service, err := resolveServiceName(instanceName, args)
		if err != nil {
			return err
		}
		target := ""
		if len(args) > 1 {
			target = args[1]
		}
		if target == "" {
			if quietMode() {
				return toError("name the address, or `%s`, as the second argument in quiet mode", addressHere)
			}
			if target, err = prompter.String("Enter the address of "+service+" (or `"+addressHere+"` for this instance)", textValidate); err != nil {
				return err
			}
		}
		use := compose.ServiceUse{Source: core.ServiceHere}
		if target != addressHere {
			address, err := compose.CheckedServiceAddress(instanceName, service, target)
			if err != nil {
				return err
			}
			use = compose.ServiceUse{Source: core.ServiceElsewhere, Address: address}
			if ok, err := confirmServiceAddress(instanceName, service, address); err != nil || !ok {
				return err
			}
		}
		wasRunning := core.InstanceStatus(instanceName) == core.StatusUp
		res, err := compose.SetServiceUse(instanceName, service, use)
		if err != nil {
			return toError("failed to set where %s of %s comes from: %w", service, instanceName, err)
		}
		where := "this instance"
		if use.Address != "" {
			where = use.Address
		}
		core.ShowDone("The ELN of %s gets %s from %s after a restart.", "let the ELN of %s get %s from %s after a restart", instanceName, service, where)
		if res.ElnFileChanged {
			return offerConfigRestart(instanceName, wasRunning, true)
		}
		return nil
	},
}

// confirmServiceAddress says what the server at address answered, and asks
// whether to go on when it doesn't work; quiet mode goes on.
func confirmServiceAddress(instanceName, service, address string) (bool, error) {
	check := compose.ProbeService(instanceName, service, address)
	text := toSprintf("%s at %s: %s.", service, address, check.Text)
	if check.State == compose.CheckWorks || check.State == compose.CheckUnknown {
		core.ZBoth.Info().Msg(text)
		return true, nil
	}
	core.ZBoth.Warn().Msg(text)
	if quietMode() || core.DryRun() {
		return true, nil
	}
	return prompter.Confirm("Use this address anyway?", false)
}

// versionServiceCmd gives one service another image.
var versionServiceCmd = &cobra.Command{
	Use:   "version <service> <image-or-version>",
	Short: "Give one service another image the service matrix allows (eln and worker together)",
	Long: `Give one service another image, one that the service matrix allows for the instance's
ELN release, named as an image or by its product or tag version (e.g. 1.6.0). eln and
worker move together; db and dbupgrade change only with a full ELN upgrade.

The image is pulled (air-gapped: it must already be on the host, e.g. from
` + "`system maintain parcel load`" + `), compose.orc.yml is written again and only that
service is recreated if the instance runs. If it doesn't get healthy, it goes back to
the image it ran before on its own; eln and worker stay on the new one, since it may
have changed the database. A snapshot is taken before eln and worker change; the other
services hold no data and get none. --unsupported pins an image outside the matrix
(asked interactively).`,
	Args: cobra.MaximumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		detail, err := resolveMovableService(instanceName, args, false)
		if err != nil {
			return err
		}
		target := ""
		if len(args) > 1 {
			target = args[1]
		}
		if target == "" {
			if quietMode() {
				return toError("name the image or version as the second argument in quiet mode")
			}
			if target, err = pickServiceTarget(detail); err != nil {
				return err
			}
		}
		image, err := compose.ResolveServiceTarget(instanceName, detail.Name, target)
		if err != nil {
			return err
		}
		unsupported, err := confirmUnsupported(cmd, instanceName, detail.Name, image)
		if err != nil {
			return err
		}
		res, err := compose.ChangeServiceVersion(instanceName, detail.Name, image, unsupported)
		if err := reportServiceChange(res, err); err != nil {
			return err
		}
		noteStaleImages()
		return nil
	},
}

// rollbackServiceCmd gives one service its previous image back.
var rollbackServiceCmd = &cobra.Command{
	Use:   "rollback <service>",
	Short: "Give one service back the image it ran before its last change",
	Long: `Give one service back the image it ran before its last version change
(previous_image in chem_orc.yml), the same way ` + "`version`" + ` changes it: pulled
(air-gapped: from the host), recreated, checked for health and put back if it isn't (eln and worker: after a
snapshot, and never put back on their own).`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		detail, err := resolveMovableService(instanceName, args, true)
		if err != nil {
			return err
		}
		unsupported, err := confirmUnsupported(cmd, instanceName, detail.Name, detail.PreviousImage)
		if err != nil {
			return err
		}
		res, err := compose.RollbackService(instanceName, detail.Name, unsupported)
		if err := reportServiceChange(res, err); err != nil {
			return err
		}
		noteStaleImages()
		return nil
	},
}

// resolveMovableService is the service named by args[0], or picked from those
// that can change on their own (withPrevious: those with an image to go back
// to).
func resolveMovableService(instanceName string, args []string, withPrevious bool) (compose.ServiceDetail, error) {
	details, err := compose.ListServiceDetails(instanceName)
	if err != nil {
		return compose.ServiceDetail{}, toError("failed to list services for instance %s: %w", instanceName, err)
	}
	var names []string
	byName := map[string]compose.ServiceDetail{}
	for _, d := range details {
		byName[d.Name] = d
		if d.Movable && (!withPrevious || d.PreviousImage != "") {
			names = append(names, d.Name)
		}
	}
	if len(args) > 0 && args[0] != "" {
		d, ok := byName[args[0]]
		switch {
		case !ok:
			return d, toError("service %s not found for instance %s", args[0], instanceName)
		case !d.Movable:
			return d, toError("%s of %s changes only with a full ELN upgrade (`instance upgrade`)", d.Name, instanceName)
		case withPrevious && d.PreviousImage == "":
			return d, toError("%s of %s has no previous image to go back to", d.Name, instanceName)
		}
		return d, nil
	}
	if quietMode() {
		return compose.ServiceDetail{}, toError("service name is required in quiet mode (pass it as a positional argument)")
	}
	if len(names) == 0 {
		return compose.ServiceDetail{}, toError("no service of %s has an image to go back to", instanceName)
	}
	name, err := prompter.Select("Choose a service:", names)
	if err != nil {
		return compose.ServiceDetail{}, err
	}
	return byName[name], nil
}

// pickServiceTarget asks for one of the images the matrix allows, or for
// another image (an unsupported pin).
func pickServiceTarget(d compose.ServiceDetail) (string, error) {
	const other = "another image (outside the service matrix)"
	var labels []string
	images := map[string]string{}
	for _, o := range d.Options {
		if o.Relation == "current" {
			continue
		}
		label := o.Image
		if o.Product != "" || o.Relation != "" {
			label += " (" + strings.Trim(o.Product+", "+o.Relation, ", ") + ")"
		}
		labels = append(labels, label)
		images[label] = o.Image
	}
	labels = append(labels, other)
	choice, err := prompter.Select("Choose the image for "+d.Name+" (it runs "+d.Image+"):", labels)
	if err != nil {
		return "", err
	}
	if choice == other {
		return prompter.String("Enter the image (e.g. complat/chemotion:spectra-4.0.1)", textValidate)
	}
	return images[choice], nil
}

// confirmUnsupported is --unsupported, or, interactively, the answer to
// "pin it anyway?" when image is outside the service matrix. Any other
// problem of the pin is returned as it is.
func confirmUnsupported(cmd *cobra.Command, instanceName, service, image string) (bool, error) {
	unsupported, _ := cmd.Flags().GetBool("unsupported")
	if unsupported {
		return true, nil
	}
	errPin := compose.ValidateServicePin(instanceName, service, image, false)
	if errPin == nil {
		return false, nil
	}
	if compose.ValidateServicePin(instanceName, service, image, true) != nil {
		return false, errPin // the matrix is not the only problem
	}
	if quietMode() {
		return false, toError("%w; --unsupported pins it anyway", errPin)
	}
	consoleln(errPin.Error())
	ok, err := prompter.Confirm("Pin "+image+" anyway, as an unsupported image?", false)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, toError("not changed: %s is not in the service matrix", image)
	}
	return true, nil
}

// reportServiceChange tells what a version change or rollback did.
func reportServiceChange(res compose.ServiceChangeResult, err error) error {
	for _, w := range res.Warnings {
		core.ZBoth.Warn().Msg(w)
	}
	if err != nil {
		return err
	}
	core.ZBoth.Info().Msg(res.Message)
	return nil
}

// enableServiceCmd represents the enable service command
var enableServiceCmd = &cobra.Command{
	Use:   "enable <service>",
	Short: "Enable a service for an instance",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		serviceName, err := resolveServiceName(instanceName, args)
		if err != nil {
			return err
		}
		return toggleService(instanceName, serviceName, true)
	},
}

// toggleService turns a service on or off (the table of what the ELN's files
// say about it is engine's: pdftext's file is written or given back there) and
// says so. The ELN reads its files at boot, so when one changed and the
// instance runs, it offers the restart; otherwise it asks for one by hand.
func toggleService(instanceName, serviceName string, enable bool) error {
	verb, failed := "enabled", "enable"
	if !enable {
		verb, failed = "disabled", "disable"
	}
	wasRunning := core.InstanceStatus(instanceName) == core.StatusUp
	res, err := compose.ToggleService(instanceName, serviceName, enable)
	if err != nil {
		return toError("failed to %s service %s for instance %s: %w", failed, serviceName, instanceName, err)
	}
	core.ShowDone("Service %s successfully %s for instance %s. Please restart the instance to apply changes.", "mark service %s %s for instance %s; the instance would need a restart to apply the change", serviceName, verb, instanceName)
	if res.ElnFileChanged {
		core.LogDecision(instanceName, "service restart").Str("service", serviceName).Str("file", res.ElnFile).
			Bool("running", wasRunning).Msg("The ELN reads its file at boot: a restart is offered if the instance runs")
		return offerConfigRestart(instanceName, wasRunning, true)
	}
	return nil
}

// disableServiceCmd represents the disable service command
var disableServiceCmd = &cobra.Command{
	Use:   "disable <service>",
	Short: "Disable a service for an instance",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		serviceName, err := resolveServiceName(instanceName, args)
		if err != nil {
			return err
		}
		return toggleService(instanceName, serviceName, false)
	},
}

// resolveServiceName resolves the single required positional value that has
// no logical default: args[0] (validated against the instance's actual
// service list) if given, otherwise an interactive pick from that same list,
// otherwise an error in quiet mode.
func resolveServiceName(instanceName string, args []string) (string, error) {
	services, err := compose.ListInstanceServices(instanceName)
	if err != nil {
		return "", toError("failed to list services for instance %s: %w", instanceName, err)
	}
	names := make([]string, len(services))
	for i, s := range services {
		names[i] = s.Name
	}
	if len(args) > 0 && args[0] != "" {
		if core.ElementInSlice(args[0], &names) == -1 {
			return "", toError("service %s not found for instance %s (available: %s)", args[0], instanceName, strings.Join(names, ", "))
		}
		return args[0], nil
	}
	if quietMode() {
		return "", toError("service name is required in quiet mode (pass it as a positional argument)")
	}
	return prompter.Select("Choose a service:", names)
}

// getTargetInstance resolves the instance a manage command should act on: the
// --name flag if given (validated), else the currently selected instance.
func getTargetInstance(cmd *cobra.Command) (string, error) {
	if flagChanged(cmd, "name") {
		instanceName := flagVal(cmd, "name")
		all := core.AllInstances()
		if core.ElementInSlice(instanceName, &all) == -1 {
			return "", toError("instance %s does not exist", instanceName)
		}
		if core.InstanceCreating(instanceName) {
			return "", toError("the instance %s is still being created", instanceName)
		}
		return instanceName, nil
	}
	if core.CurrentInstance == "" {
		return "", toError("no instance specified")
	}
	if core.InstanceCreating(core.CurrentInstance) {
		return "", toError("the instance %s is still being created", core.CurrentInstance)
	}
	return core.CurrentInstance, nil
}

func init() {
	listServicesCmd.Flags().StringP("name", "n", "", "Name of the instance")
	enableServiceCmd.Flags().StringP("name", "n", "", "Name of the instance")
	disableServiceCmd.Flags().StringP("name", "n", "", "Name of the instance")
	addressServiceCmd.Flags().StringP("name", "n", "", "Name of the instance")

	for _, c := range []*cobra.Command{versionServiceCmd, rollbackServiceCmd} {
		c.Flags().StringP("name", "n", "", "Name of the instance")
		c.Flags().Bool("unsupported", false, "Accept an image outside the service matrix (logged; default: ask, or refuse in quiet mode)")
	}

	servicesInstanceCmd.AddCommand(listServicesCmd)
	servicesInstanceCmd.AddCommand(enableServiceCmd)
	servicesInstanceCmd.AddCommand(disableServiceCmd)
	servicesInstanceCmd.AddCommand(addressServiceCmd)
	servicesInstanceCmd.AddCommand(versionServiceCmd)
	servicesInstanceCmd.AddCommand(rollbackServiceCmd)

}
