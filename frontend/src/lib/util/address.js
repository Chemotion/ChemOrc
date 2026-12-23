// Address (instances.<name>.accessAddress): the dashboard's side of
// `instance settings address <url>`. Same plain-controller shape as
// networks.js: the state lives in instance-areas.svelte.js, which passes
// setters in `bindings`, and offers the restart after a change that needs one (the
// CLI's --restart / prompt).

import { reportError, readJSON } from "./http-error.js";
import { createAreaFetcher, getJSON } from "../state/load-state.svelte.js";

export function createAddressController({ backendUrl, notify, bindings }) {
  const fetcher = createAreaFetcher(bindings);
  const fetchAddress = (instanceName) =>
    fetcher.fetchArea(
      "address",
      () => getJSON(`${backendUrl}/api/instances/${instanceName}/address`),
      (data) => {
        bindings.setAddress(data.address || "");
        bindings.setRouting?.({ routed: data.routed === true, noProxy: data.noProxy === true });
      }
    );

  // setProxyRouting routes the instance through chemOrc's reverse proxy or
  // keeps it out (`instance settings address --route`, `--no-route`); it returns the response (with
  // restartNeeded) or null when it failed.
  async function setProxyRouting(instanceName, routed) {
    if (!instanceName) return null;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instanceName}/proxy-routing`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ routed })
      });
      const data = await readJSON(res);
      if (!res.ok) {
        reportError(res, data, notify.setError, "Failed to change the proxy routing");
        return null;
      }
      bindings.setRouting?.({ routed: data.routed === true, noProxy: data.noProxy === true });
      notify.setSuccess(data.message || "Saved.");
      return data;
    } catch (e) {
      notify.setError("Request failed: " + e.message);
      return null;
    } finally {
      notify.setLoading(false);
    }
  }

  // setAddress changes the address; it returns the response (with
  // restartNeeded) or null when it failed.
  async function setAddress(instanceName, address) {
    if (!instanceName) return null;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instanceName}/address`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ address })
      });
      const data = await readJSON(res);
      if (!res.ok) {
        reportError(res, data, notify.setError, "Failed to change the address");
        return null;
      }
      bindings.setAddress(data.address);
      notify.setSuccess(data.message || `Address set to ${data.address}.`);
      return data;
    } catch (e) {
      notify.setError("Request failed: " + e.message);
      return null;
    } finally {
      notify.setLoading(false);
    }
  }

  return { fetchAddress, setAddress, setProxyRouting, reset: fetcher.reset };
}
