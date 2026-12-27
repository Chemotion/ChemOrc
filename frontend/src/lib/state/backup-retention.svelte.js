// How long each place keeps its backups: the numbers, and with them when the
// clean-up of the place runs, which is a part of the schedule.
import { reportError, readJSON } from "../util/http-error.js";
import { beginRequest } from "../util/run-request.js";
import { createLoad } from "./load-state.svelte.js";
import { getJSON, instancePath, sendJSON } from "./api.js";

const LOCAL_SNAPSHOTS = "snapshot-local";

// why a half was not saved when the page shows the refusal itself
const BUSY = "another operation is running. Try again when it is done.";

// view is what the page gets. schedule: the one of backup-schedule.svelte.js;
// refreshLists reads what there is of the backups again.
export function createBackupRetention({ notify, getSelectedInstance, schedule, placesInUse, refreshLists }) {
  // what a prune keeps (GET .../backups/retention): {keepDays, keepWeekly,
  // keepMonthly}, the defaults, and up to which age the weekly
  // rule applies; retentionDraft is the form's copy
  // (by place: snapshot-local is the one the other places follow until they
  // have their own)
  let retentions = $state({});
  let retentionDrafts = $state({});
  // one per place, made when the place is first asked for
  const retentionLoads = { [LOCAL_SNAPSHOTS]: createLoad() };
  const retentionLoad = (place) => (retentionLoads[place] ||= createLoad());

  async function fetchBackupRetention(place = LOCAL_SNAPSHOTS) {
    const name = getSelectedInstance();
    if (!name) return;
    await retentionLoad(place).load(
      () => getJSON(`${instancePath(name, "backups", "retention")}?place=${place}`),
      (data) => {
        retentions = { ...retentions, [place]: data };
        retentionDrafts = { ...retentionDrafts, [place]: data ? { ...data.retention } : null };
      }
    );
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
  const keptUnsaved = (place) => retentionDirty(place) || schedule.pruneDirty(place);

  // saveKept saves how long one place keeps its backups: the numbers (the
  // retention of the place) and when its clean-up runs (part of the schedule).
  // Nothing else of the schedule changes: the rest is sent as it was last
  // read. What did not change is not sent, but for the numbers when nothing
  // did, which gives a place its own retention.
  async function saveKept(place) {
    const name = getSelectedInstance();
    if (!name) return;
    const draft = retentionDrafts[place];
    const cleanUp = schedule.pruneDirty(place) ? { ...schedule.view.pruneOf(place) } : null;
    const numbers = !!draft && (retentionDirty(place) || !cleanUp);
    if (!numbers && !cleanUp) return;
    // the rest of the schedule as it is now: another instance can be chosen,
    // and its schedule read, while the numbers are sent
    const saved = schedule.view.savedSchedule;
    beginRequest(notify);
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
              sendJSON(`${instancePath(name, "backups", "retention")}?place=${place}`, "POST", numbersOf(draft)),
            "Failed to change how long the backups are kept"
          );
      const cleanUpSaved = !cleanUp
        ? null
        : await attempt(
            () => schedule.postSchedule(name, { ...saved, prunes: { ...saved.prunes, [place]: cleanUp } }),
            "Failed to change when the clean-up runs"
          );
      if (getSelectedInstance() !== name) return;
      const failed = [numbersSaved, cleanUpSaved].filter((r) => typeof r === "string");
      if (cleanUpSaved !== null) {
        const others = placesInUse().filter((p) => p !== place);
        const kept = schedule.drafts({ fields: true, places: cleanUpSaved === true ? others : [...others, place] });
        await schedule.view.fetchBackupSchedule();
        if (getSelectedInstance() !== name) return; // the drafts are of the former instance
        schedule.reapply(kept);
      }
      if (numbersSaved === true) {
        await fetchBackupRetention(place);
        // the marks follow the new numbers; places without their own follow
        // the snapshots' on this computer
        if (place === LOCAL_SNAPSHOTS) await fetchPlaceRetentions();
      }
      if (numbersSaved === true || cleanUpSaved === true) {
        await refreshLists({ keepMessages: true });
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

  // reset: another instance is selected
  function reset() {
    for (const l of Object.values(retentionLoads)) l.reset();
    retentions = {};
    retentionDrafts = {};
  }

  const view = {
    retentionOf: (place) => retentions[place] || null,
    draftOf: (place) => retentionDrafts[place] || null,
    retentionLoadingOf: (place) => retentionLoad(place).loading,
    retentionErrorOf: (place) => retentionLoad(place).error,
    keptUnsaved,
    saveKept,
    get retention() {
      return retentions[LOCAL_SNAPSHOTS] || null;
    },
    get retentionDraft() {
      return retentionDrafts[LOCAL_SNAPSHOTS] || null;
    },
    get retentionLoading() { return retentionLoads[LOCAL_SNAPSHOTS].loading; },
    get retentionError() { return retentionLoads[LOCAL_SNAPSHOTS].error; },
    fetchBackupRetention,
    resetRetentionDraft
  };

  return { view, reset, fetchPlaceRetentions };
}
