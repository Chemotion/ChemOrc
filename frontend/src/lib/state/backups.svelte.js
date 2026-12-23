// Backup Manager domain (snapshot list, restic archive list, cron schedule),
// extracted out of App.svelte. Runes module — unlike session.js/
// services-configs.js/instance-actions.js, this state is read only by
// BackupsView (a runes CHILD component), never by App.svelte's own markup
// directly, so it's safe to own as `$state` here (see the interop note in
// session.js for why that distinction matters).
import { get } from "svelte/store";
import { ask } from "./ask.svelte.js";
import { selectedInstanceUpgradeRequired } from "./app-state.js";
import { createPlaceController, newLocationState } from "../util/backup-place.js";
import { createLocalFolderController, newFolderState } from "../util/backup-folder.js";
import { reportError, readJSON } from "../util/http-error.js";
import { createLoad, getJSON } from "./load-state.svelte.js";
import { periodCron, periodLabel, periodNames, periodOf } from "../util/schedule-periods.js";

// The places of the backups, each with its own retention, are the keys of the
// schedule answer's pruneJobs (the API's own list); the prune of a place not
// read yet is none, and off.
const LOCAL_SNAPSHOTS = "snapshot-local";
const NO_PRUNE = { enabled: false, cron: "" };

// why a half was not saved when the page shows the refusal itself
const BUSY = "another operation is running. Try again when it is done.";

export function createBackupsState({ backendUrl, notify, getSelectedInstance, getCurrentPage, onArchiveLocationChanged, onPlaceChanged }) {
  let backupsList = $state([]);
  let archivesList = $state([]);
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
  // asking and switching the encryption on, while the key-loss warning counts
  let encryptionSwitchingOn = $state(false);
  // job -> period -> cron expression, as the API sends it with a schedule
  let schedulePeriods = $state({});
  let backupPeriodicity = $state("daily");
  let archivePeriodicity = $state("disabled");
  // whether the scheduled snapshot reads itself through (--verify)
  let snapshotVerify = $state(false);
  // the "all instances" schedule (one crontab block for every instance but
  // retired ones; set on the command line, shown with the instance's own)
  let allSchedule = $state({ snapshotEnabled: false, archiveEnabled: false, prunes: {} });
  // the instance's snapshot encryption (GET .../backups/encryption): enabled,
  // keyId, keyStored, keyFile, algorithm, warning. The secret key never
  // comes to the browser; exporting it is `instance backup encryption key
  // export` on the CLI.
  let encryption = $state(null);
  // what a prune keeps (GET .../backups/retention): {keepDays, keepWeekly,
  // keepMonthly}, the defaults, and up to which age the weekly
  // rule applies; retentionDraft is the form's copy
  // (by place: snapshot-local is the one the other places follow until they
  // have their own)
  let retentions = $state({});
  let retentionDrafts = $state({});
  // what is at the remote place of each kind (GET .../backups?type=remote-…)
  let remoteLists = $state({ snapshot: [], archive: [] });
  let remoteLoaded = $state({ snapshot: false, archive: false });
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
  // one per place, made when the place is first asked for
  const retentionLoads = { [LOCAL_SNAPSHOTS]: createLoad() };
  const retentionLoad = (place) => (retentionLoads[place] ||= createLoad());
  const remoteLoads = { snapshot: createLoad(), archive: createLoad() };
  const encryptionLoad = createLoad();
  const allScheduleLoad = createLoad();
  // where the instance's archives are kept (see backup-place.js); after
  // a change the archive list and the freshness line are read again
  const archiveLocationState = $state(newLocationState());
  const archiveLocation = createPlaceController({
    backendUrl,
    notify,
    getInstance: getSelectedInstance,
    state: archiveLocationState,
    afterChange: async () => {
      await fetchBackupsList({ keepMessages: true });
      await afterPlaceChange("archive");
      if (onArchiveLocationChanged) await onArchiveLocationChanged();
    }
  });
  // where the instance's snapshots are kept besides this computer
  const snapshotLocationState = $state(newLocationState("snapshot"));
  const snapshotLocation = createPlaceController({
    backendUrl,
    notify,
    getInstance: getSelectedInstance,
    state: snapshotLocationState,
    afterChange: async () => {
      await fetchBackupsList({ keepMessages: true });
      await afterPlaceChange("snapshot");
    }
  });
  const locations = { snapshot: snapshotLocation, archive: archiveLocation };
  // the folder on this computer of each kind (see backup-folder.js); after
  // a move the lists are read again
  const snapshotFolderState = $state(newFolderState("snapshot"));
  const archiveFolderState = $state(newFolderState("archive"));
  const folders = Object.fromEntries(
    [
      ["snapshot", snapshotFolderState],
      ["archive", archiveFolderState]
    ].map(([kind, state]) => [
      kind,
      createLocalFolderController({ backendUrl, notify, getInstance: getSelectedInstance, state, afterChange: () => fetchBackupsList({ keepMessages: true }) })
    ])
  );

  // after a place changed: the schedule (its jobs follow the places), the
  // list there, and the retention of the places in use are read again. The
  // logins of a place given up are kept aside, so their list changes too.
  async function afterPlaceChange(kind) {
    const name = getSelectedInstance();
    if (onPlaceChanged) onPlaceChanged();
    await fetchBackupSchedule();
    if (getSelectedInstance() !== name) return; // another instance was chosen meanwhile
    remoteLists = { ...remoteLists, [kind]: [] };
    remoteLoaded = { ...remoteLoaded, [kind]: false };
    await fetchRemoteList(kind, { keepMessages: true });
    fetchPlaceRetentions();
  }
  // a refresh of the whole page is running; the number tells it from one
  // of an instance no longer selected
  let refreshing = $state(false);
  let refreshRun = 0;

  // refreshAll reads the lists here and at the remote places again, and what
  // the status of each kind is made of: where the kind is kept, the schedule
  // and the instance's status. Changes that are not saved stay.
  async function refreshAll() {
    const name = getSelectedInstance();
    if (!name || refreshing) return;
    const run = ++refreshRun;
    refreshing = true;
    try {
      const lists = fetchBackupsList();
      await Promise.all(locked() ? [] : [snapshotLocation.fetchPlace(), archiveLocation.fetchPlace()]);
      if (run !== refreshRun || getSelectedInstance() !== name) return;
      await Promise.all([
        lists,
        refreshRemoteLists(),
        fetchBackupSchedule({ keepDrafts: true }),
        fetchAllInstancesSchedule(),
        // the instance's status, which says whether a backup is overdue
        onArchiveLocationChanged && onArchiveLocationChanged()
      ]);
    } finally {
      if (run === refreshRun) refreshing = false;
    }
  }
  let snapshotsLoaded = $state(false);
  let archivesLoaded = $state(false);
  let scheduleLoaded = $state(false);
  let allScheduleLoaded = $state(false);

  // Called when the session ends: the all-instances answers are the
  // system's, not the instance's, and go with the login.
  function resetForLogout() {
    allScheduleLoad.reset();
    allSchedule = { snapshotEnabled: false, archiveEnabled: false, prunes: {} };
    allScheduleLoaded = false;
  }

  // Called when another instance is selected: what was read for the former one
  // goes, and its answers still on their way are dropped. The all-instances
  // schedule is the system's, not the instance's, and stays.
  function resetForInstanceSwitch() {
    for (const l of [snapshotsLoad, archivesLoad, verificationLoad, scheduleLoad, encryptionLoad, ...Object.values(retentionLoads), ...Object.values(remoteLoads)]) l.reset();
    backupsList = [];
    archivesList = [];
    snapshotsLoaded = false;
    archivesLoaded = false;
    scheduleLoaded = false;
    refreshRun++;
    refreshing = false;
    saved = null;
    coupledPrune = false;
    encryption = null;
    retentions = {};
    retentionDrafts = {};
    remoteLists = { snapshot: [], archive: [] };
    remoteLoaded = { snapshot: false, archive: false };
    archiveVerification = null;
    archiveLocation.reset();
    snapshotLocation.reset();
    for (const f of Object.values(folders)) f.reset();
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
      const data = await readJSON(res);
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

  // fetchBackupsList reads the snapshots and the archives on this computer
  // (kind: one of them). It clears the messages on the page, as any read of
  // its own; after a change (keepMessages) the message of that change stays.
  async function fetchBackupsList({ keepMessages = false, kind = "" } = {}) {
    const name = getSelectedInstance();
    if (!name) return;
    notify.setLoading(true);
    if (!keepMessages) {
      notify.setError("");
      notify.setSuccess("");
    }
    try {
      const reads = [];
      if (kind !== "archive") {
        reads.push(
          snapshotsLoad.load(
            () => getJSON(`${backendUrl}/api/instances/${name}/backups?type=snapshot`),
            (list) => {
              backupsList = Array.isArray(list) ? list : [];
              snapshotsLoaded = true;
            }
          )
        );
      }
      if (kind !== "snapshot") {
        reads.push(
          archivesLoad
            .load(
              () => getJSON(`${backendUrl}/api/instances/${name}/backups?type=archive`),
              (list) => {
                archivesList = Array.isArray(list) ? list : [];
                archivesLoaded = true;
              }
            )
            .then((ok) => (ok ? fetchArchiveVerification() : ok))
        );
      }
      await Promise.all(reads);
    } finally {
      notify.setLoading(false);
    }
  }

  // hasRemote: the kind has a remote place (as last read).
  const hasRemote = (kind) => !!(locations[kind].state.place && locations[kind].state.place.location);
  // keptHere: the kind is kept on this computer (no remote place, or both).
  const keptHere = (kind) => !hasRemote(kind) || !!locations[kind].state.place.local;
  // listsRemote: the page shows what is at the remote place of the kind. The
  // archives there are listed only beside the ones here: kept only there, the
  // archives list of the backups call is that same listing.
  const listsRemote = (kind) => hasRemote(kind) && (kind !== "archive" || keptHere("archive"));

  // An instance below the ELN version chemOrc manages refuses (412) to tell
  // its remote places and its encryption, so they are not asked for.
  const locked = () => !!get(selectedInstanceUpgradeRequired);

  // fetchPlaces reads where both kinds are kept, then what is at their
  // remote places and the retention of the places in use.
  async function fetchPlaces() {
    const places = locked() ? [] : [snapshotLocation.fetchPlace(), archiveLocation.fetchPlace()];
    await Promise.all([...places, folders.snapshot.fetchFolder(), folders.archive.fetchFolder()]);
    for (const kind of ["snapshot", "archive"]) {
      fetchRemoteList(kind, { keepMessages: true });
    }
    fetchPlaceRetentions();
  }

  // fetchRemoteList reads what is at the remote place of a kind.
  async function fetchRemoteList(kind, { keepMessages = false } = {}) {
    const name = getSelectedInstance();
    if (!name || !listsRemote(kind)) return false;
    if (!keepMessages) {
      notify.setError("");
      notify.setSuccess("");
    }
    return remoteLoads[kind].load(
      () => getJSON(`${backendUrl}/api/instances/${name}/backups?type=remote-${kind}`),
      (list) => {
        remoteLists = { ...remoteLists, [kind]: Array.isArray(list) ? list : [] };
        remoteLoaded = { ...remoteLoaded, [kind]: true };
      }
    );
  }

  // The "where" of each backup in a list says what the other place has, so a
  // change at one place refreshes the list of the other.
  async function refreshRemoteLists() {
    for (const kind of ["snapshot", "archive"]) await fetchRemoteList(kind, { keepMessages: true });
  }

  // pruneRemote deletes what the remote place of a kind keeps no longer. It
  // resolves with the server's message, false when it failed, and null when it
  // was not asked for.
  async function pruneRemote(kind) {
    const name = getSelectedInstance();
    if (!name || !hasRemote(kind)) return null;
    const going = remoteLists[kind].filter((b) => !b.keep).length;
    const question = `Delete ${oldOnes(going, kind)} at the remote place? They cannot be restored from there afterwards.`;
    if (!(await ask(question, { action: "Delete", role: "delete", title: "Delete Old Backups There" }))) return null;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/backups/prune?type=remote-${kind}`, { method: "POST" });
      const data = await readJSON(res);
      if (res.ok) {
        const message = data.message || `Deleted the old ${kind}s at the remote place.`;
        notify.setSuccess(message);
        await fetchRemoteList(kind, { keepMessages: true });
        await fetchBackupsList({ keepMessages: true, kind: kind });
        return message;
      }
      reportError(res, data, notify.setError, `Failed to delete the old ${kind}s at the remote place`);
    } catch (e) {
      notify.setError("Request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
    return false;
  }

  async function executeBackupInstance() {
    const name = getSelectedInstance();
    if (!name) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/backup`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ portion: "full" })
      });
      const data = await readJSON(res);
      if (res.ok) {
        notify.setSuccess(data.message || "Instance backup completed successfully");
        if (getCurrentPage() === "backups") {
          await fetchBackupsList({ keepMessages: true, kind: "snapshot" });
          // the run sent the set to the remote place too
          await fetchRemoteList("snapshot", { keepMessages: true });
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
    if (!name) return null;
    const going = backupsList.filter((b) => !b.keep).length;
    const question = `Delete ${oldOnes(going, "snapshot")} on this computer? They cannot be restored from this computer afterwards.`;
    if (!(await ask(question, { action: "Delete", role: "delete", title: "Delete Old Snapshots" }))) return null;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/backups/prune`, { method: "POST" });
      const data = await readJSON(res);
      if (res.ok) {
        const message = data.message || "Deleted the old snapshots.";
        notify.setSuccess(message);
        await fetchBackupsList({ keepMessages: true, kind: "snapshot" });
        await fetchRemoteList("snapshot", { keepMessages: true });
        return message;
      }
      reportError(res, data, notify.setError, "Failed to delete the old snapshots");
    } catch (e) {
      notify.setError("Request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
    return false;
  }

  async function executeBackupArchive() {
    const name = getSelectedInstance();
    if (!name) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/backup`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ portion: "full", type: "archive" })
      });
      const data = await readJSON(res);
      if (res.ok) {
        notify.setSuccess(data.message || "Instance archive completed successfully");
        await fetchBackupsList({ keepMessages: true, kind: "archive" });
        // the run made it there, or copied it there
        await fetchRemoteList("archive", { keepMessages: true });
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
    if (!name) return null;
    const where = keptHere("archive") ? "on this computer" : "at the remote place";
    const going = archivesList.filter((a) => !a.keep).length;
    const question = `Delete ${oldOnes(going, "archive")} ${where}? They cannot be restored from there afterwards.`;
    if (!(await ask(question, { action: "Delete", role: "delete", title: "Delete Old Archives" }))) return null;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/backups/prune?type=archive`, { method: "POST" });
      const data = await readJSON(res);
      if (res.ok) {
        const message = data.message || "Deleted the old archives.";
        notify.setSuccess(message);
        await fetchBackupsList({ keepMessages: true, kind: "archive" });
        await fetchRemoteList("archive", { keepMessages: true });
        return message;
      }
      reportError(res, data, notify.setError, "Failed to delete the old archives");
    } catch (e) {
      notify.setError("Request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
    return false;
  }

  const oldOnes = (n, kind) => (n === 1 ? `the 1 old ${kind}` : `the ${n} old ${kind}s`);

  // deleteOld deletes what the next clean-up of the kind would, at each place
  // that has some, asking for each on its own. A failure ends it, so that its
  // message stays.
  async function deleteOld(kind) {
    const name = getSelectedInstance();
    const messages = [];
    const list = kind === "snapshot" ? backupsList : archivesList;
    if (list.some((b) => !b.keep)) {
      const done = await (kind === "snapshot" ? executePruneBackups() : executePruneArchives());
      if (done === false) return;
      if (done) messages.push(done);
    }
    if (getSelectedInstance() === name && listsRemote(kind) && remoteLists[kind].some((b) => !b.keep)) {
      const done = await pruneRemote(kind);
      if (done === false) return;
      if (done) messages.push(done);
    }
    if (messages.length > 1) notify.setSuccess(messages.join(" "));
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
      () => getJSON(`${backendUrl}/api/instances/${name}/backups/schedule`),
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
    fetch(`${backendUrl}/api/instances/${name}/backups/schedule`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        supported: backupScheduleSupported,
        snapshotEnabled: schedule.snapshotEnabled,
        snapshotCron: schedule.snapshotCron,
        snapshotVerify: schedule.snapshotEnabled && schedule.snapshotVerify,
        prunes: schedule.prunes,
        archiveEnabled: schedule.archiveEnabled,
        archiveCron: schedule.archiveCron
      })
    });

  async function fetchBackupRetention(place = LOCAL_SNAPSHOTS) {
    const name = getSelectedInstance();
    if (!name) return;
    await retentionLoad(place).load(
      () => getJSON(`${backendUrl}/api/instances/${name}/backups/retention?place=${place}`),
      (data) => {
        retentions = { ...retentions, [place]: data };
        retentionDrafts = { ...retentionDrafts, [place]: data ? { ...data.retention } : null };
      }
    );
  }

  // placesInUse: the places whose backups exist, as last read: this
  // computer for a kind kept here, the remote place when there is one.
  function placesInUse() {
    const out = [LOCAL_SNAPSHOTS];
    if (keptHere("archive")) out.push("archive-local");
    if (hasRemote("snapshot")) out.push("snapshot-remote");
    if (hasRemote("archive")) out.push("archive-remote");
    return out;
  }

  // fetchPlaceRetentions reads the retention of the places in use but the
  // snapshots on this computer (fetchBackupRetention reads that one).
  function fetchPlaceRetentions() {
    return Promise.all(placesInUse().filter((p) => p !== LOCAL_SNAPSHOTS).map((p) => fetchBackupRetention(p)));
  }

  function resetRetentionDraft(place = LOCAL_SNAPSHOTS) {
    const r = retentions[place];
    if (r) retentionDrafts = { ...retentionDrafts, [place]: { ...r.defaults } };
  }

  const numbersOf = (draft) => Object.fromEntries(Object.entries(draft || {}).map(([k, v]) => [k, Number(v)]));
  function retentionDirty(place) {
    const read = retentions[place];
    const draft = retentionDrafts[place];
    return !!read && !!draft && Object.entries(numbersOf(draft)).some(([k, v]) => v !== read.retention[k]);
  }
  const keptUnsaved = (place) => retentionDirty(place) || pruneDirty(place);

  // saveKept saves how long one place keeps its backups: the numbers (the
  // retention of the place) and when its clean-up runs (part of the schedule).
  // Nothing else of the schedule changes: the rest is sent as it was last
  // read. What did not change is not sent, but for the numbers when nothing
  // did, which gives a place its own retention.
  async function saveKept(place) {
    const name = getSelectedInstance();
    if (!name) return;
    const draft = retentionDrafts[place];
    const cleanUp = pruneDirty(place) ? { ...prunes[place] } : null;
    const numbers = !!draft && (retentionDirty(place) || !cleanUp);
    if (!numbers && !cleanUp) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    // send one half; resolves true when it was saved, else the words of why
    const attempt = async (send, fallback) => {
      try {
        const res = await send();
        if (res.ok) return true;
        let why = "";
        reportError(res, await readJSON(res), (text) => (why = text), fallback);
        return why;
      } catch (e) {
        return "Request failed: " + e.message;
      }
    };
    try {
      const numbersSaved = !numbers
        ? null
        : await attempt(
            () =>
              fetch(`${backendUrl}/api/instances/${name}/backups/retention?place=${place}`, {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify(numbersOf(draft))
              }),
            "Failed to change how long the backups are kept"
          );
      const cleanUpSaved = !cleanUp
        ? null
        : await attempt(() => postSchedule(name, { ...saved, prunes: { ...saved.prunes, [place]: cleanUp } }), "Failed to change when the clean-up runs");
      if (getSelectedInstance() !== name) return;
      const failed = [numbersSaved, cleanUpSaved].filter((r) => typeof r === "string");
      if (cleanUpSaved !== null) {
        const others = placesInUse().filter((p) => p !== place);
        const kept = drafts({ fields: true, places: cleanUpSaved === true ? others : [...others, place] });
        await fetchBackupSchedule();
        if (getSelectedInstance() !== name) return; // the drafts are of the former instance
        reapply(kept);
      }
      if (numbersSaved === true) {
        await fetchBackupRetention(place);
        // the marks follow the new numbers; places without their own follow
        // the snapshots' on this computer
        if (place === LOCAL_SNAPSHOTS) await fetchPlaceRetentions();
      }
      if (numbersSaved === true || cleanUpSaved === true) {
        await fetchBackupsList({ keepMessages: true });
        await refreshRemoteLists();
      }
      if (!failed.length) {
        notify.setSuccess("Saved how long backups are kept.");
      } else if (numbersSaved === true) {
        notify.setError(`The numbers were saved, but the clean-up time was not: ${failed[0] || BUSY}`);
      } else if (cleanUpSaved === true) {
        notify.setError(`The clean-up time was saved, but the numbers were not: ${failed[0] || BUSY}`);
      } else if (failed[0]) {
        notify.setError(failed.join(" "));
      }
    } finally {
      notify.setLoading(false);
    }
  }

  async function fetchBackupEncryption() {
    const name = getSelectedInstance();
    if (!name || locked()) return;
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
    encryptionSwitchingOn = enabled;
    try {
      await switchEncryption(name, enabled, newKey);
    } finally {
      encryptionSwitchingOn = false;
    }
  }

  async function switchEncryption(name, enabled, newKey) {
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
      const data = await readJSON(res);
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

  // saveBackupSchedule saves the schedule's own controls. The clean-up times
  // go as they were last read: each is saved in its own block (saveKept), but
  // for the one the archive switch turned on.
  async function saveBackupSchedule() {
    const name = getSelectedInstance();
    if (!name) return;
    const coupled = coupledPrune && prunes["archive-local"] ? { "archive-local": prunes["archive-local"] } : {};
    const schedule = { ...draftFields(), prunes: { ...(saved ? saved.prunes : prunes), ...coupled } };
    const rest = placesInUse().filter((place) => !coupled[place]);
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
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
      () => getJSON(`${backendUrl}/api/system/backups/schedule`),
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
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/system/backups/run`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ job: what })
      });
      const data = await readJSON(res);
      if (res.ok) {
        // (refreshing the list first: it clears the messages)
        await fetchBackupsList();
        await refreshRemoteLists();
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

  // handlePruneChange sets the prune of place: "disabled", a period, or
  // "custom" keeping the expression.
  function handlePruneChange(place, val) {
    const next = { ...prunes[place], enabled: val !== "disabled" };
    const cron = next.enabled && val !== "custom" ? periodCron(schedulePeriods, pruneJob(place), val) : "";
    if (cron) next.cron = cron;
    prunes = { ...prunes, [place]: next };
    prunePeriods = { ...prunePeriods, [place]: val };
  }

  return {
    snapshotLocation,
    locations,
    folders,
    hasRemote,
    keptHere,
    placesInUse,
    remoteList: (kind) => remoteLists[kind],
    remoteLoaded: (kind) => remoteLoaded[kind],
    remoteLoading: (kind) => remoteLoads[kind].loading,
    remoteError: (kind) => remoteLoads[kind].error,
    retentionOf: (place) => retentions[place] || null,
    draftOf: (place) => retentionDrafts[place] || null,
    retentionLoadingOf: (place) => retentionLoad(place).loading,
    retentionErrorOf: (place) => retentionLoad(place).error,
    fetchPlaces,
    fetchRemoteList,
    listsRemote,
    refreshRemoteLists,
    refreshAll,
    get refreshing() {
      return refreshing;
    },
    pruneRemote,
    deleteOld,
    get backupsList() {
      return backupsList;
    },
    get archivesList() {
      return archivesList;
    },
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
    keptUnsaved,
    saveKept,
    get encryptionSwitchingOn() {
      return encryptionSwitchingOn;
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
    get encryption() {
      return encryption;
    },
    archiveLocation,
    get retention() {
      return retentions[LOCAL_SNAPSHOTS] || null;
    },
    get retentionDraft() {
      return retentionDrafts[LOCAL_SNAPSHOTS] || null;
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
    get retentionLoading() { return retentionLoads[LOCAL_SNAPSHOTS].loading; },
    get retentionError() { return retentionLoads[LOCAL_SNAPSHOTS].error; },
    get encryptionLoading() { return encryptionLoad.loading; },
    get encryptionError() { return encryptionLoad.error; },
    get allScheduleLoaded() { return allScheduleLoaded; },
    resetForInstanceSwitch,
    resetForLogout,
    fetchArchiveVerification,
    verifyBackup,
    fetchBackupRetention,
    resetRetentionDraft,
    fetchBackupEncryption,
    setBackupEncryption,
    fetchAllInstancesSchedule,
    runAllInstances,
    fetchBackupsList,
    executeBackupInstance,
    executePruneBackups,
    executeBackupArchive,
    executePruneArchives,
    fetchBackupSchedule,
    saveBackupSchedule,
    handleArchivePeriodicityChange,
    handleBackupPeriodicityChange,
    handlePruneChange
  };
}
