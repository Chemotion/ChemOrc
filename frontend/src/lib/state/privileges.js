// Privileges (minimal: chemOrc writes each service's capabilities into the
// instance's compose.orc.yml; the level is in chem_orc.yml): the
// dashboard's side of
// `instance settings privileges minimal|standard`. Same plain-controller
// shape as services-configs.js: the state lives in instance-areas.svelte.js,
// which passes setters in `bindings` and offers the restart after a change
// that needs one (the CLI's --restart / prompt).

import { reportError, readJSON } from "../util/http-error.js";
import { createAreaFetcher } from "./load-state.svelte.js";
import { getJSON, instancePath, sendJSON } from "./api.js";

export const PRIVILEGES_MINIMAL = "minimal";
export const PRIVILEGES_STANDARD = "standard";

// describePrivileges is the state in a few words (as the CLI's status says).
export function describePrivileges(state) {
  if (!state || state.level !== PRIVILEGES_MINIMAL) return "Standard (the images' own)";
  return "Minimal";
}

export function createPrivilegesController({ notify, bindings }) {
  const fetcher = createAreaFetcher(bindings);
  const fetchPrivileges = (instanceName) =>
    fetcher.fetchArea(
      "privileges",
      () => getJSON(instancePath(instanceName, "privileges")),
      (data) => bindings.setPrivileges(data)
    );

  // setPrivileges switches to level; it returns the response (with
  // restartNeeded) or null when it failed.
  async function setPrivileges(instanceName, level) {
    if (!instanceName) return null;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await sendJSON(instancePath(instanceName, "privileges"), "POST", { level });
      const data = await readJSON(res);
      if (!res.ok) {
        reportError(res, data, notify.setError, `Failed to set the privileges to ${level}`);
        return null;
      }
      bindings.setPrivileges(data);
      notify.setSuccess(data.message || `Privileges set to ${level}.`);
      for (const w of data.warnings || []) notify.setError(w);
      return data;
    } catch (e) {
      notify.setError("Request failed: " + e.message);
      return null;
    } finally {
      notify.setLoading(false);
    }
  }

  return { fetchPrivileges, setPrivileges, reset: fetcher.reset };
}
