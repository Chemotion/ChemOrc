package core

import (
	"os"
	"runtime"
)

// DisplayAvailable reports whether this machine can show the dashboard in a
// browser: macOS and Windows always; Linux when a desktop session sets
// DISPLAY or WAYLAND_DISPLAY, but never inside WSL. It is a variable so
// tests can simulate either case.
var DisplayAvailable = func() bool {
	return displayAvailableOn(runtime.GOOS, os.Getenv)
}

func displayAvailableOn(goos string, env func(string) string) bool {
	switch goos {
	case "darwin", "windows":
		return true
	case "linux":
		if env(WSLDistroEnv) != "" || env(WSLInteropEnv) != "" {
			return false
		}
		return env(EnvDisplay) != "" || env(EnvWayland) != ""
	}
	return false
}

// StartTextMenu reports the stored start choice (cli_state.text_menu in
// chem_orc.yml) and whether one is stored: true means a start without a
// command shows the text menu, false the dashboard.
func StartTextMenu() (textMenu, stored bool) {
	key := JoinKey(StateWord, StartTextMenuKey)
	return Conf.GetBool(key), Conf.IsSet(key)
}

// PersistStartTextMenu stores the start choice the way PersistAccessible
// stores --accessible: set directly, not bound to a flag.
func PersistStartTextMenu(textMenu bool) error {
	if current, stored := StartTextMenu(); stored && current == textMenu {
		return nil
	}
	Conf.Set(JoinKey(StateWord, StartTextMenuKey), textMenu)
	if PendingMigration != "" {
		return nil // the takeover of the chemCLI folder writes chem_orc.yml with it
	}
	return WriteConfig(!ExistingFile(Conf.ConfigFileUsed()))
}
