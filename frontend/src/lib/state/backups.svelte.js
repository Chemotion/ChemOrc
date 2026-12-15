// Backup Manager domain (snapshot list, restic archive list, cron schedule),
// extracted out of App.svelte. Runes module — unlike session.js/
// services-configs.js/instance-actions.js, this state is read only by
// BackupsView (a runes CHILD component), never by App.svelte's own markup
// directly, so it's safe to own as `$state` here (see the interop note in
// session.js for why that distinction matters).
import { ask } from "./ask.svelte.js";
import { createArchiveLocationController, newLocationState } from "../util/archive-location.js";
import { reportError } from "../util/http-error.js";
import { createLoad, getJSON } from "./load-state.svelte.js";
import { periodCron, periodLabel, periodNames, periodOf, periodWhen } from "../util/schedule-periods.js";

export function createBackupsState({ backendUrl, notify, getSelectedInstance, getCurrentPage, onArchiveLocationChanged }) {
  let backupsList = $state([]);
  let archivesList = $state([]);
  let activeBackupTab = $state("snapshot");
  let backupScheduleSupported = $state(true);
  let backupCronEnabled = $state(false);
  let backupCronValue = $state("");
  let pruneCronEnabled = $state(false);
  let pruneCronValue = $state("");
  let archiveCronEnabled = $state(false);
  let archiveCronValue = $state("");
  // job -> period -> cron expression, as the API sends it with a schedule
  let schedulePeriods = $state({});
  let backupPeriodicity = $state("daily");
  // whether the scheduled snapshot reads itself through (--verify)
  let snapshotVerify = $state(false);
  let prunePeriodicity = $state("daily");
  // the "all instances" schedule (one crontab block for every instance but
  // retired ones) and the result of the last "all instances" run
  let allSchedule = $state({ snapshotEnabled: false, archiveEnabled: false, pruneEnabled: false });
  let allRunResult = $state(null);
  // the instance's snapshot encryption (GET .../backups/encryption): enabled,
  // keyId, keyStored, keyPath, algorithm, warning. The secret key never
  // comes to the browser; exporting it is `instance backup encryption key
  // export` on the CLI.
  let encryption = $state(null);
  // what a prune keeps (GET .../backups/retention): {keepDays, keepWeekly,
  // keepMonthly}, the defaults, and up to which age the weekly
  // rule applies; retentionDraft is the form's copy
  let retention = $state(null);
  let retentionDraft = $state(null);
  // the last verification of the archive (GET .../backups/verify, key
  // "archive"): {ok, time, reason} or null; a snapshot set's comes with its
  // list entry as `verified`
  let archiveVerification = $state(null);

  // One fetch state per area (see load-state.svelte.js); the *Loaded flags tell
  // "not read yet" from "read, and nothing there".
  const snapshotsLoad = createLoad();
  const archivesLoad = createLoad();
  const verificationLoad = createLoad();
  const scheduleLoad = createLoad();
  const retentionLoad = createLoad();
  const encryptionLoad = createLoad();
  const allScheduleLoad = createLoad();
  // where the instance's archives are kept (see archive-location.js); after
  // a change the archive list and the freshness line are read again
  const archiveLocationState = $state(newLocationState());
  const archiveLocation = createArchiveLocationController({
    backendUrl,
    notify,
    getInstance: getSelectedInstance,
    state: archiveLocationState,
    afterChange: async () => {
      await fetchBackupsList({ keepMessages: true });
      if (onArchiveLocationChanged) await onArchiveLocationChanged();
    }
  });
  let snapshotsLoaded = $state(false);
  let archivesLoaded = $state(false);
  let scheduleLoaded = $state(false);
  let allScheduleLoaded = $state(false);

  // Called when another instance is selected: what was read for the former one
  // goes, and its answers still on their way are dropped. The all-instances
  // schedule is the system's, not the instance's, and stays.
  function resetForInstanceSwitch() {
    for (const l of [snapshotsLoad, archivesLoad, verificationLoad, scheduleLoad, retentionLoad, encryptionLoad]) l.reset();
    backupsList = [];
    archivesList = [];
    snapshotsLoaded = false;
    archivesLoaded = false;
    scheduleLoaded = false;
    encryption = null;
    retention = null;
    retentionDraft = null;
    archiveVerification = null;
    archiveLocation.reset();
  }

  function fetchArchiveVerification() {
    const name = getSelectedInstance();
    if (!name) return Promise.resolve(false);
    return verificationLoad.load(
      () => getJSON(`${backendUrl}/api/instances/${name}/backups/verify`),
      (records) => {
        archiveVerification = (records && records.archive) || null;
      }
    );
  }

  // Reads a snapshot set (target: its stamp) or the archive (target: "")
  // through without restoring it; the result is recorded by the server.
  async function verifyBackup(target) {
    const name = getSelectedInstance();
    if (!name) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/backups/verify`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ target })
      });
      const data = await res.json();
      if (res.ok) {
        // refresh first: the list fetch clears the messages
        await fetchBackupsList();
        await fetchArchiveVerification();
        const what = data.kind === "archive" ? "The archive" : `Snapshot ${data.target}`;
        if (data.ok) {
          notify.setSuccess(`${what} read back intact.`);
        } else {
          notify.setError(`${what} is DAMAGED: ${data.reason}`);
        }
      } else {
        reportError(res, data, notify.setError, "Failed to verify the backup");
      }
    } catch (e) {
      notify.setError("Request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  // fetchBackupsList reads the list of the shown tab. It clears the messages
  // on the page, as any read of its own; after a change (keepMessages) the
  // message of that change stays.
  async function fetchBackupsList({ keepMessages = false } = {}) {
    const name = getSelectedInstance();
    if (!name) return;
    const tab = activeBackupTab;
    notify.setLoading(true);
    if (!keepMessages) {
      notify.setError("");
      notify.setSuccess("");
    }
    try {
      if (tab === "archive") {
        const ok = await archivesLoad.load(
          () => getJSON(`${backendUrl}/api/instances/${name}/backups?type=archive`),
          (list) => {
            archivesList = Array.isArray(list) ? list : [];
            archivesLoaded = true;
          }
        );
        if (ok) await fetchArchiveVerification();
      } else {
        await snapshotsLoad.load(
          () => getJSON(`${backendUrl}/api/instances/${name}/backups?type=${tab}`),
          (list) => {
            backupsList = Array.isArray(list) ? list : [];
            snapshotsLoaded = true;
          }
        );
      }
    } finally {
      notify.setLoading(false);
    }
  }

  function changeBackupTab(tab) {
    activeBackupTab = tab;
    fetchBackupsList();
  }

  async function executeBackupInstance() {
    const name = getSelectedInstance();
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/backup`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ portion: "full" })
      });
      const data = await res.json();
      if (res.ok) {
        notify.setSuccess(data.message || "Instance backup completed successfully");
        if (getCurrentPage() === "instance") {
          await fetchBackupsList({ keepMessages: true });
        }
      } else {
        reportError(res, data, notify.setError, "Failed to backup instance");
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function executePruneBackups() {
    const name = getSelectedInstance();
    if (!name) return;
    const going = backupsList.filter((b) => !b.keep).length;
    const question = `Delete the ${going} snapshot${going === 1 ? "" : "s"} marked PRUNE? They cannot be restored afterwards.`;
    if (!(await ask(question, { action: "Delete", role: "delete", title: "Delete Old Snapshots" }))) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/backups/prune`, { method: "POST" });
      const data = await res.json();
      if (res.ok) {
        notify.setSuccess(data.message || "Backups pruned successfully.");
        await fetchBackupsList({ keepMessages: true });
      } else {
        reportError(res, data, notify.setError, "Failed to prune backups");
      }
    } catch (e) {
      notify.setError("Request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function executeBackupArchive() {
    const name = getSelectedInstance();
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/backup`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ portion: "full", type: "archive" })
      });
      const data = await res.json();
      if (res.ok) {
        notify.setSuccess(data.message || "Instance archive completed successfully");
        await fetchBackupsList({ keepMessages: true });
      } else {
        reportError(res, data, notify.setError, "Failed to archive instance");
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function executePruneArchives() {
    const name = getSelectedInstance();
    const question = "Delete the archives past the retention (those marked PRUNE)? They cannot be restored afterwards.";
    if (!(await ask(question, { action: "Delete", role: "delete", title: "Delete Old Archives" }))) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/backups/prune?type=archive`, { method: "POST" });
      const data = await res.json();
      if (res.ok) {
        notify.setSuccess(data.message || "Restic archives pruned successfully.");
        await fetchBackupsList({ keepMessages: true });
      } else {
        reportError(res, data, notify.setError, "Failed to prune restic archives");
      }
    } catch (e) {
      notify.setError("Request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  const getPeriodicityValue = (job, cron, enabled) => periodOf(schedulePeriods, job, cron, enabled);
  const dailyCron = (job) => periodCron(schedulePeriods, job, "daily");
  const periodLabelOf = (job, period) => periodLabel(schedulePeriods, job, period);
  const periodNamesOf = (job) => periodNames(schedulePeriods, job);
  const dailyWhen = (job) => periodWhen(schedulePeriods, job, "daily");

  async function fetchBackupSchedule() {
    const name = getSelectedInstance();
    if (!name) return;
    await scheduleLoad.load(
      () => getJSON(`${backendUrl}/api/instances/${name}/backups/schedule`),
      (data) => {
        scheduleLoaded = true;
        backupScheduleSupported = data.supported;
        backupCronEnabled = data.snapshotEnabled;
        snapshotVerify = data.snapshotVerify || false;
        schedulePeriods = data.periods || {};
        backupCronValue = data.snapshotCron || dailyCron("snapshot");
        pruneCronEnabled = data.pruneEnabled;
        pruneCronValue = data.pruneCron || dailyCron("prune");
        archiveCronEnabled = data.archiveEnabled || false;
        archiveCronValue = data.archiveCron || dailyCron("archive");
        backupPeriodicity = getPeriodicityValue("snapshot", backupCronValue, backupCronEnabled);
        prunePeriodicity = getPeriodicityValue("prune", pruneCronValue, pruneCronEnabled);
      }
    );
  }

  async function fetchBackupRetention() {
    const name = getSelectedInstance();
    if (!name) return;
    await retentionLoad.load(
      () => getJSON(`${backendUrl}/api/instances/${name}/backups/retention`),
      (data) => {
        retention = data;
        retentionDraft = data ? { ...data.retention } : null;
      }
    );
  }

  function resetRetentionDraft() {
    if (retention) retentionDraft = { ...retention.defaults };
  }

  async function saveBackupRetention() {
    const name = getSelectedInstance();
    if (!name || !retentionDraft) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const body = {};
      for (const [k, v] of Object.entries(retentionDraft)) body[k] = Number(v);
      const res = await fetch(`${backendUrl}/api/instances/${name}/backups/retention`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body)
      });
      const data = await res.json();
      if (res.ok) {
        notify.setSuccess("Backup retention updated.");
        await fetchBackupRetention();
        // the KEEP/PRUNE marks follow the new numbers
        if (activeBackupTab === "snapshot" || activeBackupTab === "archive") await fetchBackupsList({ keepMessages: true });
      } else {
        reportError(res, data, notify.setError, "Failed to update the backup retention");
      }
    } catch (e) {
      notify.setError("Request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function fetchBackupEncryption() {
    const name = getSelectedInstance();
    if (!name) return;
    await encryptionLoad.load(
      () => getJSON(`${backendUrl}/api/instances/${name}/backups/encryption`),
      (data) => {
        encryption = data;
      }
    );
  }

  // setBackupEncryption switches the encryption of new snapshot sets on
  // (keeping the instance's key, or making a new one with newKey) or off.
  // Switching on needs the key-loss warning confirmed first.
  async function setBackupEncryption(enabled, newKey = false) {
    const name = getSelectedInstance();
    if (!name) return;
    if (enabled) {
      const warning = (encryption && encryption.warning) || "";
      const action = newKey ? "Make a new key and encrypt the new snapshots with it?" : "Encrypt the new snapshots?";
      if (!(await ask(`${warning}\n\n${action}`, { action: "Encrypt", role: "start", title: "Encrypt New Snapshots" }))) return;
    } else {
      const question = "Stop encrypting new snapshots? The sets taken so far stay encrypted and still need their key.";
      if (!(await ask(question, { action: "Stop Encrypting", role: "stop", title: "Stop Encrypting" }))) return;
    }
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/backups/encryption`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enabled, newKey, iUnderstandKeyLoss: enabled })
      });
      const data = await res.json();
      if (res.ok) {
        encryption = data;
        notify.setSuccess(enabled ? `New snapshots are encrypted (key ${data.keyId}).` : "New snapshots are no longer encrypted.");
      } else {
        reportError(res, data, notify.setError, "Failed to change the backup encryption");
      }
    } catch (e) {
      notify.setError("Request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function saveBackupSchedule() {
    const name = getSelectedInstance();
    if (!name) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/backups/schedule`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          supported: backupScheduleSupported,
          snapshotEnabled: backupCronEnabled,
          snapshotCron: backupCronValue,
          snapshotVerify: backupCronEnabled && snapshotVerify,
          pruneEnabled: pruneCronEnabled,
          pruneCron: pruneCronValue,
          archiveEnabled: archiveCronEnabled,
          archiveCron: archiveCronValue
        })
      });
      if (res.ok) {
        notify.setSuccess("Backup schedule updated successfully.");
        await fetchBackupSchedule();
      } else {
        const data = await res.json();
        reportError(res, data, notify.setError, "Failed to update backup schedule");
      }
    } catch (e) {
      notify.setError("Request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function handleArchiveScheduleChange(checked) {
    archiveCronEnabled = checked;
    if (checked) {
      archiveCronValue = dailyCron("archive");
      pruneCronEnabled = true;
      pruneCronValue = dailyCron("prune");
      prunePeriodicity = "daily";
    }
    await saveBackupSchedule();
  }

  async function fetchAllInstancesSchedule() {
    await allScheduleLoad.load(
      () => getJSON(`${backendUrl}/api/system/backups/schedule`),
      (data) => {
        const { periods, ...schedule } = data;
        schedulePeriods = periods || schedulePeriods;
        allSchedule = schedule;
        allScheduleLoaded = true;
      }
    );
  }

  // setAllInstancesSchedule turns the daily snapshots, or the daily archives
  // (with their prune), of every instance on or off.
  async function setAllInstancesSchedule(kind, enabled) {
    const next = { ...allSchedule };
    if (kind === "snapshot") {
      next.snapshotEnabled = enabled;
      next.snapshotCron = dailyCron("snapshot");
      if (!enabled) next.snapshotVerify = false;
    } else if (kind === "snapshot-verify") {
      next.snapshotVerify = enabled;
    } else {
      next.archiveEnabled = enabled;
      next.archiveCron = dailyCron("archive");
      next.pruneEnabled = enabled;
      next.pruneCron = dailyCron("prune");
    }
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/system/backups/schedule`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(next)
      });
      if (res.ok) {
        notify.setSuccess("The schedule for all instances was updated.");
        await fetchAllInstancesSchedule();
      } else {
        reportError(res, await res.json(), notify.setError, "Failed to update the schedule for all instances");
      }
    } catch (e) {
      notify.setError("Request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  // runAllInstances runs one job ("snapshot", "archive", "prune-snapshot" or
  // "prune-archive") for every instance but retired ones, going on after a
  // failure. The prunes delete, so they ask first.
  const jobNames = { snapshot: "snapshot", archive: "archive", "prune-snapshot": "snapshot prune", "prune-archive": "archive prune" };
  const pruneAsk = {
    "prune-snapshot": "Delete the snapshots past the retention (those marked PRUNE) of every instance but the retired ones? They cannot be restored afterwards.",
    "prune-archive": "Delete the archives past the retention (those marked PRUNE) of every instance but the retired ones? They cannot be restored afterwards."
  };
  async function runAllInstances(job) {
    if (pruneAsk[job] && !(await ask(pruneAsk[job], { action: "Delete", role: "delete", title: "Delete for All Instances" }))) return;
    const what = jobNames[job] || job;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    allRunResult = null;
    try {
      const res = await fetch(`${backendUrl}/api/system/backups/run`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ job })
      });
      const data = await res.json();
      if (res.ok) {
        allRunResult = data;
        // (refreshing the list first: it clears the messages)
        await fetchBackupsList();
        const failed = Object.keys(data.failed || {});
        if (failed.length) {
          notify.setError(`The ${what} failed for: ${failed.map((n) => `${n} (${data.failed[n]})`).join(", ")}`);
        } else {
          notify.setSuccess(`The ${what} is done for: ${(data.done || []).join(", ") || "no instance"}.`);
        }
      } else {
        reportError(res, data, notify.setError, `Failed to run the ${what} for all instances`);
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  function handleBackupPeriodicityChange(val) {
    if (val === "disabled") {
      backupCronEnabled = false;
    } else {
      backupCronEnabled = true;
      const cron = periodCron(schedulePeriods, "snapshot", val);
      if (cron) backupCronValue = cron;
    }
    backupPeriodicity = val;
  }

  function handlePrunePeriodicityChange(val) {
    if (val === "disabled") {
      pruneCronEnabled = false;
    } else {
      pruneCronEnabled = true;
      const cron = periodCron(schedulePeriods, "prune", val);
      if (cron) pruneCronValue = cron;
    }
    prunePeriodicity = val;
  }

  return {
    get backupsList() {
      return backupsList;
    },
    get archivesList() {
      return archivesList;
    },
    get activeBackupTab() {
      return activeBackupTab;
    },
    get backupScheduleSupported() {
      return backupScheduleSupported;
    },
    get backupCronEnabled() {
      return backupCronEnabled;
    },
    set backupCronEnabled(v) {
      backupCronEnabled = v;
    },
    get snapshotVerify() {
      return snapshotVerify;
    },
    set snapshotVerify(v) {
      snapshotVerify = v;
    },
    get backupCronValue() {
      return backupCronValue;
    },
    set backupCronValue(v) {
      backupCronValue = v;
    },
    get pruneCronEnabled() {
      return pruneCronEnabled;
    },
    set pruneCronEnabled(v) {
      pruneCronEnabled = v;
    },
    get pruneCronValue() {
      return pruneCronValue;
    },
    set pruneCronValue(v) {
      pruneCronValue = v;
    },
    get archiveCronEnabled() {
      return archiveCronEnabled;
    },
    set archiveCronEnabled(v) {
      archiveCronEnabled = v;
    },
    get archiveCronValue() {
      return archiveCronValue;
    },
    dailyCron,
    dailyWhen,
    periodLabel: periodLabelOf,
    periodNames: periodNamesOf,
    get backupPeriodicity() {
      return backupPeriodicity;
    },
    get prunePeriodicity() {
      return prunePeriodicity;
    },
    get allSchedule() {
      return allSchedule;
    },
    get allRunResult() {
      return allRunResult;
    },
    get encryption() {
      return encryption;
    },
    archiveLocation,
    get retention() {
      return retention;
    },
    get retentionDraft() {
      return retentionDraft;
    },
    get archiveVerification() {
      return archiveVerification;
    },
    // fetch states for DataState: loading / error / loaded per area
    get snapshotsLoading() { return snapshotsLoad.loading; },
    get snapshotsError() { return snapshotsLoad.error; },
    get snapshotsLoaded() { return snapshotsLoaded; },
    get archivesLoading() { return archivesLoad.loading; },
    get archivesError() { return archivesLoad.error; },
    get archivesLoaded() { return archivesLoaded; },
    get verificationLoading() { return verificationLoad.loading; },
    get verificationError() { return verificationLoad.error; },
    get scheduleLoading() { return scheduleLoad.loading; },
    get scheduleError() { return scheduleLoad.error; },
    get scheduleLoaded() { return scheduleLoaded; },
    get retentionLoading() { return retentionLoad.loading; },
    get retentionError() { return retentionLoad.error; },
    get encryptionLoading() { return encryptionLoad.loading; },
    get encryptionError() { return encryptionLoad.error; },
    get allScheduleLoading() { return allScheduleLoad.loading; },
    get allScheduleError() { return allScheduleLoad.error; },
    get allScheduleLoaded() { return allScheduleLoaded; },
    resetForInstanceSwitch,
    fetchArchiveVerification,
    verifyBackup,
    fetchBackupRetention,
    saveBackupRetention,
    resetRetentionDraft,
    fetchBackupEncryption,
    setBackupEncryption,
    fetchAllInstancesSchedule,
    setAllInstancesSchedule,
    runAllInstances,
    fetchBackupsList,
    changeBackupTab,
    executeBackupInstance,
    executePruneBackups,
    executeBackupArchive,
    executePruneArchives,
    fetchBackupSchedule,
    saveBackupSchedule,
    handleArchiveScheduleChange,
    handleBackupPeriodicityChange,
    handlePrunePeriodicityChange
  };
}
