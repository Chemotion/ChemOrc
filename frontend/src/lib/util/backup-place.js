// Where an instance's snapshots or archives are kept: in its own folder, at
// a bucket or server (restic), or both. The dashboard's side of `instance
// settings backups snapshots` and `instance settings backups archives`.
// The form is built from what GET .../backups/location sends (the storages
// with their settings and examples); nothing about a storage is written here.
// The state is a plain object the caller makes reactive (a $state); this
// module only changes it.

import { ask } from "../state/ask.svelte.js";
import { errorText, isBusyAnswer, isQuiet409, readAnswer } from "./http-error.js";
import { createLoad } from "../state/load-state.svelte.js";
import { startPlaceWait, endPlaceWait } from "../state/place-wait.svelte.js";
import { apiFetch, getJSON, instancePath, sendJSON } from "../state/api.js";

const KEEP_STORED_HINT = "Stored; leave empty to keep it";

// schemeOf: the storage a location names ("s3" for "s3:https://…").
export function schemeOf(location) {
  const i = (location || "").indexOf(":");
  return i > 0 ? location.slice(0, i) : "";
}

export function backendOf(place, scheme) {
  return ((place && place.backends) || []).find((b) => b.scheme === scheme) || null;
}

// isElsewhere: the archives are not in the instance's folder (also when the
// stored place can't be read: place.problem says so).
export function isElsewhere(place) {
  return !!place && !!(place.location || place.problem);
}

// storedFor: the stored settings belong to the selected storage.
export function storedFor(place, scheme) {
  return !!(place && place.location) && schemeOf(place.location) === scheme;
}

// variableFields: one field per setting of the storage; a secret one is a
// password field, and one that is stored says so in its placeholder. The
// label and the tip are the API's label and hint.
export function variableFields(place, scheme) {
  const backend = backendOf(place, scheme);
  if (!backend) return [];
  const stored = storedFor(place, scheme);
  return (backend.variables || []).map((v) => ({
    name: v.name,
    label: v.label,
    tip: v.hint || "",
    secret: !!v.secret,
    required: !!v.required,
    placeholder: stored && (place.set || []).includes(v.name) ? KEEP_STORED_HINT : ""
  }));
}

export function keyFileHint(place, scheme) {
  return storedFor(place, scheme) && place.hasKeyFile ? KEEP_STORED_HINT : "";
}

// KIND_WORDS: how the messages name each kind of backups.
export const KIND_WORDS = { snapshot: "snapshots", archive: "archives" };

export function newPlaceState(kind = "archive") {
  return {
    kind,
    place: null,
    // keep the backups on this computer too; null: a new place keeps them
    // only there, a place set again keeps its choice
    keepLocal: null,
    open: false,
    scheme: "",
    location: "",
    variables: {},
    keyFile: "",
    password: "",
    // the answer to Test connection or Save, shown inside the form
    result: null, // {ok, text}
    // set by a 409: the instances whose archives are at the location
    takeOver: null, // {others, text}
    // the last try found archives its password does not open
    needsPassword: false,
    working: false
  };
}

// requestBody: what the form sends; empty settings are left out (the server
// keeps the stored ones for the same server).
export function requestBody(state, takeOver = false) {
  const variables = {};
  for (const [name, value] of Object.entries(state.variables)) {
    if ((value || "").trim() !== "") variables[name] = value.trim();
  }
  const body = { kind: state.kind || "archive", location: state.location.trim(), variables, keyFile: state.keyFile, password: state.password };
  if (state.keepLocal === true || state.keepLocal === false) body.local = state.keepLocal;
  if (takeOver) body.takeOver = true;
  return body;
}

// clearSecrets: nothing typed stays in memory once the form is done with it.
export function clearSecrets(state) {
  state.variables = {};
  state.keyFile = "";
  state.password = "";
}

export function createPlaceController({ getInstance, notify, state, afterChange }) {
  const placeLoad = createLoad();
  const url = (name, suffix = "") => `${instancePath(name, "backups", "location")}${suffix}`;
  const kind = state.kind || "archive";
  const kinds = KIND_WORDS[kind];
  // GET and DELETE name the kind in the query; the archives are the default
  const query = kind === "archive" ? "" : `?kind=${kind}`;
  let run = 0; // the newest request; an older one still under way ends nothing

  // begin marks the form as working, and gives what ends that
  // (with the page's overlay, where the request shows one)
  function begin() {
    const mine = ++run;
    state.working = true;
    return () => {
      if (mine !== run) return;
      state.working = false;
      endPlaceWait();
    };
  }

  function reset() {
    placeLoad.reset();
    run++;
    state.place = null;
    state.open = false;
    state.result = null;
    state.takeOver = null;
    state.working = false;
    state.location = "";
    clearSecrets(state);
    endPlaceWait();
  }

  function fetchPlace() {
    const name = getInstance();
    if (!name) return Promise.resolve(false);
    return placeLoad.load(
      () => getJSON(url(name, query)),
      (place) => {
        state.place = place;
      }
    );
  }

  // The form starts at the place the archives are at now.
  function openForm() {
    const place = state.place;
    if (!place) return;
    state.scheme = schemeOf(place.location) || ((place.backends || [])[0] || {}).scheme || "";
    state.location = place.location || "";
    state.keepLocal = place.location ? !!place.local : null;
    clearSecrets(state);
    state.result = null;
    state.takeOver = null;
    state.needsPassword = false;
    state.open = true;
  }

  function closeForm() {
    state.open = false;
    state.result = null;
    state.takeOver = null;
    state.needsPassword = false;
    clearSecrets(state);
  }

  // selectScheme: another storage; what was typed for the former one goes.
  function selectScheme(scheme) {
    if (scheme === state.scheme) return;
    state.scheme = scheme;
    state.location = storedFor(state.place, scheme) ? state.place.location : "";
    clearSecrets(state);
    state.result = null;
    state.takeOver = null;
  }

  function readKeyFile(text) {
    state.keyFile = text || "";
  }

  // post: one request of the form; resolves {res, data}, or null when the
  // request could not be made (the error is in the result).
  async function post(name, suffix, body) {
    const end = begin();
    // the page's overlay shows how long the place may take
    startPlaceWait(state.place && state.place.reachSeconds);
    try {
      const res = await sendJSON(url(name, suffix), "POST", body);
      const data = await readAnswer(res);
      return { res, data };
    } catch (e) {
      if (getInstance() === name) state.result = { ok: false, text: "Request failed: " + e.message };
      return null;
    } finally {
      end();
    }
  }

  async function test() {
    const name = getInstance();
    if (!name) return false;
    state.result = null;
    state.takeOver = null;
    state.needsPassword = false;
    const answer = await post(name, "/test", requestBody(state));
    if (!answer || getInstance() !== name) return false;
    const { res, data } = answer;
    if (res.status === 409 && isBusyAnswer(data)) return false; // another operation is running: shown by the page
    state.result = res.ok
      ? { ok: true, text: (data && data.message) || "The location answers." }
      : { ok: false, text: errorText(data, "The location could not be tried.") };
    state.needsPassword = !res.ok && !!(data && data.needsPassword);
    return res.ok;
  }

  // save: keeps the archives at the place of the form. A 409 with
  // confirm "takeOver" asks first (state.takeOver); confirmTakeOver sends the
  // request again with takeOver.
  async function save(takeOver = false) {
    const name = getInstance();
    if (!name) return false;
    state.result = null;
    state.takeOver = null;
    state.needsPassword = false;
    const answer = await post(name, "", requestBody(state, takeOver));
    if (!answer || getInstance() !== name) return false;
    const { res, data } = answer;
    if (res.status === 409 && data && data.confirm === "takeOver") {
      const others = data.others || [];
      state.takeOver = {
        others,
        text: `The ${kinds} there belong to ${others.join(", ") || "another instance"}. Pruning from here would delete theirs too.`
      };
      return false;
    }
    if (res.status === 409 && isBusyAnswer(data)) return false; // busy: shown by the page
    if (!res.ok) {
      state.result = { ok: false, text: errorText(data, "The location could not be saved.") };
      state.needsPassword = !!(data && data.needsPassword);
      return false;
    }
    state.place = data.place;
    closeForm();
    const where = data.place.local ? `on this computer and at ${data.place.location}` : `at ${data.place.location}`;
    // the logins of a replaced place stay under a kept key, which the message names
    const kept = data.check && data.check.keptKey ? " " + data.check.message : "";
    notify.setSuccess(`The ${kinds} are kept ${where} from now on.${kept}`);
    if (afterChange) await afterChange();
    return true;
  }

  const confirmTakeOver = () => save(true);

  // local: the backups go back to the instance's folder only; the ones at
  // the storage stay there, and so do the logins that reach them (the
  // answer's message names the key they are kept under). Kept only at the
  // storage, those are the only copies: the server answers 409 with
  // confirm "leaveOnlyCopies" and its words, which are asked before the
  // request is sent again with leaveOnlyCopies.
  async function local() {
    const name = getInstance();
    if (!name || !isElsewhere(state.place)) return false;
    const where = state.place.location || "the storage";
    const title = kinds.charAt(0).toUpperCase() + kinds.slice(1);
    const options = { action: "Keep Them in the Folder", title: `Keep the ${title} in the Folder` };
    if (state.place.local) {
      const question = `The ${kinds} at ${where} stay there. They are not listed or pruned any more. Keep the ${kinds} in the instance's folder again?`;
      if (!(await ask(question, options))) return false;
    }
    const send = async (leave) => {
      const suffix = leave ? `${query ? query + "&" : "?"}leaveOnlyCopies=true` : query;
      const res = await apiFetch(url(name, suffix), { method: "DELETE" });
      const data = await readAnswer(res);
      return { res, data };
    };
    let end = begin();
    notify.setError("");
    try {
      let { res, data } = await send(false);
      if (getInstance() !== name) return false;
      if (res.status === 409 && data && data.confirm === "leaveOnlyCopies") {
        end();
        if (!(await ask(`${data.error} Keep the ${kinds} in the instance's folder again?`, options)) || getInstance() !== name) return false;
        end = begin();
        ({ res, data } = await send(true));
        if (getInstance() !== name) return false;
      }
      if (!res.ok) {
        if (!isQuiet409(res, data)) notify.setError(errorText(data, `The place of the ${kinds} could not be changed.`));
        return false;
      }
      state.place = data;
      closeForm();
      notify.setSuccess(`The ${kinds} are kept in the instance's folder again.${data && data.message ? " " + data.message : ""}`);
      if (afterChange) await afterChange();
      return true;
    } catch (e) {
      notify.setError("Request failed: " + e.message);
      return false;
    } finally {
      end();
    }
  }

  // setLocal: keep the backups on this computer and at the remote place
  // (true), or only there (false); the schedule follows on the server.
  async function setLocal(keep) {
    const name = getInstance();
    if (!name || !(state.place && state.place.location)) return false;
    notify.setError("");
    const answer = await post(name, "/local", { kind, local: !!keep });
    if (getInstance() !== name) return false;
    if (!answer) {
      // the form is closed: its result is not shown, the error is
      notify.setError(state.result?.text || "The request failed.");
      return false;
    }
    const { res, data } = answer;
    if (!res.ok) {
      if (!isQuiet409(res, data)) notify.setError(errorText(data, `Where the ${kinds} are kept could not be changed.`));
      return false;
    }
    state.place = data;
    notify.setSuccess(keep ? `The ${kinds} are kept on this computer and at ${data.location}.` : `The ${kinds} are kept only at ${data.location}.`);
    if (afterChange) await afterChange();
    return true;
  }

  return {
    state,
    get loading() {
      return placeLoad.loading;
    },
    get error() {
      return placeLoad.error;
    },
    reset,
    fetchPlace,
    openForm,
    closeForm,
    selectScheme,
    readKeyFile,
    test,
    save,
    confirmTakeOver,
    local,
    setLocal
  };
}
