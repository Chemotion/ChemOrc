// The Backups page: the snapshots and archives of the selected instance here and
// at the remote places, and making, reading back and deleting them. The
// schedule, the retention and the encryption are modules of their own, joined
// here into the one object the page gets.
import { get } from "svelte/store";
import { ask } from "./ask.svelte.js";
import { selectedInstanceUpgradeRequired } from "./app-state.js";
import { createPlaceController, newPlaceState } from "../util/backup-place.js";
import { createLocalFolderController, newFolderState } from "../util/backup-folder.js";
import { reportError, readJSON } from "../util/http-error.js";
import { runRequest } from "../util/run-request.js";
import { createBackupEncryption } from "./backup-encryption.svelte.js";
import { createBackupRetention } from "./backup-retention.svelte.js";
import { createBackupSchedule } from "./backup-schedule.svelte.js";
import { joinState } from "./join-state.js";
import { createLoad } from "./load-state.svelte.js";
import { apiFetch, getJSON, instancePath, sendJSON } from "./api.js";

export function createBackupsState({ notify, getSelectedInstance, getCurrentPage, onArchivePlaceChanged, onPlaceChanged }) {
  let backupsList = $state([]);
  let archivesList = $state([]);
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
  const remoteLoads = { snapshot: createLoad(), archive: createLoad() };
  // where the instance's archives are kept (see backup-place.js); after
  // a change the archive list and the freshness line are read again
  const archivePlaceState = $state(newPlaceState());
  const archivePlace = createPlaceController({
    notify,
    getInstance: getSelectedInstance,
    state: archivePlaceState,
    afterChange: async () => {
      await fetchBackupsList({ keepMessages: true });
      await afterPlaceChange("archive");
      if (onArchivePlaceChanged) await onArchivePlaceChanged();
    }
  });
  // where the instance's snapshots are kept besides this computer
  const snapshotPlaceState = $state(newPlaceState("snapshot"));
  const snapshotPlace = createPlaceController({
    notify,
    getInstance: getSelectedInstance,
    state: snapshotPlaceState,
    afterChange: async () => {
      await fetchBackupsList({ keepMessages: true });
      await afterPlaceChange("snapshot");
    }
  });
  const places = { snapshot: snapshotPlace, archive: archivePlace };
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
      createLocalFolderController({ notify, getInstance: getSelectedInstance, state, afterChange: () => fetchBackupsList({ keepMessages: true }) })
    ])
  );

  let snapshotsLoaded = $state(false);
  let archivesLoaded = $state(false);

  // hasRemote: the kind has a remote place (as last read).
  const hasRemote = (kind) => !!(places[kind].state.place && places[kind].state.place.location);
  // keptHere: the kind is kept on this computer (no remote place, or both).
  const keptHere = (kind) => !hasRemote(kind) || !!places[kind].state.place.local;
  // listsRemote: the page shows what is at the remote place of the kind. The
  // archives there are listed only beside the ones here: kept only there, the
  // archives list of the backups call is that same listing.
  const listsRemote = (kind) => hasRemote(kind) && (kind !== "archive" || keptHere("archive"));

  // An instance below the ELN version chemOrc manages refuses (412) to tell
  // its remote places and its encryption, so they are not asked for.
  const locked = () => !!get(selectedInstanceUpgradeRequired);

  // placesInUse: the places whose backups exist, as last read: this
  // computer for a kind kept here, the remote place when there is one.
  function placesInUse() {
    const out = ["snapshot-local"];
    if (keptHere("archive")) out.push("archive-local");
    if (hasRemote("snapshot")) out.push("snapshot-remote");
    if (hasRemote("archive")) out.push("archive-remote");
    return out;
  }

  // refreshLists reads the lists here, then those at the remote places. The
  // messages go, unless they are to stay.
  async function refreshLists(options) {
    await fetchBackupsList(options);
    await refreshRemoteLists();
  }

  const schedule = createBackupSchedule({ notify, getSelectedInstance, keptHere, placesInUse, refreshLists });
  const retention = createBackupRetention({ notify, getSelectedInstance, schedule, placesInUse, refreshLists });
  const encryption = createBackupEncryption({ notify, getSelectedInstance, locked });
  const { fetchBackupSchedule, fetchAllInstancesSchedule } = schedule.view;
  const { fetchPlaceRetentions } = retention;

  // Called when another instance is selected: what was read for the former one
  // goes, and its answers still on their way are dropped. The all-instances
  // schedule is the system's, not the instance's, and stays.
  function resetForInstanceSwitch() {
    for (const l of [snapshotsLoad, archivesLoad, verificationLoad, ...Object.values(remoteLoads)]) l.reset();
    for (const part of [schedule, retention, encryption]) part.reset();
    backupsList = [];
    archivesList = [];
    snapshotsLoaded = false;
    archivesLoaded = false;
    refreshRun++;
    refreshing = false;
    remoteLists = { snapshot: [], archive: [] };
    remoteLoaded = { snapshot: false, archive: false };
    archiveVerification = null;
    archivePlace.reset();
    snapshotPlace.reset();
    for (const f of Object.values(folders)) f.reset();
  }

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
      await Promise.all(locked() ? [] : [snapshotPlace.fetchPlace(), archivePlace.fetchPlace()]);
      if (run !== refreshRun || getSelectedInstance() !== name) return;
      await Promise.all([
        lists,
        refreshRemoteLists(),
        fetchBackupSchedule({ keepDrafts: true }),
        fetchAllInstancesSchedule(),
        // the instance's status, which says whether a backup is overdue
        onArchivePlaceChanged && onArchivePlaceChanged()
      ]);
    } finally {
      if (run === refreshRun) refreshing = false;
    }
  }
  function fetchArchiveVerification() {
    const name = getSelectedInstance();
    if (!name) return Promise.resolve(false);
    return verificationLoad.load(
      () => getJSON(instancePath(name, "backups", "verify")),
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
    await runRequest(notify, async () => {
      const res = await sendJSON(instancePath(name, "backups", "verify"), "POST", { target });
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
    }, "Request failed: ");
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
            () => getJSON(`${instancePath(name, "backups")}?type=snapshot`),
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
              () => getJSON(`${instancePath(name, "backups")}?type=archive`),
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

  // fetchPlaces reads where both kinds are kept, then what is at their
  // remote places and the retention of the places in use.
  async function fetchPlaces() {
    const reads = locked() ? [] : [snapshotPlace.fetchPlace(), archivePlace.fetchPlace()];
    await Promise.all([...reads, folders.snapshot.fetchFolder(), folders.archive.fetchFolder()]);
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
      () => getJSON(`${instancePath(name, "backups")}?type=remote-${kind}`),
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
    const deleted = await runRequest(notify, async () => {
      const res = await apiFetch(`${instancePath(name, "backups", "prune")}?type=remote-${kind}`, { method: "POST" });
      const data = await readJSON(res);
      if (res.ok) {
        const message = data.message || `Deleted the old ${kind}s at the remote place.`;
        notify.setSuccess(message);
        await fetchRemoteList(kind, { keepMessages: true });
        await fetchBackupsList({ keepMessages: true, kind: kind });
        return message;
      }
      reportError(res, data, notify.setError, `Failed to delete the old ${kind}s at the remote place`);
    }, "Request failed: ");
    return deleted ?? false;
  }

  async function executeBackupInstance() {
    const name = getSelectedInstance();
    if (!name) return;
    await runRequest(notify, async () => {
      const res = await sendJSON(instancePath(name, "backup"), "POST", { portion: "full" });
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
    });
  }

  async function executePruneBackups() {
    const name = getSelectedInstance();
    if (!name) return null;
    const going = backupsList.filter((b) => !b.keep).length;
    const question = `Delete ${oldOnes(going, "snapshot")} on this computer? They cannot be restored from this computer afterwards.`;
    if (!(await ask(question, { action: "Delete", role: "delete", title: "Delete Old Snapshots" }))) return null;
    const deleted = await runRequest(notify, async () => {
      const res = await apiFetch(instancePath(name, "backups", "prune"), { method: "POST" });
      const data = await readJSON(res);
      if (res.ok) {
        const message = data.message || "Deleted the old snapshots.";
        notify.setSuccess(message);
        await fetchBackupsList({ keepMessages: true, kind: "snapshot" });
        await fetchRemoteList("snapshot", { keepMessages: true });
        return message;
      }
      reportError(res, data, notify.setError, "Failed to delete the old snapshots");
    }, "Request failed: ");
    return deleted ?? false;
  }

  async function executeBackupArchive() {
    const name = getSelectedInstance();
    if (!name) return;
    await runRequest(notify, async () => {
      const res = await sendJSON(instancePath(name, "backup"), "POST", { portion: "full", type: "archive" });
      const data = await readJSON(res);
      if (res.ok) {
        notify.setSuccess(data.message || "Instance archive completed successfully");
        await fetchBackupsList({ keepMessages: true, kind: "archive" });
        // the run made it there, or copied it there
        await fetchRemoteList("archive", { keepMessages: true });
      } else {
        reportError(res, data, notify.setError, "Failed to archive instance");
      }
    });
  }

  async function executePruneArchives() {
    const name = getSelectedInstance();
    if (!name) return null;
    // kept only at the remote place, the list is of what is there
    const here = keptHere("archive");
    const where = here ? "on this computer" : "at the remote place";
    const going = archivesList.filter((a) => !a.keep).length;
    const question = `Delete ${oldOnes(going, "archive")} ${where}? They cannot be restored from there afterwards.`;
    if (!(await ask(question, { action: "Delete", role: "delete", title: "Delete Old Archives" }))) return null;
    const deleted = await runRequest(notify, async () => {
      const res = await apiFetch(`${instancePath(name, "backups", "prune")}?type=${here ? "archive" : "remote-archive"}`, { method: "POST" });
      const data = await readJSON(res);
      if (res.ok) {
        const message = data.message || "Deleted the old archives.";
        notify.setSuccess(message);
        await fetchBackupsList({ keepMessages: true, kind: "archive" });
        await fetchRemoteList("archive", { keepMessages: true });
        return message;
      }
      reportError(res, data, notify.setError, "Failed to delete the old archives");
    }, "Request failed: ");
    return deleted ?? false;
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

  return joinState(schedule.view, retention.view, encryption.view, {
    snapshotPlace,
    places,
    folders,
    hasRemote,
    keptHere,
    placesInUse,
    remoteList: (kind) => remoteLists[kind],
    remoteLoaded: (kind) => remoteLoaded[kind],
    remoteLoading: (kind) => remoteLoads[kind].loading,
    remoteError: (kind) => remoteLoads[kind].error,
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
    archivePlace,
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
    resetForInstanceSwitch,
    fetchArchiveVerification,
    verifyBackup,
    fetchBackupsList,
    executeBackupInstance,
    executePruneBackups,
    executeBackupArchive,
    executePruneArchives
  });
}
