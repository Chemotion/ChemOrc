import { describe, it, expect, beforeEach } from "vitest";
import { createDialogs } from "./dialogs.svelte.js";

describe("the open dialogs", () => {
  let loading;
  let workspace;
  let recoverSite;
  let dialogs;
  const openOnes = () => Object.keys(dialogs.open).filter((name) => dialogs.open[name]);

  beforeEach(() => {
    loading = false;
    workspace = { showWorkspaceFileModal: false, workspaceFileEditing: false, closeWorkspaceFileModal: () => (workspace.showWorkspaceFileModal = false) };
    recoverSite = { state: { open: false, working: false }, close: () => (recoverSite.state.open = false) };
    dialogs = createDialogs({ isLoading: () => loading, workspace, recoverSite });
  });

  it("Escape closes one at a time, the topmost first", () => {
    for (const name of ["configEditor", "configDelete", "configRestart", "upgrade"]) dialogs.open[name] = true;
    workspace.showWorkspaceFileModal = true;
    recoverSite.state.open = true;
    const order = [];
    for (let i = 0; i < 6; i++) {
      const before = [...openOnes(), workspace.showWorkspaceFileModal && "file", recoverSite.state.open && "recover"].filter(Boolean);
      dialogs.closeTop();
      const after = [...openOnes(), workspace.showWorkspaceFileModal && "file", recoverSite.state.open && "recover"].filter(Boolean);
      order.push(...before.filter((name) => !after.includes(name)));
    }
    expect(order).toEqual(["upgrade", "file", "configRestart", "configDelete", "configEditor", "recover"]);
  });

  it("one that cannot be closed now stays, and so does what is below it", () => {
    dialogs.open.commandLog = true;
    dialogs.open.upgrade = true;
    loading = true;
    dialogs.closeTop();
    expect(openOnes()).toEqual(["commandLog", "upgrade"]);
    loading = false;
    dialogs.closeTop();
    expect(openOnes()).toEqual(["upgrade"]);
    dialogs.closeTop();
    dialogs.open.newUser = true;
    workspace.showWorkspaceFileModal = workspace.workspaceFileEditing = true;
    dialogs.closeTop();
    expect(workspace.showWorkspaceFileModal).toBe(true);
    expect(openOnes()).toEqual(["newUser"]);
    workspace.showWorkspaceFileModal = false;
    dialogs.closeTop();
    recoverSite.state = { open: true, working: true };
    dialogs.closeTop();
    expect(recoverSite.state.open).toBe(true);
  });

  it("the end of the session closes them all", () => {
    for (const name of Object.keys(dialogs.open)) dialogs.open[name] = true;
    dialogs.closeAll();
    expect(openOnes()).toEqual([]);
  });
});
