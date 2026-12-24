// The instance the dashboard shows: its name and status, and switching to
// another one, which drops everything read for the former and reads the new
// one's.
import { get } from "svelte/store";
import {
  selectedInstanceBackupFreshness,
  selectedInstanceElnVersion,
  selectedInstancePatchFeed,
  selectedInstanceRetired,
  selectedInstanceUpgradeRequired
} from "./app-state.js";
import { errorText, isBusyAnswer, readJSON } from "../util/http-error.js";
import { apiFetch, instancePath } from "./api.js";

const UNKNOWN = "Unknown"; // the status until it is read
const HEALTH_EVERY = 60000; // ms

// areas, users, backups: what is read of the instance (instance-areas,
// users and backups .svelte.js); refreshInstances reads the list of instances
// again; onSwitched is told of another instance before it is read.
export function createSelectedInstance({ notify, areas, users, backups, getCurrentPage, refreshInstances, onSwitched }) {
  let name = $state("");
  let status = $state(UNKNOWN);
  let healthReadAt = 0;

  // drop: what was read for the instance goes, and its answers still on their
  // way are dropped.
  function drop() {
    users.resetForInstanceSwitch();
    backups.resetForInstanceSwitch();
    areas.drop();
    selectedInstanceUpgradeRequired.set("");
    selectedInstanceRetired.set(null);
    selectedInstanceBackupFreshness.set(null);
    selectedInstancePatchFeed.set(null);
    selectedInstanceElnVersion.set("");
    status = UNKNOWN;
  }

  function show(data) {
    // a poll each minute, and at once when the instance goes up or down
    if (data.status !== status || Date.now() - healthReadAt > HEALTH_EVERY) {
      healthReadAt = Date.now();
      areas.read.health(name);
    }
    status = data.status;
    // set when its ELN is below the minimum: the dashboard then offers
    // only upgrade, stop, backups and remove
    const upgraded = !!get(selectedInstanceUpgradeRequired) && !data.upgradeRequired;
    selectedInstanceUpgradeRequired.set(data.upgradeRequired || "");
    // upgraded elsewhere: read what was not asked for before
    if (upgraded && getCurrentPage() === "backups") {
      backups.fetchPlaces();
      backups.fetchBackupEncryption();
    }
    selectedInstanceRetired.set(data.retired || null);
    selectedInstanceBackupFreshness.set(data.backupFreshness || null);
    selectedInstancePatchFeed.set(data.patchFeed || null);
    selectedInstanceElnVersion.set(data.elnVersion || "");
    areas.setFetchState("status", { loading: false, error: "" });
  }

  // An answer for an instance no longer selected is dropped. A status that was
  // never read says why; a poll that fails later keeps the last status.
  async function fetchStatus(asked) {
    const failed = (error) => {
      if (status === UNKNOWN) areas.setFetchState("status", { loading: false, error });
    };
    try {
      const res = await apiFetch(instancePath(asked));
      if (asked !== name) return;
      if (res.ok) {
        const data = await readJSON(res);
        if (asked === name) show(data);
        return;
      }
      let data = null;
      try {
        data = await readJSON(res);
      } catch (e) {
        data = null;
      }
      if (asked === name) failed(errorText(data, `The request failed (HTTP ${res.status}).`));
    } catch (e) {
      console.error(e);
      if (asked === name) failed(e.message);
    }
  }

  // askSwitch has the server switch; it returns whether it did. A failed
  // switch leaves the dashboard on the instance it showed (the server still
  // manages that one) and shows the error.
  async function askSwitch(wanted) {
    const res = await apiFetch(instancePath(wanted, "switch"), { method: "POST" });
    if (res.ok) return true;
    let reason = `HTTP ${res.status}`;
    let data = null;
    try {
      data = await readJSON(res);
      if (data && data.error) reason = errorText(data, reason);
    } catch (e) {
      // not JSON: keep the status
    }
    // the busy answer is already shown by the API client
    if (res.status === 409 && isBusyAnswer(data)) return false;
    // a 400 says the name isn't an instance (any more): the list is stale
    if (res.status === 400) await refreshInstances();
    notify.setError(`Could not switch to ${wanted}: ${reason}`);
    return false;
  }

  // readAll reads the instance just selected, one area after the other, and
  // stops when isCurrent says that another one was chosen meanwhile.
  async function readAll(selected, isCurrent) {
    await fetchStatus(selected);
    if (!isCurrent()) return;
    // The user list only while the Users page is shown: GET .../users runs a
    // full `rails runner` boot (multi-second) and has no reason to run in the
    // background when nobody looks at it.
    if (status === "Up" && getCurrentPage() === "users") {
      await users.fetchUsers(selected);
      if (!isCurrent()) return;
    }
    await areas.readAll(selected, isCurrent);
    if (!isCurrent() || getCurrentPage() !== "backups") return;
    await backups.fetchBackupsList();
    if (!isCurrent()) return;
    await backups.fetchBackupSchedule();
    if (!isCurrent()) return;
    backups.fetchBackupEncryption();
    backups.fetchPlaces();
    backups.fetchBackupRetention();
    await backups.fetchAllInstancesSchedule();
  }

  // switchRun numbers the switches: one that was overtaken by a later one stops
  // reading, so its answers never land in the instance chosen last.
  let switchRun = 0;
  let left = 0; // how often the page was left: a switch asked for before is off

  return {
    get name() {
      return name;
    },
    set name(other) {
      name = other;
    },
    get status() {
      return status;
    },
    fetchStatus,

    // select switches to an instance; it returns whether the dashboard
    // switched. `alreadyActive`: the server said that it manages this one
    // already (the start of the page). It is not asked to switch then: that
    // would write its configuration and log a switch on every reload.
    async select(wanted, alreadyActive = false) {
      notify.setError("");
      notify.setSuccess("");
      notify.setLoading(true);
      let switched = false;
      const leftBefore = left;
      try {
        if (!alreadyActive && !(await askSwitch(wanted))) return false;
        if (left !== leftBefore) return false;
        drop();
        onSwitched();
        const run = ++switchRun;
        name = wanted;
        switched = true;
        await readAll(wanted, () => run === switchRun);
      } catch (e) {
        notify.setError("Error switching instance: " + e.message);
      } finally {
        notify.setLoading(false);
      }
      return switched;
    },

    // leave: no instance is selected any more; a switch still reading stops
    leave() {
      switchRun += 1;
      left += 1;
      drop();
      name = "";
    }
  };
}
