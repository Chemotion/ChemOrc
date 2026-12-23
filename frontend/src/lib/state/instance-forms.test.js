import { describe, it, expect, vi, beforeEach } from "vitest";
import { createInstanceForms } from "./instance-forms.svelte.js";
import { createCommandLog } from "./command-log.svelte.js";

describe("the forms of the dialogs that act on an instance", () => {
  let dialogs;
  let loadSnapshots;
  let forms;

  beforeEach(() => {
    dialogs = { open: {} };
    loadSnapshots = vi.fn();
    forms = createInstanceForms({ dialogs, getSelectedInstance: () => "lab", loadSnapshots });
  });

  it("opens each dialog with its form as new", () => {
    forms.openUpgrade();
    forms.upgrade.action = "pull-only";
    forms.upgrade.takeSnapshot = false;
    forms.openUpgrade();
    expect(forms.bindings.getUpgradeForm()).toEqual({ use: "embedded", action: "all", startAfter: false, noBackup: false });

    forms.openRemove();
    Object.assign(forms.destructive, { confirmText: "lab", dryRun: true, force: true });
    forms.openRemove();
    expect(forms.destructive).toEqual({ confirmText: "", dryRun: false, force: false });

    forms.openRestoreBackup();
    forms.restoreBackup.dbFile = "/x";
    forms.openRestoreBackup();
    expect(forms.bindings.getRestoreInstanceForm()).toEqual({ givenName: "lab", accessAddress: "https://", port: "", folderFile: "", dbFile: "", dataFile: "" });

    forms.openDuplicate();
    expect(forms.duplicateName).toBe("lab-copy");
    expect(dialogs.open).toEqual({ upgrade: true, removeInstance: true, restoreBackup: true, duplicate: true });
  });

  it("asks for a snapshot first only when the upgrade does everything", () => {
    forms.upgrade.takeSnapshot = false;
    expect(forms.bindings.getUpgradeForm().noBackup).toBe(true);
    forms.upgrade.action = "prepare";
    expect(forms.bindings.getUpgradeForm().noBackup).toBe(false);
  });

  it("reads the snapshots for a restore from one, not for an archive or a remote place", () => {
    forms.openRestoreWizard("");
    expect(loadSnapshots).toHaveBeenCalledTimes(1);
    expect(loadSnapshots).toHaveBeenLastCalledWith("");
    forms.bindings.setRestoreResult({ message: "ok" });
    expect(forms.wizard.step).toBe(3);
    forms.openRestoreWizard("a1b2");
    expect(forms.wizard).toMatchObject({ step: 1, archiveId: "a1b2", result: null });
    forms.openRestoreWizard("", { kind: "snapshot", stamp: "s" });
    expect(loadSnapshots).toHaveBeenCalledTimes(1);
    forms.openRestoreWizard("", null, "20261220-020000");
    expect(loadSnapshots).toHaveBeenLastCalledWith("20261220-020000");
    forms.openRestoreWizard("", { kind: "snapshot", stamp: "s" });
    forms.wizard.newName = " new ";
    expect(forms.bindings.getRestoreOptions()).toMatchObject({ newName: "new", archiveId: "", remote: { stamp: "s" } });
  });

  it("hands out the admin account of a new instance once, and keeps the rest until it is made", () => {
    const admin = { email: "boss@example.org", password: "pw" };
    forms.fillNewInstance({ name: "lab2", address: "", port: "", use: "", skipServices: ["db"], admin });
    expect(forms.bindings.takeNewInstanceAdmin()).toEqual(admin);
    expect(forms.bindings.takeNewInstanceAdmin()).toBeNull();
    expect(forms.bindings.getNewInstanceForm()).toEqual({ name: "lab2", address: "", port: "", use: "", skipServices: ["db"], admin: null, proxy: true });
    forms.bindings.resetNewInstanceForm();
    expect(forms.bindings.getNewInstanceForm().name).toBe("");
  });
});

describe("the outcome of the command in the log", () => {
  it("has failed by an error while the log is open, until the next command", () => {
    const dialogs = { open: { commandLog: false } };
    const setError = vi.fn();
    const log = createCommandLog({ dialogs, notify: { setError } });
    log.notify.setError("elsewhere");
    expect(log.failed).toBe(false);
    log.bindings.setShowTerminalLogs(true);
    log.notify.setError("");
    expect(log.failed).toBe(false);
    log.notify.setError("stop failed");
    expect(log.failed).toBe(true);
    expect(setError.mock.calls).toEqual([["elsewhere"], [""], ["stop failed"]]);
    log.bindings.setShowTerminalLogs(false);
    expect(log.failed).toBe(true);
    log.bindings.setShowTerminalLogs(true);
    expect(log.failed).toBe(false);
  });
});
