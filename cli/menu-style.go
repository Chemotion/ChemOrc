package cli

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// category says what a menu item does, and so what colour it has in the
// interactive menus. A diagnostic item looks and changes nothing, an upgrade
// item upgrades or updates, a changes item changes something, an attention
// item is destructive or hard to undo. A menu (a "▸" item) only leads to
// others and has no colour.
type category int

const (
	catMenu category = iota
	catDiagnostic
	catUpgrade
	catChanges
	catAttention
)

// commandCategories gives every command that does something (every leaf of
// the tree, and `gui`, which starts the dashboard) its category, keyed by
// its path below the root. TestEveryItemHasACategory keeps it in step with
// the tree; a menu command is not listed and is catMenu.
var commandCategories = map[string]category{
	"on":      catChanges,
	"off":     catChanges,
	"restart": catChanges,
	"switch":  catChanges,

	"gui":          catChanges,
	"gui connect":  catDiagnostic,
	"gui headless": catChanges,

	"instance check status":   catDiagnostic,
	"instance check logs":     catDiagnostic,
	"instance check log-dump": catDiagnostic,
	"instance check backups":  catDiagnostic,

	"instance backup list":                  catDiagnostic,
	"instance backup snapshot":              catChanges,
	"instance backup archive":               catChanges,
	"instance backup schedule":              catChanges,
	"instance backup prune":                 catAttention,
	"instance backup restore":               catAttention,
	"instance backup encryption status":     catDiagnostic,
	"instance backup encryption on":         catAttention,
	"instance backup encryption off":        catChanges,
	"instance backup encryption key export": catDiagnostic,

	"instance settings backups archives show":         catDiagnostic,
	"instance settings backups archives test":         catDiagnostic,
	"instance settings backups archives folder":       catChanges,
	"instance settings backups archives set":          catChanges,
	"instance settings backups archives both":         catChanges,
	"instance settings backups archives remote-only":  catChanges,
	"instance settings backups archives local":        catChanges,
	"instance settings backups snapshots show":        catDiagnostic,
	"instance settings backups snapshots test":        catDiagnostic,
	"instance settings backups snapshots folder":      catChanges,
	"instance settings backups snapshots set":         catChanges,
	"instance settings backups snapshots both":        catChanges,
	"instance settings backups snapshots remote-only": catChanges,
	"instance settings backups snapshots local":       catChanges,
	"instance settings config list":                   catDiagnostic,
	"instance settings config view":                   catDiagnostic,
	"instance settings config set":                    catChanges,
	"instance settings config test-mail":              catDiagnostic,
	"instance settings config delete":                 catChanges,

	"instance settings services list":     catDiagnostic,
	"instance settings services enable":   catChanges,
	"instance settings services disable":  catChanges,
	"instance settings services address":  catChanges,
	"instance settings services version":  catUpgrade,
	"instance settings services rollback": catChanges,

	"instance settings address": catChanges,

	"instance settings privileges minimal":  catChanges,
	"instance settings privileges standard": catChanges,

	"instance settings networks shared":   catChanges,
	"instance settings networks per-link": catChanges,

	"instance settings patch list":      catDiagnostic,
	"instance settings patch available": catDiagnostic,
	"instance settings patch add":       catChanges,
	"instance settings patch revert":    catChanges,
	"instance settings patch reset":     catAttention,

	"instance users list":      catDiagnostic,
	"instance users describe":  catDiagnostic,
	"instance users create":    catChanges,
	"instance users update":    catChanges,
	"instance users unlock":    catChanges,
	"instance users reset-2fa": catChanges,
	"instance users delete":    catAttention,

	"instance upgrade": catUpgrade,

	"instance new duplicate local":  catChanges,
	"instance new duplicate remote": catChanges,
	"instance maintain files in":    catChanges,
	"instance maintain files out":   catDiagnostic,

	"instance maintain console shell": catChanges,
	"instance maintain console rails": catChanges,
	"instance maintain console psql":  catChanges,
	"instance maintain reset":         catAttention,
	"instance maintain remove":        catAttention,

	"instance new fresh":       catChanges,
	"instance new from-backup": catChanges,

	"system instances":       catDiagnostic,
	"system check info":      catDiagnostic,
	"system check log":       catDiagnostic,
	"system check addresses": catDiagnostic,

	"system plugins proxy status":                catDiagnostic,
	"system plugins proxy configure":             catChanges,
	"system plugins proxy start":                 catChanges,
	"system plugins sign-in shibboleth status":   catDiagnostic,
	"system plugins sign-in oidc show":           catDiagnostic,
	"system plugins sign-in oidc set":            catChanges,
	"system plugins sign-in oidc test":           catDiagnostic,
	"system plugins sign-in oidc disable":        catChanges,
	"system plugins sign-in shibboleth apache":   catChanges,
	"system plugins sign-in shibboleth idp":      catChanges,
	"system plugins sign-in shibboleth register": catChanges,
	"system plugins sign-in shibboleth sign-in":  catChanges,
	"system plugins sign-in shibboleth app-id":   catChanges,
	"system plugins sign-in shibboleth check":    catDiagnostic,
	"system plugins proxy stop":                  catChanges,
	"system plugins proxy remove":                catAttention,
	"system plugins alerts status":               catDiagnostic,
	"system plugins alerts mail":                 catChanges,
	"system plugins alerts webhook":              catChanges,
	"system plugins alerts test":                 catDiagnostic,
	"system plugins alerts remove":               catChanges,
	"system plugins dozzle status":               catDiagnostic,
	"system plugins dozzle configure":            catChanges,
	"system plugins dozzle start":                catChanges,
	"system plugins dozzle stop":                 catChanges,
	"system plugins goaccess status":             catDiagnostic,
	"system plugins goaccess configure":          catChanges,
	"system plugins goaccess start":              catChanges,
	"system plugins goaccess stop":               catChanges,
	"system plugins glances status":              catDiagnostic,
	"system plugins glances configure":           catChanges,
	"system plugins glances start":               catChanges,
	"system plugins glances stop":                catChanges,

	"system history list":    catDiagnostic,
	"system history show":    catDiagnostic,
	"system history diff":    catDiagnostic,
	"system history enable":  catChanges,
	"system history disable": catChanges,
	"system history restore": catAttention,
	"system history prune":   catAttention,

	"system telemetry status":   catDiagnostic,
	"system telemetry preview":  catDiagnostic,
	"system completion enable":  catChanges,
	"system completion disable": catChanges,
	"system telemetry enable":   catChanges,
	"system telemetry disable":  catChanges,
	"system telemetry register": catChanges,
	"system telemetry send":     catChanges, // hidden: run by the daily job

	"system maintain cleanup":                 catAttention,
	"system maintain check-installation":      catDiagnostic, // hidden: run by the daily job
	"system maintain update":                  catUpgrade,
	"system maintain parcel request":          catDiagnostic,
	"system maintain parcel export":           catDiagnostic,
	"system maintain parcel import":           catChanges,
	"system maintain parcel upgrade":          catChanges,
	"system maintain parcel image":            catDiagnostic,
	"system maintain parcel load":             catChanges,
	"system maintain files list":              catDiagnostic,
	"system maintain files view":              catDiagnostic,
	"system maintain files edit":              catChanges,
	"system maintain support-bundle":          catDiagnostic,
	"system maintain credentials status":      catDiagnostic,
	"system maintain credentials copy":        catChanges,
	"system maintain credentials acknowledge": catChanges,
	"system maintain credentials forget":      catAttention,
	"system maintain uninstall":               catAttention,
}

// itemCategory is the category of a menu item: that of the command it
// opens, except that the state of the instance wins: `upgrade` is a matter
// of attention for an instance below ELN 4, which must be upgraded before
// chemOrc manages it again.
func itemCategory(it menuItem) category {
	path := strings.Join(it.args, " ")
	cat := categoryOfPath(path)
	if path == "instance upgrade" && core.CurrentInstance != "" && core.RefuseBelowMinimumELN(core.CurrentInstance) != nil {
		return catAttention
	}
	return cat
}

// categoryColor is the colour of a category, "" for a menu. Accessible mode
// uses the Okabe-Ito palette instead of the terminal's blue, green, yellow
// and red.
func categoryColor(cat category, accessible bool) string {
	switch cat {
	case catDiagnostic:
		return pick(accessible, core.AccessibleColorDiagnostic, core.MenuColorDiagnostic)
	case catUpgrade:
		return pick(accessible, core.AccessibleColorUpgrade, core.MenuColorUpgrade)
	case catChanges:
		return pick(accessible, core.AccessibleColorChanges, core.MenuColorChanges)
	case catAttention:
		return pick(accessible, core.AccessibleColorAttention, core.MenuColorAttention)
	}
	return ""
}

func pick(first bool, a, b string) string {
	if first {
		return a
	}
	return b
}

// categoryMarker is the marker that goes before an item in accessible mode,
// "" for a menu.
func categoryMarker(cat category) string {
	switch cat {
	case catDiagnostic:
		return core.MarkerDiagnostic
	case catUpgrade:
		return core.MarkerUpgrade
	case catChanges:
		return core.MarkerChanges
	case catAttention:
		return core.MarkerAttention
	}
	return ""
}

// styleText renders text for a category: in accessible mode behind its
// marker, in its colour unless the terminal has none.
func styleText(text string, cat category, accessible bool) string {
	if accessible {
		if marker := categoryMarker(cat); marker != "" {
			text = marker + " " + text
		}
	}
	color := categoryColor(cat, accessible)
	if color == "" || core.NoColorTerminal() {
		return text
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render(text)
}

// menuLabel is how an item is shown in an interactive menu: its label in the
// colour of its category (plain on a terminal without colour), and in
// accessible mode behind the marker of its category.
func menuLabel(it menuItem) string {
	return styleText(it.label, itemCategory(it), core.AccessibleRun())
}

// helpName is a command's name in the list of commands of --help, styled like
// a menu item and padded to the width cobra aligns the descriptions at (wider
// by the marker in accessible mode).
func helpName(c *cobra.Command) string {
	accessible := core.AccessibleRun() || accessibleFlagGiven()
	cat := categoryOfPath(commandPath(c))
	width := c.NamePadding()
	if accessible {
		width += len(core.MarkerChanges) + 1
	}
	text := styleText(c.Name(), cat, accessible)
	if accessible && categoryMarker(cat) == "" {
		text = strings.Repeat(" ", len(core.MarkerChanges)+1) + text // line up with the marked names
	}
	// pad by the visible width: the colour codes of text don't count
	visible := len(c.Name())
	if accessible {
		visible += len(core.MarkerChanges) + 1
	}
	return text + strings.Repeat(" ", max(0, width-visible))
}

// accessibleFlagGiven reports whether --accessible was passed on this command
// line: --help is answered before the flags are applied to the configuration.
func accessibleFlagGiven() bool {
	flag := rootCmd.Flag("accessible")
	return flag != nil && flag.Changed && flag.Value.String() == "true"
}

// categoryOfPath is the category of the command at path; a menu is catMenu.
func categoryOfPath(path string) category {
	return commandCategories[path]
}

func init() {
	// Colour the names in the list of commands of every --help.
	cobra.AddTemplateFunc("helpName", helpName)
	rootCmd.SetUsageTemplate(strings.ReplaceAll(rootCmd.UsageTemplate(), "{{rpad .Name .NamePadding }}", "{{helpName .}}"))
}
