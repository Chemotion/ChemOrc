// The reverse proxy, on the Plugins page: its form and status, the instances
// to restart after a change, and the guided Shibboleth set-up, which needs it.
import { ask } from "./ask.svelte.js";
import { reportError, readJSON } from "../util/http-error.js";
import { beginRequest, runRequest } from "../util/run-request.js";
import { restartInstance } from "../util/restart-instance.js";
import { createLoad } from "./load-state.svelte.js";
import { createProxyCertificate } from "./proxy-certificate.svelte.js";
import { createShibbolethGuide } from "./shibboleth-guide.svelte.js";
import { apiFetch, getJSON, sendJSON, serverUrl } from "./api.js";

// view is what the page gets. onInstancesChanged runs after instances were
// restarted, onRemoved when the proxy was taken away.
export function createProxySettings({ notify, onInstancesChanged, onRemoved }) {
  let proxyStatus = $state("Unknown");
  let proxyType = $state("nginx");
  let proxyHttpPort = $state(80);
  let proxyHttpsPort = $state(443);
  // Traefik's dashboard port: empty keeps the one it has, else the next free one is taken
  let proxyDashboardPort = $state("");
  let proxyDashboardDefaultPort = $state(0);
  let proxySSLType = $state("none");
  // Prefilled with the address given before, if any (proxy status); there
  // is no default. The two texts explain what Let's Encrypt needs, the same
  // as in the CLI.
  let proxySSLEmail = $state("");
  const proxyCertificate = createProxyCertificate();
  let letsEncryptEmailHelp = $state("");
  let letsEncryptHostHelp = $state("");
  let customCertificateHelp = $state("");
  // the form starts from what is configured; what was typed since then, or
  // chosen in the onboarding, isn't overwritten by a later status
  let proxyFormLoaded = false;
  // the instances whose public address (PUBLIC_URL) the last configure made
  // the proxy's (from the configure response); running ones need a restart
  let proxiedInstances = $state([]);
  let restartInstances = $state([]);
  // what may keep an instance from a trusted certificate (same response)
  let proxyWarnings = $state([]);
  // from /api/system/proxy/status (core.Airgapped()): Shibboleth needs an
  // image built from downloaded packages, so it isn't offered then
  let airgapped = $state(false);
  // where the dashboard's server serves Traefik's dashboard (from the proxy
  // status; "" unless Traefik is the configured proxy)
  let traefikDashboardPath = $state("");
  // the type of the configured proxy ("" while there is none); it decides
  // which types the form offers
  let proxyConfiguredType = $state("");
  // what containers of your own need for Traefik: {network, label,
  // otherContainers}; null unless Traefik is the configured proxy
  let traefikShared = $state(null);
  // the proxy was removed and these instances keep its address until restarted
  let proxyRemovedRestart = $state(false);
  // the containers that are not chemOrc's and use Traefik, when Stop or
  // Remove waits for the typed word: {action: "stop"|"remove", names}
  let otherContainersAsk = $state(null);

  const shibbolethGuide = createShibbolethGuide({
    notify,
    noteRestartInstances: (names) => {
      restartInstances = [...new Set([...restartInstances, ...names])];
      proxyRemovedRestart = false;
    },
    onProxyChanged: () => fetchProxyStatus()
  });

  let configuredProxyType = ""; // the proxy type of the last read
  const proxyLoad = createLoad();
  function fetchProxyStatus() {
    return proxyLoad.load(
      () => getJSON("/api/system/proxy/status"),
      (data) => {
        proxyStatus = data.status || "Unknown";
        airgapped = data.airgapped === true;
        // the form follows the server when it is first read, and again when
        // the server's proxy type changed (the Shibboleth guide turns Nginx
        // into Apache); otherwise what the user typed stays
        if (data.configured && (!proxyFormLoaded || data.configured.proxyType !== configuredProxyType)) {
          const c = data.configured;
          configuredProxyType = c.proxyType;
          proxyType = c.proxyType;
          proxyHttpPort = c.httpPort;
          if (c.httpsPort) proxyHttpsPort = c.httpsPort;
          proxyDashboardPort = c.dashboardPort || "";
          proxySSLType = c.sslType;
        }
        if (!data.configured) configuredProxyType = "";
        proxyConfiguredType = data.configured?.proxyType || "";
        traefikShared = proxyConfiguredType === "traefik" && data.shared ? { network: data.shared.network || "", label: data.shared.label || "", otherContainers: data.shared.otherContainers || [] } : null;
        proxyFormLoaded = true;
        proxyCertificate.current = data.certificate || null;
        traefikDashboardPath = data.dashboardPath || "";
        proxyDashboardDefaultPort = data.dashboardDefaultPort || 0;
        if (data.sslEmail && !proxySSLEmail) proxySSLEmail = data.sslEmail;
        letsEncryptEmailHelp = data.letsEncryptEmailHelp || "";
        letsEncryptHostHelp = data.letsEncryptHostHelp || "";
        customCertificateHelp = data.customCertificateHelp || "";
      }
    );
  }

  async function startProxy() {
    await runRequest(notify, async () => {
      const res = await apiFetch("/api/system/proxy/start", { method: "POST" });
      if (res.ok) {
        notify.setSuccess("Proxy started successfully");
        await fetchProxyStatus();
      } else {
        const data = await readJSON(res);
        reportError(res, data, notify.setError, "Failed to start proxy");
        if (data.wentBack) await fetchProxyStatus();
      }
    });
  }

  // stopProxy stops the proxy. While containers that are not chemOrc's use
  // Traefik the server answers 409 with their names: the typed confirmation
  // is asked, and the request is repeated with force.
  async function stopProxy(force = false) {
    await runRequest(notify, async () => {
      const res = await apiFetch("/api/system/proxy/stop", force ? forceRequest : { method: "POST" });
      if (res.ok) {
        notify.setSuccess("Proxy stopped successfully");
        await fetchProxyStatus();
      } else {
        const data = await readJSON(res);
        if (!askOtherContainers("stop", res, data)) reportError(res, data, notify.setError, "Failed to stop proxy");
      }
    });
  }

  const forceRequest = { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ force: true }) };

  // askOtherContainers: whether the answer is the 409 that asks for the
  // typed confirmation (and then it is asked).
  function askOtherContainers(action, res, data) {
    if (res.status !== 409 || data?.confirm !== "otherContainers") return false;
    otherContainersAsk = { action, names: Array.isArray(data.otherContainers) ? data.otherContainers : [] };
    return true;
  }

  // confirmOtherContainers repeats the request the user was asked about,
  // with force; cancelOtherContainers changes nothing.
  async function confirmOtherContainers() {
    const pending = otherContainersAsk;
    otherContainersAsk = null;
    if (!pending) return;
    if (pending.action === "stop") await stopProxy(true);
    else await removeProxy(true);
  }

  function cancelOtherContainers() {
    otherContainersAsk = null;
  }

  // removeProxy takes the proxy away (the CLI's `system plugins proxy
  // remove`) after the question; the instances that keep its address until
  // restarted are offered the restart like after a change of the type.
  async function removeProxy(force = false) {
    if (!force && !(await ask(
      "Take the reverse proxy away? The proxy stops and its folder is kept aside, with its certificates. Each instance gets its own address back once it is restarted. The Network Dashboard stops.",
      { action: "Remove Proxy", role: "delete", title: "Remove the Proxy" }
    ))) return;
    await runRequest(notify, async () => {
      const res = await apiFetch("/api/system/proxy/remove", force ? forceRequest : { method: "POST" });
      const data = await readJSON(res);
      if (res.ok) {
        proxiedInstances = [];
        proxyWarnings = [];
        restartInstances = Array.isArray(data.restartInstances) ? data.restartInstances : [];
        proxyRemovedRestart = restartInstances.length > 0;
        notify.setSuccess("The reverse proxy is gone; its folder is kept aside, with its certificates");
        await fetchProxyStatus();
        onRemoved?.();
      } else if (!askOtherContainers("remove", res, data)) {
        reportError(res, data, notify.setError, "Failed to remove the proxy");
      }
    });
  }

  async function saveProxyConfig() {
    await runRequest(notify, async () => {
      proxiedInstances = [];
      proxyWarnings = [];
      const res = await sendJSON("/api/system/proxy/configure", "POST", {
        proxyType,
        httpPort: parseInt(proxyHttpPort) || 80,
        httpsPort: parseInt(proxyHttpsPort) || 443,
        dashboardPort: proxyType === "traefik" ? parseInt(proxyDashboardPort) || 0 : 0,
        ssl: proxySSLType !== "none",
        sslType: proxySSLType,
        sslEmail: proxySSLEmail,
        ...(proxySSLType === "custom" && proxyCertificate.chosen ? { certificate: proxyCertificate.body() } : {})
      });
      if (res.ok) {
        const data = await readJSON(res);
        proxyCertificate.clear();
        proxiedInstances = Array.isArray(data.proxiedInstances) ? data.proxiedInstances : [];
        // those of an earlier change that were not restarted still need it
        const toRestart = Array.isArray(data.restartInstances) ? data.restartInstances : [];
        if (toRestart.length > 0) {
          restartInstances = [...new Set([...restartInstances, ...toRestart])];
          proxyRemovedRestart = false;
          shibbolethGuide.noteProxyChange();
        }
        proxyWarnings = Array.isArray(data.warnings) ? data.warnings : [];
        notify.setSuccess(data.restarted ? "Proxy configuration saved, and the proxy restarted with it" : "Proxy configuration saved successfully");
        await fetchProxyStatus();
      } else {
        const data = await readJSON(res);
        reportError(res, data, notify.setError, "Failed to configure proxy");
        if (data.wentBack) await fetchProxyStatus();
      }
    });
  }

  // restartRoutedInstances restarts, one after the other, the instances that
  // the proxy can't reach since it is new or of another type, as the CLI offers after
  // configure. Each one that came back leaves the list; a failure ends it, so
  // the button stays for the rest.
  async function restartRoutedInstances() {
    const names = [...restartInstances];
    if (names.length === 0) return;
    const question = `Restart ${names.join(", ")}? Each one is unavailable for a few minutes, and users who are working in it are interrupted.`;
    if (!(await ask(question, { action: "Restart", role: "stop", title: "Restart the Instances" }))) return;
    beginRequest(notify);
    let failed = "";
    let done = "";
    try {
      for (const name of names) {
        const failure = await restartInstance(name);
        if (failure) {
          failed = failure;
          break;
        }
        restartInstances = restartInstances.filter((n) => n !== name);
      }
      if (!failed) done = `Restarted ${names.join(", ")}`;
    } catch (e) {
      failed = e.message;
    } finally {
      notify.setLoading(false);
    }
    // reading the dashboard again clears the messages: say what happened after
    await onInstancesChanged?.();
    if (failed) notify.setError(failed);
    else if (done) notify.setSuccess(done);
  }

  function reset() {
    proxyLoad.reset();
    proxyStatus = "Unknown";
    proxyType = "nginx";
    proxyHttpPort = 80;
    proxyHttpsPort = 443;
    proxyDashboardPort = "";
    proxyDashboardDefaultPort = 0;
    proxySSLType = "none";
    proxySSLEmail = "";
    proxiedInstances = [];
    restartInstances = [];
    proxyWarnings = [];
    airgapped = false;
    traefikDashboardPath = "";
    proxyConfiguredType = "";
    configuredProxyType = "";
    traefikShared = null;
    proxyRemovedRestart = false;
    proxyCertificate.clear();
    proxyCertificate.current = null;
    shibbolethGuide.forget();
    proxyFormLoaded = false;
    otherContainersAsk = null;
  }

  const view = {
    get proxyStatus() {
      return proxyStatus;
    },
    get proxyType() {
      return proxyType;
    },
    set proxyType(v) {
      proxyType = v;
    },
    get proxyHttpPort() {
      return proxyHttpPort;
    },
    set proxyHttpPort(v) {
      proxyHttpPort = v;
    },
    get proxyHttpsPort() {
      return proxyHttpsPort;
    },
    set proxyHttpsPort(v) {
      proxyHttpsPort = v;
    },
    get proxyDashboardPort() {
      return proxyDashboardPort;
    },
    set proxyDashboardPort(v) {
      proxyDashboardPort = v;
    },
    get proxyDashboardDefaultPort() {
      return proxyDashboardDefaultPort;
    },
    get proxySSLType() {
      return proxySSLType;
    },
    set proxySSLType(v) {
      proxySSLType = v;
    },
    get letsEncryptEmailHelp() {
      return letsEncryptEmailHelp;
    },
    get letsEncryptHostHelp() {
      return letsEncryptHostHelp;
    },
    get customCertificateHelp() {
      return customCertificateHelp;
    },
    get proxyWarnings() {
      return proxyWarnings;
    },
    proxyCertificate,
    get proxySSLEmail() {
      return proxySSLEmail;
    },
    set proxySSLEmail(v) {
      proxySSLEmail = v;
    },
    get airgapped() {
      return airgapped;
    },
    get proxiedInstances() {
      return proxiedInstances;
    },
    get restartInstances() {
      return restartInstances;
    },
    // the instances the guided Shibboleth setup found to restart (the proxy
    // became another type); restartRoutedInstances restarts them
    noteRestartInstances(names) {
      restartInstances = names;
      proxyRemovedRestart = false;
    },
    get proxyRemovedRestart() {
      return proxyRemovedRestart;
    },
    get proxyConfigured() {
      return proxyConfiguredType !== "";
    },
    // the type of the configured proxy, "" when none is
    get proxyConfiguredType() {
      return proxyConfiguredType;
    },
    // the types the form may switch to from the configured one: no proxy
    // yet, any; nginx, any (Traefik and Apache replace it); Traefik and
    // Apache, only themselves (remove the proxy first)
    get proxyTypeChoices() {
      return proxyConfiguredType === "traefik" || proxyConfiguredType === "apache" ? [proxyConfiguredType] : ["nginx", "traefik", "apache"];
    },
    get traefikShared() {
      return traefikShared;
    },
    get otherContainersAsk() {
      return otherContainersAsk;
    },
    confirmOtherContainers,
    cancelOtherContainers,
    removeProxy,
    get shibbolethGuide() {
      return shibbolethGuide;
    },
    // The link to Traefik's dashboard while Traefik is the configured proxy.
    get traefikDashboardUrl() {
      return traefikDashboardPath ? serverUrl(traefikDashboardPath) : "";
    },
    get proxyLoading() {
      return proxyLoad.loading;
    },
    get proxyError() {
      return proxyLoad.error;
    },
    fetchProxyStatus,
    startProxy,
    stopProxy,
    saveProxyConfig,
    restartRoutedInstances
  };

  return { view, reset };
}
