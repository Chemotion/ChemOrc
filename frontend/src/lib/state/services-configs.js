// Services (per-instance Docker service toggles) + Configs (per-instance
// config file editor) domain logic, extracted out of App.svelte. Plain
// (non-runes) module, same "extract logic, not state" shape as
// session.js: `services`/`configs`/`selectedConfigName`/
// `selectedConfigContent`/`showConfigEditorModal`/`showConfigDeleteConfirmModal`
// stay local `let`s in App.svelte because its own `mergedItems` derived
// value (services+configs merged for DashboardView) and its markup both need
// to react to them directly, which they can't do against an external runes
// module's state without also converting DashboardView itself to runes — a
// much larger, separately-scoped change. This module only receives setter
// callbacks (`bindings`) for the handful of fields it needs to write.

// Which files are edited key by key comes from the API: GET .../configs
// lists every editable file with its structured "kind". Nothing here keeps
// its own copy of that list.

import { reportError } from "../util/http-error.js";

// .env is edited key by key too, but has no sections.
const ENV_KIND = "env";

// The two sections of a YAML file, as the API's sections route gives them:
// always both, each an object.
function normalizeSections(data) {
  const obj = (v) => (v && typeof v === "object" && !Array.isArray(v) ? v : {});
  return { shared: obj(data && data.shared), production: obj(data && data.production) };
}

export function configKindForFilename(configs, filename) {
  const cfg = (configs || []).find((c) => c.name === filename);
  return (cfg && cfg.kind) || null;
}

// The rows of Services and Configurations, all from the API: one row per
// optional service (GET .../services: "optional", in the API's order) with
// its toggle and the config file it is linked to ("file"; none for msconvert),
// or, for a service that goes on and off with another ("goes_with"), no toggle,
// then the .env row GET .../configs lists. Nothing else gets a row.
export const ENV_FILE = ".env";

export function buildServiceConfigRows(services, configs) {
  const configOf = (name) => (configs || []).find((c) => c.name === name);
  const row = (id, displayName, serviceName, enabled, configName, goesWith) => {
    const cfg = configName ? configOf(configName) : null;
    return {
      id,
      displayName,
      serviceName,
      configName: configName || null,
      goesWith: goesWith || null,
      enabled,
      configExists: cfg ? cfg.exists : null,
      configKind: cfg ? cfg.kind || null : null,
    };
  };
  const rows = (services || [])
    .filter((s) => s.optional)
    .map((s) => row(s.name, s.name, s.name, s.enabled, s.file, s.goes_with));
  if (configOf(ENV_FILE)) rows.push(row("env", ENV_FILE, null, null, ENV_FILE));
  return rows;
}

import { createAreaFetcher, getJSON } from "./load-state.svelte.js";

export function createServicesConfigsController({ backendUrl, notify, bindings }) {
  const fetcher = createAreaFetcher(bindings);
  const fetchServices = (instanceName) =>
    fetcher.fetchArea(
      "services",
      () => getJSON(`${backendUrl}/api/instances/${instanceName}/services`),
      (data) => bindings.setServices(data || [])
    );

  async function toggleService(instanceName, serviceName) {
    if (!instanceName) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instanceName}/services/${serviceName}/toggle`, {
        method: "POST"
      });
      const data = await res.json();
      if (res.ok) {
        // what stops working without the service goes beside the message
        const text = [data.message || `Service ${serviceName} toggled successfully.`, ...(data.warnings || [])];
        notify.setSuccess(text.join(" "));
        await fetchServices(instanceName);
      } else {
        reportError(res, data, notify.setError, `Failed to toggle service ${serviceName}`);
      }
    } catch (e) {
      notify.setError("Request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  const fetchConfigs = (instanceName) =>
    fetcher.fetchArea(
      "configs",
      () => getJSON(`${backendUrl}/api/instances/${instanceName}/configs`),
      (data) => bindings.setConfigs(data || [])
    );

  // The editor opens at once; what it shows meanwhile is the fetch state
  // (setConfigFetch: {loading, error}). A newer open, or a closed editor,
  // drops an answer still on its way.
  let openRun = 0;
  async function openConfigEditor(instanceName, filename, kind) {
    const mine = ++openRun;
    const state = (loading, error = "") => bindings.setConfigFetch?.({ loading, error });
    bindings.setSelectedConfigName(filename);
    notify.setError("");
    notify.setSuccess("");
    state(true);
    bindings.setShowConfigEditorModal(true);
    notify.setLoading(true);
    try {
      if (!kind) throw new Error("This file is not edited key by key.");
      // What the ELN reads from the file (the instance's copy, else the
      // image's own file), its two sections and the image's keys. A failed
      // fetch must not show a blank {}: that would look like "genuinely
      // empty" and an "Add key" could silently overwrite what is stored.
      const [data, imageKeys, sections] = await Promise.all([
        getJSON(`${backendUrl}/api/instances/${instanceName}/config/${kind}`),
        fetchStructuredImageKeys(instanceName, kind),
        kind === ENV_KIND ? Promise.resolve(null) : getJSON(`${backendUrl}/api/instances/${instanceName}/config/${kind}/sections`)
      ]);
      if (mine !== openRun) return;
      bindings.setStructuredConfigData(data || {});
      bindings.setStructuredImageKeys(imageKeys.keys);
      bindings.setStructuredImageSections?.(imageKeys.sections);
      bindings.setStructuredSections?.(sections ? normalizeSections(sections) : null);
      state(false);
    } catch (e) {
      if (mine === openRun) state(false, e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  // The editor was closed: an answer still on its way is dropped.
  function cancelConfigOpen() {
    openRun++;
  }

  // fetchStructuredConfig/setStructuredConfigValue/deleteStructuredConfigKey
  // back the key/value config editor, targeting
  // /api/instances/:name/config/:kind (singular "config"), unlike the
  // whole-file .../configs/file routes of executeDeleteConfig. fetchStructuredConfig
  // returns `null` (not `{}`) on failure so callers can tell "fetch failed"
  // apart from "genuinely no keys set yet" — collapsing those would let a
  // failed refresh look like an empty config and invite an "Add key" that
  // silently overwrites whatever was actually stored.
  async function fetchStructuredConfig(instanceName, kind) {
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instanceName}/config/${kind}`);
      return res.ok ? await res.json() : null;
    } catch (e) {
      console.error(e);
      return null;
    }
  }

  // The two sections of a YAML file; null when they can't be read.
  async function fetchStructuredSections(instanceName, kind) {
    if (kind === ENV_KIND) return null;
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instanceName}/config/${kind}/sections`);
      return res.ok ? normalizeSections(await res.json()) : null;
    } catch (e) {
      console.error(e);
      return null;
    }
  }

  // The keys the image's own file has, in all and per section: a key outside
  // them has nothing to be reset to, so the editor offers Clear there. keys
  // and sections are null when they can't be read: every key then keeps
  // Reset.
  async function fetchStructuredImageKeys(instanceName, kind) {
    const none = { keys: null, sections: null };
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instanceName}/config/${kind}/image-keys`);
      if (!res.ok) return none;
      const data = await res.json();
      const list = (v) => (Array.isArray(v) ? v : null);
      return {
        keys: list(data.keys),
        sections: list(data.shared) && list(data.production) ? { shared: data.shared, production: data.production } : null
      };
    } catch (e) {
      console.error(e);
      return none;
    }
  }

  // Shows what a save or a delete left: the ELN's view and the two sections.
  async function refreshStructured(instanceName, kind) {
    const [refreshed, sections] = await Promise.all([
      fetchStructuredConfig(instanceName, kind),
      fetchStructuredSections(instanceName, kind)
    ]);
    if (refreshed !== null) bindings.setStructuredConfigData(refreshed);
    if (sections !== null) bindings.setStructuredSections?.(sections);
  }

  async function setStructuredConfigValue(instanceName, kind, key, value, section) {
    if (!instanceName || !kind || !key) return null;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instanceName}/config/${kind}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(section ? { key, value, section } : { key, value })
      });
      const data = await res.json();
      if (res.ok) {
        notify.setSuccess(`Configuration key ${key} successfully saved.`);
        await refreshStructured(instanceName, kind);
        return data; // { changed, wasRunning }
      }
      reportError(res, data, notify.setError, `Failed to save configuration key ${key}`);
      return null;
    } catch (e) {
      notify.setError("Request failed: " + e.message);
      return null;
    } finally {
      notify.setLoading(false);
    }
  }

  async function deleteStructuredConfigKey(instanceName, kind, key, section) {
    if (!instanceName || !kind || !key) return null;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(
        `${backendUrl}/api/instances/${instanceName}/config/${kind}?key=${encodeURIComponent(key)}${section ? `&section=${encodeURIComponent(section)}` : ""}`,
        { method: "DELETE" }
      );
      const data = await res.json();
      if (res.ok) {
        notify.setSuccess(`Configuration key ${key} successfully removed.`);
        await refreshStructured(instanceName, kind);
        return data; // { changed, wasRunning }
      }
      reportError(res, data, notify.setError, `Failed to remove configuration key ${key}`);
      return null;
    } catch (e) {
      notify.setError("Request failed: " + e.message);
      return null;
    } finally {
      notify.setLoading(false);
    }
  }

  function confirmDeleteConfig(filename) {
    bindings.setSelectedConfigName(filename);
    bindings.setShowConfigDeleteConfirmModal(true);
  }

  async function executeDeleteConfig(instanceName, selectedConfigName) {
    if (!instanceName || !selectedConfigName) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    bindings.setShowConfigDeleteConfirmModal(false);
    try {
      const res = await fetch(
        `${backendUrl}/api/instances/${instanceName}/configs/file?filename=${encodeURIComponent(selectedConfigName)}`,
        { method: "DELETE" }
      );
      const data = await res.json();
      if (res.ok) {
        notify.setSuccess(`${selectedConfigName} is the image's own file again.`);
        await fetchConfigs(instanceName);
        return data; // { changed, wasRunning }
      }
      reportError(res, data, notify.setError, `Failed to restore configuration ${selectedConfigName}`);
      return null;
    } catch (e) {
      notify.setError("Request failed: " + e.message);
      return null;
    } finally {
      notify.setLoading(false);
    }
  }

  return {
    fetchServices,
    toggleService,
    fetchConfigs,
    openConfigEditor,
    cancelConfigOpen,
    reset: () => {
      fetcher.reset();
      openRun++;
    },
    confirmDeleteConfig,
    executeDeleteConfig,
    fetchStructuredConfig,
    setStructuredConfigValue,
    deleteStructuredConfigKey,
    // shows what the form of the .env settings left in the list
    refreshStructuredConfig: refreshStructured
  };
}
