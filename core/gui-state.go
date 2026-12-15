package core

import ()

// GUIStateFilename is the shared state file all headless services write
// into; the connect command reads it by this name.
const GUIStateFilename = ChemOrcStateFilename

// WriteGUIStateFile records the headless session's port and token under the
// shared state file's gui_state section, leaving any other service's section
// (dozzle_state, goaccess_state, ...) untouched.
func WriteGUIStateFile(port int, token string) error {
	return WriteStateSection("gui_state", map[string]any{"port": port, "token": token})
}

// RemoveGUIStateFile removes just the gui_state section; missing file or
// section is not an error.
func RemoveGUIStateFile() {
	RemoveStateSection("gui_state")
}

// ClearGUIState removes the gui_state block from the configuration file under
// the same write lock WriteConfig uses — the previous raw read/modify/write
// raced against concurrent config writes.
func ClearGUIState() error {
	return DeleteConfigKey("gui_state")
}
