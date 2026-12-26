// Which dialogs of the page are open, and which one Escape closes. The
// workspace file and the recovery of a site keep their own state
// (workspace.svelte.js, recover-site.svelte.js); they take their place in the
// order here.

// Topmost first: later-in-the-page dialogs render on top, and confirms come
// before the editor they belong to.
const ABOVE_WORKSPACE_FILE = ["restoreBackup", "upgrade", "restoreWizard", "duplicate"];
const BELOW_WORKSPACE_FILE = [
  // can be open on top of the config editor (a structured save keeps the
  // editor open, the restart offer sits above it)
  "configRestart",
  "privilegesRestart",
  "networksRestart",
  "addressRestart",
  "configDelete",
  "patch",
  "configEditor",
  "welcomeMessage",
  "resetTwoFactor",
  "deleteUser",
  "removeInstance",
  "resetInstance",
  "newUser"
];
const ALL = ["commandLog", "newInstance", ...ABOVE_WORKSPACE_FILE, ...BELOW_WORKSPACE_FILE];

export function createDialogs({ isLoading, workspace, recoverSite }) {
  const open = $state(Object.fromEntries(ALL.map((name) => [name, false])));

  // held.<name>: true while closing that dialog would lose what was typed
  const held = $state({});

  const own = (name) => ({ open: open[name], closable: !held[name], close: () => (open[name] = false) });

  return {
    // open.<name>: true while that dialog is shown
    open,
    held,
    // closeTop closes the topmost open dialog, the way its close button would.
    // A dialog that can't be closed right now (its close button is hidden or
    // disabled: the command log and the new-instance form while their command
    // runs, the workspace file while it is being edited, one that is held) stays open, and so
    // does everything below it.
    closeTop() {
      const topmostFirst = [
        {
          open: open.commandLog || open.newInstance,
          closable: !isLoading(),
          close: () => {
            open.commandLog = false;
            open.newInstance = false;
          }
        },
        ...ABOVE_WORKSPACE_FILE.map(own),
        {
          open: workspace.showWorkspaceFileModal,
          closable: !workspace.workspaceFileEditing,
          close: () => workspace.closeWorkspaceFileModal()
        },
        ...BELOW_WORKSPACE_FILE.map(own),
        { open: recoverSite.state.open, closable: !recoverSite.state.working, close: () => recoverSite.close() }
      ];
      const top = topmostFirst.find((dialog) => dialog.open);
      if (top && top.closable) top.close();
    },
    // closeAll: the session ended
    closeAll() {
      for (const name of ALL) open[name] = false;
    }
  };
}
