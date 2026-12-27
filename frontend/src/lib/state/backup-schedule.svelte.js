// The schedule of an instance's backups: when snapshots and archives are made
// and when each place is cleaned up, with the changes not saved yet; and the
// schedule of all instances.
import { reportError, readJSON } from "../util/http-error.js";
import { beginRequest, runRequest } from "../util/run-request.js";
import { periodCron, periodLabel, periodNames, periodOf } from "../util/schedule-periods.js";
import { createLoad } from "./load-state.svelte.js";
import { getJSON, instancePath, sendJSON } from "./api.js";

// The places of the backups are the keys of the schedule answer's pruneJobs
// (the API's own list); the prune of a place not read yet is none, and off.
const NO_PRUNE = { enabled: false, cron: "" };

// view is what the page gets; the rest is for the retention, whose Save sends
// the clean-up of its place as a part of the schedule. keptHere, placesInUse:
// where the backups are; refreshLists reads what there is of them again.
export function createBackupSchedule({ notify, getSelectedInstance, keptHere, placesInUse, refreshLists }) {
  let backupScheduleSupported = $state(true);
  let backupCronEnabled = $state(false);
  let backupCronValue = $state("");
  // the prune of each place: {enabled, cron}, and the period its
  // select shows; pruneJobs is its key in the periods table, pruneDefaults
  // the period it starts with (both from the API)
  let prunes = $state({});
  let prunePeriods = $state({});
  let pruneJobs = $state({});
  let pruneDefaults = $state({});
  let archiveCronEnabled = $state(false);
  let archiveCronValue = $state("");
  // the schedule as last read, which the drafts above are compared with
  let saved = $state(null);
  // the archive switch turned the clean-up of the archives here on: that goes
  // with the Save of the schedule, not only with the one of its own block
  let coupledPrune = $state(false);
  // job -> period -> cron expression, as the API sends it with a schedule
  let schedulePeriods = $state({});
  let backupPeriodicity = $state("daily");
  let archivePeriodicity = $state("disabled");
  // whether the scheduled snapshot reads itself through (--verify)
  let snapshotVerify = $state(false);
  // the "all instances" schedule (one crontab block for every instance but
  // retired ones; set on the command line, shown with the instance's own)
  let allSchedule = $state({ snapshotEnabled: false, archiveEnabled: false, prunes: {} });
  const scheduleLoad = createLoad();
  const allScheduleLoad = createLoad();
  let scheduleLoaded = $state(false);
  let allScheduleLoaded = $state(false);

  // Called when the session ends: the all-instances answers are the
  // system's, not the instance's, and go with the login.
  function resetForLogout() {
    allScheduleLoad.reset();
    allSchedule = { snapshotEnabled: false, archiveEnabled: false, prunes: {} };
    allScheduleLoaded = false;
  }

  const getPeriodicityValue = (job, cron, enabled) => periodOf(schedulePeriods, job, cron, enabled);
  const dailyCron = (job) => periodCron(schedulePeriods, job, "daily");
  const periodLabelOf = (job, period) => periodLabel(schedulePeriods, job, period);
  const periodNamesOf = (job) => periodNames(schedulePeriods, job);
  // pruneJob is the key of the prune of place in the periods table;
  // pruneStart the prune as it is turned on without a period of its own.
  const pruneJob = (place) => pruneJobs[place] || "prune";
  const pruneStart = (place) => ({ enabled: true, cron: periodCron(schedulePeriods, pruneJob(place), pruneDefaults[place]) });
  // readPrunes takes the prunes of a schedule answer, and its tables.
  function readPrunes(data) {
    pruneJobs = data.pruneJobs || pruneJobs;
    pruneDefaults = data.pruneDefaults || pruneDefaults;
    const read = {};
    for (const place of Object.keys(pruneJobs)) {
      const p = (data.prunes && data.prunes[place]) || {};
      read[place] = { enabled: !!p.enabled, cron: p.cron || pruneStart(place).cron };
    }
    return read;
  }

  // jobOf is what saving would keep of a job: its expression counts only
  // while it is on.
  const jobOf = (j) => !!(j && j.enabled) && j.cron;
  const scheduleFields = (s) => JSON.stringify([s.snapshotEnabled && [s.snapshotCron, s.snapshotVerify], s.archiveEnabled && s.archiveCron]);
  const draftFields = () => ({ snapshotEnabled: backupCronEnabled, snapshotCron: backupCronValue, snapshotVerify, archiveEnabled: archiveCronEnabled, archiveCron: archiveCronValue });
  const scheduleDirty = () => scheduleLoaded && !!saved && scheduleFields(draftFields()) !== scheduleFields(saved);
  const pruneDirty = (place) => scheduleLoaded && !!saved && !!prunes[place] && jobOf(prunes[place]) !== jobOf(saved.prunes[place]);

  async function fetchBackupSchedule({ keepDrafts = false } = {}) {
    const name = getSelectedInstance();
    if (!name) return;
    await scheduleLoad.load(
      () => getJSON(instancePath(name, "backups", "schedule")),
      (data) => {
        const kept = keepDrafts ? drafts({ fields: true, places: Object.keys(prunes) }) : null;
        scheduleLoaded = true;
        backupScheduleSupported = data.supported;
        backupCronEnabled = data.snapshotEnabled;
        snapshotVerify = data.snapshotVerify || false;
        schedulePeriods = data.periods || {};
        backupCronValue = data.snapshotCron || dailyCron("snapshot");
        prunes = readPrunes(data);
        archiveCronEnabled = data.archiveEnabled || false;
        archiveCronValue = data.archiveCron || dailyCron("archive");
        backupPeriodicity = getPeriodicityValue("snapshot", backupCronValue, backupCronEnabled);
        archivePeriodicity = getPeriodicityValue("archive", archiveCronValue, archiveCronEnabled);
        prunePeriods = Object.fromEntries(Object.keys(pruneJobs).map((place) => [place, getPeriodicityValue(pruneJob(place), prunes[place].cron, prunes[place].enabled)]));
        saved = { ...draftFields(), prunes: Object.fromEntries(Object.entries(prunes).map(([place, p]) => [place, { ...p }])) };
        coupledPrune = false;
        if (kept) reapply(kept);
      }
    );
  }

  // drafts are the changes not saved yet: the schedule's own controls (when
  // asked for), and the clean-up of the places named. reapply puts them back
  // over what was read again, so that saving one part keeps the others.
  function drafts({ fields, places }) {
    return {
      fields: fields && scheduleDirty() ? { ...draftFields(), backupPeriodicity, archivePeriodicity, coupledPrune } : null,
      prunes: places.filter(pruneDirty).map((place) => [place, { ...prunes[place] }, prunePeriods[place]])
    };
  }
  function reapply(kept) {
    if (kept.fields) {
      ({ snapshotVerify, backupPeriodicity, archivePeriodicity, coupledPrune } = kept.fields);
      backupCronEnabled = kept.fields.snapshotEnabled;
      backupCronValue = kept.fields.snapshotCron;
      archiveCronEnabled = kept.fields.archiveEnabled;
      archiveCronValue = kept.fields.archiveCron;
    }
    for (const [place, job, period] of kept.prunes) {
      prunes = { ...prunes, [place]: job };
      prunePeriods = { ...prunePeriods, [place]: period };
    }
  }

  // postSchedule sends a whole schedule of the instance; the answer's body is
  // read by the caller.
  const postSchedule = (name, schedule) =>
    sendJSON(instancePath(name, "backups", "schedule"), "POST", {
      supported: backupScheduleSupported,
      snapshotEnabled: schedule.snapshotEnabled,
      snapshotCron: schedule.snapshotCron,
      snapshotVerify: schedule.snapshotEnabled && schedule.snapshotVerify,
      prunes: schedule.prunes,
      archiveEnabled: schedule.archiveEnabled,
      archiveCron: schedule.archiveCron
    });

  // saveBackupSchedule saves the schedule's own controls. The clean-up times
  // go as they were last read: each is saved in its own block (saveKept), but
  // for the one the archive switch turned on.
  async function saveBackupSchedule() {
    const name = getSelectedInstance();
    if (!name) return;
    const coupled = coupledPrune && prunes["archive-local"] ? { "archive-local": prunes["archive-local"] } : {};
    const schedule = { ...draftFields(), prunes: { ...(saved ? saved.prunes : prunes), ...coupled } };
    const rest = placesInUse().filter((place) => !coupled[place]);
    beginRequest(notify);
    try {
      const res = await postSchedule(name, schedule);
      let data = null;
      if (!res.ok) data = await readJSON(res);
      if (getSelectedInstance() !== name) return;
      const kept = drafts({ fields: false, places: res.ok ? rest : placesInUse() });
      if (res.ok) {
        notify.setSuccess("Backup schedule updated successfully.");
      } else {
        reportError(res, data, notify.setError, "Failed to update backup schedule");
      }
      await fetchBackupSchedule(); // on a refusal the controls go back to what the server has
      if (getSelectedInstance() !== name) return; // the drafts are of the former instance
      reapply(kept);
    } catch (e) {
      notify.setError("Request failed: " + e.message);
      await fetchBackupSchedule();
    } finally {
      notify.setLoading(false);
    }
  }

  // Like the other schedule controls, the archives' period is a draft until
  // saveBackupSchedule: "disabled", a period, or "custom" keeping the
  // expression.
  function handleArchivePeriodicityChange(val) {
    const wasOn = archiveCronEnabled;
    archivePeriodicity = val;
    archiveCronEnabled = val !== "disabled";
    if (archiveCronEnabled) {
      const cron = periodCron(schedulePeriods, "archive", val);
      if (cron) archiveCronValue = cron;
      // turned on, the archives here are cleaned up too, from their starting
      // period on; another period leaves the clean-up as it is
      if (!wasOn && keptHere("archive") && !prunes["archive-local"]?.enabled) {
        prunes = { ...prunes, "archive-local": pruneStart("archive-local") };
        prunePeriods = { ...prunePeriods, "archive-local": pruneDefaults["archive-local"] };
        coupledPrune = true;
      }
    } else if (coupledPrune && saved) {
      prunes = { ...prunes, "archive-local": { ...saved.prunes["archive-local"] } };
      prunePeriods = { ...prunePeriods, "archive-local": getPeriodicityValue(pruneJob("archive-local"), prunes["archive-local"].cron, prunes["archive-local"].enabled) };
      coupledPrune = false;
    }
  }

  async function fetchAllInstancesSchedule() {
    await allScheduleLoad.load(
      () => getJSON("/api/system/backups/schedule"),
      (data) => {
        const { periods, pruneJobs: _jobs, pruneDefaults: _defaults, ...schedule } = data;
        schedulePeriods = periods || schedulePeriods;
        allSchedule = { ...schedule, prunes: readPrunes(data) };
        allScheduleLoaded = true;
      }
    );
  }

  // runAllInstances takes a snapshot, or makes an archive, of every instance
  // but retired ones, going on after a failure.
  async function runAllInstances(what) {
    await runRequest(notify, async () => {
      const res = await sendJSON("/api/system/backups/run", "POST", { job: what });
      const data = await readJSON(res);
      if (res.ok) {
        // (refreshing the list first: it clears the messages)
        await refreshLists();
        const failed = Object.keys(data.failed || {});
        if (failed.length) {
          notify.setError(`The ${what} failed for: ${failed.map((n) => `${n} (${data.failed[n]})`).join(", ")}`);
        } else {
          notify.setSuccess(`The ${what} is done for: ${(data.done || []).join(", ") || "no instance"}.`);
        }
      } else {
        reportError(res, data, notify.setError, `Failed to run the ${what} for all instances`);
      }
    });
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

  // handlePruneChange sets the prune of place: "disabled", a period, or
  // "custom" keeping the expression.
  function handlePruneChange(place, val) {
    const next = { ...prunes[place], enabled: val !== "disabled" };
    const cron = next.enabled && val !== "custom" ? periodCron(schedulePeriods, pruneJob(place), val) : "";
    if (cron) next.cron = cron;
    prunes = { ...prunes, [place]: next };
    prunePeriods = { ...prunePeriods, [place]: val };
  }

  // reset: another instance is selected. The schedule of all instances is the
  // system's and stays.
  function reset() {
    scheduleLoad.reset();
    scheduleLoaded = false;
    saved = null;
    coupledPrune = false;
    backupScheduleSupported = true;
    backupCronEnabled = false;
    backupCronValue = "";
    snapshotVerify = false;
    backupPeriodicity = "daily";
    archiveCronEnabled = false;
    archiveCronValue = "";
    archivePeriodicity = "disabled";
    prunes = {};
    prunePeriods = {};
  }

  const view = {
    get scheduleUnsaved() {
      return scheduleDirty() || (coupledPrune && pruneDirty("archive-local"));
    },
    // the schedule as last read, not the drafts; null before
    get savedSchedule() {
      return saved;
    },
    get coupledPrune() {
      return coupledPrune && pruneDirty("archive-local");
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
    pruneOf: (place) => prunes[place] || NO_PRUNE,
    prunePeriodOf: (place) => prunePeriods[place] || "disabled",
    setPruneCron: (place, cron) => (prunes = { ...prunes, [place]: { ...prunes[place], cron } }),
    pruneJob,
    get archiveCronEnabled() {
      return archiveCronEnabled;
    },
    set archiveCronEnabled(v) {
      archiveCronEnabled = v;
    },
    get archiveCronValue() {
      return archiveCronValue;
    },
    set archiveCronValue(v) {
      archiveCronValue = v;
    },
    get archivePeriodicity() {
      return archivePeriodicity;
    },
    get periods() {
      return schedulePeriods;
    },
    dailyCron,
    periodLabel: periodLabelOf,
    periodNames: periodNamesOf,
    get backupPeriodicity() {
      return backupPeriodicity;
    },
    get allSchedule() {
      return allSchedule;
    },
    get scheduleLoading() { return scheduleLoad.loading; },
    get scheduleError() { return scheduleLoad.error; },
    get scheduleLoaded() { return scheduleLoaded; },
    get allScheduleLoaded() { return allScheduleLoaded; },
    resetForLogout,
    fetchAllInstancesSchedule,
    runAllInstances,
    fetchBackupSchedule,
    saveBackupSchedule,
    handleArchivePeriodicityChange,
    handleBackupPeriodicityChange,
    handlePruneChange
  };

  return { view, reset, pruneDirty, drafts, reapply, postSchedule };
}
