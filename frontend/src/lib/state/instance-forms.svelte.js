// What is typed and chosen in the dialogs that act on an instance: create,
// reset, remove, duplicate, upgrade and the two restores. open...() shows a
// dialog with its form as new, and `bindings` is what instance-actions.js
// reads the forms through when it acts.
import { ADDRESS_PREFIX } from "../util/address-check.js";

const newInstanceForm = () => ({
  name: "",
  address: "http://localhost",
  port: "",
  use: "embedded",
  skipServices: [],
  proxy: true, // false: the new instance is kept out of the reverse proxy
  // the admin account asked for in the form (null: the default one stays);
  // cleared as soon as the request is sent
  admin: null
});

// the safeguards of what destroys data (parity with the CLI): the instance's
// name typed again to confirm; an optional dry-run preview; an explicit force
// on remove
const destructiveForm = () => ({ confirmText: "", dryRun: false, force: false });

const upgradeForm = () => ({
  use: "embedded",
  action: "all", // all | prepare | upgrade-only | pull-only (CLI parity)
  startAfter: false,
  // the "all" action takes a snapshot first unless this is off (CLI: --no-backup)
  takeSnapshot: true
});

// the restore wizard (restore by replacement); the choices start as in the CLI
const wizardForm = () => ({
  step: 1, // 1 source, 2 choices, 3 result
  takeName: true,
  nameWarned: false,
  newName: "",
  moveBackups: true,
  moveSchedules: true,
  removeRetired: false,
  archiveId: "", // "" restores a snapshot
  remote: null, // a restore from a remote place: {kind, stamp, location} (null: from here)
  result: null
});

// restoring a backup's files into a new instance
const restoreBackupForm = () => ({ givenName: "", accessAddress: ADDRESS_PREFIX, port: "", folderFile: "", dbFile: "", dataFile: "" });

// loadSnapshots reads the snapshots the restore wizard offers, and chooses the
// one with the stamp it gets ("": the newest).
export function createInstanceForms({ dialogs, getSelectedInstance, loadSnapshots }) {
  let newInstance = newInstanceForm(); // not shown from here: the dialog has fields of its own
  let duplicateName = $state("");
  const destructive = $state(destructiveForm());
  const upgrade = $state(upgradeForm());
  const wizard = $state(wizardForm());
  // the complete snapshots of the instance (null while loading) and the
  // chosen one's stamp; the newest is preselected, as in the CLI
  const snapshots = $state({ list: null, error: "", chosen: "" });
  const restoreBackup = $state(restoreBackupForm());

  return {
    get duplicateName() {
      return duplicateName;
    },
    set duplicateName(name) {
      duplicateName = name;
    },
    destructive,
    upgrade,
    wizard,
    snapshots,
    restoreBackup,

    openDuplicate() {
      duplicateName = getSelectedInstance() + "-copy";
      dialogs.open.duplicate = true;
    },
    openUpgrade() {
      Object.assign(upgrade, upgradeForm());
      dialogs.open.upgrade = true;
    },
    openReset() {
      Object.assign(destructive, destructiveForm());
      dialogs.open.resetInstance = true;
    },
    openRemove() {
      Object.assign(destructive, destructiveForm());
      dialogs.open.removeInstance = true;
    },
    openRestoreBackup() {
      Object.assign(restoreBackup, restoreBackupForm(), { givenName: getSelectedInstance() });
      dialogs.open.restoreBackup = true;
    },
    // openRestoreWizard restores a snapshot (stamp: the one chosen at first) or
    // (archiveId) an archive, kept here or (remote) at the remote place of its
    // kind.
    openRestoreWizard(archiveId = "", remote = null, stamp = "") {
      Object.assign(wizard, wizardForm(), { archiveId: archiveId || "", remote });
      dialogs.open.restoreWizard = true;
      if (!wizard.archiveId && !wizard.remote) loadSnapshots(stamp);
    },
    // fillNewInstance takes what the dialog's Create sends
    fillNewInstance(form) {
      newInstance = { ...form, admin: form.admin || null, proxy: form.proxy !== false };
    },

    bindings: {
      getDestructiveDryRun: () => destructive.dryRun,
      getRemoveForce: () => destructive.force,
      setShowResetConfirmModal: (show) => (dialogs.open.resetInstance = show),
      setShowRemoveInstanceConfirmModal: (show) => (dialogs.open.removeInstance = show),
      getNewInstanceForm: () => ({ ...newInstance }),
      takeNewInstanceAdmin() {
        const { admin } = newInstance;
        newInstance.admin = null;
        return admin;
      },
      resetNewInstanceForm: () => (newInstance = newInstanceForm()),
      setShowNewInstanceModal: (show) => (dialogs.open.newInstance = show),
      getRestoreInstanceForm: () => ({ ...restoreBackup, accessAddress: restoreBackup.accessAddress.trim() }),
      setShowRestoreBackupModal: (show) => (dialogs.open.restoreBackup = show),
      getDuplicateName: () => duplicateName,
      setShowDuplicateModal: (show) => (dialogs.open.duplicate = show),
      setRollbackSnapshots: (list) => (snapshots.list = list),
      setRollbackSnapshotsError: (error) => (snapshots.error = error),
      getRollbackSnapshot: () => snapshots.chosen,
      setRollbackSnapshot: (stamp) => (snapshots.chosen = stamp),
      getRestoreOptions: () => ({
        takeName: wizard.takeName,
        newName: wizard.newName.trim(),
        moveBackups: wizard.moveBackups,
        moveSchedules: wizard.moveSchedules,
        removeRetired: wizard.removeRetired,
        archiveId: wizard.archiveId,
        remote: wizard.remote
      }),
      setRestoreResult(result) {
        wizard.result = result;
        wizard.step = 3;
      },
      getUpgradeForm: () => ({
        use: upgrade.use,
        action: upgrade.action,
        startAfter: upgrade.startAfter,
        noBackup: upgrade.action === "all" && !upgrade.takeSnapshot
      }),
      setShowUpgradeModal: (show) => (dialogs.open.upgrade = show)
    },
    // reset: the session ended
    reset() {
      destructive.confirmText = "";
    }
  };
}
