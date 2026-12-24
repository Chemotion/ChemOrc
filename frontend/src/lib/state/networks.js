// Networks (instances.<name>.networks): the dashboard's side of
// `instance settings networks shared|per-link`. Same plain-controller shape
// as privileges.js: the state lives in instance-areas.svelte.js, which passes
// setters in `bindings`, and offers the restart after a change that needs one (the
// CLI's --restart / prompt).

import { reportError, readJSON } from "../util/http-error.js";
import { createAreaFetcher } from "./load-state.svelte.js";
import { getJSON, instancePath, sendJSON } from "./api.js";

export const NETWORKS_SHARED = "shared";
export const NETWORKS_PER_LINK = "per-link";

// describeNetworks is the setting in a few words.
export function describeNetworks(state) {
  if (state && state.mode === NETWORKS_PER_LINK) return "Per-link";
  return "Shared (default)";
}

export function createNetworksController({ notify, bindings }) {
  const fetcher = createAreaFetcher(bindings);
  const fetchNetworks = (instanceName) =>
    fetcher.fetchArea(
      "networks",
      () => getJSON(instancePath(instanceName, "networks")),
      (data) => bindings.setNetworks(data)
    );

  // setNetworks switches to mode; it returns the response (with
  // restartNeeded) or null when it failed.
  async function setNetworks(instanceName, mode) {
    if (!instanceName) return null;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await sendJSON(instancePath(instanceName, "networks"), "POST", { mode });
      const data = await readJSON(res);
      if (!res.ok) {
        reportError(res, data, notify.setError, `Failed to set the networks to ${mode}`);
        return null;
      }
      bindings.setNetworks(data);
      notify.setSuccess(data.message || `Networks set to ${mode}.`);
      return data;
    } catch (e) {
      notify.setError("Request failed: " + e.message);
      return null;
    } finally {
      notify.setLoading(false);
    }
  }

  return { fetchNetworks, setNetworks, reset: fetcher.reset };
}
