// Rebuild every instance of a site from its backups (`instance new
// from-backup --scan`, `--archive-location` and `--snapshot-location`): the
// dashboard's side of
// /api/system/recovery. Three steps: where the backups are (a folder on the
// machine chemOrc runs on, or a bucket or server), the instances found with
// the choices, and the result for each instance. The server keeps nothing
// between the steps, so the place (with its credentials) is sent again with
// the run; it stays in this state only until the dialog is closed or the run
// is done. A runes module: read by RecoverSiteModal, a runes child.

import { newLocationState, requestBody, schemeOf, clearSecrets, storedFor } from "../util/backup-place.js";
import { errorText, isBusyAnswer, readAnswer } from "../util/http-error.js";
import { getJSON } from "./load-state.svelte.js";
import { startPlaceWait, endPlaceWait } from "./place-wait.svelte.js";

export function createRecoverSite({ backendUrl, afterRecovered }) {
  const state = $state({
    open: false,
    step: "where", // where | sources | result
    mode: "folder", // folder | location (archives) | snapshots (at a place)
    folder: "",
    // a copy of the credentials file of the installation that made the
    // backups (a path on the machine chemOrc runs on): it has the logins,
    // passwords and keys; read for the recovery only
    credentialsFile: "",
    // the form of a location (backup-place.js); place has the storages
    where: newLocationState(),
    storagesError: "",
    working: false,
    error: "",
    // step 2: what the scan found, and the choices
    sources: [],
    canAdoptInstallation: false,
    chosen: {}, // name -> ticked
    stamps: {}, // name -> the snapshot to rebuild from
    recreateSchedules: true,
    copyBackups: true,
    adoptInstallation: false,
    keyPaths: {}, // key id -> path of its key file on the machine chemOrc runs on
    missingKeyIds: [],
    // step 3
    result: null // {outcomes, failed}
  });

  function clearCredentials() {
    clearSecrets(state.where);
    state.where.needsPassword = false;
  }

  // opening numbers the dialog's openings and closings: the answer of a request
  // made before is dropped, so it never moves a dialog that was closed or
  // opened again.
  let opening = 0;

  function reset() {
    opening += 1;
    endPlaceWait();
    clearCredentials();
    state.step = "where";
    state.mode = "folder";
    state.folder = "";
    state.where.location = "";
    state.credentialsFile = "";
    state.working = false;
    state.where.working = false;
    state.error = "";
    state.sources = [];
    state.canAdoptInstallation = false;
    state.chosen = {};
    state.stamps = {};
    state.recreateSchedules = true;
    state.copyBackups = true;
    state.adoptInstallation = false;
    state.keyPaths = {};
    state.missingKeyIds = [];
    state.result = null;
  }

  async function loadStorages() {
    const mine = opening;
    state.storagesError = "";
    try {
      const data = await getJSON(`${backendUrl}/api/system/recovery/storages`);
      if (mine !== opening) return;
      state.where.place = { backends: data.backends || [], reachSeconds: data.reachSeconds, location: "", set: [] };
      const first = (data.backends || [])[0];
      state.where.scheme = first ? first.scheme : "";
    } catch (e) {
      if (mine === opening) state.storagesError = e.message;
    }
  }

  function open() {
    reset();
    state.open = true;
    state.where.place = null;
    loadStorages();
  }

  // close: nothing typed stays in memory
  function close() {
    state.open = false;
    reset();
    state.where.place = null;
  }

  function setMode(mode) {
    state.mode = mode;
    state.error = "";
    state.where.needsPassword = false;
  }

  function selectScheme(scheme) {
    if (scheme === state.where.scheme) return;
    state.where.scheme = scheme;
    state.where.location = storedFor(state.where.place, scheme) ? state.where.place.location : "";
    clearCredentials();
  }

  function readKeyFile(text) {
    state.where.keyFile = text || "";
  }

  // A remote place may need no password typed: the logins kept for it are
  // looked up, and the scan asks for one when none is found.
  const canScan = () => (state.mode === "folder" ? state.folder.trim() !== "" : state.where.location.trim() !== "");
  // kinds: what is at the place of the form, in words
  const kinds = () => (state.mode === "snapshots" ? "snapshots" : "archives");

  // placeBody: where the backups are; sent with the scan and again with the run
  function placeBody() {
    const copy = state.credentialsFile.trim();
    const withCopy = (body) => (copy ? { ...body, credentialsFile: copy } : body);
    if (state.mode === "folder") return withCopy({ folder: state.folder.trim() });
    const { location, variables, keyFile, password } = requestBody(state.where);
    if (state.mode === "snapshots") return withCopy({ kind: "snapshot", location, variables, keyFile, password });
    return withCopy({ location, variables, keyFile, password });
  }

  // send: one request of the dialog (a function that makes it); resolves
  // {res, data}, or null when it could not be made (the error is in the state).
  // withWait: the request tries the place, which may take as long as the API's
  // limit; a run takes as long as the rebuilding does, so it has no countdown.
  async function send(request, withWait = false) {
    const mine = opening;
    // the form's fields and the countdown of the place read where.working
    state.working = state.where.working = true;
    state.error = "";
    // a bucket or server may take a while to answer: the page's overlay says how long
    const waits = withWait && state.mode !== "folder";
    if (waits) startPlaceWait(state.where.place && state.where.place.reachSeconds);
    try {
      const res = await request();
      const data = await readAnswer(res);
      return mine === opening ? { res, data } : null;
    } catch (e) {
      if (mine === opening) state.error = "Request failed: " + e.message;
      return null;
    } finally {
      if (waits && mine === opening) endPlaceWait();
      if (mine === opening) state.working = state.where.working = false;
    }
  }

  // newest: the snapshot a source is rebuilt from unless another is chosen
  const newest = (s) => (s.sets && s.sets.length ? s.sets[0].stamp : "");

  async function scan() {
    if (!canScan()) return false;
    const answer = await send(() => fetch(`${backendUrl}/api/system/recovery/scan`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(placeBody()) }), true);
    if (!answer) return false;
    const { res, data } = answer;
    if (res.status === 409 && isBusyAnswer(data)) return false; // another operation is running: shown by the page
    if (!res.ok) {
      state.error = errorText(data, "The backups could not be read.");
      state.where.needsPassword = !!(data && data.needsPassword);
      return false;
    }
    state.sources = data.sources || [];
    state.canAdoptInstallation = !!data.canAdoptInstallation;
    state.chosen = {};
    state.stamps = {};
    for (const s of state.sources) {
      state.chosen[s.givenName] = s.recoverable && !s.retired;
      state.stamps[s.givenName] = newest(s);
    }
    state.recreateSchedules = true;
    state.copyBackups = true;
    state.adoptInstallation = false;
    state.keyPaths = {};
    state.missingKeyIds = [];
    state.step = "sources";
    return true;
  }

  const chosenSources = () => state.sources.filter((s) => s.recoverable && state.chosen[s.givenName]);

  // What the choices apply to: a switch is shown only where it means something.
  const anySchedule = () => chosenSources().some((s) => s.hasSchedule);
  const anyBackups = () => chosenSources().some((s) => s.hasBackupsToCopy || s.archiveLocation || s.snapshotLocation);
  // the keys the scan found missing, and those the run found missing on top
  // (a snapshot set's keys are known only when it is read)
  const missingKeys = () => [...new Set([...chosenSources().flatMap((s) => s.missingKeys || []), ...state.missingKeyIds])];
  const canRun = () => !state.working && chosenSources().length > 0;

  function back() {
    state.step = "where";
    state.error = "";
  }

  async function run() {
    const chosen = chosenSources();
    if (!chosen.length) return false;
    const stamps = {};
    for (const s of chosen) {
      if (s.sets && s.sets.length > 1 && state.stamps[s.givenName]) stamps[s.givenName] = state.stamps[s.givenName];
    }
    const keyPaths = [...new Set(missingKeys().map((id) => (state.keyPaths[id] || "").trim()).filter(Boolean))];
    const body = {
      ...placeBody(),
      instances: chosen.map((s) => s.givenName),
      stamps,
      recreateSchedules: state.recreateSchedules && anySchedule(),
      copyBackups: state.copyBackups && anyBackups(),
      keyPaths,
      adoptInstallation: state.canAdoptInstallation && state.adoptInstallation
    };
    const answer = await send(() => fetch(`${backendUrl}/api/system/recovery/run`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }));
    if (!answer) return false;
    const { res, data } = answer;
    if (res.status === 409 && isBusyAnswer(data)) return false;
    if (res.status === 422 && data && data.missingKeyIds) {
      state.missingKeyIds = data.missingKeyIds;
      state.error = errorText(data, "A backup key is missing.");
      return false;
    }
    if (!res.ok) {
      state.error = errorText(data, "The instances could not be rebuilt.");
      return false;
    }
    state.result = data;
    state.step = "result";
    clearCredentials(); // done with them
    state.credentialsFile = "";
    state.keyPaths = {};
    const rebuilt = (data.outcomes || []).filter((o) => o.ok).map((o) => o.name);
    if (afterRecovered) await afterRecovered(rebuilt);
    return true;
  }

  return {
    state,
    open,
    close,
    setMode,
    selectScheme,
    readKeyFile,
    scan,
    run,
    back,
    canScan,
    kinds,
    canRun,
    chosenSources,
    anySchedule,
    anyBackups,
    missingKeys,
    schemeOf
  };
}
