// Where an instance's archives are kept (restic): in its own folder, or at a
// bucket or server. The dashboard's side of `instance settings archives`.
// The form is built from what GET .../backups/location sends (the storages
// with their settings and examples); nothing about a storage is written here.
// The state is a plain object the caller makes reactive (a $state); this
// module only changes it.

import { ask } from "../state/ask.svelte.js";
import { errorText } from "./http-error.js";
import { createLoad, getJSON } from "../state/load-state.svelte.js";

export const KEEP_STORED_HINT = "Stored; leave empty to keep it";

// schemeOf: the storage a location names ("s3" for "s3:https://…").
export function schemeOf(location) {
  const i = (location || "").indexOf(":");
  return i > 0 ? location.slice(0, i) : "";
}

export function backendOf(place, scheme) {
  return ((place && place.backends) || []).find((b) => b.scheme === scheme) || null;
}

// describePlace: where the archives are, in a few words.
export function describePlace(place) {
  if (place && place.problem) return "Not known";
  return place && place.location ? place.location : "In the instance's folder";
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
// password field, and one that is stored says so in its placeholder.
export function variableFields(place, scheme) {
  const backend = backendOf(place, scheme);
  if (!backend) return [];
  const stored = storedFor(place, scheme);
  return (backend.variables || []).map((v) => ({
    name: v.name,
    label: v.label,
    secret: !!v.secret,
    required: !!v.required,
    placeholder: stored && (place.set || []).includes(v.name) ? KEEP_STORED_HINT : ""
  }));
}

export function keyFileHint(place, scheme) {
  return storedFor(place, scheme) && place.hasKeyFile ? KEEP_STORED_HINT : "";
}

export function newLocationState() {
  return {
    place: null,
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
  const body = { location: state.location.trim(), variables, keyFile: state.keyFile, password: state.password };
  if (takeOver) body.takeOver = true;
  return body;
}

// clearSecrets: nothing typed stays in memory once the form is done with it.
export function clearSecrets(state) {
  state.variables = {};
  state.keyFile = "";
  state.password = "";
}

export function createArchiveLocationController({ backendUrl, getInstance, notify, state, afterChange }) {
  const placeLoad = createLoad();
  const url = (name, suffix = "") => `${backendUrl}/api/instances/${name}/backups/location${suffix}`;

  function reset() {
    placeLoad.reset();
    state.place = null;
    state.open = false;
    state.result = null;
    state.takeOver = null;
    state.working = false;
    clearSecrets(state);
  }

  function fetchPlace() {
    const name = getInstance();
    if (!name) return Promise.resolve(false);
    return placeLoad.load(
      () => getJSON(url(name)),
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
    state.working = true;
    try {
      const res = await fetch(url(name, suffix), {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body)
      });
      let data = null;
      try {
        data = await res.json();
      } catch (e) {
        data = null;
      }
      return { res, data };
    } catch (e) {
      state.result = { ok: false, text: "Request failed: " + e.message };
      return null;
    } finally {
      state.working = false;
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
    if (res.status === 409) return false; // another operation is running: shown by the page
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
        text: `The archives there belong to ${others.join(", ") || "another instance"}. Pruning from here would delete their archives too.`
      };
      return false;
    }
    if (res.status === 409) return false; // busy: shown by the page
    if (!res.ok) {
      state.result = { ok: false, text: errorText(data, "The location could not be saved.") };
      state.needsPassword = !!(data && data.needsPassword);
      return false;
    }
    state.place = data.place;
    closeForm();
    notify.setSuccess(`The archives are kept at ${data.place.location} from now on.`);
    if (afterChange) await afterChange();
    return true;
  }

  const confirmTakeOver = () => save(true);

  // local: the archives go back to the instance's folder; the ones at the
  // storage stay there.
  async function local() {
    const name = getInstance();
    if (!name || !isElsewhere(state.place)) return false;
    const where = state.place.location || "the storage";
    const question = `The archives at ${where} stay there. They are not listed or pruned any more. Keep the archives in the instance's folder again?`;
    if (!(await ask(question, { action: "Keep Them in the Folder", title: "Keep the Archives in the Folder" }))) return false;
    state.working = true;
    notify.setError("");
    try {
      const res = await fetch(url(name), { method: "DELETE" });
      let data = null;
      try {
        data = await res.json();
      } catch (e) {
        data = null;
      }
      if (getInstance() !== name) return false;
      if (!res.ok) {
        if (res.status !== 409) notify.setError(errorText(data, "The place of the archives could not be changed."));
        return false;
      }
      state.place = data;
      closeForm();
      notify.setSuccess("The archives are kept in the instance's folder again.");
      if (afterChange) await afterChange();
      return true;
    } catch (e) {
      notify.setError("Request failed: " + e.message);
      return false;
    } finally {
      state.working = false;
    }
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
    local
  };
}
